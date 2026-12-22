package handler

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/analytics"
	"github.com/multica-ai/multica/server/internal/auth"
	"github.com/multica-ai/multica/server/internal/logger"
	obsmetrics "github.com/multica-ai/multica/server/internal/metrics"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const ssoLoginCodeAccountWithoutEmail = "sso_account_no_email"

type SSOLoginRequest struct {
	Code        string `json:"code"`
	RedirectURI string `json:"redirect_uri"`
}

type ssoTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Error       string `json:"error"`
	Message     string `json:"message"`
}

type ssoUserInfo struct {
	Username       string `json:"username"`
	Name           string `json:"name"`
	Nickname       string `json:"nickname"`
	Email          string `json:"email"`
	Picture        string `json:"picture"`
	EmployeeID     string `json:"employee_id"`
	EmployeeNumber *int64 `json:"employee_number"`
	TenantAlias    string `json:"tenant_alias"`
	OperatorType   string `json:"operator_type"`
	Code           *int64 `json:"code"`
	Message        string `json:"message"`
	Error          string `json:"error"`
}

var ssoOAuthClient = &http.Client{Timeout: 15 * time.Second}

func (h *Handler) ssoHTTPClient() *http.Client {
	if h.ssoOAuthHTTPClient != nil {
		return h.ssoOAuthHTTPClient
	}
	return ssoOAuthClient
}

// ssoPublicConfigFromEnv returns the validated SSO base URL and client ID
// safe to expose on /api/config. Both must be valid for SSO sign-in to appear.
func ssoPublicConfigFromEnv() (string, string) {
	baseURL := normalizeSSOBaseURL(os.Getenv("SSO_BASE_URL"))
	clientID := strings.TrimSpace(os.Getenv("SSO_CLIENT_ID"))
	if baseURL == "" || clientID == "" {
		return "", ""
	}
	return baseURL, clientID
}

func normalizeSSOBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return trimmed
}

func (h *Handler) SSOLogin(w http.ResponseWriter, r *http.Request) {
	var req SSOLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "code is required")
		return
	}

	baseURL, clientID := ssoPublicConfigFromEnv()
	clientSecret := strings.TrimSpace(os.Getenv("SSO_CLIENT_SECRET"))
	if baseURL == "" || clientID == "" || clientSecret == "" {
		writeFeatureDisabled(w, "sso_login_not_configured", "SSO login is not configured")
		return
	}

	redirectURI := strings.TrimSpace(req.RedirectURI)
	if redirectURI == "" {
		redirectURI = strings.TrimSpace(os.Getenv("SSO_REDIRECT_URI"))
	}

	tokenForm := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {req.Code},
		"redirect_uri": {redirectURI},
	}
	tokenReq, err := http.NewRequestWithContext(
		r.Context(),
		http.MethodPost,
		baseURL+"/oauth2/access_token",
		strings.NewReader(tokenForm.Encode()),
	)
	if err != nil {
		slog.Error("failed to create sso token request", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenReq.SetBasicAuth(clientID, clientSecret)

	tokenResp, err := h.ssoHTTPClient().Do(tokenReq)
	if err != nil {
		slog.Error("sso oauth token exchange failed", "error", err)
		writeError(w, http.StatusBadGateway, "failed to exchange code with SSO")
		return
	}
	defer tokenResp.Body.Close()

	tokenBody, err := io.ReadAll(io.LimitReader(tokenResp.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to read SSO token response")
		return
	}

	var ssoToken ssoTokenResponse
	if tokenResp.StatusCode != http.StatusOK {
		slog.Error("sso oauth token exchange returned error", "status", tokenResp.StatusCode, "body", string(tokenBody))
		if err := json.Unmarshal(tokenBody, &ssoToken); err == nil &&
			tokenResp.StatusCode == http.StatusBadRequest && ssoToken.Error == "invalid_grant" {
			writeErrorCode(w, http.StatusBadRequest, googleLoginCodeInvalidOAuthCode, "failed to exchange code with SSO")
			return
		}
		writeError(w, http.StatusBadGateway, "failed to exchange code with SSO")
		return
	}

	if err := json.Unmarshal(tokenBody, &ssoToken); err != nil {
		writeError(w, http.StatusBadGateway, "failed to parse SSO token response")
		return
	}
	if ssoToken.Error == "invalid_grant" {
		writeErrorCode(w, http.StatusBadRequest, googleLoginCodeInvalidOAuthCode, "failed to exchange code with SSO")
		return
	}
	if strings.TrimSpace(ssoToken.AccessToken) == "" {
		slog.Error("sso oauth token response has no access token", "body", string(tokenBody))
		writeError(w, http.StatusBadGateway, "invalid SSO token response")
		return
	}

	userInfoReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/oauth2/userinfo", nil)
	if err != nil {
		slog.Error("failed to create sso userinfo request", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	userInfoReq.Header.Set("Authorization", "Bearer "+ssoToken.AccessToken)

	userInfoResp, err := h.ssoHTTPClient().Do(userInfoReq)
	if err != nil {
		slog.Error("sso userinfo fetch failed", "error", err)
		writeError(w, http.StatusBadGateway, "failed to fetch user info from SSO")
		return
	}
	defer userInfoResp.Body.Close()

	userInfoBody, err := io.ReadAll(io.LimitReader(userInfoResp.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to read SSO user info")
		return
	}
	if userInfoResp.StatusCode != http.StatusOK {
		slog.Error("sso userinfo returned error", "status", userInfoResp.StatusCode, "body", string(userInfoBody))
		writeError(w, http.StatusBadGateway, "failed to fetch user info from SSO")
		return
	}

	var ssoUser ssoUserInfo
	if err := json.Unmarshal(userInfoBody, &ssoUser); err != nil {
		writeError(w, http.StatusBadGateway, "failed to parse SSO user info")
		return
	}
	// SSO userinfo may return HTTP 200 with a non-zero application error code.
	if (ssoUser.Code != nil && *ssoUser.Code != 0) || ssoUser.Error != "" {
		var appCode int64
		if ssoUser.Code != nil {
			appCode = *ssoUser.Code
		}
		slog.Error("sso userinfo returned application error", "code", appCode, "error", ssoUser.Error, "message", ssoUser.Message)
		writeError(w, http.StatusBadGateway, "failed to fetch user info from SSO")
		return
	}

	email := strings.ToLower(strings.TrimSpace(ssoUser.Email))
	if email == "" {
		writeErrorCode(w, http.StatusBadRequest, ssoLoginCodeAccountWithoutEmail, "SSO did not provide an email address for this sign-in")
		return
	}

	if auth.IsTemporarilyDisabledUserEmail(email) {
		writeErrorCode(w, http.StatusForbidden, googleLoginCodeAccountDisabled, auth.TemporarilyDisabledUserError)
		return
	}

	user, isNew, err := h.findOrCreateUser(r.Context(), email)
	if err != nil {
		if writeGoogleLoginActionableError(w, err) {
			return
		}
		slog.Warn("sso login user lookup or creation failed", append(logger.RequestAttrs(r), "error", err, "email", email)...)
		writeError(w, http.StatusInternalServerError, "failed to create user")
		return
	}
	if isNew {
		evt := analytics.Signup(uuidToString(user.ID), user.Email, signupSourceFromRequest(r))
		evt.Properties["auth_method"] = "sso"
		obsmetrics.RecordEvent(h.Analytics, h.Metrics, evt)
	}

	profileName := strings.TrimSpace(ssoUser.Nickname)
	if profileName == "" {
		profileName = strings.TrimSpace(ssoUser.Name)
	}
	if profileName == "" {
		profileName = strings.TrimSpace(ssoUser.Username)
	}
	profilePicture := strings.TrimSpace(ssoUser.Picture)

	needsUpdate := false
	newName := user.Name
	newAvatar := user.AvatarUrl

	if profileName != "" && user.Name == strings.Split(email, "@")[0] {
		newName = profileName
		needsUpdate = true
	}
	if profilePicture != "" && !user.AvatarUrl.Valid {
		newAvatar = pgtype.Text{String: profilePicture, Valid: true}
		needsUpdate = true
	}

	if needsUpdate {
		updated, err := h.Queries.UpdateUser(r.Context(), db.UpdateUserParams{
			ID:        user.ID,
			Name:      newName,
			AvatarUrl: newAvatar,
		})
		if err == nil {
			user = updated
		}
	}

	tokenString, err := h.issueJWT(user)
	if err != nil {
		if writeGoogleLoginActionableError(w, err) {
			return
		}
		slog.Warn("sso login failed", append(logger.RequestAttrs(r), "error", err, "email", email)...)
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	if err := auth.SetAuthCookies(w, tokenString); err != nil {
		slog.Warn("failed to set auth cookies", "error", err)
	}

	if h.CFSigner != nil {
		for _, cookie := range h.CFSigner.SignedCookies(time.Now().Add(72 * time.Hour)) {
			http.SetCookie(w, cookie)
		}
	}

	slog.Info("user logged in via sso", append(logger.RequestAttrs(r), "user_id", uuidToString(user.ID), "email", user.Email)...)
	writeJSON(w, http.StatusOK, LoginResponse{
		Token: tokenString,
		User:  h.userToResponse(user),
	})
}

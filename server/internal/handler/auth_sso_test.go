package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestGetConfigSSOFields(t *testing.T) {
	t.Setenv("SSO_BASE_URL", "https://sso.example.com/")
	t.Setenv("SSO_CLIENT_ID", "sso-client-1")
	t.Setenv("SSO_DISPLAY_NAME", "Team SSO")

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	w := httptest.NewRecorder()
	testHandler.GetConfig(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GetConfig: want 200, got %d: %s", w.Code, w.Body.String())
	}

	var cfg AppConfig
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if cfg.SSOBaseURL != "https://sso.example.com" {
		t.Fatalf("sso_base_url: want https://sso.example.com, got %q", cfg.SSOBaseURL)
	}
	if cfg.SSOClientID != "sso-client-1" {
		t.Fatalf("sso_client_id: want sso-client-1, got %q", cfg.SSOClientID)
	}
	if cfg.SSODisplayName != "Team SSO" {
		t.Fatalf("sso_display_name: want Team SSO, got %q", cfg.SSODisplayName)
	}
}

func TestSSOLoginTokenAndUserInfoErrors(t *testing.T) {
	t.Setenv("SSO_BASE_URL", "https://sso.example.com")
	t.Setenv("SSO_CLIENT_ID", "sso-client")
	t.Setenv("SSO_CLIENT_SECRET", "sso-secret")
	t.Setenv("SSO_REDIRECT_URI", "http://localhost:3000/auth/sso/callback")

	tests := []struct {
		name           string
		tokenStatus    int
		tokenBody      string
		userInfoStatus int
		userInfoBody   string
		wantStatus     int
		wantCode       string
	}{
		{
			name:        "invalid grant on 400",
			tokenStatus: http.StatusBadRequest,
			tokenBody:   `{"error":"invalid_grant"}`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "oauth_code_invalid",
		},
		{
			name:           "userinfo 200 with non-zero code",
			tokenStatus:    http.StatusOK,
			tokenBody:      `{"access_token":"tok-1"}`,
			userInfoStatus: http.StatusOK,
			userInfoBody:   `{"code":401,"message":"token expired","error":"expired_token"}`,
			wantStatus:     http.StatusBadGateway,
		},
		{
			name:           "userinfo missing email",
			tokenStatus:    http.StatusOK,
			tokenBody:      `{"access_token":"tok-1"}`,
			userInfoStatus: http.StatusOK,
			userInfoBody:   `{"username":"alice","nickname":"Alice"}`,
			wantStatus:     http.StatusBadRequest,
			wantCode:       "sso_account_no_email",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHandler(Config{})
			h.ssoOAuthHTTPClient = &http.Client{Transport: googleRoundTripper(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/oauth2/access_token":
					user, pass, ok := req.BasicAuth()
					if !ok || user != "sso-client" || pass != "sso-secret" {
						t.Fatalf("expected Basic auth with client credentials, got ok=%v user=%q", ok, user)
					}
					body, _ := io.ReadAll(req.Body)
					vals, _ := url.ParseQuery(string(body))
					if vals.Get("grant_type") != "authorization_code" || vals.Get("code") != "auth-code" {
						t.Fatalf("unexpected token form: %q", string(body))
					}
					return googleResponse(req, tt.tokenStatus, tt.tokenBody), nil
				case "/oauth2/userinfo":
					if got := req.Header.Get("Authorization"); got != "Bearer tok-1" {
						t.Fatalf("unexpected Authorization header: %q", got)
					}
					return googleResponse(req, tt.userInfoStatus, tt.userInfoBody), nil
				default:
					t.Fatalf("unexpected SSO path: %s", req.URL.Path)
					return nil, nil
				}
			})}

			req := httptest.NewRequest(http.MethodPost, "/auth/sso", strings.NewReader(`{"code":"auth-code"}`))
			var got struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}
			testutil.Call(t, h.SSOLogin, req).Want(tt.wantStatus).JSON(&got)
			if got.Code != tt.wantCode || got.Error == "" {
				t.Fatalf("want code=%q with non-empty error, got %+v", tt.wantCode, got)
			}
		})
	}
}

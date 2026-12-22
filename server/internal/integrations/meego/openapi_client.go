package meego

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OpenAPIClient speaks the official Feishu Project / Meego Plugin OpenAPI
// (https://meego-hc.larkoffice.com/b/helpcenter/1p8d7djs/4id4bvnf):
//   - Exchanges MEEGO_PLUGIN_ID + MEEGO_PLUGIN_SECRET for X-PLUGIN-TOKEN
//   - Passes X-USER-KEY of the acting member on every space/work-item request
//     so Meego enforces that member's permissions and audit trail.
type cachedOptionsEntry struct {
	options   []FieldOption
	expiresAt time.Time
}

type cachedRelationMapEntry struct {
	targetByRelID map[string]string // relation_id -> target work_item_type_key (same space)
	expiresAt     time.Time
}

type OpenAPIClient struct {
	BaseURL      string
	PluginID     string
	PluginSecret string
	HTTPClient   *http.Client

	mu          sync.Mutex
	cachedToken string
	tokenExpiry time.Time

	metaMu          sync.Mutex
	relationCache   map[string]cachedRelationMapEntry // projectKey -> relation map
	typeOptionCache map[string]cachedOptionsEntry     // projectKey + ":" + typeKey -> options
	businessCache   map[string]cachedOptionsEntry     // projectKey -> business options
}

// NewOpenAPIClientFromEnv returns an OpenAPIClient when MEEGO_PLUGIN_ID and
// MEEGO_PLUGIN_SECRET are both configured; otherwise returns nil.
func NewOpenAPIClientFromEnv() *OpenAPIClient {
	pluginID := strings.TrimSpace(os.Getenv("MEEGO_PLUGIN_ID"))
	pluginSecret := strings.TrimSpace(os.Getenv("MEEGO_PLUGIN_SECRET"))
	if pluginID == "" || pluginSecret == "" {
		return nil
	}
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("MEEGO_API_BASE_URL")), "/")
	if baseURL == "" {
		baseURL = defaultMeegoAPIBaseURL
	}
	return &OpenAPIClient{
		BaseURL:      baseURL,
		PluginID:     pluginID,
		PluginSecret: pluginSecret,
		HTTPClient:   &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *OpenAPIClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *OpenAPIClient) getPluginToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.cachedToken != "" && time.Now().Before(c.tokenExpiry) {
		tok := c.cachedToken
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()

	body, _ := json.Marshal(map[string]any{
		"plugin_id":     c.PluginID,
		"plugin_secret": c.PluginSecret,
		"type":          0,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/open_api/authen/plugin_token", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("request plugin_token: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Error struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		} `json:"error"`
		Data struct {
			Token      string `json:"token"`
			ExpireTime int    `json:"expire_time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("parse plugin_token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || parsed.Error.Code != 0 || parsed.Data.Token == "" {
		return "", fmt.Errorf("meego plugin_token failed (status=%d code=%d): %s", resp.StatusCode, parsed.Error.Code, parsed.Error.Msg)
	}

	ttl := time.Duration(parsed.Data.ExpireTime) * time.Second
	if ttl <= 5*time.Minute {
		ttl = 30 * time.Minute
	} else {
		ttl -= 5 * time.Minute
	}

	c.mu.Lock()
	c.cachedToken = parsed.Data.Token
	c.tokenExpiry = time.Now().Add(ttl)
	c.mu.Unlock()
	return parsed.Data.Token, nil
}

type openAPIResponse struct {
	ErrCode int    `json:"err_code"`
	ErrMsg  string `json:"err_msg"`
	Err     *struct {
		Code  int    `json:"code"`
		Msg   string `json:"msg"`
		LogID string `json:"log_id"`
	} `json:"err"`
	Data json.RawMessage `json:"data"`
}

func (c *OpenAPIClient) doJSON(ctx context.Context, method, path, userKey string, payload any) (json.RawMessage, error) {
	token, err := c.getPluginToken(ctx)
	if err != nil {
		return nil, err
	}

	var bodyReader io.Reader
	if payload != nil && method != http.MethodGet {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-PLUGIN-TOKEN", token)
	if uk := strings.TrimSpace(userKey); uk != "" {
		req.Header.Set("X-USER-KEY", uk)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var env openAPIResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("meego api %s returned HTTP %d: %s", path, resp.StatusCode, string(raw))
		}
		return nil, fmt.Errorf("parse meego api %s response: %w", path, err)
	}
	if resp.StatusCode >= 400 || env.ErrCode != 0 {
		msg := env.ErrMsg
		if env.Err != nil && env.Err.Msg != "" {
			msg = env.Err.Msg
		}
		if env.ErrCode == 10301 {
			return nil, fmt.Errorf("Meego 插件权限校验失败 (code=10301)：请确认已在目标 Meego 空间安装该插件，并在插件开发者后台开启对应的 OpenAPI 权限。(%s)", msg)
		}
		return nil, fmt.Errorf("meego api %s failed (http=%d code=%d): %s", path, resp.StatusCode, env.ErrCode, msg)
	}
	return env.Data, nil
}

func (c *OpenAPIClient) Status(ctx context.Context) (AuthStatus, error) {
	if _, err := c.getPluginToken(ctx); err != nil {
		return AuthStatus{
			Authenticated: false,
			Provider:      "meego_plugin",
			Endpoint:      c.BaseURL,
			PluginID:      c.PluginID,
			Message:       err.Error(),
		}, nil
	}
	return AuthStatus{
		Authenticated: true,
		Provider:      "meego_plugin",
		Endpoint:      c.BaseURL,
		PluginID:      c.PluginID,
	}, nil
}

func (c *OpenAPIClient) ResolveUsersByEmail(ctx context.Context, emails []string) ([]MeegoUser, error) {
	cleaned := make([]string, 0, len(emails))
	for _, e := range emails {
		if v := strings.TrimSpace(e); v != "" {
			cleaned = append(cleaned, v)
		}
	}
	if len(cleaned) == 0 {
		return []MeegoUser{}, nil
	}
	data, err := c.doJSON(ctx, http.MethodPost, "/open_api/user/query", "", map[string]any{
		"emails": cleaned,
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		UserKey   string `json:"user_key"`
		Username  string `json:"username"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
		NameCn    string `json:"name_cn"`
		Name      struct {
			Default string `json:"default"`
			ZhCN    string `json:"zh_cn"`
			EnUS    string `json:"en_us"`
		} `json:"name"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse meego users: %w", err)
	}
	out := make([]MeegoUser, 0, len(rows))
	for _, r := range rows {
		name := strings.TrimSpace(r.Name.ZhCN)
		if name == "" {
			name = strings.TrimSpace(r.Name.Default)
		}
		if name == "" {
			name = strings.TrimSpace(r.NameCn)
		}
		if name == "" {
			name = strings.TrimSpace(r.Name.EnUS)
		}
		out = append(out, MeegoUser{
			UserKey:   strings.TrimSpace(r.UserKey),
			Username:  strings.TrimSpace(r.Username),
			Email:     strings.ToLower(strings.TrimSpace(r.Email)),
			Name:      name,
			AvatarURL: strings.TrimSpace(r.AvatarURL),
		})
	}
	return out, nil
}

func extractSpaceIdentifier(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if u, err := url.Parse(s); err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) > 0 && parts[0] != "" {
				return parts[0]
			}
		}
	}
	return s
}

func (c *OpenAPIClient) probeSpaceByIdentifier(ctx context.Context, userKey, identifier string) *ProjectInfo {
	id := strings.TrimSpace(identifier)
	if id == "" || strings.ContainsAny(id, " /\t\n") {
		return nil
	}
	types, err := c.ListWorkItemTypes(ctx, userKey, id)
	if err != nil || len(types) == 0 {
		return nil
	}

	projectKey := ""
	simpleName := ""
	if len(id) == 24 && isHex(id) {
		projectKey = id
	} else {
		simpleName = id
	}

	// Fetch 1 work item to resolve both canonical project_key and simple_name.
	for _, wt := range types {
		data, err := c.doJSON(ctx, http.MethodPost, "/open_api/"+url.PathEscape(id)+"/work_item/filter", userKey, map[string]any{
			"work_item_type_keys": []string{wt.TypeKey},
			"page_num":            1,
			"page_size":           1,
		})
		if err != nil {
			continue
		}
		var rows []openAPIWorkItem
		if err := json.Unmarshal(data, &rows); err == nil && len(rows) > 0 {
			if strings.TrimSpace(rows[0].ProjectKey) != "" {
				projectKey = strings.TrimSpace(rows[0].ProjectKey)
			}
			if strings.TrimSpace(rows[0].SimpleName) != "" {
				simpleName = strings.TrimSpace(rows[0].SimpleName)
			}
			break
		}
	}

	if projectKey == "" {
		projectKey = id
	}
	webURL := ""
	if simpleName != "" {
		webURL = strings.TrimRight(c.BaseURL, "/") + "/" + simpleName
	}
	name := simpleName
	if name == "" {
		name = projectKey
	}
	return &ProjectInfo{
		ProjectKey: projectKey,
		SimpleName: simpleName,
		Name:       name,
		WebURL:     webURL,
	}
}

func (c *OpenAPIClient) SearchProjects(ctx context.Context, userKey, query string) ([]ProjectInfo, error) {
	q := strings.TrimSpace(query)
	identifier := extractSpaceIdentifier(q)

	// If query is provided, try direct lookup by simple_name, project_key, or pasted Meego URL first
	// so users can immediately resolve a space like "bytereplay", its URL, or its 24-char key.
	if identifier != "" {
		reqBody := map[string]any{"user_key": userKey}
		isHexKey := len(identifier) == 24 && isHex(identifier)
		if isHexKey {
			reqBody["project_keys"] = []string{identifier}
		} else {
			reqBody["simple_names"] = []string{identifier}
		}
		if detailData, err := c.doJSON(ctx, http.MethodPost, "/open_api/projects/detail", userKey, reqBody); err == nil {
			if parsed := parseOpenAPIProjectDetailMap(c.BaseURL, detailData); len(parsed) > 0 {
				return parsed, nil
			}
		}
		// Fallback when plugin has work-item permissions in the space but not global project/detail scope.
		if probed := c.probeSpaceByIdentifier(ctx, userKey, identifier); probed != nil {
			return []ProjectInfo{*probed}, nil
		}
	}

	// List all spaces where this plugin is installed and userKey has access.
	keysData, err := c.doJSON(ctx, http.MethodPost, "/open_api/projects", userKey, map[string]any{
		"user_key": userKey,
	})
	if err != nil {
		return nil, err
	}
	var projectKeys []string
	if err := json.Unmarshal(keysData, &projectKeys); err != nil {
		return nil, fmt.Errorf("parse meego project keys: %w", err)
	}
	if len(projectKeys) == 0 {
		return []ProjectInfo{}, nil
	}

	detailData, err := c.doJSON(ctx, http.MethodPost, "/open_api/projects/detail", userKey, map[string]any{
		"project_keys": projectKeys,
		"user_key":     userKey,
	})
	if err != nil {
		return nil, err
	}
	all := parseOpenAPIProjectDetailMap(c.BaseURL, detailData)
	if q == "" {
		return all, nil
	}
	lowerQ := strings.ToLower(q)
	filtered := make([]ProjectInfo, 0, len(all))
	for _, p := range all {
		if strings.Contains(strings.ToLower(p.Name), lowerQ) ||
			strings.Contains(strings.ToLower(p.SimpleName), lowerQ) ||
			strings.Contains(strings.ToLower(p.ProjectKey), lowerQ) {
			filtered = append(filtered, p)
		}
	}
	return filtered, nil
}

func parseOpenAPIProjectDetailMap(baseURL string, data []byte) []ProjectInfo {
	var m map[string]struct {
		ProjectKey string `json:"project_key"`
		Name       string `json:"name"`
		SimpleName string `json:"simple_name"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	out := make([]ProjectInfo, 0, len(m))
	for k, v := range m {
		pk := strings.TrimSpace(v.ProjectKey)
		if pk == "" {
			pk = k
		}
		sn := strings.TrimSpace(v.SimpleName)
		webURL := ""
		if sn != "" {
			webURL = strings.TrimRight(baseURL, "/") + "/" + sn
		}
		out = append(out, ProjectInfo{
			ProjectKey: pk,
			SimpleName: sn,
			Name:       strings.TrimSpace(v.Name),
			WebURL:     webURL,
		})
	}
	return out
}

func (c *OpenAPIClient) ListWorkItemTypes(ctx context.Context, userKey, projectKey string) ([]WorkItemType, error) {
	data, err := c.doJSON(ctx, http.MethodGet, "/open_api/"+url.PathEscape(projectKey)+"/work_item/all-types", userKey, nil)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		TypeKey   string `json:"type_key"`
		APIName   string `json:"api_name"`
		Name      string `json:"name"`
		IsDisable int    `json:"is_disable"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse meego work item types: %w", err)
	}
	out := make([]WorkItemType, 0, len(rows))
	for _, r := range rows {
		if r.IsDisable == 1 {
			continue
		}
		out = append(out, WorkItemType{
			TypeKey: r.TypeKey,
			APIName: r.APIName,
			Name:    r.Name,
		})
	}
	return out, nil
}

func (c *OpenAPIClient) ListFields(ctx context.Context, userKey, projectKey, workItemTypeKey string) ([]FieldDef, error) {
	data, err := c.doJSON(ctx, http.MethodPost, "/open_api/"+url.PathEscape(projectKey)+"/field/all", userKey, map[string]any{
		"work_item_type_key": workItemTypeKey,
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		FieldKey          string `json:"field_key"`
		FieldAlias        string `json:"field_alias"`
		FieldName         string `json:"field_name"`
		FieldTypeKey      string `json:"field_type_key"`
		RelationID        string `json:"relation_id"`
		ValueGenerateMode string `json:"value_generate_mode"`
		Options           []struct {
			Value any    `json:"value"`
			Label string `json:"label"`
		} `json:"options"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse meego fields: %w", err)
	}
	out := make([]FieldDef, 0, len(rows))
	hasRelatedFields := false
	needsBusinessFallback := false
	for _, r := range rows {
		fd := FieldDef{
			FieldKey:          r.FieldKey,
			FieldAlias:        strings.TrimSpace(r.FieldAlias),
			FieldName:         r.FieldName,
			FieldTypeKey:      r.FieldTypeKey,
			RelationID:        strings.TrimSpace(r.RelationID),
			ValueGenerateMode: strings.TrimSpace(r.ValueGenerateMode),
		}
		for _, opt := range r.Options {
			fd.Options = append(fd.Options, FieldOption{
				Value: anyToString(opt.Value),
				Label: opt.Label,
			})
		}
		if (fd.FieldTypeKey == "work_item_related_select" || fd.FieldTypeKey == "work_item_related_multi_select") && len(fd.Options) == 0 {
			hasRelatedFields = true
		}
		if fd.FieldTypeKey == "business" && len(fd.Options) == 0 {
			needsBusinessFallback = true
		}
		out = append(out, fd)
	}

	if needsBusinessFallback {
		if bizOpts := c.listBusinessOptions(ctx, userKey, projectKey); len(bizOpts) > 0 {
			for i := range out {
				if out[i].FieldTypeKey == "business" && len(out[i].Options) == 0 {
					out[i].Options = bizOpts
				}
			}
		}
	}

	if hasRelatedFields {
		relTargets := c.listRelationTargetTypes(ctx, userKey, projectKey)
		for i := range out {
			ft := out[i].FieldTypeKey
			if ft != "work_item_related_select" && ft != "work_item_related_multi_select" {
				continue
			}
			targetType := relTargets[out[i].RelationID]
			if targetType == "" {
				lower := strings.ToLower(out[i].FieldKey + " " + out[i].FieldAlias + " " + out[i].FieldName)
				switch {
				case strings.Contains(lower, "version") || strings.Contains(lower, "版本"):
					targetType = "version"
				case strings.Contains(lower, "sprint") || strings.Contains(lower, "迭代"):
					targetType = "sprint"
				}
			}
			if targetType == "version" || targetType == "sprint" {
				if opts := c.listRelatedTypeOptions(ctx, userKey, projectKey, targetType); len(opts) > 0 {
					out[i].Options = opts
				}
			}
		}
	}

	return out, nil
}

func (c *OpenAPIClient) listRelationTargetTypes(ctx context.Context, userKey, projectKey string) map[string]string {
	c.metaMu.Lock()
	if c.relationCache != nil {
		if entry, ok := c.relationCache[projectKey]; ok && time.Now().Before(entry.expiresAt) {
			c.metaMu.Unlock()
			return entry.targetByRelID
		}
	}
	c.metaMu.Unlock()

	data, err := c.doJSON(ctx, http.MethodGet, "/open_api/"+url.PathEscape(projectKey)+"/work_item/relation", userKey, nil)
	if err != nil {
		return nil
	}
	var rows []struct {
		ID              string `json:"id"`
		RelationDetails []struct {
			WorkItemTypeKey string `json:"work_item_type_key"`
			ProjectKey      string `json:"project_key"`
		} `json:"relation_details"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.ID == "" || len(r.RelationDetails) == 0 {
			continue
		}
		// Prefer target inside the same project space.
		for _, d := range r.RelationDetails {
			if d.ProjectKey == projectKey && d.WorkItemTypeKey != "" {
				out[r.ID] = d.WorkItemTypeKey
				break
			}
		}
		if _, ok := out[r.ID]; !ok && r.RelationDetails[0].WorkItemTypeKey != "" {
			out[r.ID] = r.RelationDetails[0].WorkItemTypeKey
		}
	}

	c.metaMu.Lock()
	if c.relationCache == nil {
		c.relationCache = make(map[string]cachedRelationMapEntry)
	}
	c.relationCache[projectKey] = cachedRelationMapEntry{
		targetByRelID: out,
		expiresAt:     time.Now().Add(2 * time.Minute),
	}
	c.metaMu.Unlock()
	return out
}

func (c *OpenAPIClient) listRelatedTypeOptions(ctx context.Context, userKey, projectKey, targetTypeKey string) []FieldOption {
	cacheKey := projectKey + ":" + targetTypeKey
	c.metaMu.Lock()
	if c.typeOptionCache != nil {
		if entry, ok := c.typeOptionCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			c.metaMu.Unlock()
			return entry.options
		}
	}
	c.metaMu.Unlock()

	var opts []FieldOption
	for page := 1; page <= 2; page++ {
		data, err := c.doJSON(ctx, http.MethodPost, "/open_api/"+url.PathEscape(projectKey)+"/work_item/filter", userKey, map[string]any{
			"work_item_type_keys": []string{targetTypeKey},
			"page_num":            page,
			"page_size":           50,
		})
		if err != nil {
			break
		}
		var rows []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 {
			break
		}
		for _, r := range rows {
			if r.ID > 0 && strings.TrimSpace(r.Name) != "" {
				opts = append(opts, FieldOption{
					Value: strconv.FormatInt(r.ID, 10),
					Label: strings.TrimSpace(r.Name),
				})
			}
		}
		if len(rows) < 50 {
			break
		}
	}

	c.metaMu.Lock()
	if c.typeOptionCache == nil {
		c.typeOptionCache = make(map[string]cachedOptionsEntry)
	}
	c.typeOptionCache[cacheKey] = cachedOptionsEntry{
		options:   opts,
		expiresAt: time.Now().Add(2 * time.Minute),
	}
	c.metaMu.Unlock()
	return opts
}

func (c *OpenAPIClient) listBusinessOptions(ctx context.Context, userKey, projectKey string) []FieldOption {
	c.metaMu.Lock()
	if c.businessCache != nil {
		if entry, ok := c.businessCache[projectKey]; ok && time.Now().Before(entry.expiresAt) {
			c.metaMu.Unlock()
			return entry.options
		}
	}
	c.metaMu.Unlock()

	data, err := c.doJSON(ctx, http.MethodGet, "/open_api/"+url.PathEscape(projectKey)+"/business/all", userKey, nil)
	if err != nil {
		return nil
	}
	var rows []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Disabled bool   `json:"disabled"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil
	}
	opts := make([]FieldOption, 0, len(rows))
	for _, r := range rows {
		if r.Disabled || strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Name) == "" {
			continue
		}
		opts = append(opts, FieldOption{
			Value: strings.TrimSpace(r.ID),
			Label: strings.TrimSpace(r.Name),
		})
	}

	c.metaMu.Lock()
	if c.businessCache == nil {
		c.businessCache = make(map[string]cachedOptionsEntry)
	}
	c.businessCache[projectKey] = cachedOptionsEntry{
		options:   opts,
		expiresAt: time.Now().Add(2 * time.Minute),
	}
	c.metaMu.Unlock()
	return opts
}

func (c *OpenAPIClient) resolveMissingRelatedIDs(ctx context.Context, userKey, projectKey string, item openAPIWorkItem, defs []FieldDef) map[string]string {
	known := make(map[string]struct{})
	for _, d := range defs {
		for _, o := range d.Options {
			if o.Value != "" && o.Label != "" {
				known[o.Value] = struct{}{}
			}
		}
	}
	var missing []int64
	seen := make(map[int64]struct{})
	collect := func(v any) {
		switch n := v.(type) {
		case float64:
			id := int64(n)
			if id > 0 {
				if _, ok := known[strconv.FormatInt(id, 10)]; !ok {
					if _, dup := seen[id]; !dup {
						seen[id] = struct{}{}
						missing = append(missing, id)
					}
				}
			}
		case []any:
			for _, elem := range n {
				if f, ok := elem.(float64); ok {
					id := int64(f)
					if id > 0 {
						if _, ok := known[strconv.FormatInt(id, 10)]; !ok {
							if _, dup := seen[id]; !dup {
								seen[id] = struct{}{}
								missing = append(missing, id)
							}
						}
					}
				}
			}
		}
	}
	for _, f := range item.Fields {
		if f.FieldTypeKey == "work_item_related_select" || f.FieldTypeKey == "work_item_related_multi_select" {
			collect(f.FieldValue)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if len(missing) > 50 {
		missing = missing[:50]
	}
	data, err := c.doJSON(ctx, http.MethodPost, "/open_api/"+url.PathEscape(projectKey)+"/work_item/filter", userKey, map[string]any{
		"work_item_type_keys": []string{"version", "sprint", "story", "issue"},
		"work_item_ids":       missing,
		"page_num":            1,
		"page_size":           len(missing),
	})
	if err != nil {
		return nil
	}
	var rows []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil
	}
	resolved := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.ID > 0 && strings.TrimSpace(r.Name) != "" {
			resolved[strconv.FormatInt(r.ID, 10)] = strings.TrimSpace(r.Name)
		}
	}
	return resolved
}

func (c *OpenAPIClient) ListSprints(ctx context.Context, userKey, projectKey string) ([]SprintInfo, error) {
	// Try sprint first, then version if sprint is unavailable in this space.
	for _, typeKey := range []string{"sprint", "version"} {
		items, err := c.ListWorkItems(ctx, userKey, projectKey, "", typeKey, "", 30)
		if err != nil || len(items) == 0 {
			continue
		}
		out := make([]SprintInfo, 0, len(items))
		for _, it := range items {
			out = append(out, SprintInfo{
				ID:         it.WorkItemID,
				Name:       it.Name,
				TypeKey:    typeKey,
				StatusName: it.StatusName,
				WebURL:     it.WebURL,
			})
		}
		return out, nil
	}
	return []SprintInfo{}, nil
}

type openAPIUserDetail struct {
	UserKey  string `json:"user_key"`
	Username string `json:"username"`
	Email    string `json:"email"`
	NameCN   string `json:"name_cn"`
	NameEN   string `json:"name_en"`
}

type openAPIWorkItem struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	ProjectKey      string `json:"project_key"`
	SimpleName      string `json:"simple_name"`
	WorkItemTypeKey string `json:"work_item_type_key"`
	Pattern         string `json:"pattern"`
	SubStage        string `json:"sub_stage"`
	UpdatedAt       int64  `json:"updated_at"`
	CreatedBy       string `json:"created_by"`
	WorkItemStatus  *struct {
		StateKey string `json:"state_key"`
	} `json:"work_item_status"`
	CurrentNodes []struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Owners []string `json:"owners"`
	} `json:"current_nodes"`
	UserDetails []openAPIUserDetail `json:"user_details"`
	MultiTexts  []struct {
		FieldKey   string `json:"field_key"`
		FieldValue struct {
			DocText string `json:"doc_text"`
		} `json:"field_value"`
	} `json:"multi_texts"`
	Fields []struct {
		FieldKey     string `json:"field_key"`
		FieldName    string `json:"field_name"`
		FieldTypeKey string `json:"field_type_key"`
		FieldValue   any    `json:"field_value"`
	} `json:"fields"`
}

func (c *OpenAPIClient) ListWorkItems(ctx context.Context, userKey, projectKey, simpleName, typeKey, _ string, limit int) ([]WorkItemSummary, error) {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	data, err := c.doJSON(ctx, http.MethodPost, "/open_api/"+url.PathEscape(projectKey)+"/work_item/filter", userKey, map[string]any{
		"work_item_type_keys": []string{typeKey},
		"page_num":            1,
		"page_size":           limit,
	})
	if err != nil {
		return nil, err
	}
	var rows []openAPIWorkItem
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse meego work_item/filter: %w", err)
	}
	fieldDefs, _ := c.ListFields(ctx, userKey, projectKey, typeKey)
	out := make([]WorkItemSummary, 0, len(rows))
	for _, r := range rows {
		detail := c.convertOpenAPIWorkItem(r, simpleName, fieldDefs)
		out = append(out, WorkItemSummary{
			WorkItemID:   detail.WorkItemID,
			Name:         detail.Name,
			Description:  detail.Description,
			WorkItemType: detail.WorkItemType,
			StatusKey:    detail.StatusKey,
			StatusName:   detail.StatusName,
			PriorityKey:  detail.PriorityKey,
			PriorityName: detail.PriorityName,
			UpdatedAt:    detail.UpdatedAt,
			WebURL:       detail.WebURL,
		})
	}
	return out, nil
}

func (c *OpenAPIClient) GetWorkItem(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID string) (*WorkItemDetail, error) {
	numID, err := strconv.ParseInt(strings.TrimSpace(workItemID), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid meego work_item_id %q: %w", workItemID, err)
	}
	if strings.TrimSpace(workItemTypeKey) == "" {
		workItemTypeKey = "story"
	}
	path := fmt.Sprintf("/open_api/%s/work_item/%s/query", url.PathEscape(projectKey), url.PathEscape(workItemTypeKey))
	data, err := c.doJSON(ctx, http.MethodPost, path, userKey, map[string]any{
		"work_item_ids": []int64{numID},
		"expand": map[string]any{
			"need_workflow":    true,
			"need_multi_text":  true,
			"need_user_detail": true,
		},
	})
	if err != nil {
		return nil, err
	}
	var rows []openAPIWorkItem
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse meego workitem query: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("meego work item %s not found", workItemID)
	}

	// Best-effort field metadata enrichment so UI gets Chinese field names & option labels.
	fieldDefs, _ := c.ListFields(ctx, userKey, projectKey, workItemTypeKey)
	if extraNames := c.resolveMissingRelatedIDs(ctx, userKey, projectKey, rows[0], fieldDefs); len(extraNames) > 0 {
		for i := range fieldDefs {
			if fieldDefs[i].FieldTypeKey == "work_item_related_select" || fieldDefs[i].FieldTypeKey == "work_item_related_multi_select" {
				for id, name := range extraNames {
					fieldDefs[i].Options = append(fieldDefs[i].Options, FieldOption{Value: id, Label: name})
				}
			}
		}
	}
	detail := c.convertOpenAPIWorkItem(rows[0], "", fieldDefs)
	return detail, nil
}

func (c *OpenAPIClient) convertOpenAPIWorkItem(r openAPIWorkItem, fallbackSimpleName string, defs []FieldDef) *WorkItemDetail {
	defByKey := make(map[string]FieldDef, len(defs))
	for _, d := range defs {
		defByKey[d.FieldKey] = d
	}
	userByKey := make(map[string]openAPIUserDetail, len(r.UserDetails))
	for _, u := range r.UserDetails {
		if uk := strings.TrimSpace(u.UserKey); uk != "" {
			userByKey[uk] = u
		}
	}

	sn := strings.TrimSpace(r.SimpleName)
	if sn == "" {
		sn = strings.TrimSpace(fallbackSimpleName)
	}
	webURL := ""
	if sn != "" && r.WorkItemTypeKey != "" && r.ID > 0 {
		webURL = fmt.Sprintf("%s/%s/%s/detail/%d", strings.TrimRight(c.BaseURL, "/"), sn, r.WorkItemTypeKey, r.ID)
	}
	updatedAt := ""
	if r.UpdatedAt > 0 {
		// Meego timestamps are milliseconds since epoch.
		ts := r.UpdatedAt
		if ts > 1e12 {
			updatedAt = time.UnixMilli(ts).UTC().Format(time.RFC3339)
		} else {
			updatedAt = time.Unix(ts, 0).UTC().Format(time.RFC3339)
		}
	}

	flowMode := r.Pattern
	if strings.EqualFold(flowMode, "node") {
		flowMode = "节点流"
	} else if strings.EqualFold(flowMode, "state") {
		flowMode = "状态流"
	}

	statusKey := ""
	statusName := ""
	if r.WorkItemStatus != nil && strings.TrimSpace(r.WorkItemStatus.StateKey) != "" {
		statusKey = strings.TrimSpace(r.WorkItemStatus.StateKey)
	}
	if statusKey == "" && strings.TrimSpace(r.SubStage) != "" {
		statusKey = strings.TrimSpace(r.SubStage)
	}
	if len(r.CurrentNodes) > 0 {
		nodeNames := make([]string, 0, len(r.CurrentNodes))
		for _, n := range r.CurrentNodes {
			if n.Name != "" {
				nodeNames = append(nodeNames, n.Name)
			}
			if statusKey == "" {
				statusKey = n.ID
			}
		}
		if len(nodeNames) > 0 {
			statusName = strings.Join(nodeNames, ", ")
		}
	}
	if statusName == "" && statusKey != "" {
		if subDef, ok := defByKey["sub_stage"]; ok {
			statusName = resolveOptionDisplay(statusKey, subDef.Options)
		} else if stDef, ok := defByKey["work_item_status"]; ok {
			statusName = resolveOptionDisplay(statusKey, stDef.Options)
		}
	}

	creatorEmail := ""
	if u, ok := userByKey[strings.TrimSpace(r.CreatedBy)]; ok {
		creatorEmail = strings.ToLower(strings.TrimSpace(u.Email))
	}

	detail := &WorkItemDetail{
		WorkItemID:   strconv.FormatInt(r.ID, 10),
		Name:         strings.TrimSpace(r.Name),
		ProjectKey:   r.ProjectKey,
		SimpleName:   sn,
		WorkItemType: r.WorkItemTypeKey,
		FlowMode:     flowMode,
		StatusKey:    statusKey,
		StatusName:   statusName,
		UpdatedAt:    updatedAt,
		WebURL:       webURL,
		CreatorEmail: creatorEmail,
	}

	for _, f := range r.Fields {
		def := defByKey[f.FieldKey]
		fieldName := def.FieldName
		if fieldName == "" {
			fieldName = f.FieldName
		}
		display := formatOpenAPIFieldDisplay(f.FieldTypeKey, f.FieldValue, def.Options, userByKey)
		detail.Fields = append(detail.Fields, RawFieldValue{
			FieldKey:     f.FieldKey,
			FieldName:    fieldName,
			FieldTypeKey: f.FieldTypeKey,
			Value:        f.FieldValue,
			DisplayValue: display,
		})
		switch f.FieldKey {
		case "description":
			if detail.Description == "" {
				detail.Description = display
			}
		case "priority":
			detail.PriorityName = display
			if m, ok := f.FieldValue.(map[string]any); ok {
				detail.PriorityKey = anyToString(m["value"])
			} else if s := anyToString(f.FieldValue); s != "" {
				detail.PriorityKey = s
			}
		case "work_item_status", "sub_stage":
			if detail.StatusName == "" && display != "" {
				detail.StatusName = display
			}
		case "role_owners":
			detail.RoleMembers = append(detail.RoleMembers, extractRoleOwners(f.FieldValue, userByKey)...)
		}
	}
	if detail.Description == "" {
		for _, mt := range r.MultiTexts {
			if mt.FieldKey == "description" && strings.TrimSpace(mt.FieldValue.DocText) != "" {
				detail.Description = strings.TrimSpace(mt.FieldValue.DocText)
				break
			}
		}
	}
	if detail.StatusName == "" {
		detail.StatusName = detail.StatusKey
	}
	return detail
}

func formatOpenAPIFieldDisplay(fieldTypeKey string, raw any, options []FieldOption, userByKey map[string]openAPIUserDetail) string {
	if raw == nil {
		return ""
	}
	switch fieldTypeKey {
	case "date":
		if num, ok := raw.(float64); ok && num > 1e11 {
			return time.UnixMilli(int64(num)).UTC().Format("2006-01-02")
		}
	case "user":
		if uk := anyToString(raw); uk != "" {
			if u, ok := userByKey[uk]; ok {
				if strings.TrimSpace(u.NameCN) != "" {
					return strings.TrimSpace(u.NameCN)
				}
				if strings.TrimSpace(u.NameEN) != "" {
					return strings.TrimSpace(u.NameEN)
				}
			}
			return uk
		}
	}
	return resolveOptionDisplay(raw, options)
}

func resolveOptionDisplay(raw any, options []FieldOption) string {
	optByVal := make(map[string]string, len(options))
	for _, o := range options {
		if o.Value != "" && o.Label != "" {
			optByVal[o.Value] = o.Label
		}
	}
	if len(optByVal) > 0 {
		switch v := raw.(type) {
		case string:
			if lbl, ok := optByVal[v]; ok {
				return lbl
			}
		case float64:
			key := strconv.FormatInt(int64(v), 10)
			if lbl, ok := optByVal[key]; ok {
				return lbl
			}
		case int64:
			key := strconv.FormatInt(v, 10)
			if lbl, ok := optByVal[key]; ok {
				return lbl
			}
		case map[string]any:
			if lbl, ok := v["label"].(string); ok && lbl != "" {
				return lbl
			}
			if val := anyToString(v["value"]); val != "" {
				if lbl, ok := optByVal[val]; ok {
					return lbl
				}
			}
		case []any:
			parts := make([]string, 0, len(v))
			for _, elem := range v {
				resolved := resolveOptionDisplay(elem, options)
				if resolved != "" {
					parts = append(parts, resolved)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}
	return formatFieldDisplayValue(raw)
}

func extractRoleOwners(raw any, userByKey map[string]openAPIUserDetail) []RoleMember {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []RoleMember
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		roleKey := anyToString(m["role"])
		owners, _ := m["owners"].([]any)
		for _, o := range owners {
			if uk := anyToString(o); uk != "" {
				rm := RoleMember{
					RoleKey:  roleKey,
					RoleName: roleKey,
					UserKey:  uk,
				}
				if u, ok := userByKey[uk]; ok {
					rm.Email = strings.ToLower(strings.TrimSpace(u.Email))
					if strings.TrimSpace(u.NameCN) != "" {
						rm.Name = strings.TrimSpace(u.NameCN)
					} else if strings.TrimSpace(u.NameEN) != "" {
						rm.Name = strings.TrimSpace(u.NameEN)
					}
				}
				out = append(out, rm)
			}
		}
	}
	return out
}

func (c *OpenAPIClient) ListComments(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID string) ([]CommentItem, error) {
	if strings.TrimSpace(workItemTypeKey) == "" {
		workItemTypeKey = "story"
	}
	path := fmt.Sprintf(
		"/open_api/%s/work_item/%s/%s/comments?page_num=1&page_size=50",
		url.PathEscape(projectKey),
		url.PathEscape(workItemTypeKey),
		url.PathEscape(workItemID),
	)
	data, err := c.doJSON(ctx, http.MethodGet, path, userKey, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []struct {
			ID        any    `json:"id"`
			Content   string `json:"content"`
			Operator  string `json:"operator"`
			CreatedAt any    `json:"created_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse meego openapi comments: %w", err)
	}
	out := make([]CommentItem, 0, len(payload.Items))
	for _, it := range payload.Items {
		id := anyToString(it.ID)
		content := strings.TrimSpace(it.Content)
		if id == "" || content == "" {
			continue
		}
		out = append(out, CommentItem{
			ID:        id,
			Content:   content,
			AuthorKey: strings.TrimSpace(it.Operator),
			CreatedAt: anyToString(it.CreatedAt),
		})
	}
	return out, nil
}

func (c *OpenAPIClient) CreateComment(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID, content string) (string, error) {
	if strings.TrimSpace(workItemTypeKey) == "" {
		workItemTypeKey = "story"
	}
	path := fmt.Sprintf(
		"/open_api/%s/work_item/%s/%s/comment/create",
		url.PathEscape(projectKey),
		url.PathEscape(workItemTypeKey),
		url.PathEscape(workItemID),
	)
	data, err := c.doJSON(ctx, http.MethodPost, path, userKey, map[string]any{
		"content": content,
	})
	if err != nil {
		return "", err
	}
	id := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if id == "" || id == "null" {
		id = fmt.Sprintf("outbound-%d", time.Now().UnixNano())
	}
	return id, nil
}

func (c *OpenAPIClient) TransitionStatus(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID, flowMode, targetStatus string) error {
	target := strings.TrimSpace(targetStatus)
	if target == "" {
		return errors.New("target Meego status is empty")
	}
	if strings.TrimSpace(workItemTypeKey) == "" {
		workItemTypeKey = "story"
	}

	wfPath := fmt.Sprintf(
		"/open_api/%s/work_item/%s/%s/workflow/query",
		url.PathEscape(projectKey),
		url.PathEscape(workItemTypeKey),
		url.PathEscape(workItemID),
	)
	wfData, err := c.doJSON(ctx, http.MethodPost, wfPath, userKey, map[string]any{"flow_type": 0})
	if err != nil {
		return err
	}

	var wf struct {
		WorkflowNodes []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status int    `json:"status"` // 1=not_started, 2=in_progress, 3=finished
		} `json:"workflow_nodes"`
		Connections []struct {
			SourceStateKey string `json:"source_state_key"`
			TargetStateKey string `json:"target_state_key"`
			TransitionID   int64  `json:"transition_id"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(wfData, &wf); err != nil {
		return fmt.Errorf("parse meego workflow: %w", err)
	}

	// Node-flow: confirm the matching workflow node.
	if strings.Contains(flowMode, "节点") || len(wf.Connections) == 0 {
		for _, node := range wf.WorkflowNodes {
			if matchesAny(target, node.ID, node.Name) {
				if node.Status == 3 {
					return nil
				}
				opPath := fmt.Sprintf(
					"/open_api/%s/workflow/%s/%s/node/%s/operate",
					url.PathEscape(projectKey),
					url.PathEscape(workItemTypeKey),
					url.PathEscape(workItemID),
					url.PathEscape(node.ID),
				)
				_, err := c.doJSON(ctx, http.MethodPost, opPath, userKey, map[string]any{
					"action": "confirm",
				})
				return err
			}
		}
		return fmt.Errorf("未找到匹配的 Meego 节点 %q（请在绑定配置中设置对应的节点名称或 ID）", target)
	}

	// State-flow: find transition_id to target state.
	var transitionID int64
	for _, conn := range wf.Connections {
		if matchesAny(target, conn.TargetStateKey) {
			transitionID = conn.TransitionID
			break
		}
	}
	if transitionID == 0 {
		return fmt.Errorf("当前状态无法直接流转到 Meego 状态 %q", target)
	}
	statePath := fmt.Sprintf(
		"/open_api/%s/work_item/%s/%s/workflow/state_change",
		url.PathEscape(projectKey),
		url.PathEscape(workItemTypeKey),
		url.PathEscape(workItemID),
	)
	_, err = c.doJSON(ctx, http.MethodPost, statePath, userKey, map[string]any{
		"transition_id": transitionID,
	})
	return err
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

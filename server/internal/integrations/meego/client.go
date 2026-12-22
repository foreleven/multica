package meego

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMeegoAPIBaseURL = "https://meego.larkoffice.com"
	defaultBytedCLIBin     = "bytedcli"
	defaultCLITimeout      = 30 * time.Second
)

// AuthStatus describes the current Meego backend authentication state.
type AuthStatus struct {
	Authenticated bool   `json:"authenticated"`
	Provider      string `json:"provider"`
	Endpoint      string `json:"endpoint"`
	PluginID      string `json:"plugin_id,omitempty"`
	Message       string `json:"message,omitempty"`
}

// MeegoUser represents a Meego employee resolved via /open_api/user/query.
type MeegoUser struct {
	UserKey   string `json:"user_key"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// ProjectInfo represents a Meego space.
type ProjectInfo struct {
	ProjectKey string `json:"project_key"`
	SimpleName string `json:"simple_name"`
	Name       string `json:"name"`
	WebURL     string `json:"web_url"`
}

// WorkItemType represents a work item type (e.g. story, issue) in a Meego space.
type WorkItemType struct {
	TypeKey string `json:"type_key"`
	APIName string `json:"api_name"`
	Name    string `json:"name"`
}

// FieldOption represents an option on a select/status/priority field.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FieldDef describes one field on a Meego work item type.
type FieldDef struct {
	FieldKey          string        `json:"field_key"`
	FieldAlias        string        `json:"field_alias,omitempty"`
	FieldName         string        `json:"field_name"`
	FieldTypeKey      string        `json:"field_type_key"`
	RelationID        string        `json:"relation_id,omitempty"`
	ValueGenerateMode string        `json:"value_generate_mode,omitempty"`
	Options           []FieldOption `json:"options,omitempty"`
}

// SprintInfo represents a Meego sprint (迭代) or version (版本) item.
type SprintInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	TypeKey    string `json:"type_key"`
	StatusName string `json:"status_name,omitempty"`
	WebURL     string `json:"web_url,omitempty"`
}

// WorkItemSummary is one work item row returned from list/filter queries.
type WorkItemSummary struct {
	WorkItemID   string `json:"work_item_id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	WorkItemType string `json:"work_item_type,omitempty"`
	StatusKey    string `json:"status_key"`
	StatusName   string `json:"status_name"`
	PriorityKey  string `json:"priority_key"`
	PriorityName string `json:"priority_name"`
	UpdatedAt    string `json:"updated_at"`
	WebURL       string `json:"web_url"`
}

// RoleMember represents a person assigned to a role on a Meego work item.
type RoleMember struct {
	RoleKey  string `json:"role_key"`
	RoleName string `json:"role_name"`
	UserKey  string `json:"user_key"`
	Name     string `json:"name"`
	Email    string `json:"email"`
}

// RawFieldValue captures a Meego field value for sample preview & dynamic mapping.
type RawFieldValue struct {
	FieldKey     string `json:"field_key"`
	FieldName    string `json:"field_name,omitempty"`
	FieldTypeKey string `json:"field_type_key,omitempty"`
	Value        any    `json:"value"`
	DisplayValue string `json:"display_value"`
}

// WorkItemDetail is the detailed attributes + fields of a single Meego work item.
type WorkItemDetail struct {
	WorkItemID   string          `json:"work_item_id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	ProjectKey   string          `json:"project_key"`
	SimpleName   string          `json:"simple_name"`
	ProjectName  string          `json:"project_name"`
	WorkItemType string          `json:"work_item_type"`
	FlowMode     string          `json:"flow_mode"`
	StatusKey    string          `json:"status_key"`
	StatusName   string          `json:"status_name"`
	PriorityKey  string          `json:"priority_key,omitempty"`
	PriorityName string          `json:"priority_name,omitempty"`
	UpdatedAt    string          `json:"updated_at"`
	WebURL       string          `json:"web_url"`
	CreatorEmail string          `json:"creator_email"`
	RoleMembers  []RoleMember    `json:"role_members"`
	Fields       []RawFieldValue `json:"fields,omitempty"`
}

// CommentItem represents a comment on a Meego work item.
type CommentItem struct {
	ID          string `json:"id"`
	Content     string `json:"content"`
	AuthorName  string `json:"author_name"`
	AuthorEmail string `json:"author_email"`
	AuthorKey   string `json:"author_key"`
	CreatedAt   string `json:"created_at"`
}

// ParsedWorkItemRef is extracted from a Meego detail URL or bare ID.
type ParsedWorkItemRef struct {
	Space        string `json:"space"`
	WorkItemType string `json:"work_item_type"`
	WorkItemID   string `json:"work_item_id"`
}

// ParseMeegoWorkItemURL parses URLs such as
// https://meego.larkoffice.com/bytereplay/story/detail/8855381 or a bare numeric ID.
func ParseMeegoWorkItemURL(raw string) ParsedWorkItemRef {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedWorkItemRef{}
	}
	if isDigits(s) {
		return ParsedWorkItemRef{WorkItemID: s}
	}
	u, err := url.Parse(s)
	if err != nil {
		return ParsedWorkItemRef{}
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Expected: /<space>/<type>/detail/<id>
	if len(parts) >= 4 && parts[2] == "detail" && isDigits(parts[3]) {
		return ParsedWorkItemRef{
			Space:        parts[0],
			WorkItemType: parts[1],
			WorkItemID:   parts[3],
		}
	}
	// Fallback: find last numeric segment.
	for i := len(parts) - 1; i >= 0; i-- {
		if isDigits(parts[i]) {
			ref := ParsedWorkItemRef{WorkItemID: parts[i]}
			if len(parts) >= 1 {
				ref.Space = parts[0]
			}
			if len(parts) >= 2 && parts[1] != "detail" {
				ref.WorkItemType = parts[1]
			}
			return ref
		}
	}
	return ParsedWorkItemRef{}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Client abstracts Meego operations. Production uses OpenAPIClient with
// MEEGO_PLUGIN_ID + MEEGO_PLUGIN_SECRET + per-user X-USER-KEY.
type Client interface {
	Status(ctx context.Context) (AuthStatus, error)
	ResolveUsersByEmail(ctx context.Context, emails []string) ([]MeegoUser, error)
	SearchProjects(ctx context.Context, userKey, query string) ([]ProjectInfo, error)
	ListWorkItemTypes(ctx context.Context, userKey, projectKey string) ([]WorkItemType, error)
	ListFields(ctx context.Context, userKey, projectKey, workItemTypeKey string) ([]FieldDef, error)
	ListSprints(ctx context.Context, userKey, projectKey string) ([]SprintInfo, error)
	ListWorkItems(ctx context.Context, userKey, projectKey, simpleName, typeKey, mqlFilter string, limit int) ([]WorkItemSummary, error)
	GetWorkItem(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID string) (*WorkItemDetail, error)
	ListComments(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID string) ([]CommentItem, error)
	CreateComment(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID, content string) (string, error)
	TransitionStatus(ctx context.Context, userKey, projectKey, workItemTypeKey, workItemID, flowMode, targetStatus string) error
}

// NewClientFromEnv selects OpenAPIClient when MEEGO_PLUGIN_ID & MEEGO_PLUGIN_SECRET
// are configured; otherwise falls back to BytedCLIClient.
func NewClientFromEnv() Client {
	if client := NewOpenAPIClientFromEnv(); client != nil {
		return client
	}
	return NewBytedCLIClientFromEnv()
}

// BytedCLIClient invokes the local `bytedcli meego` binary in JSON mode (fallback).
type BytedCLIClient struct {
	Bin     string
	Timeout time.Duration
}

// NewBytedCLIClientFromEnv creates a BytedCLIClient configured via MEEGO_BYTEDCLI_BIN.
func NewBytedCLIClientFromEnv() *BytedCLIClient {
	bin := strings.TrimSpace(os.Getenv("MEEGO_BYTEDCLI_BIN"))
	if bin == "" {
		bin = defaultBytedCLIBin
	}
	return &BytedCLIClient{
		Bin:     bin,
		Timeout: defaultCLITimeout,
	}
}

type cliEnvelope struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	Error  *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (c *BytedCLIClient) runJSON(ctx context.Context, args ...string) (json.RawMessage, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	fullArgs := append([]string{"meego"}, args...)
	fullArgs = append(fullArgs, "--json")

	cmd := exec.CommandContext(runCtx, c.Bin, fullArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	rawOut := strings.TrimSpace(stdout.String())
	if rawOut == "" {
		if err != nil {
			errMsg := strings.TrimSpace(stderr.String())
			if errMsg == "" {
				errMsg = err.Error()
			}
			return nil, fmt.Errorf("bytedcli meego failed: %s", errMsg)
		}
		return nil, errors.New("bytedcli meego returned empty output")
	}

	return unwrapCLIEnvelope([]byte(rawOut))
}

func unwrapCLIEnvelope(raw []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if idx := bytes.IndexByte(trimmed, '{'); idx > 0 {
		trimmed = trimmed[idx:]
	}

	var env cliEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("parse bytedcli envelope: %w", err)
	}
	if env.Status != "success" {
		msg := "unknown meego error"
		if env.Error != nil && strings.TrimSpace(env.Error.Message) != "" {
			msg = env.Error.Message
		}
		return nil, errors.New(msg)
	}

	var mcpWrapper struct {
		Result *struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(env.Data, &mcpWrapper); err == nil && mcpWrapper.Result != nil && len(mcpWrapper.Result.Content) > 0 {
		text := strings.TrimSpace(mcpWrapper.Result.Content[0].Text)
		if mcpWrapper.Result.IsError {
			return nil, errors.New(text)
		}
		if json.Valid([]byte(text)) {
			return json.RawMessage(text), nil
		}
		encoded, _ := json.Marshal(map[string]string{"text": text})
		return json.RawMessage(encoded), nil
	}

	return env.Data, nil
}

func (c *BytedCLIClient) Status(ctx context.Context) (AuthStatus, error) {
	data, err := c.runJSON(ctx, "status")
	if err != nil {
		return AuthStatus{Authenticated: false, Provider: "bytedcli", Message: err.Error()}, nil
	}
	var parsed struct {
		Authenticated   bool   `json:"authenticated"`
		PrimaryProvider string `json:"primary_provider"`
		Endpoint        string `json:"endpoint"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return AuthStatus{Authenticated: false, Provider: "bytedcli", Message: err.Error()}, nil
	}
	return AuthStatus{
		Authenticated: parsed.Authenticated,
		Provider:      "bytedcli",
		Endpoint:      parsed.Endpoint,
	}, nil
}

func (c *BytedCLIClient) ResolveUsersByEmail(_ context.Context, _ []string) ([]MeegoUser, error) {
	return []MeegoUser{}, nil
}

func (c *BytedCLIClient) SearchProjects(ctx context.Context, _, query string) ([]ProjectInfo, error) {
	args := []string{"project", "search"}
	if q := strings.TrimSpace(query); q != "" {
		args = append(args, "--project-key", q)
	}
	data, err := c.runJSON(ctx, args...)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Projects []ProjectInfo `json:"projects"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Projects == nil {
		return []ProjectInfo{}, nil
	}
	return payload.Projects, nil
}

func (c *BytedCLIClient) ListWorkItemTypes(ctx context.Context, _, projectKey string) ([]WorkItemType, error) {
	data, err := c.runJSON(ctx, "workitem", "config", "type", "list", "--project-key", projectKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		List []struct {
			TypeKey   string `json:"type_key"`
			APIName   string `json:"api_name"`
			Name      string `json:"name"`
			IsDisable int    `json:"is_disable"`
		} `json:"list"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	out := make([]WorkItemType, 0, len(payload.List))
	for _, item := range payload.List {
		if item.IsDisable == 1 {
			continue
		}
		out = append(out, WorkItemType{TypeKey: item.TypeKey, APIName: item.APIName, Name: item.Name})
	}
	return out, nil
}

func (c *BytedCLIClient) ListFields(ctx context.Context, _, projectKey, workItemTypeKey string) ([]FieldDef, error) {
	data, err := c.runJSON(ctx, "workitem", "config", "field", "list", "--project-key", projectKey, "--work-item-type-key", workItemTypeKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		List []struct {
			FieldKey     string `json:"field_key"`
			FieldName    string `json:"field_name"`
			FieldTypeKey string `json:"field_type_key"`
		} `json:"list"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return []FieldDef{}, nil
	}
	out := make([]FieldDef, 0, len(payload.List))
	for _, f := range payload.List {
		out = append(out, FieldDef{FieldKey: f.FieldKey, FieldName: f.FieldName, FieldTypeKey: f.FieldTypeKey})
	}
	return out, nil
}

func (c *BytedCLIClient) ListSprints(ctx context.Context, userKey, projectKey string) ([]SprintInfo, error) {
	items, err := c.ListWorkItems(ctx, userKey, projectKey, "", "sprint", "", 30)
	if err != nil {
		return []SprintInfo{}, nil
	}
	out := make([]SprintInfo, 0, len(items))
	for _, it := range items {
		out = append(out, SprintInfo{ID: it.WorkItemID, Name: it.Name, TypeKey: "sprint", StatusName: it.StatusName, WebURL: it.WebURL})
	}
	return out, nil
}

// BuildMQL constructs an MQL query for fetching work items.
func BuildMQL(spaceIdent, typeKey, mqlFilter string, limit int) string {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	space := strings.ReplaceAll(strings.TrimSpace(spaceIdent), "`", "")
	typ := strings.ReplaceAll(strings.TrimSpace(typeKey), "`", "")
	var b strings.Builder
	b.WriteString("SELECT `work_item_id`, `name`, `work_item_status`, `priority`, `updated_at`, `description` FROM `")
	b.WriteString(space)
	b.WriteString("`.`")
	b.WriteString(typ)
	b.WriteString("`")
	if filter := strings.TrimSpace(mqlFilter); filter != "" {
		if strings.HasPrefix(strings.ToUpper(filter), "WHERE ") {
			b.WriteString(" ")
			b.WriteString(filter)
		} else {
			b.WriteString(" WHERE ")
			b.WriteString(filter)
		}
	}
	b.WriteString(" ORDER BY `updated_at` DESC LIMIT ")
	b.WriteString(strconv.Itoa(limit))
	return b.String()
}

func (c *BytedCLIClient) ListWorkItems(ctx context.Context, _, projectKey, simpleName, typeKey, mqlFilter string, limit int) ([]WorkItemSummary, error) {
	spaceIdent := strings.TrimSpace(simpleName)
	if spaceIdent == "" {
		spaceIdent = strings.TrimSpace(projectKey)
	}
	mql := BuildMQL(spaceIdent, typeKey, mqlFilter, limit)
	data, err := c.runJSON(ctx, "workitem", "list", "--project-key", projectKey, "--mql", mql)
	if err != nil {
		return nil, err
	}
	return parseWorkItemListPayload(data)
}

type moqlField struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	ValueType string `json:"value_type"`
	Value     struct {
		LongValue   *int64  `json:"long_value"`
		StringValue *string `json:"string_value"`
		KeyLabel    *struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"key_label_value"`
		KeyLabelList []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"key_label_value_list"`
	} `json:"value"`
}

func parseWorkItemListPayload(data []byte) ([]WorkItemSummary, error) {
	var payload struct {
		Data map[string][]struct {
			MoqlFieldList []moqlField `json:"moql_field_list"`
			WebURL        string      `json:"web_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse meego workitem list: %w", err)
	}
	var out []WorkItemSummary
	for _, rows := range payload.Data {
		for _, row := range rows {
			item := WorkItemSummary{WebURL: row.WebURL}
			for _, f := range row.MoqlFieldList {
				switch f.Key {
				case "work_item_id":
					if f.Value.LongValue != nil {
						item.WorkItemID = strconv.FormatInt(*f.Value.LongValue, 10)
					} else if f.Value.StringValue != nil {
						item.WorkItemID = strings.TrimSpace(*f.Value.StringValue)
					}
				case "name":
					if f.Value.StringValue != nil {
						item.Name = strings.TrimSpace(*f.Value.StringValue)
					}
				case "description":
					if f.Value.StringValue != nil {
						item.Description = *f.Value.StringValue
					}
				case "updated_at":
					if f.Value.StringValue != nil {
						item.UpdatedAt = strings.TrimSpace(*f.Value.StringValue)
					}
				case "work_item_status":
					if f.Value.KeyLabel != nil {
						item.StatusKey = f.Value.KeyLabel.Key
						item.StatusName = f.Value.KeyLabel.Label
					} else if len(f.Value.KeyLabelList) > 0 {
						item.StatusKey = f.Value.KeyLabelList[0].Key
						item.StatusName = f.Value.KeyLabelList[0].Label
					}
				case "priority":
					if f.Value.KeyLabel != nil {
						item.PriorityKey = f.Value.KeyLabel.Key
						item.PriorityName = f.Value.KeyLabel.Label
					} else if len(f.Value.KeyLabelList) > 0 {
						item.PriorityKey = f.Value.KeyLabelList[0].Key
						item.PriorityName = f.Value.KeyLabelList[0].Label
					}
				}
			}
			if item.WorkItemID != "" {
				out = append(out, item)
			}
		}
	}
	return out, nil
}

func (c *BytedCLIClient) GetWorkItem(ctx context.Context, _, projectKey, _, workItemID string) (*WorkItemDetail, error) {
	data, err := c.runJSON(ctx, "workitem", "get", "--project-key", projectKey, "--work-item-id", workItemID)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Attr struct {
			WorkItemID   any    `json:"work_item_id"`
			WorkItemName string `json:"work_item_name"`
			Description  string `json:"description"`
			WorkItemMod  string `json:"work_item_mod"`
			UpdateTime   string `json:"update_time"`
			WebURL       string `json:"web_url"`
			CreateBy     *struct {
				Email string `json:"email"`
			} `json:"create_by"`
			OwnedProject *struct {
				Key        string `json:"key"`
				Name       string `json:"name"`
				SimpleName string `json:"simple_name"`
			} `json:"owned_project"`
			WorkItemStatus *struct {
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"work_item_status"`
			WorkItemType *struct {
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"work_item_type"`
			RoleMembers []struct {
				Key     string `json:"key"`
				Name    string `json:"name"`
				Members []struct {
					Email string `json:"email"`
					Key   string `json:"key"`
					Name  string `json:"name"`
				} `json:"members"`
			} `json:"role_members"`
		} `json:"work_item_attribute"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	a := payload.Attr
	detail := &WorkItemDetail{
		WorkItemID:  anyToString(a.WorkItemID),
		Name:        strings.TrimSpace(a.WorkItemName),
		Description: a.Description,
		FlowMode:    strings.TrimSpace(a.WorkItemMod),
		UpdatedAt:   strings.TrimSpace(a.UpdateTime),
		WebURL:      strings.TrimSpace(a.WebURL),
	}
	if a.CreateBy != nil {
		detail.CreatorEmail = strings.TrimSpace(a.CreateBy.Email)
	}
	if a.OwnedProject != nil {
		detail.ProjectKey = a.OwnedProject.Key
		detail.ProjectName = a.OwnedProject.Name
		detail.SimpleName = a.OwnedProject.SimpleName
	}
	if a.WorkItemStatus != nil {
		detail.StatusKey = a.WorkItemStatus.Key
		detail.StatusName = a.WorkItemStatus.Name
	}
	if a.WorkItemType != nil {
		detail.WorkItemType = a.WorkItemType.Key
	}
	for _, role := range a.RoleMembers {
		for _, m := range role.Members {
			detail.RoleMembers = append(detail.RoleMembers, RoleMember{
				RoleKey:  role.Key,
				RoleName: role.Name,
				UserKey:  m.Key,
				Name:     m.Name,
				Email:    strings.TrimSpace(m.Email),
			})
		}
	}
	return detail, nil
}

func (c *BytedCLIClient) ListComments(ctx context.Context, _, projectKey, _, workItemID string) ([]CommentItem, error) {
	data, err := c.runJSON(ctx, "comment", "list", "--project-key", projectKey, "--work-item-id", workItemID)
	if err != nil {
		return nil, err
	}
	return parseCommentsPayload(data)
}

func parseCommentsPayload(data []byte) ([]CommentItem, error) {
	var payload struct {
		Comments []struct {
			ID         any    `json:"id"`
			CommentID  any    `json:"comment_id"`
			Content    string `json:"content"`
			Text       string `json:"text"`
			CreatedAt  any    `json:"created_at"`
			CreateTime any    `json:"create_time"`
			Operator   *struct {
				Name    string `json:"name"`
				Email   string `json:"email"`
				UserKey string `json:"user_key"`
				Key     string `json:"key"`
			} `json:"operator"`
			Creator *struct {
				Name    string `json:"name"`
				Email   string `json:"email"`
				UserKey string `json:"user_key"`
				Key     string `json:"key"`
			} `json:"creator"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse meego comments: %w", err)
	}
	out := make([]CommentItem, 0, len(payload.Comments))
	for _, item := range payload.Comments {
		id := anyToString(item.ID)
		if id == "" {
			id = anyToString(item.CommentID)
		}
		content := strings.TrimSpace(item.Content)
		if content == "" {
			content = strings.TrimSpace(item.Text)
		}
		if id == "" || content == "" {
			continue
		}
		author := item.Operator
		if author == nil {
			author = item.Creator
		}
		ci := CommentItem{ID: id, Content: content, CreatedAt: anyToString(item.CreatedAt)}
		if ci.CreatedAt == "" {
			ci.CreatedAt = anyToString(item.CreateTime)
		}
		if author != nil {
			ci.AuthorName = author.Name
			ci.AuthorEmail = strings.TrimSpace(author.Email)
			ci.AuthorKey = author.UserKey
			if ci.AuthorKey == "" {
				ci.AuthorKey = author.Key
			}
		}
		out = append(out, ci)
	}
	return out, nil
}

func (c *BytedCLIClient) CreateComment(ctx context.Context, _, projectKey, _, workItemID, content string) (string, error) {
	_, err := c.runJSON(ctx, "comment", "create", "--project-key", projectKey, "--work-item-id", workItemID, "--content", content)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("outbound-%d", time.Now().UnixNano()), nil
}

func (c *BytedCLIClient) TransitionStatus(ctx context.Context, _, projectKey, workItemType, workItemID, flowMode, targetStatus string) error {
	if strings.TrimSpace(targetStatus) == "" {
		return errors.New("target Meego status is empty")
	}
	if strings.Contains(flowMode, "节点") || strings.EqualFold(flowMode, "node") {
		data, err := c.runJSON(ctx, "node", "get", "--project-key", projectKey, "--work-item-id", workItemID)
		if err != nil {
			return err
		}
		var payload struct {
			List []struct {
				Basic struct {
					Name    string `json:"name"`
					NodeKey string `json:"node_key"`
					Status  string `json:"status"`
				} `json:"basic"`
			} `json:"list"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return err
		}
		for _, n := range payload.List {
			if matchesAny(targetStatus, n.Basic.NodeKey, n.Basic.Name) {
				if n.Basic.Status == "finished" {
					return nil
				}
				_, err = c.runJSON(ctx, "node", "transition", "--project-key", projectKey, "--work-item-id", workItemID, "--node-id", n.Basic.NodeKey, "--action", "confirm")
				return err
			}
		}
		return fmt.Errorf("no node matching %q on work item %s", targetStatus, workItemID)
	}
	args := []string{"state", "list", "--project-key", projectKey, "--work-item-id", workItemID}
	if workItemType != "" {
		args = append(args, "--work-item-type", workItemType)
	}
	data, err := c.runJSON(ctx, args...)
	if err != nil {
		return err
	}
	var payload struct {
		States []struct {
			TransitionID any    `json:"transition_id"`
			StateKey     string `json:"state_key"`
			StateName    string `json:"state_name"`
			TargetKey    string `json:"target_state_key"`
			TargetName   string `json:"target_state_name"`
			Name         string `json:"name"`
			Key          string `json:"key"`
		} `json:"states"`
	}
	_ = json.Unmarshal(data, &payload)
	for _, st := range payload.States {
		if matchesAny(targetStatus, st.StateKey, st.StateName, st.TargetKey, st.TargetName, st.Key, st.Name) {
			_, err = c.runJSON(ctx, "state", "transition", "--project-key", projectKey, "--work-item-id", workItemID, "--transition-id", anyToString(st.TransitionID))
			return err
		}
	}
	return fmt.Errorf("no valid Meego state transition matching %q for work item %s", targetStatus, workItemID)
}

func matchesAny(target string, candidates ...string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		return false
	}
	for _, c := range candidates {
		if strings.ToLower(strings.TrimSpace(c)) == t {
			return true
		}
	}
	return false
}

func anyToString(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case int64:
		return strconv.FormatInt(val, 10)
	case int:
		return strconv.Itoa(val)
	case json.Number:
		return val.String()
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

func formatFieldDisplayValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case map[string]any:
		for _, k := range []string{"label", "name", "value", "key"} {
			if s, ok := val[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		b, _ := json.Marshal(val)
		return string(b)
	case []any:
		parts := make([]string, 0, len(val))
		for _, item := range val {
			if s := formatFieldDisplayValue(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

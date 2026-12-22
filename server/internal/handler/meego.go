package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/meego"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type MeegoSpaceBindingResponse struct {
	ID                   string              `json:"id"`
	WorkspaceID          string              `json:"workspace_id"`
	ProjectID            *string             `json:"project_id"`
	MeegoProjectKey      string              `json:"meego_project_key"`
	MeegoSimpleName      string              `json:"meego_simple_name"`
	MeegoSpaceName       string              `json:"meego_space_name"`
	MeegoWebURL          string              `json:"meego_web_url"`
	WorkItemTypeKey      string              `json:"work_item_type_key"`
	WorkItemTypeName     string              `json:"work_item_type_name"`
	MQLFilter            string              `json:"mql_filter"`
	SyncLimit            int32               `json:"sync_limit"`
	PollIntervalSeconds  int32               `json:"poll_interval_seconds"`
	Enabled              bool                `json:"enabled"`
	SyncMode             string              `json:"sync_mode"`
	ProjectMappingMode   string              `json:"project_mapping_mode"`
	SyncCommentsInbound  bool                `json:"sync_comments_inbound"`
	SyncCommentsOutbound bool                `json:"sync_comments_outbound"`
	SyncStatusOutbound   bool                `json:"sync_status_outbound"`
	StatusMapping        meego.StatusMapping `json:"status_mapping"`
	FieldMapping         meego.FieldMapping  `json:"field_mapping"`
	LastSyncedAt         *string             `json:"last_synced_at"`
	LastSyncStatus       string              `json:"last_sync_status"`
	LastSyncError        string              `json:"last_sync_error"`
	WebhookPath          string              `json:"webhook_path"`
	CreatedAt            string              `json:"created_at"`
	UpdatedAt            string              `json:"updated_at"`
}

type MeegoIssueLinkResponse struct {
	ID                 string  `json:"id"`
	WorkspaceID        string  `json:"workspace_id"`
	BindingID          string  `json:"binding_id"`
	IssueID            string  `json:"issue_id"`
	MeegoProjectKey    string  `json:"meego_project_key"`
	MeegoWorkItemType  string  `json:"meego_work_item_type"`
	MeegoWorkItemID    string  `json:"meego_work_item_id"`
	MeegoWebURL        string  `json:"meego_web_url"`
	MeegoFlowMode      string  `json:"meego_flow_mode"`
	MeegoStatusKey     string  `json:"meego_status_key"`
	MeegoStatusName    string  `json:"meego_status_name"`
	LastMeegoUpdatedAt string  `json:"last_meego_updated_at"`
	LastSyncedAt       *string `json:"last_synced_at"`
	LastSyncError      string  `json:"last_sync_error"`
}

type MeegoMemberMappingResponse struct {
	UserID       string `json:"user_id"`
	UserName     string `json:"user_name"`
	UserEmail    string `json:"user_email"`
	MeegoUserKey string `json:"meego_user_key"`
	MeegoName    string `json:"meego_name"`
	Source       string `json:"source"` // "auto" | "manual" | "unmapped"
}

type createMeegoBindingRequest struct {
	ProjectID            *string              `json:"project_id"`
	MeegoProjectKey      string               `json:"meego_project_key"`
	MeegoSimpleName      string               `json:"meego_simple_name"`
	MeegoSpaceName       string               `json:"meego_space_name"`
	MeegoWebURL          string               `json:"meego_web_url"`
	WorkItemTypeKey      string               `json:"work_item_type_key"`
	WorkItemTypeName     string               `json:"work_item_type_name"`
	MQLFilter            string               `json:"mql_filter"`
	SyncLimit            *int32               `json:"sync_limit"`
	PollIntervalSeconds  *int32               `json:"poll_interval_seconds"`
	Enabled              *bool                `json:"enabled"`
	SyncMode             string               `json:"sync_mode"`
	ProjectMappingMode   string               `json:"project_mapping_mode"`
	SyncCommentsInbound  *bool                `json:"sync_comments_inbound"`
	SyncCommentsOutbound *bool                `json:"sync_comments_outbound"`
	SyncStatusOutbound   *bool                `json:"sync_status_outbound"`
	StatusMapping        *meego.StatusMapping `json:"status_mapping"`
	FieldMapping         *meego.FieldMapping  `json:"field_mapping"`
}

type updateMeegoBindingRequest struct {
	ProjectID            *string              `json:"project_id"`
	ClearProject         bool                 `json:"clear_project"`
	MeegoSimpleName      *string              `json:"meego_simple_name"`
	MeegoSpaceName       *string              `json:"meego_space_name"`
	MeegoWebURL          *string              `json:"meego_web_url"`
	WorkItemTypeName     *string              `json:"work_item_type_name"`
	MQLFilter            *string              `json:"mql_filter"`
	SyncLimit            *int32               `json:"sync_limit"`
	PollIntervalSeconds  *int32               `json:"poll_interval_seconds"`
	Enabled              *bool                `json:"enabled"`
	SyncMode             *string              `json:"sync_mode"`
	ProjectMappingMode   *string              `json:"project_mapping_mode"`
	SyncCommentsInbound  *bool                `json:"sync_comments_inbound"`
	SyncCommentsOutbound *bool                `json:"sync_comments_outbound"`
	SyncStatusOutbound   *bool                `json:"sync_status_outbound"`
	StatusMapping        *meego.StatusMapping `json:"status_mapping"`
	FieldMapping         *meego.FieldMapping  `json:"field_mapping"`
}

func normalizeSyncMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case meego.SyncModeActiveOnly:
		return meego.SyncModeActiveOnly
	case meego.SyncModeAutoPull:
		return meego.SyncModeAutoPull
	default:
		return meego.SyncModeManual
	}
}

func normalizeProjectMappingMode(raw string) string {
	if strings.TrimSpace(raw) == meego.ProjectMappingSprint {
		return meego.ProjectMappingSprint
	}
	return meego.ProjectMappingFixed
}

func meegoBindingToResponse(b db.MeegoSpaceBinding) MeegoSpaceBindingResponse {
	id := uuidToString(b.ID)
	return MeegoSpaceBindingResponse{
		ID:                   id,
		WorkspaceID:          uuidToString(b.WorkspaceID),
		ProjectID:            uuidToPtr(b.ProjectID),
		MeegoProjectKey:      b.MeegoProjectKey,
		MeegoSimpleName:      b.MeegoSimpleName,
		MeegoSpaceName:       b.MeegoSpaceName,
		MeegoWebURL:          b.MeegoWebUrl,
		WorkItemTypeKey:      b.WorkItemTypeKey,
		WorkItemTypeName:     b.WorkItemTypeName,
		MQLFilter:            b.MqlFilter,
		SyncLimit:            b.SyncLimit,
		PollIntervalSeconds:  b.PollIntervalSeconds,
		Enabled:              b.Enabled,
		SyncMode:             normalizeSyncMode(b.SyncMode),
		ProjectMappingMode:   normalizeProjectMappingMode(b.ProjectMappingMode),
		SyncCommentsInbound:  b.SyncCommentsInbound,
		SyncCommentsOutbound: b.SyncCommentsOutbound,
		SyncStatusOutbound:   b.SyncStatusOutbound,
		StatusMapping:        meego.ParseStatusMapping(b.StatusMapping),
		FieldMapping:         meego.ParseFieldMapping(b.FieldMapping),
		LastSyncedAt:         timestampToPtr(b.LastSyncedAt),
		LastSyncStatus:       b.LastSyncStatus,
		LastSyncError:        b.LastSyncError,
		WebhookPath:          "/api/webhooks/meego/" + id,
		CreatedAt:            timestampToString(b.CreatedAt),
		UpdatedAt:            timestampToString(b.UpdatedAt),
	}
}

func meegoIssueLinkToResponse(l db.MeegoIssueLink) MeegoIssueLinkResponse {
	return MeegoIssueLinkResponse{
		ID:                 uuidToString(l.ID),
		WorkspaceID:        uuidToString(l.WorkspaceID),
		BindingID:          uuidToString(l.BindingID),
		IssueID:            uuidToString(l.IssueID),
		MeegoProjectKey:    l.MeegoProjectKey,
		MeegoWorkItemType:  l.MeegoWorkItemType,
		MeegoWorkItemID:    l.MeegoWorkItemID,
		MeegoWebURL:        l.MeegoWebUrl,
		MeegoFlowMode:      l.MeegoFlowMode,
		MeegoStatusKey:     l.MeegoStatusKey,
		MeegoStatusName:    l.MeegoStatusName,
		LastMeegoUpdatedAt: l.LastMeegoUpdatedAt,
		LastSyncedAt:       timestampToPtr(l.LastSyncedAt),
		LastSyncError:      l.LastSyncError,
	}
}

func (h *Handler) requireMeegoAdmin(w http.ResponseWriter, r *http.Request) (workspaceID, userID string, ok bool) {
	workspaceID = h.resolveWorkspaceID(r)
	userID, ok = requireUserID(w, r)
	if !ok {
		return "", "", false
	}
	if actorType, _ := h.resolveActor(r, userID, workspaceID); actorType == "agent" {
		writeError(w, http.StatusForbidden, "agents cannot manage Meego bindings")
		return "", "", false
	}
	if _, roleOK := h.requireWorkspaceRole(w, r, workspaceID, "workspace not found", "owner", "admin"); !roleOK {
		return "", "", false
	}
	return workspaceID, userID, true
}

func (h *Handler) requireMeegoSync(w http.ResponseWriter) bool {
	if h.MeegoSync == nil || h.MeegoSync.Client == nil {
		writeFeatureDisabled(w, "meego_integration_disabled", "Meego integration is disabled on this server")
		return false
	}
	return true
}

func (h *Handler) meegoActorContext(w http.ResponseWriter, r *http.Request) (wsUUID, userUUID pgtype.UUID, userKey string, ok bool) {
	wsUUID, ok = parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return pgtype.UUID{}, pgtype.UUID{}, "", false
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return pgtype.UUID{}, pgtype.UUID{}, "", false
	}
	userUUID, ok = parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return pgtype.UUID{}, pgtype.UUID{}, "", false
	}
	userKey = h.MeegoSync.ResolveUserKeyForMember(r.Context(), wsUUID, userUUID)
	return wsUUID, userUUID, userKey, true
}

func (h *Handler) GetMeegoStatus(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	status, err := h.MeegoSync.Client.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) SearchMeegoSpaces(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	_, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	spaces, err := h.MeegoSync.Client.SearchProjects(r.Context(), userKey, query)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to query Meego spaces: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"spaces": spaces})
}

func (h *Handler) ListMeegoWorkItemTypes(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	_, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	projectKey := strings.TrimSpace(chi.URLParam(r, "projectKey"))
	if projectKey == "" {
		writeError(w, http.StatusBadRequest, "projectKey is required")
		return
	}
	types, err := h.MeegoSync.Client.ListWorkItemTypes(r.Context(), userKey, projectKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to load Meego work item types: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": types})
}

func (h *Handler) ListMeegoFields(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	_, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	projectKey := strings.TrimSpace(chi.URLParam(r, "projectKey"))
	typeKey := strings.TrimSpace(r.URL.Query().Get("work_item_type_key"))
	if typeKey == "" {
		typeKey = "story"
	}
	fields, err := h.MeegoSync.Client.ListFields(r.Context(), userKey, projectKey, typeKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to load Meego fields: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields})
}

func (h *Handler) ListMeegoSprints(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	_, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	projectKey := strings.TrimSpace(chi.URLParam(r, "projectKey"))
	sprints, err := h.MeegoSync.Client.ListSprints(r.Context(), userKey, projectKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to load Meego sprints: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sprints": sprints})
}

// GetMeegoSample fetches a sample work item (either the latest 1 item in the
// space or a user-specified work_item_id/URL) together with the space's field
// definitions so the binding wizard can render live visual field mapping.
func (h *Handler) GetMeegoSample(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	_, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	projectKey := strings.TrimSpace(chi.URLParam(r, "projectKey"))
	if projectKey == "" {
		writeError(w, http.StatusBadRequest, "projectKey is required")
		return
	}
	var req struct {
		WorkItemTypeKey string `json:"work_item_type_key"`
		WorkItemIDOrURL string `json:"work_item_id_or_url"`
		SimpleName      string `json:"simple_name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	typeKey := strings.TrimSpace(req.WorkItemTypeKey)
	if typeKey == "" {
		typeKey = "story"
	}

	targetID := ""
	if raw := strings.TrimSpace(req.WorkItemIDOrURL); raw != "" {
		parsed := meego.ParseMeegoWorkItemURL(raw)
		if parsed.WorkItemID == "" {
			writeError(w, http.StatusBadRequest, "无法从输入中解析 Meego 工作项 ID")
			return
		}
		targetID = parsed.WorkItemID
		if parsed.WorkItemType != "" {
			typeKey = parsed.WorkItemType
		}
	}

	fields, fieldErr := h.MeegoSync.Client.ListFields(r.Context(), userKey, projectKey, typeKey)
	if fieldErr != nil {
		writeError(w, http.StatusBadGateway, "获取 Meego 字段定义失败: "+fieldErr.Error())
		return
	}

	if targetID == "" {
		items, listErr := h.MeegoSync.Client.ListWorkItems(r.Context(), userKey, projectKey, req.SimpleName, typeKey, "", 1)
		if listErr != nil {
			writeError(w, http.StatusBadGateway, "拉取 Meego 最近工作项失败: "+listErr.Error())
			return
		}
		if len(items) > 0 {
			targetID = items[0].WorkItemID
		}
	}

	var sample *meego.WorkItemDetail
	if targetID != "" {
		detail, err := h.MeegoSync.Client.GetWorkItem(r.Context(), userKey, projectKey, typeKey, targetID)
		if err != nil {
			writeError(w, http.StatusBadGateway, "拉取 Meego 样板单详情失败: "+err.Error())
			return
		}
		sample = detail
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"fields":            fields,
		"sample":            sample,
		"suggested_mapping": meego.DefaultFieldMapping(fields),
	})
}

func (h *Handler) ListMeegoBindings(w http.ResponseWriter, r *http.Request) {
	wsID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	rows, err := h.Queries.ListMeegoSpaceBindings(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list Meego bindings")
		return
	}
	out := make([]MeegoSpaceBindingResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, meegoBindingToResponse(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": out})
}

func (h *Handler) ListMeegoBindingWorkItems(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	wsUUID, _, userKey, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "binding id")
	if !ok {
		return
	}
	binding, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
		ID:          bindingUUID,
		WorkspaceID: wsUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Meego binding not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
		return
	}

	items, err := h.MeegoSync.Client.ListWorkItems(
		r.Context(),
		userKey,
		binding.MeegoProjectKey,
		binding.MeegoSimpleName,
		binding.WorkItemTypeKey,
		binding.MqlFilter,
		30,
	)
	if err != nil {
		writeError(w, http.StatusBadGateway, "拉取 Meego 工作项列表失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) CreateMeegoBinding(w http.ResponseWriter, r *http.Request) {
	workspaceID, userID, ok := h.requireMeegoAdmin(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}

	var req createMeegoBindingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	projectKey := strings.TrimSpace(req.MeegoProjectKey)
	if projectKey == "" {
		writeError(w, http.StatusBadRequest, "meego_project_key is required")
		return
	}
	typeKey := strings.TrimSpace(req.WorkItemTypeKey)
	if typeKey == "" {
		typeKey = "story"
	}

	var projectUUID pgtype.UUID
	if req.ProjectID != nil && strings.TrimSpace(*req.ProjectID) != "" {
		parsed, ok := parseUUIDOrBadRequest(w, *req.ProjectID, "project_id")
		if !ok {
			return
		}
		projectUUID = parsed
	}

	syncLimit := int32(50)
	if req.SyncLimit != nil && *req.SyncLimit >= 1 && *req.SyncLimit <= 50 {
		syncLimit = *req.SyncLimit
	}
	pollInterval := int32(120)
	if req.PollIntervalSeconds != nil && *req.PollIntervalSeconds >= 30 && *req.PollIntervalSeconds <= 86400 {
		pollInterval = *req.PollIntervalSeconds
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	syncCommentsInbound := true
	if req.SyncCommentsInbound != nil {
		syncCommentsInbound = *req.SyncCommentsInbound
	}
	syncCommentsOutbound := false
	if req.SyncCommentsOutbound != nil {
		syncCommentsOutbound = *req.SyncCommentsOutbound
	}
	syncStatusOutbound := false
	if req.SyncStatusOutbound != nil {
		syncStatusOutbound = *req.SyncStatusOutbound
	}

	statusMappingBytes := []byte("{}")
	if req.StatusMapping != nil {
		if encoded, err := json.Marshal(req.StatusMapping); err == nil {
			statusMappingBytes = encoded
		}
	}
	fieldMappingBytes := []byte("{}")
	if req.FieldMapping != nil {
		if encoded, err := json.Marshal(req.FieldMapping); err == nil {
			fieldMappingBytes = encoded
		}
	}

	created, err := h.Queries.CreateMeegoSpaceBinding(r.Context(), db.CreateMeegoSpaceBindingParams{
		WorkspaceID:          wsUUID,
		ProjectID:            projectUUID,
		MeegoProjectKey:      projectKey,
		MeegoSimpleName:      strings.TrimSpace(req.MeegoSimpleName),
		MeegoSpaceName:       strings.TrimSpace(req.MeegoSpaceName),
		MeegoWebUrl:          strings.TrimSpace(req.MeegoWebURL),
		WorkItemTypeKey:      typeKey,
		WorkItemTypeName:     strings.TrimSpace(req.WorkItemTypeName),
		MqlFilter:            strings.TrimSpace(req.MQLFilter),
		SyncLimit:            syncLimit,
		PollIntervalSeconds:  pollInterval,
		Enabled:              enabled,
		SyncMode:             normalizeSyncMode(req.SyncMode),
		ProjectMappingMode:   normalizeProjectMappingMode(req.ProjectMappingMode),
		SyncCommentsInbound:  syncCommentsInbound,
		SyncCommentsOutbound: syncCommentsOutbound,
		SyncStatusOutbound:   syncStatusOutbound,
		StatusMapping:        statusMappingBytes,
		FieldMapping:         fieldMappingBytes,
		CreatedBy:            userUUID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "this Meego space and work item type is already bound in this workspace")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create Meego binding")
		return
	}

	writeJSON(w, http.StatusCreated, meegoBindingToResponse(created))
}

func (h *Handler) UpdateMeegoBinding(w http.ResponseWriter, r *http.Request) {
	workspaceID, _, ok := h.requireMeegoAdmin(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "binding id")
	if !ok {
		return
	}

	existing, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
		ID:          bindingUUID,
		WorkspaceID: wsUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Meego binding not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
		return
	}

	var req updateMeegoBindingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	projectUUID := existing.ProjectID
	if req.ClearProject {
		projectUUID = pgtype.UUID{}
	} else if req.ProjectID != nil {
		if strings.TrimSpace(*req.ProjectID) == "" {
			projectUUID = pgtype.UUID{}
		} else {
			parsed, ok := parseUUIDOrBadRequest(w, *req.ProjectID, "project_id")
			if !ok {
				return
			}
			projectUUID = parsed
		}
	}

	simpleName := existing.MeegoSimpleName
	if req.MeegoSimpleName != nil {
		simpleName = strings.TrimSpace(*req.MeegoSimpleName)
	}
	spaceName := existing.MeegoSpaceName
	if req.MeegoSpaceName != nil {
		spaceName = strings.TrimSpace(*req.MeegoSpaceName)
	}
	webURL := existing.MeegoWebUrl
	if req.MeegoWebURL != nil {
		webURL = strings.TrimSpace(*req.MeegoWebURL)
	}
	typeName := existing.WorkItemTypeName
	if req.WorkItemTypeName != nil {
		typeName = strings.TrimSpace(*req.WorkItemTypeName)
	}
	mqlFilter := existing.MqlFilter
	if req.MQLFilter != nil {
		mqlFilter = strings.TrimSpace(*req.MQLFilter)
	}
	syncLimit := existing.SyncLimit
	if req.SyncLimit != nil && *req.SyncLimit >= 1 && *req.SyncLimit <= 50 {
		syncLimit = *req.SyncLimit
	}
	pollInterval := existing.PollIntervalSeconds
	if req.PollIntervalSeconds != nil && *req.PollIntervalSeconds >= 30 && *req.PollIntervalSeconds <= 86400 {
		pollInterval = *req.PollIntervalSeconds
	}
	enabled := existing.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	syncMode := existing.SyncMode
	if req.SyncMode != nil {
		syncMode = normalizeSyncMode(*req.SyncMode)
	}
	projectMappingMode := existing.ProjectMappingMode
	if req.ProjectMappingMode != nil {
		projectMappingMode = normalizeProjectMappingMode(*req.ProjectMappingMode)
	}
	syncCommentsInbound := existing.SyncCommentsInbound
	if req.SyncCommentsInbound != nil {
		syncCommentsInbound = *req.SyncCommentsInbound
	}
	syncCommentsOutbound := existing.SyncCommentsOutbound
	if req.SyncCommentsOutbound != nil {
		syncCommentsOutbound = *req.SyncCommentsOutbound
	}
	syncStatusOutbound := existing.SyncStatusOutbound
	if req.SyncStatusOutbound != nil {
		syncStatusOutbound = *req.SyncStatusOutbound
	}
	statusMappingBytes := existing.StatusMapping
	if req.StatusMapping != nil {
		if encoded, err := json.Marshal(req.StatusMapping); err == nil {
			statusMappingBytes = encoded
		}
	}
	fieldMappingBytes := existing.FieldMapping
	if req.FieldMapping != nil {
		if encoded, err := json.Marshal(req.FieldMapping); err == nil {
			fieldMappingBytes = encoded
		}
	}

	updated, err := h.Queries.UpdateMeegoSpaceBinding(r.Context(), db.UpdateMeegoSpaceBindingParams{
		ID:                   bindingUUID,
		WorkspaceID:          wsUUID,
		ProjectID:            projectUUID,
		MeegoSimpleName:      simpleName,
		MeegoSpaceName:       spaceName,
		MeegoWebUrl:          webURL,
		WorkItemTypeName:     typeName,
		MqlFilter:            mqlFilter,
		SyncLimit:            syncLimit,
		PollIntervalSeconds:  pollInterval,
		Enabled:              enabled,
		SyncMode:             syncMode,
		ProjectMappingMode:   projectMappingMode,
		SyncCommentsInbound:  syncCommentsInbound,
		SyncCommentsOutbound: syncCommentsOutbound,
		SyncStatusOutbound:   syncStatusOutbound,
		StatusMapping:        statusMappingBytes,
		FieldMapping:         fieldMappingBytes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update Meego binding")
		return
	}
	writeJSON(w, http.StatusOK, meegoBindingToResponse(updated))
}

func (h *Handler) DeleteMeegoBinding(w http.ResponseWriter, r *http.Request) {
	workspaceID, _, ok := h.requireMeegoAdmin(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "binding id")
	if !ok {
		return
	}

	_ = h.Queries.DeleteMeegoIssueLinksByBinding(r.Context(), db.DeleteMeegoIssueLinksByBindingParams{
		WorkspaceID: wsUUID,
		BindingID:   bindingUUID,
	})
	if err := h.Queries.DeleteMeegoSpaceBinding(r.Context(), db.DeleteMeegoSpaceBindingParams{
		ID:          bindingUUID,
		WorkspaceID: wsUUID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete Meego binding")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) SyncMeegoBinding(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	wsUUID, userUUID, _, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "binding id")
	if !ok {
		return
	}
	binding, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
		ID:          bindingUUID,
		WorkspaceID: wsUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Meego binding not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
		return
	}

	res, err := h.MeegoSync.SyncBinding(r.Context(), binding, userUUID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Meego sync failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

var meegoPropertyColorPalette = []string{
	"#3b82f6", "#8b5cf6", "#ec4899", "#f97316", "#eab308",
	"#22c55e", "#14b8a6", "#06b6d4", "#6366f1", "#64748b",
}

func mapMeegoFieldDefToMulticaProperty(def meego.FieldDef) (propType, icon string, cfg PropertyConfig) {
	switch strings.ToLower(strings.TrimSpace(def.FieldTypeKey)) {
	case "link":
		return "url", "link", PropertyConfig{}
	case "multi_link":
		return "multi_url", "link", PropertyConfig{}
	case "select", "radio", "tree_select", "business", "work_item_related_select":
		opts := convertMeegoFieldOptions(def.Options)
		if len(opts) == 0 {
			return "text", "tag", PropertyConfig{}
		}
		return "select", "tag", PropertyConfig{Options: opts}
	case "multi_select", "tree_multi_select", "work_item_related_multi_select":
		opts := convertMeegoFieldOptions(def.Options)
		if len(opts) == 0 {
			return "multi_text", "tag", PropertyConfig{}
		}
		return "multi_select", "tag", PropertyConfig{Options: opts}
	case "date":
		return "date", "calendar-days", PropertyConfig{}
	case "bool":
		return "checkbox", "circle-check", PropertyConfig{}
	case "number":
		return "number", "hash", PropertyConfig{}
	case "user":
		return "actor", "user-round", PropertyConfig{}
	case "multi_user":
		return "multi_actor", "user-round", PropertyConfig{}
	default:
		return "text", "circle-dot", PropertyConfig{}
	}
}

func convertMeegoFieldOptions(src []meego.FieldOption) []PropertyOption {
	seen := make(map[string]struct{}, len(src))
	out := make([]PropertyOption, 0, len(src))
	for _, opt := range src {
		if len(out) >= maxPropertySelectOptions {
			break
		}
		name, err := validateLabelName(opt.Label)
		if err != nil {
			continue
		}
		lower := strings.ToLower(name)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, PropertyOption{
			ID:    uuid.NewString(),
			Name:  name,
			Color: meegoPropertyColorPalette[len(out)%len(meegoPropertyColorPalette)],
		})
	}
	return out
}

func (h *Handler) mergeMeegoOptionsIntoProperty(ctx context.Context, prop db.IssueProperty, def meego.FieldDef) db.IssueProperty {
	if !propertyTypeHasOptions(prop.Type) || len(def.Options) == 0 {
		return prop
	}
	cfg := parsePropertyConfig(prop.Config)
	seen := make(map[string]struct{}, len(cfg.Options))
	for _, opt := range cfg.Options {
		seen[strings.ToLower(strings.TrimSpace(opt.Name))] = struct{}{}
	}
	added := false
	for _, opt := range def.Options {
		if len(cfg.Options) >= maxPropertySelectOptions {
			break
		}
		name, err := validateLabelName(opt.Label)
		if err != nil {
			continue
		}
		lower := strings.ToLower(name)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		cfg.Options = append(cfg.Options, PropertyOption{
			ID:    uuid.NewString(),
			Name:  name,
			Color: meegoPropertyColorPalette[len(cfg.Options)%len(meegoPropertyColorPalette)],
		})
		added = true
	}
	if !added {
		return prop
	}
	cfgBytes, err := validatePropertyConfig(prop.Type, &cfg)
	if err != nil {
		return prop
	}
	updated, err := h.Queries.UpdateIssueProperty(ctx, db.UpdateIssuePropertyParams{
		ID:          prop.ID,
		WorkspaceID: prop.WorkspaceID,
		Config:      cfgBytes,
	})
	if err != nil {
		return prop
	}
	return updated
}

func sanitizeMeegoPropertyName(rawName, fallbackKey string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(rawName))
	if clean == "" {
		clean = strings.TrimSpace(fallbackKey)
	}
	if _, reserved := reservedPropertyNames[normalizePropertyName(clean)]; reserved {
		clean = "Meego " + clean
	}
	if utf8.RuneCountInString(clean) > maxPropertyNameLen {
		clean = string([]rune(clean)[:maxPropertyNameLen])
	}
	return strings.TrimSpace(clean)
}

// SyncMeegoBindingProperties creates (or reuses) native Multica issue_property
// definitions for the chosen Meego fields, links them in binding.field_mapping,
// and optionally refreshes already-imported active issues so values populate immediately.
func (h *Handler) SyncMeegoBindingProperties(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	workspaceID, userID, ok := h.requireMeegoAdmin(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "binding id")
	if !ok {
		return
	}

	var req struct {
		FieldKeys      []string `json:"field_keys"`
		ResyncExisting *bool    `json:"resync_existing"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.FieldKeys) == 0 {
		writeError(w, http.StatusBadRequest, "field_keys is required")
		return
	}
	resyncExisting := true
	if req.ResyncExisting != nil {
		resyncExisting = *req.ResyncExisting
	}

	binding, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
		ID:          bindingUUID,
		WorkspaceID: wsUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Meego binding not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
		return
	}

	userKey := h.MeegoSync.ResolveUserKeyForMember(r.Context(), wsUUID, userUUID)
	fields, err := h.MeegoSync.Client.ListFields(r.Context(), userKey, binding.MeegoProjectKey, binding.WorkItemTypeKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, "获取 Meego 字段定义失败: "+err.Error())
		return
	}
	fieldByKey := make(map[string]meego.FieldDef, len(fields))
	for _, f := range fields {
		if k := strings.TrimSpace(f.FieldKey); k != "" {
			fieldByKey[k] = f
		}
	}

	existingProps, err := h.Queries.ListIssueProperties(r.Context(), db.ListIssuePropertiesParams{
		WorkspaceID:     wsUUID,
		IncludeArchived: false,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workspace properties")
		return
	}
	activeCount := len(existingProps)
	propByID := make(map[string]db.IssueProperty, len(existingProps))
	propByName := make(map[string]db.IssueProperty, len(existingProps))
	for _, p := range existingProps {
		propByID[uuidToString(p.ID)] = p
		propByName[strings.ToLower(strings.TrimSpace(p.Name))] = p
	}

	fm := meego.ParseFieldMapping(binding.FieldMapping)
	if fm.Properties == nil {
		fm.Properties = make(map[string]string)
	}
	// Normalize any legacy reversed mapping entries (meegoKey -> propID) into canonical (propID -> meegoKey).
	normalizedProps := make(map[string]string, len(fm.Properties))
	for k, v := range fm.Properties {
		if _, ok := propByID[k]; ok {
			normalizedProps[k] = v
		} else if _, ok := propByID[v]; ok {
			normalizedProps[v] = k
		}
	}
	fm.Properties = normalizedProps

	propIDByMeegoKey := make(map[string]string, len(fm.Properties))
	for propID, mk := range fm.Properties {
		propIDByMeegoKey[mk] = propID
	}

	var createdProps []PropertyResponse
	var linkedProps []PropertyResponse
	var skipped []string

	for _, rawKey := range req.FieldKeys {
		fieldKey := strings.TrimSpace(rawKey)
		if fieldKey == "" {
			continue
		}
		def, exists := fieldByKey[fieldKey]
		if !exists {
			skipped = append(skipped, fmt.Sprintf("%s: Meego 字段不存在", fieldKey))
			continue
		}

		if existingPropID, alreadyMapped := propIDByMeegoKey[fieldKey]; alreadyMapped {
			if p, ok := propByID[existingPropID]; ok {
				p = h.mergeMeegoOptionsIntoProperty(r.Context(), p, def)
				propByID[existingPropID] = p
				linkedProps = append(linkedProps, propertyToResponse(p, 0))
				continue
			}
		}

		propName := sanitizeMeegoPropertyName(def.FieldName, fieldKey)
		if existing, sameName := propByName[strings.ToLower(propName)]; sameName {
			existing = h.mergeMeegoOptionsIntoProperty(r.Context(), existing, def)
			pid := uuidToString(existing.ID)
			propByID[pid] = existing
			propByName[strings.ToLower(propName)] = existing
			fm.Properties[pid] = fieldKey
			propIDByMeegoKey[fieldKey] = pid
			linkedProps = append(linkedProps, propertyToResponse(existing, 0))
			continue
		}

		if activeCount >= maxActivePropertiesPerWorkspace {
			skipped = append(skipped, fmt.Sprintf("%s: 工作区启用属性已达上限 (%d)", propName, maxActivePropertiesPerWorkspace))
			continue
		}

		propType, icon, propCfg := mapMeegoFieldDefToMulticaProperty(def)
		cfgBytes, cfgErr := validatePropertyConfig(propType, &propCfg)
		if cfgErr != nil {
			propType = "text"
			cfgBytes = []byte(`{}`)
		}

		created, createErr := h.Queries.CreateIssueProperty(r.Context(), db.CreateIssuePropertyParams{
			WorkspaceID: wsUUID,
			Name:        propName,
			Type:        propType,
			Description: fmt.Sprintf("Synced from Meego field: %s", fieldKey),
			Icon:        icon,
			Config:      cfgBytes,
		})
		if createErr != nil {
			skipped = append(skipped, fmt.Sprintf("%s: %v", propName, createErr))
			continue
		}

		activeCount++
		pid := uuidToString(created.ID)
		propByID[pid] = created
		propByName[strings.ToLower(propName)] = created
		fm.Properties[pid] = fieldKey
		propIDByMeegoKey[fieldKey] = pid

		resp := propertyToResponse(created, 0)
		createdProps = append(createdProps, resp)
		linkedProps = append(linkedProps, resp)
		h.publish(protocol.EventPropertyCreated, workspaceID, "member", userID, map[string]any{"property": resp})
	}

	fieldMappingBytes, _ := json.Marshal(fm)
	updatedBinding, err := h.Queries.UpdateMeegoSpaceBinding(r.Context(), db.UpdateMeegoSpaceBindingParams{
		ID:                   binding.ID,
		WorkspaceID:          binding.WorkspaceID,
		ProjectID:            binding.ProjectID,
		MeegoSimpleName:      binding.MeegoSimpleName,
		MeegoSpaceName:       binding.MeegoSpaceName,
		MeegoWebUrl:          binding.MeegoWebUrl,
		WorkItemTypeName:     binding.WorkItemTypeName,
		MqlFilter:            binding.MqlFilter,
		SyncLimit:            binding.SyncLimit,
		PollIntervalSeconds:  binding.PollIntervalSeconds,
		Enabled:              binding.Enabled,
		SyncMode:             binding.SyncMode,
		ProjectMappingMode:   binding.ProjectMappingMode,
		SyncCommentsInbound:  binding.SyncCommentsInbound,
		SyncCommentsOutbound: binding.SyncCommentsOutbound,
		SyncStatusOutbound:   binding.SyncStatusOutbound,
		StatusMapping:        binding.StatusMapping,
		FieldMapping:         fieldMappingBytes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save Meego property mappings")
		return
	}

	resyncedIssues := 0
	if resyncExisting {
		if res, syncErr := h.MeegoSync.SyncActiveIssuesForBinding(r.Context(), updatedBinding, userUUID); syncErr == nil {
			resyncedIssues = res.SyncedIssues
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"binding":            meegoBindingToResponse(updatedBinding),
		"created_properties": createdProps,
		"linked_properties":  linkedProps,
		"skipped":            skipped,
		"resynced_issues":    resyncedIssues,
	})
}

// ImportMeegoWorkItems imports one or more explicit Meego work items on demand
// by URL/ID or by binding + selected work_item_ids.
func (h *Handler) ImportMeegoWorkItems(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	wsUUID, userUUID, _, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}

	var req struct {
		BindingID   string   `json:"binding_id"`
		URLOrID     string   `json:"url_or_id"`
		WorkItemIDs []string `json:"work_item_ids"`
		ProjectID   *string  `json:"project_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var overrideProjectUUID pgtype.UUID
	if req.ProjectID != nil && strings.TrimSpace(*req.ProjectID) != "" {
		parsed, ok := parseUUIDOrBadRequest(w, *req.ProjectID, "project_id")
		if !ok {
			return
		}
		overrideProjectUUID = parsed
	}

	var binding db.MeegoSpaceBinding
	ids := append([]string{}, req.WorkItemIDs...)

	if raw := strings.TrimSpace(req.URLOrID); raw != "" {
		for _, line := range strings.FieldsFunc(raw, func(c rune) bool { return c == '\n' || c == ',' || c == ' ' || c == '\t' }) {
			ref := meego.ParseMeegoWorkItemURL(line)
			if ref.WorkItemID != "" {
				ids = append(ids, ref.WorkItemID)
			}
			if !binding.ID.Valid && ref.Space != "" {
				typeKey := ref.WorkItemType
				if typeKey == "" {
					typeKey = "story"
				}
				if found, err := h.Queries.FindMeegoSpaceBindingBySpaceAndType(r.Context(), db.FindMeegoSpaceBindingBySpaceAndTypeParams{
					WorkspaceID:     wsUUID,
					MeegoProjectKey: ref.Space,
					WorkItemTypeKey: typeKey,
				}); err == nil {
					binding = found
				}
			}
		}
	}

	if !binding.ID.Valid && strings.TrimSpace(req.BindingID) != "" {
		bindingUUID, ok := parseUUIDOrBadRequest(w, req.BindingID, "binding_id")
		if !ok {
			return
		}
		found, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
			ID:          bindingUUID,
			WorkspaceID: wsUUID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "Meego binding not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
			return
		}
		binding = found
	}

	if !binding.ID.Valid {
		writeError(w, http.StatusBadRequest, "未找到对应的 Meego 空间绑定，请先在设置中绑定该空间或手动选择绑定")
		return
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "请提供至少一个 Meego 链接或工作项 ID")
		return
	}

	res, err := h.MeegoSync.ImportWorkItems(r.Context(), binding, ids, overrideProjectUUID, userUUID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "导入 Meego 工作项失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) ListMeegoMemberMappings(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	members, err := h.Queries.ListMembersWithUser(r.Context(), wsUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workspace members")
		return
	}
	existingRows, _ := h.Queries.ListMeegoMemberMappings(r.Context(), wsUUID)
	mappedByUser := make(map[string]db.MeegoMemberMapping, len(existingRows))
	for _, row := range existingRows {
		mappedByUser[uuidToString(row.UserID)] = row
	}

	// Batch auto-resolve any unmapped members by company email.
	var unmappedEmails []string
	for _, m := range members {
		uid := uuidToString(m.UserID)
		if _, exists := mappedByUser[uid]; !exists && strings.TrimSpace(m.UserEmail) != "" {
			unmappedEmails = append(unmappedEmails, m.UserEmail)
		}
	}
	if len(unmappedEmails) > 0 {
		if resolved, err := h.MeegoSync.Client.ResolveUsersByEmail(r.Context(), unmappedEmails); err == nil {
			byEmail := make(map[string]meego.MeegoUser, len(resolved))
			for _, u := range resolved {
				if u.Email != "" && u.UserKey != "" {
					byEmail[strings.ToLower(u.Email)] = u
				}
			}
			for _, m := range members {
				uid := uuidToString(m.UserID)
				if _, exists := mappedByUser[uid]; exists {
					continue
				}
				if mu, ok := byEmail[strings.ToLower(strings.TrimSpace(m.UserEmail))]; ok {
					if saved, err := h.Queries.UpsertMeegoMemberMapping(r.Context(), db.UpsertMeegoMemberMappingParams{
						WorkspaceID:  wsUUID,
						UserID:       m.UserID,
						MeegoUserKey: mu.UserKey,
						MeegoEmail:   mu.Email,
						MeegoName:    mu.Name,
						Source:       "auto",
					}); err == nil {
						mappedByUser[uid] = saved
					}
				}
			}
		}
	}

	out := make([]MeegoMemberMappingResponse, 0, len(members))
	for _, m := range members {
		uid := uuidToString(m.UserID)
		item := MeegoMemberMappingResponse{
			UserID:    uid,
			UserName:  m.UserName,
			UserEmail: m.UserEmail,
			Source:    "unmapped",
		}
		if mm, ok := mappedByUser[uid]; ok {
			item.MeegoUserKey = mm.MeegoUserKey
			item.MeegoName = mm.MeegoName
			item.Source = mm.Source
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": out})
}

func (h *Handler) UpsertMeegoMemberMapping(w http.ResponseWriter, r *http.Request) {
	workspaceID, _, ok := h.requireMeegoAdmin(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	targetUserUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "userId"), "user id")
	if !ok {
		return
	}
	var req struct {
		MeegoUserKey string `json:"meego_user_key"`
		MeegoName    string `json:"meego_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	uk := strings.TrimSpace(req.MeegoUserKey)
	if uk == "" {
		_ = h.Queries.DeleteMeegoMemberMapping(r.Context(), db.DeleteMeegoMemberMappingParams{
			WorkspaceID: wsUUID,
			UserID:      targetUserUUID,
		})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	saved, err := h.Queries.UpsertMeegoMemberMapping(r.Context(), db.UpsertMeegoMemberMappingParams{
		WorkspaceID:  wsUUID,
		UserID:       targetUserUUID,
		MeegoUserKey: uk,
		MeegoEmail:   "",
		MeegoName:    strings.TrimSpace(req.MeegoName),
		Source:       "manual",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save member mapping")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":        uuidToString(saved.UserID),
		"meego_user_key": saved.MeegoUserKey,
		"meego_name":     saved.MeegoName,
		"source":         saved.Source,
	})
}

func (h *Handler) GetIssueMeegoLink(w http.ResponseWriter, r *http.Request) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	link, err := h.Queries.GetMeegoIssueLinkByIssue(r.Context(), db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: issue.WorkspaceID,
		IssueID:     issue.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"link": nil})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego link")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"link": meegoIssueLinkToResponse(link)})
}

func (h *Handler) SyncIssueFromMeego(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	_, userUUID, _, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	link, err := h.Queries.GetMeegoIssueLinkByIssue(r.Context(), db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: issue.WorkspaceID,
		IssueID:     issue.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "issue is not linked to Meego")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego link")
		return
	}
	binding, err := h.Queries.GetMeegoSpaceBinding(r.Context(), db.GetMeegoSpaceBindingParams{
		ID:          link.BindingID,
		WorkspaceID: issue.WorkspaceID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "Meego space binding not found")
		return
	}
	res, err := h.MeegoSync.SyncSingleWorkItem(r.Context(), binding, link.MeegoWorkItemID, userUUID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to refresh issue from Meego: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) PushIssueStatusToMeego(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	_, userUUID, _, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	var req struct {
		TargetStatus string `json:"target_status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	target, err := h.MeegoSync.PushStatusToMeego(r.Context(), issue.WorkspaceID, issue.ID, userUUID, issue.Status, req.TargetStatus)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "target_status": target})
}

func (h *Handler) PushIssueCommentToMeego(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	_, userUUID, _, ok := h.meegoActorContext(w, r)
	if !ok {
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "content is required")
		return
	}
	commentID, err := h.MeegoSync.PushCommentToMeego(r.Context(), issue.WorkspaceID, issue.ID, userUUID, req.Content)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"meego_comment_id": commentID})
}

func (h *Handler) HandleMeegoWebhook(w http.ResponseWriter, r *http.Request) {
	if !h.requireMeegoSync(w) {
		return
	}
	bindingUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "bindingId"), "binding id")
	if !ok {
		return
	}
	binding, err := h.Queries.GetMeegoSpaceBindingByID(r.Context(), bindingUUID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Meego binding not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load Meego binding")
		return
	}
	if !binding.Enabled {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "binding disabled"})
		return
	}

	var rawPayload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&rawPayload)
	workItemID := extractWebhookWorkItemID(rawPayload)

	// In active_only or manual mode, webhook only refreshes items already imported into Multica.
	if workItemID != "" && binding.SyncMode != meego.SyncModeAutoPull {
		if _, err := h.Queries.GetMeegoIssueLinkByWorkItem(r.Context(), db.GetMeegoIssueLinkByWorkItemParams{
			WorkspaceID:     binding.WorkspaceID,
			MeegoProjectKey: binding.MeegoProjectKey,
			MeegoWorkItemID: workItemID,
		}); errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "work item not imported"})
			return
		}
	}

	var res meego.SyncResult
	if workItemID != "" {
		res, err = h.MeegoSync.SyncSingleWorkItem(r.Context(), binding, workItemID, binding.CreatedBy)
	} else {
		res, err = h.MeegoSync.SyncBinding(r.Context(), binding, binding.CreatedBy)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "Meego webhook sync failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func extractWebhookWorkItemID(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	for _, key := range []string{"work_item_id", "workItemId", "id"} {
		if v, ok := payload[key]; ok {
			if s := strings.TrimSpace(jsonAnyString(v)); s != "" {
				return s
			}
		}
	}
	if nested, ok := payload["payload"].(map[string]any); ok {
		return extractWebhookWorkItemID(nested)
	}
	if nested, ok := payload["data"].(map[string]any); ok {
		return extractWebhookWorkItemID(nested)
	}
	return ""
}

func jsonAnyString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		b, _ := json.Marshal(int64(val))
		return string(b)
	default:
		return ""
	}
}

package meego

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/issueproperty"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

const (
	SyncSourceMeego = "meego"

	SyncModeManual     = "manual"
	SyncModeActiveOnly = "active_only"
	SyncModeAutoPull   = "auto_pull"

	ProjectMappingFixed  = "fixed"
	ProjectMappingSprint = "sprint"

	MetaKeyWorkItemID   = "meego_work_item_id"
	MetaKeyProjectKey   = "meego_project_key"
	MetaKeyWorkItemType = "meego_work_item_type"
	MetaKeyWebURL       = "meego_web_url"
	MetaKeyStatusName   = "meego_status_name"
	MetaKeyFlowMode     = "meego_flow_mode"
	MetaKeySyncError    = "meego_sync_error"
)

// StatusMapping defines inbound (Meego -> Multica) and outbound (Multica -> Meego)
// status mappings stored on meego_space_binding.status_mapping.
type StatusMapping struct {
	Inbound  map[string]string `json:"inbound,omitempty"`
	Outbound map[string]string `json:"outbound,omitempty"`
}

// FieldMapping selects the subset of Meego fields mapped into Multica Issue fields.
type FieldMapping struct {
	Title        string            `json:"title,omitempty"`
	Description  string            `json:"description,omitempty"`
	Priority     string            `json:"priority,omitempty"`
	AssigneeRole string            `json:"assignee_role,omitempty"`
	SprintField  string            `json:"sprint_field,omitempty"`
	Properties   map[string]string `json:"properties,omitempty"`
}

// SyncResult summarizes one binding or import sync pass.
type SyncResult struct {
	BindingID      string   `json:"binding_id"`
	SyncedIssues   int      `json:"synced_issues"`
	CreatedIssues  int      `json:"created_issues"`
	UpdatedIssues  int      `json:"updated_issues"`
	SyncedComments int      `json:"synced_comments"`
	IssueIDs       []string `json:"issue_ids,omitempty"`
	Errors         []string `json:"errors,omitempty"`
}

// SyncService coordinates on-demand import and bidirectional sync between Meego and Multica.
type SyncService struct {
	Pool    *pgxpool.Pool
	Queries *db.Queries
	Bus     *events.Bus
	Client  Client

	bindingLocks sync.Map // bindingID string -> *sync.Mutex
}

func NewSyncService(pool *pgxpool.Pool, queries *db.Queries, bus *events.Bus, client Client) *SyncService {
	return &SyncService{
		Pool:    pool,
		Queries: queries,
		Bus:     bus,
		Client:  client,
	}
}

func (s *SyncService) lockBinding(bindingID string) func() {
	muIface, _ := s.bindingLocks.LoadOrStore(bindingID, &sync.Mutex{})
	mu := muIface.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// ParseStatusMapping decodes status_mapping JSONB tolerating empty or flat maps.
func ParseStatusMapping(raw []byte) StatusMapping {
	if len(raw) == 0 {
		return StatusMapping{}
	}
	var m StatusMapping
	if err := json.Unmarshal(raw, &m); err == nil && (len(m.Inbound) > 0 || len(m.Outbound) > 0) {
		return m
	}
	var flat map[string]string
	if err := json.Unmarshal(raw, &flat); err == nil && len(flat) > 0 {
		return StatusMapping{Inbound: flat}
	}
	return StatusMapping{}
}

// ParseFieldMapping decodes field_mapping JSONB with sensible defaults.
func ParseFieldMapping(raw []byte) FieldMapping {
	var m FieldMapping
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

// DefaultFieldMapping returns the recommended initial field subset for a work item type.
func DefaultFieldMapping(fields []FieldDef) FieldMapping {
	fm := FieldMapping{
		Title:       "name",
		Description: "description",
		Priority:    "priority",
	}
	for _, f := range fields {
		lowerKey := strings.ToLower(f.FieldKey)
		if fm.SprintField == "" && (lowerKey == "sprint" || strings.Contains(f.FieldName, "迭代")) {
			fm.SprintField = f.FieldKey
		}
	}
	return fm
}

// ResolveUserKeyForMember returns the Meego user_key for a Multica member,
// checking meego_member_mapping first and falling back to Meego /open_api/user/query by email.
func (s *SyncService) ResolveUserKeyForMember(ctx context.Context, workspaceID, userID pgtype.UUID) string {
	if !workspaceID.Valid || !userID.Valid {
		return ""
	}
	if row, err := s.Queries.GetMeegoMemberMapping(ctx, db.GetMeegoMemberMappingParams{
		WorkspaceID: workspaceID,
		UserID:      userID,
	}); err == nil && strings.TrimSpace(row.MeegoUserKey) != "" {
		return strings.TrimSpace(row.MeegoUserKey)
	}

	user, err := s.Queries.GetUser(ctx, userID)
	if err != nil || strings.TrimSpace(user.Email) == "" || s.Client == nil {
		return ""
	}
	resolved, err := s.Client.ResolveUsersByEmail(ctx, []string{user.Email})
	if err != nil || len(resolved) == 0 || resolved[0].UserKey == "" {
		return ""
	}
	mu := resolved[0]
	_, _ = s.Queries.UpsertMeegoMemberMapping(ctx, db.UpsertMeegoMemberMappingParams{
		WorkspaceID:  workspaceID,
		UserID:       userID,
		MeegoUserKey: mu.UserKey,
		MeegoEmail:   mu.Email,
		MeegoName:    mu.Name,
		Source:       "auto",
	})
	return mu.UserKey
}

// ResolveFallbackUserKey resolves a valid Meego user_key for background polling
// (binding creator first, then any mapped member in the workspace).
func (s *SyncService) ResolveFallbackUserKey(ctx context.Context, workspaceID, preferredUserID pgtype.UUID) string {
	if uk := s.ResolveUserKeyForMember(ctx, workspaceID, preferredUserID); uk != "" {
		return uk
	}
	if rows, err := s.Queries.ListMeegoMemberMappings(ctx, workspaceID); err == nil {
		for _, r := range rows {
			if strings.TrimSpace(r.MeegoUserKey) != "" {
				return strings.TrimSpace(r.MeegoUserKey)
			}
		}
	}
	members, err := s.Queries.ListMembersWithUser(ctx, workspaceID)
	if err != nil {
		return ""
	}
	for _, m := range members {
		if uk := s.ResolveUserKeyForMember(ctx, workspaceID, m.UserID); uk != "" {
			return uk
		}
	}
	return ""
}

// MapMeegoStatusToMultica resolves a Meego status key/name to a valid Multica issue status key.
func MapMeegoStatusToMultica(statusKey, statusName string, mapping StatusMapping, validStatuses map[string]bool) string {
	for _, candidate := range []string{statusName, statusKey} {
		if c := strings.TrimSpace(candidate); c != "" {
			if target, ok := lookupCaseInsensitive(mapping.Inbound, c); ok && isValidStatus(target, validStatuses) {
				return target
			}
		}
	}

	lower := strings.ToLower(strings.TrimSpace(statusName + " " + statusKey))
	var guessed string
	switch {
	case containsAny(lower, "已取消", "取消", "作废", "不予解决", "拒绝", "cancelled", "canceled", "rejected"):
		guessed = "cancelled"
	case containsAny(lower, "已完成", "已上线", "已发布", "已关闭", "已解决", "已结束", "结束", "end", "done", "closed", "resolved", "finished", "completed"):
		guessed = "done"
	case containsAny(lower, "评审", "测试", "验收", "回归", "review", "qa", "testing", "verify"):
		guessed = "in_review"
	case containsAny(lower, "开发中", "进行中", "处理中", "修复中", "联调", "in_progress", "developing", "doing", "wip"):
		guessed = "in_progress"
	case containsAny(lower, "需求池", "backlog"):
		guessed = "backlog"
	default:
		guessed = "todo"
	}

	if isValidStatus(guessed, validStatuses) {
		return guessed
	}
	for _, fallback := range []string{"todo", "backlog", "in_progress"} {
		if isValidStatus(fallback, validStatuses) {
			return fallback
		}
	}
	return "todo"
}

// MapMulticaStatusToMeego resolves a Multica status key to a target Meego status/node name.
func MapMulticaStatusToMeego(multicaStatus string, mapping StatusMapping) string {
	if target, ok := lookupCaseInsensitive(mapping.Outbound, multicaStatus); ok {
		return target
	}
	for meegoStatus, mappedMultica := range mapping.Inbound {
		if strings.EqualFold(strings.TrimSpace(mappedMultica), strings.TrimSpace(multicaStatus)) {
			return strings.TrimSpace(meegoStatus)
		}
	}
	return ""
}

// MapMeegoPriorityToMultica converts Meego priority labels (P0/P1/P2/P3) to Multica priority values.
func MapMeegoPriorityToMultica(priorityKey, priorityName string) string {
	lower := strings.ToLower(strings.TrimSpace(priorityName + " " + priorityKey))
	switch {
	case containsAny(lower, "p0", "紧急", "urgent", "highest", "blocker"):
		return "urgent"
	case containsAny(lower, "p1", "高", "high"):
		return "high"
	case containsAny(lower, "p2", "中", "medium", "normal"):
		return "medium"
	case containsAny(lower, "p3", "p4", "低", "low"):
		return "low"
	default:
		return "none"
	}
}

// ExtractMappedFields pulls the configured subset of Meego fields from a work item.
func ExtractMappedFields(detail *WorkItemDetail, summary WorkItemSummary, fm FieldMapping) (title, desc, priorityRaw, sprintName string, extraMeta map[string]string) {
	fieldDisplay := make(map[string]string)
	if detail != nil {
		for _, f := range detail.Fields {
			if f.FieldKey != "" && f.DisplayValue != "" {
				fieldDisplay[f.FieldKey] = f.DisplayValue
			}
		}
	}

	titleKey := strings.TrimSpace(fm.Title)
	if titleKey != "" && titleKey != "name" {
		title = fieldDisplay[titleKey]
	}
	if title == "" {
		title = strings.TrimSpace(summary.Name)
	}
	if title == "" && detail != nil {
		title = strings.TrimSpace(detail.Name)
	}

	descKey := strings.TrimSpace(fm.Description)
	if descKey != "" {
		desc = fieldDisplay[descKey]
	}
	if desc == "" {
		desc = summary.Description
	}
	if desc == "" && detail != nil {
		desc = detail.Description
	}

	prioKey := strings.TrimSpace(fm.Priority)
	if prioKey != "" {
		priorityRaw = fieldDisplay[prioKey]
	}
	if priorityRaw == "" {
		priorityRaw = strings.TrimSpace(summary.PriorityName + " " + summary.PriorityKey)
	}
	if priorityRaw == "" && detail != nil {
		priorityRaw = strings.TrimSpace(detail.PriorityName + " " + detail.PriorityKey)
	}

	if sprintKey := strings.TrimSpace(fm.SprintField); sprintKey != "" {
		sprintName = strings.TrimSpace(fieldDisplay[sprintKey])
	}

	if len(fm.Properties) > 0 {
		extraMeta = make(map[string]string, len(fm.Properties))
		for targetKey, meegoFieldKey := range fm.Properties {
			if val := strings.TrimSpace(fieldDisplay[strings.TrimSpace(meegoFieldKey)]); val != "" {
				extraMeta[strings.TrimSpace(targetKey)] = val
			}
		}
	}
	return title, desc, priorityRaw, sprintName, extraMeta
}

func isValidStatus(status string, validStatuses map[string]bool) bool {
	if len(validStatuses) == 0 {
		return status != ""
	}
	return validStatuses[status]
}

func lookupCaseInsensitive(m map[string]string, key string) (string, bool) {
	if len(m) == 0 {
		return "", false
	}
	if v, ok := m[key]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), true
	}
	lower := strings.ToLower(strings.TrimSpace(key))
	for k, v := range m {
		if strings.ToLower(strings.TrimSpace(k)) == lower && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

// SyncBinding runs either active-only refresh or space pull depending on binding.SyncMode.
func (s *SyncService) SyncBinding(ctx context.Context, binding db.MeegoSpaceBinding, actorUserID pgtype.UUID) (SyncResult, error) {
	if binding.SyncMode == SyncModeActiveOnly {
		return s.SyncActiveIssuesForBinding(ctx, binding, actorUserID)
	}
	return s.SyncBindingPull(ctx, binding, actorUserID)
}

// SyncActiveIssuesForBinding refreshes ONLY already-imported, non-closed Multica issues
// linked to this binding — never creating unrelated issues from the Meego space.
func (s *SyncService) SyncActiveIssuesForBinding(ctx context.Context, binding db.MeegoSpaceBinding, actorUserID pgtype.UUID) (SyncResult, error) {
	bindingID := util.UUIDToString(binding.ID)
	unlock := s.lockBinding(bindingID)
	defer unlock()

	result := SyncResult{BindingID: bindingID}
	if s.Client == nil {
		err := errors.New("meego client is not configured")
		s.recordBindingSyncState(ctx, binding, "error", err.Error())
		return result, err
	}

	userKey := s.ResolveFallbackUserKey(ctx, binding.WorkspaceID, actorUserID)
	links, err := s.Queries.ListActiveMeegoIssueLinksByBinding(ctx, db.ListActiveMeegoIssueLinksByBindingParams{
		WorkspaceID: binding.WorkspaceID,
		BindingID:   binding.ID,
		Limit:       100,
	})
	if err != nil {
		s.recordBindingSyncState(ctx, binding, "error", err.Error())
		return result, err
	}

	memberByEmail, memberByUserKey, defaultCreatorID := s.loadWorkspaceMemberLookups(ctx, binding.WorkspaceID, binding.CreatedBy)
	validStatuses := s.loadWorkspaceStatuses(ctx, binding.WorkspaceID)
	statusMapping := ParseStatusMapping(binding.StatusMapping)
	fieldMapping := ParseFieldMapping(binding.FieldMapping)

	for _, link := range links {
		detail, err := s.Client.GetWorkItem(ctx, userKey, binding.MeegoProjectKey, binding.WorkItemTypeKey, link.MeegoWorkItemID)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", link.MeegoWorkItemID, err))
			continue
		}
		summary := detailToSummary(detail, link.MeegoWorkItemID)
		issueID, created, updated, cCount, itemErr := s.syncWorkItemInboundWithDetail(
			ctx, binding, userKey, summary, detail, statusMapping, fieldMapping, validStatuses, memberByEmail, memberByUserKey, defaultCreatorID, pgtype.UUID{},
		)
		if itemErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", link.MeegoWorkItemID, itemErr))
			continue
		}
		result.SyncedIssues++
		if issueID != "" {
			result.IssueIDs = append(result.IssueIDs, issueID)
		}
		if created {
			result.CreatedIssues++
		}
		if updated {
			result.UpdatedIssues++
		}
		result.SyncedComments += cCount
	}

	s.finishBindingSyncState(ctx, binding, result.Errors)
	return result, nil
}

// SyncBindingPull pulls latest work items from Meego space (used when sync_mode == "auto_pull" or explicit full pull).
func (s *SyncService) SyncBindingPull(ctx context.Context, binding db.MeegoSpaceBinding, actorUserID pgtype.UUID) (SyncResult, error) {
	bindingID := util.UUIDToString(binding.ID)
	unlock := s.lockBinding(bindingID)
	defer unlock()

	result := SyncResult{BindingID: bindingID}
	if s.Client == nil {
		err := errors.New("meego client is not configured")
		s.recordBindingSyncState(ctx, binding, "error", err.Error())
		return result, err
	}

	userKey := s.ResolveFallbackUserKey(ctx, binding.WorkspaceID, actorUserID)
	items, err := s.Client.ListWorkItems(
		ctx,
		userKey,
		binding.MeegoProjectKey,
		binding.MeegoSimpleName,
		binding.WorkItemTypeKey,
		binding.MqlFilter,
		int(binding.SyncLimit),
	)
	if err != nil {
		s.recordBindingSyncState(ctx, binding, "error", err.Error())
		return result, err
	}

	memberByEmail, memberByUserKey, defaultCreatorID := s.loadWorkspaceMemberLookups(ctx, binding.WorkspaceID, binding.CreatedBy)
	validStatuses := s.loadWorkspaceStatuses(ctx, binding.WorkspaceID)
	statusMapping := ParseStatusMapping(binding.StatusMapping)
	fieldMapping := ParseFieldMapping(binding.FieldMapping)

	for _, summary := range items {
		detail, _ := s.Client.GetWorkItem(ctx, userKey, binding.MeegoProjectKey, binding.WorkItemTypeKey, summary.WorkItemID)
		issueID, created, updated, cCount, itemErr := s.syncWorkItemInboundWithDetail(
			ctx, binding, userKey, summary, detail, statusMapping, fieldMapping, validStatuses, memberByEmail, memberByUserKey, defaultCreatorID, pgtype.UUID{},
		)
		if itemErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", summary.WorkItemID, itemErr))
			continue
		}
		result.SyncedIssues++
		if issueID != "" {
			result.IssueIDs = append(result.IssueIDs, issueID)
		}
		if created {
			result.CreatedIssues++
		}
		if updated {
			result.UpdatedIssues++
		}
		result.SyncedComments += cCount
	}

	s.finishBindingSyncState(ctx, binding, result.Errors)
	return result, nil
}

// ImportWorkItems imports or refreshes an explicit list of Meego work item IDs on demand.
func (s *SyncService) ImportWorkItems(
	ctx context.Context,
	binding db.MeegoSpaceBinding,
	workItemIDs []string,
	overrideProjectID pgtype.UUID,
	actorUserID pgtype.UUID,
) (SyncResult, error) {
	bindingID := util.UUIDToString(binding.ID)
	unlock := s.lockBinding(bindingID)
	defer unlock()

	result := SyncResult{BindingID: bindingID}
	if s.Client == nil {
		return result, errors.New("meego client is not configured")
	}

	userKey := s.ResolveFallbackUserKey(ctx, binding.WorkspaceID, actorUserID)
	memberByEmail, memberByUserKey, defaultCreatorID := s.loadWorkspaceMemberLookups(ctx, binding.WorkspaceID, actorUserID)
	validStatuses := s.loadWorkspaceStatuses(ctx, binding.WorkspaceID)
	statusMapping := ParseStatusMapping(binding.StatusMapping)
	fieldMapping := ParseFieldMapping(binding.FieldMapping)

	for _, rawID := range workItemIDs {
		wid := strings.TrimSpace(rawID)
		if wid == "" {
			continue
		}
		detail, err := s.Client.GetWorkItem(ctx, userKey, binding.MeegoProjectKey, binding.WorkItemTypeKey, wid)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", wid, err))
			continue
		}
		summary := detailToSummary(detail, wid)
		issueID, created, updated, cCount, itemErr := s.syncWorkItemInboundWithDetail(
			ctx, binding, userKey, summary, detail, statusMapping, fieldMapping, validStatuses, memberByEmail, memberByUserKey, defaultCreatorID, overrideProjectID,
		)
		if itemErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", wid, itemErr))
			continue
		}
		result.SyncedIssues++
		if issueID != "" {
			result.IssueIDs = append(result.IssueIDs, issueID)
		}
		if created {
			result.CreatedIssues++
		}
		if updated {
			result.UpdatedIssues++
		}
		result.SyncedComments += cCount
	}

	return result, nil
}

// SyncSingleWorkItem refreshes a single work item from Meego under the acting user's X-USER-KEY.
func (s *SyncService) SyncSingleWorkItem(ctx context.Context, binding db.MeegoSpaceBinding, workItemID string, actorUserID pgtype.UUID) (SyncResult, error) {
	return s.ImportWorkItems(ctx, binding, []string{workItemID}, pgtype.UUID{}, actorUserID)
}

func detailToSummary(detail *WorkItemDetail, fallbackID string) WorkItemSummary {
	s := WorkItemSummary{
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
	}
	if s.WorkItemID == "" {
		s.WorkItemID = fallbackID
	}
	return s
}

func (s *SyncService) syncWorkItemInboundWithDetail(
	ctx context.Context,
	binding db.MeegoSpaceBinding,
	userKey string,
	summary WorkItemSummary,
	detail *WorkItemDetail,
	statusMapping StatusMapping,
	fieldMapping FieldMapping,
	validStatuses map[string]bool,
	memberByEmail map[string]pgtype.UUID,
	memberByUserKey map[string]pgtype.UUID,
	defaultCreatorID pgtype.UUID,
	overrideProjectID pgtype.UUID,
) (issueIDStr string, created bool, updated bool, syncedComments int, err error) {
	title, desc, priorityRaw, sprintName, extraMeta := ExtractMappedFields(detail, summary, fieldMapping)
	if title == "" {
		title = fmt.Sprintf("Meego #%s", summary.WorkItemID)
	}
	statusKey := summary.StatusKey
	statusName := summary.StatusName
	if detail != nil {
		if statusKey == "" {
			statusKey = detail.StatusKey
		}
		if statusName == "" {
			statusName = detail.StatusName
		}
	}
	webURL := summary.WebURL
	if webURL == "" && detail != nil {
		webURL = detail.WebURL
	}
	if webURL == "" && binding.MeegoSimpleName != "" {
		webURL = fmt.Sprintf("https://meego.larkoffice.com/%s/%s/detail/%s", binding.MeegoSimpleName, binding.WorkItemTypeKey, summary.WorkItemID)
	}
	flowMode := ""
	if detail != nil {
		flowMode = detail.FlowMode
	}

	targetStatus := MapMeegoStatusToMultica(statusKey, statusName, statusMapping, validStatuses)
	targetPriority := MapMeegoPriorityToMultica("", priorityRaw)
	assigneeID := resolveAssigneeMember(detail, fieldMapping.AssigneeRole, memberByEmail, memberByUserKey)
	targetProjectID := s.resolveTargetProjectID(ctx, binding, overrideProjectID, sprintName, defaultCreatorID)
	syncHash := computeWorkItemHash(title, desc, statusKey, statusName, targetPriority, summary.UpdatedAt)

	existingLink, linkErr := s.Queries.GetMeegoIssueLinkByWorkItem(ctx, db.GetMeegoIssueLinkByWorkItemParams{
		WorkspaceID:     binding.WorkspaceID,
		MeegoProjectKey: binding.MeegoProjectKey,
		MeegoWorkItemID: summary.WorkItemID,
	})
	if linkErr != nil && !errors.Is(linkErr, pgx.ErrNoRows) {
		return "", false, false, 0, linkErr
	}

	var issue db.Issue
	if errors.Is(linkErr, pgx.ErrNoRows) {
		issue, err = s.createInboundIssue(ctx, binding.WorkspaceID, targetProjectID, title, desc, targetStatus, targetPriority, assigneeID, defaultCreatorID)
		if err != nil {
			return "", false, false, 0, err
		}
		created = true
		s.writeMeegoMetadata(ctx, issue.ID, binding, summary.WorkItemID, webURL, statusName, flowMode, "", extraMeta)
		s.syncMappedIssueProperties(ctx, binding.WorkspaceID, issue.ID, detail, fieldMapping, memberByEmail, memberByUserKey, defaultCreatorID)
		if _, err = s.Queries.UpsertMeegoIssueLink(ctx, db.UpsertMeegoIssueLinkParams{
			WorkspaceID:        binding.WorkspaceID,
			BindingID:          binding.ID,
			IssueID:            issue.ID,
			MeegoProjectKey:    binding.MeegoProjectKey,
			MeegoWorkItemType:  binding.WorkItemTypeKey,
			MeegoWorkItemID:    summary.WorkItemID,
			MeegoWebUrl:        webURL,
			MeegoFlowMode:      flowMode,
			MeegoStatusKey:     statusKey,
			MeegoStatusName:    statusName,
			LastMeegoUpdatedAt: summary.UpdatedAt,
			LastSyncHash:       syncHash,
			LastSyncError:      "",
		}); err != nil {
			return "", false, false, 0, err
		}
		s.publishInboundIssueEvent(protocol.EventIssueCreated, binding.WorkspaceID, defaultCreatorID, issue, "")
	} else {
		prevIssue, getErr := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{
			ID:          existingLink.IssueID,
			WorkspaceID: binding.WorkspaceID,
		})
		if errors.Is(getErr, pgx.ErrNoRows) {
			issue, err = s.createInboundIssue(ctx, binding.WorkspaceID, targetProjectID, title, desc, targetStatus, targetPriority, assigneeID, defaultCreatorID)
			if err != nil {
				return "", false, false, 0, err
			}
			created = true
		} else if getErr != nil {
			return "", false, false, 0, getErr
		} else {
			issue = prevIssue
			if flowMode == "" {
				flowMode = existingLink.MeegoFlowMode
			}
			needsUpdate := existingLink.LastSyncHash != syncHash ||
				prevIssue.Title != title ||
				prevIssue.Status != targetStatus ||
				(targetPriority != "none" && prevIssue.Priority != targetPriority) ||
				(overrideProjectID.Valid && prevIssue.ProjectID != overrideProjectID)
			if needsUpdate {
				updParams := db.UpdateIssueParams{
					ID:            prevIssue.ID,
					Title:         pgtype.Text{String: title, Valid: true},
					Status:        pgtype.Text{String: targetStatus, Valid: true},
					Priority:      pgtype.Text{String: prevIssue.Priority, Valid: true},
					AssigneeType:  prevIssue.AssigneeType,
					AssigneeID:    prevIssue.AssigneeID,
					StartDate:     prevIssue.StartDate,
					DueDate:       prevIssue.DueDate,
					ParentIssueID: prevIssue.ParentIssueID,
					ProjectID:     prevIssue.ProjectID,
					Stage:         prevIssue.Stage,
				}
				if overrideProjectID.Valid {
					updParams.ProjectID = overrideProjectID
				} else if !prevIssue.ProjectID.Valid && targetProjectID.Valid {
					updParams.ProjectID = targetProjectID
				}
				if desc != "" {
					updParams.Description = pgtype.Text{String: desc, Valid: true}
				} else {
					updParams.Description = prevIssue.Description
				}
				if targetPriority != "none" {
					updParams.Priority = pgtype.Text{String: targetPriority, Valid: true}
				}
				if assigneeID.Valid && (!prevIssue.AssigneeType.Valid || prevIssue.AssigneeType.String == "member") {
					updParams.AssigneeType = pgtype.Text{String: "member", Valid: true}
					updParams.AssigneeID = assigneeID
				}
				updatedIssue, updErr := s.Queries.UpdateIssue(ctx, updParams)
				if updErr != nil {
					return "", false, false, 0, updErr
				}
				issue = updatedIssue
				updated = true
				s.publishInboundIssueEvent(protocol.EventIssueUpdated, binding.WorkspaceID, defaultCreatorID, issue, prevIssue.Status)
			}
		}

		s.writeMeegoMetadata(ctx, issue.ID, binding, summary.WorkItemID, webURL, statusName, flowMode, "", extraMeta)
		if s.syncMappedIssueProperties(ctx, binding.WorkspaceID, issue.ID, detail, fieldMapping, memberByEmail, memberByUserKey, defaultCreatorID) {
			updated = true
		}
		if _, err = s.Queries.UpsertMeegoIssueLink(ctx, db.UpsertMeegoIssueLinkParams{
			WorkspaceID:        binding.WorkspaceID,
			BindingID:          binding.ID,
			IssueID:            issue.ID,
			MeegoProjectKey:    binding.MeegoProjectKey,
			MeegoWorkItemType:  binding.WorkItemTypeKey,
			MeegoWorkItemID:    summary.WorkItemID,
			MeegoWebUrl:        webURL,
			MeegoFlowMode:      flowMode,
			MeegoStatusKey:     statusKey,
			MeegoStatusName:    statusName,
			LastMeegoUpdatedAt: summary.UpdatedAt,
			LastSyncHash:       syncHash,
			LastSyncError:      "",
		}); err != nil {
			return "", false, false, 0, err
		}
	}

	if binding.SyncCommentsInbound {
		count, cErr := s.syncCommentsInbound(ctx, binding, userKey, issue, summary.WorkItemID, memberByEmail, memberByUserKey, defaultCreatorID)
		if cErr != nil {
			slog.Warn("meego inbound comment sync failed", "work_item_id", summary.WorkItemID, "error", cErr)
		} else {
			syncedComments = count
		}
	}

	return util.UUIDToString(issue.ID), created, updated, syncedComments, nil
}

func (s *SyncService) resolveTargetProjectID(
	ctx context.Context,
	binding db.MeegoSpaceBinding,
	overrideProjectID pgtype.UUID,
	sprintName string,
	creatorID pgtype.UUID,
) pgtype.UUID {
	if overrideProjectID.Valid {
		return overrideProjectID
	}
	if binding.ProjectMappingMode == ProjectMappingSprint && strings.TrimSpace(sprintName) != "" {
		if projects, err := s.Queries.ListProjects(ctx, db.ListProjectsParams{
			WorkspaceID: binding.WorkspaceID,
		}); err == nil {
			for _, p := range projects {
				if strings.EqualFold(strings.TrimSpace(p.Title), strings.TrimSpace(sprintName)) {
					return p.ID
				}
			}
		}
		if created, err := s.Queries.CreateProject(ctx, db.CreateProjectParams{
			WorkspaceID: binding.WorkspaceID,
			Title:       strings.TrimSpace(sprintName),
			Status:      "in_progress",
			Priority:    "none",
			CreatorType: pgtype.Text{String: "member", Valid: true},
			CreatorID:   creatorID,
		}); err == nil {
			return created.ID
		}
	}
	return binding.ProjectID
}

func (s *SyncService) createInboundIssue(
	ctx context.Context,
	workspaceID, projectID pgtype.UUID,
	title, desc, status, priority string,
	assigneeID, creatorID pgtype.UUID,
) (db.Issue, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return db.Issue{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.Queries.WithTx(tx)
	number, err := qtx.IncrementIssueCounter(ctx, workspaceID)
	if err != nil {
		return db.Issue{}, fmt.Errorf("increment issue counter: %w", err)
	}

	params := db.CreateIssueParams{
		WorkspaceID: workspaceID,
		Title:       title,
		Description: pgtype.Text{String: desc, Valid: desc != ""},
		Status:      status,
		Priority:    priority,
		CreatorType: "member",
		CreatorID:   creatorID,
		Number:      number,
		ProjectID:   projectID,
		Position:    0,
	}
	if assigneeID.Valid {
		params.AssigneeType = pgtype.Text{String: "member", Valid: true}
		params.AssigneeID = assigneeID
	}

	issue, err := qtx.CreateIssue(ctx, params)
	if err != nil {
		return db.Issue{}, fmt.Errorf("create synced issue: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return db.Issue{}, err
	}
	return issue, nil
}

func (s *SyncService) syncCommentsInbound(
	ctx context.Context,
	binding db.MeegoSpaceBinding,
	userKey string,
	issue db.Issue,
	workItemID string,
	memberByEmail map[string]pgtype.UUID,
	memberByUserKey map[string]pgtype.UUID,
	defaultAuthorID pgtype.UUID,
) (int, error) {
	comments, err := s.Client.ListComments(ctx, userKey, binding.MeegoProjectKey, binding.WorkItemTypeKey, workItemID)
	if err != nil {
		return 0, err
	}
	synced := 0
	for _, mc := range comments {
		if _, err := s.Queries.GetMeegoCommentLinkByMeegoID(ctx, db.GetMeegoCommentLinkByMeegoIDParams{
			WorkspaceID:     binding.WorkspaceID,
			MeegoWorkItemID: workItemID,
			MeegoCommentID:  mc.ID,
		}); err == nil {
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return synced, err
		}
		if strings.HasPrefix(strings.TrimSpace(mc.Content), "[Multica") {
			continue
		}

		authorID := defaultAuthorID
		matchedMember := false
		if email := strings.ToLower(strings.TrimSpace(mc.AuthorEmail)); email != "" {
			if uid, ok := memberByEmail[email]; ok {
				authorID = uid
				matchedMember = true
			}
		}
		if !matchedMember && mc.AuthorKey != "" {
			if uid, ok := memberByUserKey[mc.AuthorKey]; ok {
				authorID = uid
				matchedMember = true
			}
		}
		content := mc.Content
		if !matchedMember && mc.AuthorName != "" {
			content = fmt.Sprintf("**[Meego · %s]**\n\n%s", mc.AuthorName, mc.Content)
		}

		created, err := s.Queries.CreateComment(ctx, db.CreateCommentParams{
			IssueID:     issue.ID,
			WorkspaceID: binding.WorkspaceID,
			AuthorType:  "member",
			AuthorID:    authorID,
			Content:     content,
			Type:        "comment",
		})
		if err != nil {
			return synced, err
		}
		_, _ = s.Queries.CreateMeegoCommentLink(ctx, db.CreateMeegoCommentLinkParams{
			WorkspaceID:     binding.WorkspaceID,
			IssueID:         issue.ID,
			CommentID:       created.ID,
			MeegoWorkItemID: workItemID,
			MeegoCommentID:  mc.ID,
			Direction:       "inbound",
		})
		if s.Bus != nil {
			s.Bus.Publish(events.Event{
				Type:        protocol.EventCommentCreated,
				WorkspaceID: util.UUIDToString(binding.WorkspaceID),
				ActorType:   "member",
				ActorID:     util.UUIDToString(authorID),
				Payload: map[string]any{
					"sync_source": SyncSourceMeego,
					"issue_id":    util.UUIDToString(issue.ID),
					"comment": map[string]any{
						"id":          util.UUIDToString(created.ID),
						"issue_id":    util.UUIDToString(created.IssueID),
						"author_type": created.AuthorType,
						"author_id":   util.UUIDToString(created.AuthorID),
						"content":     created.Content,
						"type":        created.Type,
						"created_at":  created.CreatedAt.Time.UTC().Format(time.RFC3339),
						"updated_at":  created.UpdatedAt.Time.UTC().Format(time.RFC3339),
					},
				},
			})
		}
		synced++
	}
	return synced, nil
}

// PushStatusToMeego explicitly pushes the Multica issue's current status to Meego
// under the acting Multica member's X-USER-KEY.
func (s *SyncService) PushStatusToMeego(ctx context.Context, workspaceID, issueID, actorUserID pgtype.UUID, multicaStatus, overrideTarget string) (string, error) {
	link, err := s.Queries.GetMeegoIssueLinkByIssue(ctx, db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: workspaceID,
		IssueID:     issueID,
	})
	if err != nil {
		return "", errors.New("issue is not linked to Meego")
	}
	binding, err := s.Queries.GetMeegoSpaceBinding(ctx, db.GetMeegoSpaceBindingParams{
		ID:          link.BindingID,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return "", errors.New("Meego space binding not found")
	}

	target := strings.TrimSpace(overrideTarget)
	if target == "" {
		mapping := ParseStatusMapping(binding.StatusMapping)
		target = MapMulticaStatusToMeego(multicaStatus, mapping)
	}
	if target == "" {
		return "", fmt.Errorf("未配置 Multica 状态 %q 对应的 Meego 目标状态/节点映射", multicaStatus)
	}

	userKey := s.ResolveUserKeyForMember(ctx, workspaceID, actorUserID)
	if userKey == "" {
		return "", errors.New("无法解析当前登录成员的 Meego user_key，请在「设置 → 连接与扩展 → Meego → 成员映射」检查绑定")
	}

	if err := s.Client.TransitionStatus(ctx, userKey, link.MeegoProjectKey, link.MeegoWorkItemType, link.MeegoWorkItemID, link.MeegoFlowMode, target); err != nil {
		_ = s.Queries.UpdateMeegoIssueLinkSyncError(ctx, db.UpdateMeegoIssueLinkSyncErrorParams{
			WorkspaceID:   workspaceID,
			IssueID:       issueID,
			LastSyncError: err.Error(),
			Column4:       "",
		})
		s.writeMeegoMetadata(ctx, issueID, binding, link.MeegoWorkItemID, link.MeegoWebUrl, link.MeegoStatusName, link.MeegoFlowMode, err.Error(), nil)
		return "", err
	}

	_ = s.Queries.UpdateMeegoIssueLinkSyncError(ctx, db.UpdateMeegoIssueLinkSyncErrorParams{
		WorkspaceID:   workspaceID,
		IssueID:       issueID,
		LastSyncError: "",
		Column4:       target,
	})
	s.writeMeegoMetadata(ctx, issueID, binding, link.MeegoWorkItemID, link.MeegoWebUrl, target, link.MeegoFlowMode, "", nil)
	return target, nil
}

// PushCommentToMeego explicitly posts a comment to the linked Meego work item
// under the acting Multica member's X-USER-KEY.
func (s *SyncService) PushCommentToMeego(ctx context.Context, workspaceID, issueID, actorUserID pgtype.UUID, content string) (string, error) {
	link, err := s.Queries.GetMeegoIssueLinkByIssue(ctx, db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: workspaceID,
		IssueID:     issueID,
	})
	if err != nil {
		return "", errors.New("issue is not linked to Meego")
	}
	userKey := s.ResolveUserKeyForMember(ctx, workspaceID, actorUserID)
	if userKey == "" {
		return "", errors.New("无法解析当前登录成员的 Meego user_key，请在 Meego 设置中检查成员映射")
	}
	authorLabel := s.resolveAuthorLabel(ctx, "member", util.UUIDToString(actorUserID))
	formatted := fmt.Sprintf("[Multica · %s]\n%s", authorLabel, strings.TrimSpace(content))
	return s.Client.CreateComment(ctx, userKey, link.MeegoProjectKey, link.MeegoWorkItemType, link.MeegoWorkItemID, formatted)
}

func (s *SyncService) writeMeegoMetadata(
	ctx context.Context,
	issueID pgtype.UUID,
	binding db.MeegoSpaceBinding,
	workItemID, webURL, statusName, flowMode, syncErr string,
	extraMeta map[string]string,
) {
	pairs := map[string]string{
		MetaKeyWorkItemID:   workItemID,
		MetaKeyProjectKey:   binding.MeegoProjectKey,
		MetaKeyWorkItemType: binding.WorkItemTypeKey,
		MetaKeyWebURL:       webURL,
		MetaKeyStatusName:   statusName,
		MetaKeyFlowMode:     flowMode,
		MetaKeySyncError:    syncErr,
	}
	for k, v := range extraMeta {
		if k != "" && !strings.HasPrefix(k, "meego_") {
			pairs["meego_field_"+k] = v
		}
	}
	for k, v := range pairs {
		raw, err := json.Marshal(v)
		if err != nil {
			continue
		}
		_, _ = s.Queries.SetIssueMetadataKey(ctx, db.SetIssueMetadataKeyParams{
			ID:          issueID,
			WorkspaceID: binding.WorkspaceID,
			Key:         k,
			Value:       raw,
		})
	}
}

func (s *SyncService) publishInboundIssueEvent(
	eventType string,
	workspaceID, actorID pgtype.UUID,
	issue db.Issue,
	prevStatus string,
) {
	if s.Bus == nil {
		return
	}
	payload := map[string]any{
		"sync_source": SyncSourceMeego,
		"issue": map[string]any{
			"id":           util.UUIDToString(issue.ID),
			"workspace_id": util.UUIDToString(issue.WorkspaceID),
			"title":        issue.Title,
			"status":       issue.Status,
			"priority":     issue.Priority,
			"number":       issue.Number,
			"revision":     issue.Revision,
		},
	}
	if prevStatus != "" {
		payload["prev_status"] = prevStatus
	}
	s.Bus.Publish(events.Event{
		Type:        eventType,
		WorkspaceID: util.UUIDToString(workspaceID),
		ActorType:   "member",
		ActorID:     util.UUIDToString(actorID),
		Payload:     payload,
	})
}

func (s *SyncService) loadWorkspaceMemberLookups(ctx context.Context, workspaceID, fallbackCreator pgtype.UUID) (byEmail map[string]pgtype.UUID, byUserKey map[string]pgtype.UUID, creator pgtype.UUID) {
	members, err := s.Queries.ListMembersWithUser(ctx, workspaceID)
	byEmail = make(map[string]pgtype.UUID, len(members))
	byUserKey = make(map[string]pgtype.UUID)
	creator = fallbackCreator
	if err == nil {
		for _, m := range members {
			if email := strings.ToLower(strings.TrimSpace(m.UserEmail)); email != "" {
				byEmail[email] = m.UserID
			}
			if !creator.Valid {
				creator = m.UserID
			}
		}
	}
	if mappings, mErr := s.Queries.ListMeegoMemberMappings(ctx, workspaceID); mErr == nil {
		for _, mm := range mappings {
			if uk := strings.TrimSpace(mm.MeegoUserKey); uk != "" {
				byUserKey[uk] = mm.UserID
			}
		}
	}
	return byEmail, byUserKey, creator
}

func (s *SyncService) loadWorkspaceStatuses(ctx context.Context, workspaceID pgtype.UUID) map[string]bool {
	statuses := map[string]bool{
		"backlog": true, "todo": true, "in_progress": true, "in_review": true,
		"done": true, "blocked": true, "cancelled": true,
	}
	rows, err := s.Queries.ListIssueStatusEntries(ctx, db.ListIssueStatusEntriesParams{
		WorkspaceID: workspaceID,
	})
	if err == nil && len(rows) > 0 {
		custom := make(map[string]bool, len(rows))
		for _, r := range rows {
			if !r.ArchivedAt.Valid {
				custom[r.Key] = true
			}
		}
		if len(custom) > 0 {
			return custom
		}
	}
	return statuses
}

func resolveAssigneeMember(detail *WorkItemDetail, preferredRole string, memberByEmail, memberByUserKey map[string]pgtype.UUID) pgtype.UUID {
	if detail == nil {
		return pgtype.UUID{}
	}
	pref := strings.ToLower(strings.TrimSpace(preferredRole))
	if pref != "" {
		for _, rm := range detail.RoleMembers {
			if strings.EqualFold(rm.RoleKey, pref) || strings.EqualFold(rm.RoleName, pref) {
				if uid := matchMember(rm, memberByEmail, memberByUserKey); uid.Valid {
					return uid
				}
			}
		}
	}
	for _, rm := range detail.RoleMembers {
		if strings.Contains(rm.RoleName, "关注") {
			continue
		}
		if uid := matchMember(rm, memberByEmail, memberByUserKey); uid.Valid {
			return uid
		}
	}
	if email := strings.ToLower(strings.TrimSpace(detail.CreatorEmail)); email != "" {
		if uid, ok := memberByEmail[email]; ok {
			return uid
		}
	}
	return pgtype.UUID{}
}

func matchMember(rm RoleMember, memberByEmail, memberByUserKey map[string]pgtype.UUID) pgtype.UUID {
	if email := strings.ToLower(strings.TrimSpace(rm.Email)); email != "" {
		if uid, ok := memberByEmail[email]; ok {
			return uid
		}
	}
	if uk := strings.TrimSpace(rm.UserKey); uk != "" {
		if uid, ok := memberByUserKey[uk]; ok {
			return uid
		}
	}
	return pgtype.UUID{}
}

func computeWorkItemHash(title, desc, statusKey, statusName, priority, updatedAt string) string {
	h := sha256.New()
	for _, s := range []string{title, desc, statusKey, statusName, priority, updatedAt} {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *SyncService) finishBindingSyncState(ctx context.Context, binding db.MeegoSpaceBinding, errs []string) {
	syncStatus := "ok"
	syncErr := ""
	if len(errs) > 0 {
		syncStatus = "error"
		syncErr = strings.Join(errs, "; ")
		if len(syncErr) > 1000 {
			syncErr = syncErr[:1000]
		}
	}
	s.recordBindingSyncState(ctx, binding, syncStatus, syncErr)
}

func (s *SyncService) recordBindingSyncState(ctx context.Context, binding db.MeegoSpaceBinding, status, errMsg string) {
	_, _ = s.Queries.UpdateMeegoSpaceBindingSyncState(ctx, db.UpdateMeegoSpaceBindingSyncStateParams{
		ID:             binding.ID,
		WorkspaceID:    binding.WorkspaceID,
		LastSyncStatus: status,
		LastSyncError:  errMsg,
	})
}

// RegisterEventListeners hooks into the Multica event bus to propagate status
// changes and comments back to Meego ONLY when explicitly enabled on the binding,
// always resolving the acting member's own Meego X-USER-KEY.
func (s *SyncService) RegisterEventListeners() {
	if s.Bus == nil || s.Client == nil {
		return
	}

	s.Bus.Subscribe(protocol.EventIssueUpdated, func(e events.Event) {
		if isMeegoOriginEvent(e.Payload) {
			return
		}
		issueID, newStatus, prevStatus := extractIssueStatusChange(e.Payload)
		if issueID == "" || newStatus == "" || newStatus == prevStatus {
			return
		}
		go s.handleOutboundStatusChange(e.WorkspaceID, issueID, newStatus, e.ActorType, e.ActorID)
	})

	s.Bus.Subscribe(protocol.EventCommentCreated, func(e events.Event) {
		if isMeegoOriginEvent(e.Payload) {
			return
		}
		commentID, issueID, content, authorType := extractCommentCreated(e.Payload)
		if commentID == "" || issueID == "" || strings.TrimSpace(content) == "" {
			return
		}
		go s.handleOutboundComment(e.WorkspaceID, issueID, commentID, content, authorType, e.ActorID)
	})
}

func (s *SyncService) resolveActorUserID(ctx context.Context, actorType, actorIDStr string) pgtype.UUID {
	uid, err := util.ParseUUID(actorIDStr)
	if err != nil {
		return pgtype.UUID{}
	}
	if actorType == "agent" {
		if agent, err := s.Queries.GetAgent(ctx, uid); err == nil && agent.OwnerID.Valid {
			return agent.OwnerID
		}
		return pgtype.UUID{}
	}
	return uid
}

func (s *SyncService) handleOutboundStatusChange(workspaceIDStr, issueIDStr, newStatus, actorType, actorIDStr string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	wsID, err := util.ParseUUID(workspaceIDStr)
	if err != nil {
		return
	}
	issueID, err := util.ParseUUID(issueIDStr)
	if err != nil {
		return
	}
	link, err := s.Queries.GetMeegoIssueLinkByIssue(ctx, db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: wsID,
		IssueID:     issueID,
	})
	if err != nil {
		return
	}
	binding, err := s.Queries.GetMeegoSpaceBinding(ctx, db.GetMeegoSpaceBindingParams{
		ID:          link.BindingID,
		WorkspaceID: wsID,
	})
	if err != nil || !binding.Enabled || !binding.SyncStatusOutbound {
		return
	}

	actorUserID := s.resolveActorUserID(ctx, actorType, actorIDStr)
	if _, err := s.PushStatusToMeego(ctx, wsID, issueID, actorUserID, newStatus, ""); err != nil {
		slog.Warn("meego outbound status transition failed", "issue_id", issueIDStr, "error", err)
	}
}

func (s *SyncService) handleOutboundComment(workspaceIDStr, issueIDStr, commentIDStr, content, authorType, actorIDStr string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	wsID, err := util.ParseUUID(workspaceIDStr)
	if err != nil {
		return
	}
	issueID, err := util.ParseUUID(issueIDStr)
	if err != nil {
		return
	}
	commentID, err := util.ParseUUID(commentIDStr)
	if err != nil {
		return
	}

	if _, err := s.Queries.GetMeegoCommentLinkByCommentID(ctx, db.GetMeegoCommentLinkByCommentIDParams{
		WorkspaceID: wsID,
		CommentID:   commentID,
	}); err == nil {
		return
	}

	link, err := s.Queries.GetMeegoIssueLinkByIssue(ctx, db.GetMeegoIssueLinkByIssueParams{
		WorkspaceID: wsID,
		IssueID:     issueID,
	})
	if err != nil {
		return
	}
	binding, err := s.Queries.GetMeegoSpaceBinding(ctx, db.GetMeegoSpaceBindingParams{
		ID:          link.BindingID,
		WorkspaceID: wsID,
	})
	if err != nil || !binding.Enabled || !binding.SyncCommentsOutbound {
		return
	}

	actorUserID := s.resolveActorUserID(ctx, authorType, actorIDStr)
	userKey := s.ResolveUserKeyForMember(ctx, wsID, actorUserID)
	if userKey == "" {
		userKey = s.ResolveFallbackUserKey(ctx, wsID, binding.CreatedBy)
	}
	authorLabel := s.resolveAuthorLabel(ctx, authorType, actorIDStr)
	formatted := fmt.Sprintf("[Multica · %s]\n%s", authorLabel, strings.TrimSpace(content))
	meegoCommentID, err := s.Client.CreateComment(ctx, userKey, link.MeegoProjectKey, link.MeegoWorkItemType, link.MeegoWorkItemID, formatted)
	if err != nil {
		slog.Warn("meego outbound comment sync failed", "issue_id", issueIDStr, "error", err)
		return
	}

	_, _ = s.Queries.CreateMeegoCommentLink(ctx, db.CreateMeegoCommentLinkParams{
		WorkspaceID:     wsID,
		IssueID:         issueID,
		CommentID:       commentID,
		MeegoWorkItemID: link.MeegoWorkItemID,
		MeegoCommentID:  meegoCommentID,
		Direction:       "outbound",
	})
}

func (s *SyncService) resolveAuthorLabel(ctx context.Context, authorType, actorIDStr string) string {
	uid, err := util.ParseUUID(actorIDStr)
	if err != nil {
		if authorType == "agent" {
			return "Agent"
		}
		return "Member"
	}
	if authorType == "agent" {
		if a, err := s.Queries.GetAgent(ctx, uid); err == nil && a.Name != "" {
			return "Agent " + a.Name
		}
		return "Agent"
	}
	if u, err := s.Queries.GetUser(ctx, uid); err == nil && u.Name != "" {
		return u.Name
	}
	return "Member"
}

// StartPoller periodically syncs enabled non-manual Meego bindings whose poll interval has elapsed.
func (s *SyncService) StartPoller(ctx context.Context) {
	if s.Client == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.pollDueBindings(ctx)
			}
		}
	}()
}

func (s *SyncService) pollDueBindings(ctx context.Context) {
	bindings, err := s.Queries.ListEnabledMeegoSpaceBindings(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, b := range bindings {
		if b.SyncMode == SyncModeManual {
			continue
		}
		interval := time.Duration(b.PollIntervalSeconds) * time.Second
		if interval < 30*time.Second {
			interval = 30 * time.Second
		}
		if b.LastSyncedAt.Valid && now.Sub(b.LastSyncedAt.Time) < interval {
			continue
		}
		syncCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		res, syncErr := s.SyncBinding(syncCtx, b, b.CreatedBy)
		cancel()
		if syncErr != nil {
			slog.Warn("meego scheduled poll failed", "binding_id", util.UUIDToString(b.ID), "error", syncErr)
		} else if res.CreatedIssues > 0 || res.UpdatedIssues > 0 || res.SyncedComments > 0 {
			slog.Info("meego scheduled poll synced changes",
				"binding_id", res.BindingID,
				"mode", b.SyncMode,
				"created", res.CreatedIssues,
				"updated", res.UpdatedIssues,
				"comments", res.SyncedComments)
		}
	}
}

func isMeegoOriginEvent(payload any) bool {
	m, ok := payload.(map[string]any)
	if !ok {
		return false
	}
	src, _ := m["sync_source"].(string)
	return src == SyncSourceMeego
}

func extractIssueStatusChange(payload any) (issueID, newStatus, prevStatus string) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", "", ""
	}
	var parsed struct {
		PrevStatus string `json:"prev_status"`
		Issue      *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"issue"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Issue == nil {
		return "", "", ""
	}
	return parsed.Issue.ID, parsed.Issue.Status, parsed.PrevStatus
}

func extractCommentCreated(payload any) (commentID, issueID, content, authorType string) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", ""
	}
	var parsed struct {
		Comment *struct {
			ID         string `json:"id"`
			IssueID    string `json:"issue_id"`
			Content    string `json:"content"`
			AuthorType string `json:"author_type"`
		} `json:"comment"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Comment == nil {
		return "", "", "", ""
	}
	return parsed.Comment.ID, parsed.Comment.IssueID, parsed.Comment.Content, parsed.Comment.AuthorType
}

var httpURLPattern = regexp.MustCompile(`https?://[^\s<>"'\)\]]+`)

// syncMappedIssueProperties writes mapped Meego fields into the issue's native
// Multica custom properties (`issue.properties`) so they appear in the sidebar,
// table columns, filters, and agent prompts.
func (s *SyncService) syncMappedIssueProperties(
	ctx context.Context,
	workspaceID, issueID pgtype.UUID,
	detail *WorkItemDetail,
	fm FieldMapping,
	memberByEmail, memberByUserKey map[string]pgtype.UUID,
	actorID pgtype.UUID,
) bool {
	if detail == nil || len(fm.Properties) == 0 {
		return false
	}

	props, err := s.Queries.ListIssueProperties(ctx, db.ListIssuePropertiesParams{
		WorkspaceID:     workspaceID,
		IncludeArchived: false,
	})
	if err != nil || len(props) == 0 {
		return false
	}
	propByID := make(map[string]db.IssueProperty, len(props))
	for _, p := range props {
		propByID[util.UUIDToString(p.ID)] = p
	}

	fieldByKey := make(map[string]RawFieldValue, len(detail.Fields))
	for _, f := range detail.Fields {
		if k := strings.TrimSpace(f.FieldKey); k != "" {
			fieldByKey[k] = f
		}
	}

	// Normalize mapping pairs: canonical form is map[multicaPropertyID]meegoFieldKey,
	// also tolerating legacy reversed map[meegoFieldKey]multicaPropertyID entries.
	changed := false
	var lastUpdatedIssue db.Issue
	for k, v := range fm.Properties {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		propID, meegoKey := k, v
		propDef, ok := propByID[propID]
		if !ok {
			if reversed, revOK := propByID[v]; revOK {
				propID = v
				meegoKey = k
				propDef = reversed
			} else {
				continue
			}
		}

		rawField, hasField := fieldByKey[meegoKey]
		if !hasField {
			continue
		}
		encoded, valid := ConvertMeegoFieldToPropertyJSON(propDef, rawField, memberByEmail, memberByUserKey)
		if !valid {
			continue
		}

		prev, _ := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{
			ID:          issueID,
			WorkspaceID: workspaceID,
		})
		updatedIssue, setErr := s.Queries.SetIssuePropertyValue(ctx, db.SetIssuePropertyValueParams{
			ID:          issueID,
			WorkspaceID: workspaceID,
			Key:         propID,
			Value:       encoded,
		})
		if setErr != nil {
			slog.Warn("meego sync property write failed", "property_id", propID, "meego_field", meegoKey, "error", setErr)
			continue
		}
		if updatedIssue.Revision != prev.Revision {
			changed = true
			lastUpdatedIssue = updatedIssue
		}
	}

	if changed && s.Bus != nil {
		var parsedProps map[string]any
		_ = json.Unmarshal(lastUpdatedIssue.Properties, &parsedProps)
		if parsedProps == nil {
			parsedProps = map[string]any{}
		}
		s.Bus.Publish(events.Event{
			Type:        protocol.EventIssuePropertiesChanged,
			WorkspaceID: util.UUIDToString(workspaceID),
			ActorType:   "member",
			ActorID:     util.UUIDToString(actorID),
			Payload: map[string]any{
				"issue_id":       util.UUIDToString(issueID),
				"properties":     parsedProps,
				"issue_revision": lastUpdatedIssue.Revision,
				"sync_source":    SyncSourceMeego,
			},
		})
	}
	return changed
}

// ConvertMeegoFieldToPropertyJSON converts a Meego RawFieldValue into the exact
// canonical JSON expected by Multica's issueproperty.ValidateValue contract.
func ConvertMeegoFieldToPropertyJSON(
	propDef db.IssueProperty,
	raw RawFieldValue,
	memberByEmail, memberByUserKey map[string]pgtype.UUID,
) ([]byte, bool) {
	display := strings.TrimSpace(raw.DisplayValue)
	var candidate any

	switch propDef.Type {
	case "url":
		u := extractFirstURL(display)
		if u == "" {
			u = extractFirstURL(anyToString(raw.Value))
		}
		if u == "" {
			return nil, false
		}
		candidate = truncateRunes(u, 2048)

	case "multi_url":
		urls := extractAllURLs(display)
		if len(urls) == 0 {
			urls = extractAllURLs(anyToString(raw.Value))
		}
		if len(urls) == 0 {
			return nil, false
		}
		candidate = urls

	case "text":
		if display == "" {
			return nil, false
		}
		candidate = truncateRunes(display, 2000)

	case "multi_text":
		items := splitMeegoListValues(raw.Value, display)
		if len(items) == 0 {
			return nil, false
		}
		candidate = items

	case "number":
		num, ok := parseMeegoNumber(raw.Value, display)
		if !ok {
			return nil, false
		}
		candidate = num

	case "checkbox":
		b, ok := parseMeegoBool(raw.Value, display)
		if !ok {
			return nil, false
		}
		candidate = b

	case "date":
		d := parseMeegoDateOnly(raw.Value, display)
		if d == "" {
			return nil, false
		}
		candidate = d

	case "select":
		optID := matchPropertyOptionID(propDef.Config, raw.Value, display)
		if optID == "" {
			return nil, false
		}
		candidate = optID

	case "multi_select":
		optIDs := matchPropertyOptionIDs(propDef.Config, raw.Value, display)
		if len(optIDs) == 0 {
			return nil, false
		}
		candidate = optIDs

	case "actor":
		ref := matchMeegoActorRef(raw.Value, display, memberByEmail, memberByUserKey)
		if ref == "" {
			return nil, false
		}
		candidate = ref

	case "multi_actor":
		refs := matchMeegoActorRefs(raw.Value, display, memberByEmail, memberByUserKey)
		if len(refs) == 0 {
			return nil, false
		}
		candidate = refs

	default:
		if display == "" {
			return nil, false
		}
		candidate = truncateRunes(display, 2000)
	}

	rawJSON, err := json.Marshal(candidate)
	if err != nil {
		return nil, false
	}
	canonical, err := issueproperty.ValidateValue(propDef, rawJSON)
	if err != nil {
		return nil, false
	}
	return canonical, true
}

func extractFirstURL(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if idx := strings.IndexAny(s, " \t\n\r"); idx > 0 {
			return s[:idx]
		}
		return s
	}
	return httpURLPattern.FindString(s)
}

func extractAllURLs(s string) []string {
	matches := httpURLPattern.FindAllString(s, 20)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		m = truncateRunes(strings.TrimSpace(m), 2048)
		if m == "" {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	return out
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

func splitMeegoListValues(raw any, display string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(s string) {
		s = truncateRunes(strings.TrimSpace(s), 2000)
		if s == "" || len(out) >= 20 {
			return
		}
		if _, dup := seen[s]; dup {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	if arr, ok := raw.([]any); ok {
		for _, it := range arr {
			add(formatFieldDisplayValue(it))
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, part := range strings.FieldsFunc(display, func(r rune) bool { return r == '\n' || r == ',' || r == '，' }) {
		add(part)
	}
	return out
}

func parseMeegoNumber(raw any, display string) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f, true
		}
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(display), 64); err == nil {
		return f, true
	}
	return 0, false
}

func parseMeegoBool(raw any, display string) (bool, bool) {
	if b, ok := raw.(bool); ok {
		return b, true
	}
	switch strings.ToLower(strings.TrimSpace(display)) {
	case "true", "1", "yes", "是":
		return true, true
	case "false", "0", "no", "否":
		return false, true
	}
	return false, false
}

func parseMeegoDateOnly(raw any, display string) string {
	if num, ok := raw.(float64); ok && num > 1e11 {
		return time.UnixMilli(int64(num)).UTC().Format("2006-01-02")
	}
	s := strings.TrimSpace(display)
	if len(s) >= 10 {
		candidate := s[:10]
		if _, err := time.Parse("2006-01-02", candidate); err == nil {
			return candidate
		}
	}
	return ""
}

type propertyOptionEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func parsePropertyOptionEntries(cfgRaw []byte) []propertyOptionEntry {
	var cfg struct {
		Options []propertyOptionEntry `json:"options"`
	}
	_ = json.Unmarshal(cfgRaw, &cfg)
	return cfg.Options
}

func matchPropertyOptionID(cfgRaw []byte, raw any, display string) string {
	options := parsePropertyOptionEntries(cfgRaw)
	if len(options) == 0 {
		return ""
	}
	candidates := []string{display}
	if m, ok := raw.(map[string]any); ok {
		if lbl, ok := m["label"].(string); ok {
			candidates = append([]string{lbl}, candidates...)
		}
		if val := anyToString(m["value"]); val != "" {
			candidates = append(candidates, val)
		}
	}
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		for _, opt := range options {
			if strings.EqualFold(strings.TrimSpace(opt.Name), c) || opt.ID == c {
				return opt.ID
			}
		}
	}
	return ""
}

func matchPropertyOptionIDs(cfgRaw []byte, raw any, display string) []string {
	options := parsePropertyOptionEntries(cfgRaw)
	if len(options) == 0 {
		return nil
	}
	var labels []string
	if display != "" {
		for _, p := range strings.FieldsFunc(display, func(r rune) bool { return r == ',' || r == '，' }) {
			if t := strings.TrimSpace(p); t != "" {
				labels = append(labels, t)
			}
		}
	}
	if arr, ok := raw.([]any); ok {
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok {
				if lbl, ok := m["label"].(string); ok && lbl != "" {
					labels = append(labels, lbl)
					continue
				}
			}
			if s := formatFieldDisplayValue(it); s != "" {
				labels = append(labels, s)
			}
		}
	}
	seen := make(map[string]struct{})
	var out []string
	for _, lbl := range labels {
		for _, opt := range options {
			if strings.EqualFold(strings.TrimSpace(opt.Name), strings.TrimSpace(lbl)) || opt.ID == lbl {
				if _, dup := seen[opt.ID]; !dup {
					seen[opt.ID] = struct{}{}
					out = append(out, opt.ID)
				}
				break
			}
		}
	}
	return out
}

func matchMeegoActorRef(raw any, display string, memberByEmail, memberByUserKey map[string]pgtype.UUID) string {
	for _, token := range []string{anyToString(raw), display} {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if uid, ok := memberByUserKey[token]; ok && uid.Valid {
			return "member:" + util.UUIDToString(uid)
		}
		if uid, ok := memberByEmail[strings.ToLower(token)]; ok && uid.Valid {
			return "member:" + util.UUIDToString(uid)
		}
		if _, err := uuid.Parse(token); err == nil {
			return "member:" + token
		}
	}
	return ""
}

func matchMeegoActorRefs(raw any, display string, memberByEmail, memberByUserKey map[string]pgtype.UUID) []string {
	var tokens []string
	if arr, ok := raw.([]any); ok {
		for _, it := range arr {
			if s := anyToString(it); s != "" {
				tokens = append(tokens, s)
			}
		}
	} else {
		tokens = splitMeegoListValues(raw, display)
	}
	seen := make(map[string]struct{})
	var out []string
	for _, t := range tokens {
		ref := matchMeegoActorRef(t, t, memberByEmail, memberByUserKey)
		if ref != "" {
			if _, dup := seen[ref]; !dup {
				seen[ref] = struct{}{}
				out = append(out, ref)
			}
		}
	}
	return out
}

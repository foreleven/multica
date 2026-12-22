package meego

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestParseMeegoWorkItemURL(t *testing.T) {
	ref := ParseMeegoWorkItemURL("https://meego.larkoffice.com/bytereplay/story/detail/8855381?tab=desc")
	if ref.Space != "bytereplay" || ref.WorkItemType != "story" || ref.WorkItemID != "8855381" {
		t.Fatalf("unexpected parsed URL: %+v", ref)
	}

	bare := ParseMeegoWorkItemURL("8855381")
	if bare.WorkItemID != "8855381" || bare.Space != "" {
		t.Fatalf("unexpected parsed bare ID: %+v", bare)
	}
}

func TestExtractMappedFields(t *testing.T) {
	detail := &WorkItemDetail{
		WorkItemID: "8855381",
		Name:       "Default Name",
		Fields: []RawFieldValue{
			{FieldKey: "name", DisplayValue: "集成 Canvas 录制/播放"},
			{FieldKey: "field_prd", DisplayValue: "https://doc.example.com/prd"},
			{FieldKey: "priority", DisplayValue: "P1"},
			{FieldKey: "sprint", DisplayValue: "2026-W51"},
			{FieldKey: "field_biz", DisplayValue: "Data Agent"},
		},
	}
	fm := FieldMapping{
		Title:       "name",
		Description: "field_prd",
		Priority:    "priority",
		SprintField: "sprint",
		Properties:  map[string]string{"business_line": "field_biz"},
	}

	title, desc, prio, sprint, extra := ExtractMappedFields(detail, WorkItemSummary{}, fm)
	if title != "Default Name" || desc != "https://doc.example.com/prd" || prio != "P1" || sprint != "2026-W51" {
		t.Fatalf("unexpected mapped fields: title=%q desc=%q prio=%q sprint=%q", title, desc, prio, sprint)
	}
	if extra["business_line"] != "Data Agent" {
		t.Fatalf("unexpected extra metadata: %+v", extra)
	}
}

func TestBuildMQL(t *testing.T) {
	got := BuildMQL("bytereplay", "story", "", 50)
	want := "SELECT `work_item_id`, `name`, `work_item_status`, `priority`, `updated_at`, `description` FROM `bytereplay`.`story` ORDER BY `updated_at` DESC LIMIT 50"
	if got != want {
		t.Fatalf("BuildMQL mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestUnwrapAndParseWorkItemList(t *testing.T) {
	innerJSON := `{"data":{"1":[{"moql_field_list":[{"key":"work_item_id","value":{"long_value":8855381}},{"key":"name","value":{"string_value":"集成 Canvas 录制/播放"}},{"key":"work_item_status","value":{"key_label_value_list":[{"key":"end","label":"已结束"}]}},{"key":"priority","value":{"key_label_value":{"key":"1","label":"P1"}}},{"key":"updated_at","value":{"string_value":"2023-02-08 14:16:49"}}],"web_url":"https://meego.larkoffice.com/bytereplay/story/detail/8855381"}]}}`
	envelope := []byte(`{"status":"success","data":{"result":{"content":[{"type":"text","text":` + strconv.Quote(innerJSON) + `}]}}}`)

	inner, err := unwrapCLIEnvelope(envelope)
	if err != nil {
		t.Fatalf("unwrapCLIEnvelope: %v", err)
	}
	items, err := parseWorkItemListPayload(inner)
	if err != nil {
		t.Fatalf("parseWorkItemListPayload: %v", err)
	}
	if len(items) != 1 || items[0].WorkItemID != "8855381" || items[0].StatusName != "已结束" {
		t.Fatalf("unexpected parsed items: %+v", items)
	}
}

func TestStatusAndPriorityMapping(t *testing.T) {
	valid := map[string]bool{
		"backlog": true, "todo": true, "in_progress": true, "in_review": true, "done": true, "cancelled": true,
	}
	mapping := StatusMapping{
		Inbound:  map[string]string{"待技术评审": "in_review"},
		Outbound: map[string]string{"done": "已上线"},
	}
	if got := MapMeegoStatusToMultica("end", "已结束", mapping, valid); got != "done" {
		t.Fatalf("expected done, got %s", got)
	}
	if got := MapMeegoStatusToMultica("k1", "待技术评审", mapping, valid); got != "in_review" {
		t.Fatalf("expected in_review, got %s", got)
	}
	if got := MapMulticaStatusToMeego("done", mapping); got != "已上线" {
		t.Fatalf("expected 已上线, got %s", got)
	}
}

func TestConvertOpenAPIWorkItem(t *testing.T) {
	raw := `{
		"id": 8858672,
		"name": "验证/支持 eden 构建",
		"project_key": "6359ff127fd52a9052e6c375",
		"simple_name": "bytereplay",
		"work_item_type_key": "story",
		"pattern": "Node",
		"sub_stage": "end",
		"updated_at": 1675049076137,
		"created_by": "7127834531142451204",
		"work_item_status": { "state_key": "end" },
		"user_details": [
			{ "user_key": "7127834531142451204", "email": "jiangfeng.11@bytedance.com", "name_cn": "姜枫" }
		],
		"fields": [
			{ "field_key": "role_owners", "field_type_key": "role_owners", "field_value": [{ "role": "RD", "owners": ["7127834531142451204"] }] },
			{ "field_key": "start_time", "field_name": "提出时间", "field_type_key": "date", "field_value": 1674897479929 }
		]
	}`
	var item openAPIWorkItem
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	defs := []FieldDef{
		{
			FieldKey:  "sub_stage",
			FieldName: "需求状态",
			Options:   []FieldOption{{Value: "end", Label: "已结束"}},
		},
	}
	client := &OpenAPIClient{BaseURL: "https://meego.larkoffice.com"}
	detail := client.convertOpenAPIWorkItem(item, "", defs)
	if detail.StatusKey != "end" || detail.StatusName != "已结束" {
		t.Fatalf("expected status end/已结束, got %q/%q", detail.StatusKey, detail.StatusName)
	}
	if detail.CreatorEmail != "jiangfeng.11@bytedance.com" {
		t.Fatalf("expected creator email, got %q", detail.CreatorEmail)
	}
	if len(detail.RoleMembers) != 1 || detail.RoleMembers[0].Name != "姜枫" || detail.RoleMembers[0].Email != "jiangfeng.11@bytedance.com" {
		t.Fatalf("unexpected role members: %+v", detail.RoleMembers)
	}
}

func TestConvertMeegoFieldToPropertyJSON(t *testing.T) {
	// URL field (e.g. wiki / UI&UX设计稿)
	urlDef := db.IssueProperty{Type: "url", Config: []byte(`{}`)}
	gotURL, ok := ConvertMeegoFieldToPropertyJSON(urlDef, RawFieldValue{
		FieldKey:     "wiki",
		DisplayValue: "https://bytedance.larkoffice.com/wiki/ZmXOwnqGFirYcsk7IpMcHIDAn0c",
	}, nil, nil)
	if !ok || string(gotURL) != `"https://bytedance.larkoffice.com/wiki/ZmXOwnqGFirYcsk7IpMcHIDAn0c"` {
		t.Fatalf("unexpected url property JSON: ok=%v got=%s", ok, string(gotURL))
	}

	// Select field matched by label
	optID := uuid.NewString()
	selectDef := db.IssueProperty{
		Type:   "select",
		Config: []byte(`{"options":[{"id":"` + optID + `","name":"是","color":"#3b82f6"}]}`),
	}
	gotSel, ok := ConvertMeegoFieldToPropertyJSON(selectDef, RawFieldValue{
		FieldKey:     "field_475cba",
		Value:        map[string]any{"label": "是", "value": "opt_1"},
		DisplayValue: "是",
	}, nil, nil)
	if !ok || string(gotSel) != `"`+optID+`"` {
		t.Fatalf("unexpected select property JSON: ok=%v got=%s", ok, string(gotSel))
	}

	// Date field from ms timestamp
	dateDef := db.IssueProperty{Type: "date", Config: []byte(`{}`)}
	gotDate, ok := ConvertMeegoFieldToPropertyJSON(dateDef, RawFieldValue{
		FieldKey:     "start_time",
		Value:        float64(1674897479929),
		DisplayValue: "2023-01-28",
	}, nil, nil)
	if !ok || string(gotDate) != `"2023-01-28"` {
		t.Fatalf("unexpected date property JSON: ok=%v got=%s", ok, string(gotDate))
	}

	// Checkbox from bool
	boolDef := db.IssueProperty{Type: "checkbox", Config: []byte(`{}`)}
	gotBool, ok := ConvertMeegoFieldToPropertyJSON(boolDef, RawFieldValue{
		FieldKey:     "is_frozen",
		Value:        true,
		DisplayValue: "true",
	}, nil, nil)
	if !ok || string(gotBool) != `true` {
		t.Fatalf("unexpected checkbox property JSON: ok=%v got=%s", ok, string(gotBool))
	}

	// Actor from user_key
	memberID := uuid.New()
	var memberPG pgtype.UUID
	memberPG.Bytes = memberID
	memberPG.Valid = true
	actorDef := db.IssueProperty{Type: "actor", Config: []byte(`{}`)}
	gotActor, ok := ConvertMeegoFieldToPropertyJSON(actorDef, RawFieldValue{
		FieldKey:     "owner",
		Value:        "7127834531142451204",
		DisplayValue: "姜枫",
	}, nil, map[string]pgtype.UUID{"7127834531142451204": memberPG})
	if !ok || string(gotActor) != `"member:`+memberID.String()+`"` {
		t.Fatalf("unexpected actor property JSON: ok=%v got=%s", ok, string(gotActor))
	}

	// Related multi_select field (e.g. planning_version: [7403389078] -> "v2.8.0")
	verOptID := uuid.NewString()
	verDef := db.IssueProperty{
		Type:   "multi_select",
		Config: []byte(`{"options":[{"id":"` + verOptID + `","name":"v2.8.0","color":"#3b82f6"}]}`),
	}
	gotVer, ok := ConvertMeegoFieldToPropertyJSON(verDef, RawFieldValue{
		FieldKey:     "planning_version",
		Value:        []any{float64(7403389078)},
		DisplayValue: "v2.8.0",
	}, nil, nil)
	if !ok || string(gotVer) != `["`+verOptID+`"]` {
		t.Fatalf("unexpected version multi_select property JSON: ok=%v got=%s", ok, string(gotVer))
	}
}

func TestMeegoLiveByteReplay(t *testing.T) {
	if os.Getenv("MEEGO_RUN_LIVE_TEST") != "1" {
		t.Skip("set MEEGO_RUN_LIVE_TEST=1 to run live Meego plugin check")
	}
	client := NewOpenAPIClientFromEnv()
	if client == nil {
		t.Fatal("MEEGO_PLUGIN_ID / MEEGO_PLUGIN_SECRET not configured")
	}
	ctx := context.Background()

	status, err := client.Status(ctx)
	if err != nil || !status.Authenticated {
		t.Fatalf("Status failed: %+v err=%v", status, err)
	}
	t.Logf("Status: provider=%s plugin_id=%s endpoint=%s", status.Provider, status.PluginID, status.Endpoint)

	users, err := client.ResolveUsersByEmail(ctx, []string{"jiangfeng.11@bytedance.com"})
	if err != nil || len(users) == 0 {
		t.Fatalf("ResolveUsersByEmail failed: %v", err)
	}
	userKey := users[0].UserKey
	t.Logf("Resolved user: %s (%s) -> user_key=%s", users[0].Name, users[0].Email, userKey)

	const pk = "6359ff127fd52a9052e6c375"
	for _, q := range []string{pk, "bytereplay", "https://meego.larkoffice.com/bytereplay/story/homepage"} {
		spaces, err := client.SearchProjects(ctx, userKey, q)
		if err != nil || len(spaces) == 0 {
			t.Fatalf("SearchProjects(%q) failed: spaces=%+v err=%v", q, spaces, err)
		}
		if spaces[0].ProjectKey != pk || spaces[0].SimpleName != "bytereplay" {
			t.Fatalf("SearchProjects(%q) mismatch: %+v", q, spaces[0])
		}
		t.Logf("SearchProjects(%q) -> pk=%s simple_name=%s web_url=%s", q, spaces[0].ProjectKey, spaces[0].SimpleName, spaces[0].WebURL)
	}

	types, err := client.ListWorkItemTypes(ctx, userKey, pk)
	if err != nil || len(types) == 0 {
		t.Fatalf("ListWorkItemTypes failed: %v", err)
	}
	t.Logf("Enabled work item types (%d): %+v", len(types), types)

	fields, err := client.ListFields(ctx, userKey, pk, "story")
	if err != nil || len(fields) == 0 {
		t.Fatalf("ListFields failed: %v", err)
	}
	t.Logf("Loaded %d fields for story; suggested mapping: %+v", len(fields), DefaultFieldMapping(fields))

	items, err := client.ListWorkItems(ctx, userKey, pk, "bytereplay", "story", "", 5)
	if err != nil || len(items) == 0 {
		t.Fatalf("ListWorkItems failed: %v", err)
	}
	t.Logf("Listed %d stories; latest: #%s %q status=%s (%s) url=%s", len(items), items[0].WorkItemID, items[0].Name, items[0].StatusName, items[0].StatusKey, items[0].WebURL)

	detail, err := client.GetWorkItem(ctx, userKey, pk, "story", items[0].WorkItemID)
	if err != nil {
		t.Fatalf("GetWorkItem failed: %v", err)
	}
	t.Logf("Sample detail: #%s %q status=%s flow=%s creator=%s roles=%+v fields=%d", detail.WorkItemID, detail.Name, detail.StatusName, detail.FlowMode, detail.CreatorEmail, detail.RoleMembers, len(detail.Fields))
}

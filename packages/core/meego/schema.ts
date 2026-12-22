import { z } from "zod";

export type MeegoSyncMode = "manual" | "active_only" | "auto_pull";
export type MeegoProjectMappingMode = "fixed" | "sprint";

export interface MeegoStatusMapping {
  inbound?: Record<string, string>;
  outbound?: Record<string, string>;
}

export interface MeegoFieldMapping {
  title?: string;
  description?: string;
  priority?: string;
  assignee_role?: string;
  sprint_field?: string;
  properties?: Record<string, string>;
}

export interface MeegoAuthStatus {
  authenticated: boolean;
  provider: string;
  endpoint: string;
  plugin_id?: string;
  message?: string;
}

export interface MeegoSpace {
  project_key: string;
  simple_name: string;
  name: string;
  web_url: string;
}

export interface MeegoWorkItemType {
  type_key: string;
  api_name: string;
  name: string;
}

export interface MeegoFieldOption {
  value: string;
  label: string;
}

export interface MeegoFieldDef {
  field_key: string;
  field_alias?: string;
  field_name: string;
  field_type_key: string;
  value_generate_mode?: string;
  options?: MeegoFieldOption[];
}

export interface MeegoSprint {
  id: string;
  name: string;
  type_key: string;
  status_name?: string;
  web_url?: string;
}

export interface MeegoWorkItemSummary {
  work_item_id: string;
  name: string;
  description: string;
  work_item_type?: string;
  status_key: string;
  status_name: string;
  priority_key: string;
  priority_name: string;
  updated_at: string;
  web_url: string;
}

export interface MeegoRoleMember {
  role_key: string;
  role_name: string;
  user_key: string;
  name: string;
  email: string;
}

export interface MeegoRawFieldValue {
  field_key: string;
  field_name?: string;
  field_type_key?: string;
  value?: unknown;
  display_value: string;
}

export interface MeegoWorkItemDetail {
  work_item_id: string;
  name: string;
  description: string;
  project_key: string;
  simple_name: string;
  project_name: string;
  work_item_type: string;
  flow_mode: string;
  status_key: string;
  status_name: string;
  priority_key?: string;
  priority_name?: string;
  updated_at: string;
  web_url: string;
  creator_email: string;
  role_members: MeegoRoleMember[];
  fields?: MeegoRawFieldValue[];
}

export interface MeegoSampleResponse {
  fields: MeegoFieldDef[];
  sample: MeegoWorkItemDetail | null;
  suggested_mapping: MeegoFieldMapping;
}

export interface MeegoMemberMapping {
  user_id: string;
  user_name: string;
  user_email: string;
  meego_user_key: string;
  meego_name: string;
  source: "auto" | "manual" | "unmapped";
}

export interface MeegoSpaceBinding {
  id: string;
  workspace_id: string;
  project_id: string | null;
  meego_project_key: string;
  meego_simple_name: string;
  meego_space_name: string;
  meego_web_url: string;
  work_item_type_key: string;
  work_item_type_name: string;
  mql_filter: string;
  sync_limit: number;
  poll_interval_seconds: number;
  enabled: boolean;
  sync_mode: MeegoSyncMode;
  project_mapping_mode: MeegoProjectMappingMode;
  sync_comments_inbound: boolean;
  sync_comments_outbound: boolean;
  sync_status_outbound: boolean;
  status_mapping: MeegoStatusMapping;
  field_mapping: MeegoFieldMapping;
  last_synced_at: string | null;
  last_sync_status: string;
  last_sync_error: string;
  webhook_path: string;
  created_at: string;
  updated_at: string;
}

export interface MeegoIssueLink {
  id: string;
  workspace_id: string;
  binding_id: string;
  issue_id: string;
  meego_project_key: string;
  meego_work_item_type: string;
  meego_work_item_id: string;
  meego_web_url: string;
  meego_flow_mode: string;
  meego_status_key: string;
  meego_status_name: string;
  last_meego_updated_at: string;
  last_synced_at: string | null;
  last_sync_error: string;
}

export interface MeegoSyncResult {
  binding_id: string;
  synced_issues: number;
  created_issues: number;
  updated_issues: number;
  synced_comments: number;
  issue_ids?: string[];
  errors?: string[];
}

export interface CreateMeegoBindingRequest {
  project_id?: string | null;
  meego_project_key: string;
  meego_simple_name?: string;
  meego_space_name?: string;
  meego_web_url?: string;
  work_item_type_key: string;
  work_item_type_name?: string;
  mql_filter?: string;
  sync_limit?: number;
  poll_interval_seconds?: number;
  enabled?: boolean;
  sync_mode?: MeegoSyncMode;
  project_mapping_mode?: MeegoProjectMappingMode;
  sync_comments_inbound?: boolean;
  sync_comments_outbound?: boolean;
  sync_status_outbound?: boolean;
  status_mapping?: MeegoStatusMapping;
  field_mapping?: MeegoFieldMapping;
}

export interface UpdateMeegoBindingRequest {
  project_id?: string | null;
  clear_project?: boolean;
  meego_simple_name?: string;
  meego_space_name?: string;
  meego_web_url?: string;
  work_item_type_name?: string;
  mql_filter?: string;
  sync_limit?: number;
  poll_interval_seconds?: number;
  enabled?: boolean;
  sync_mode?: MeegoSyncMode;
  project_mapping_mode?: MeegoProjectMappingMode;
  sync_comments_inbound?: boolean;
  sync_comments_outbound?: boolean;
  sync_status_outbound?: boolean;
  status_mapping?: MeegoStatusMapping;
  field_mapping?: MeegoFieldMapping;
}

export interface ImportMeegoWorkItemsRequest {
  binding_id?: string;
  url_or_id?: string;
  work_item_ids?: string[];
  project_id?: string | null;
}

export interface PushIssueStatusToMeegoResponse {
  status: string;
  target_status: string;
}

export interface PushIssueCommentToMeegoResponse {
  meego_comment_id: string;
}

export interface SyncMeegoBindingPropertiesRequest {
  field_keys: string[];
  resync_existing?: boolean;
}

export interface SyncMeegoBindingPropertiesResponse {
  binding: MeegoSpaceBinding;
  created_properties: Array<{ id: string; name: string; type: string }>;
  linked_properties: Array<{ id: string; name: string; type: string }>;
  skipped: string[];
  resynced_issues: number;
}

const StringRecordSchema = z.record(z.string(), z.string()).catch({});

export const MeegoSyncModeSchema = z
  .enum(["manual", "active_only", "auto_pull"])
  .catch("manual");

export const MeegoProjectMappingModeSchema = z
  .enum(["fixed", "sprint"])
  .catch("fixed");

export const MeegoStatusMappingSchema = z
  .object({
    inbound: StringRecordSchema.optional(),
    outbound: StringRecordSchema.optional(),
  })
  .loose()
  .catch({});

export const MeegoFieldMappingSchema = z
  .object({
    title: z.string().optional().catch(undefined),
    description: z.string().optional().catch(undefined),
    priority: z.string().optional().catch(undefined),
    assignee_role: z.string().optional().catch(undefined),
    sprint_field: z.string().optional().catch(undefined),
    properties: StringRecordSchema.optional(),
  })
  .loose()
  .catch({});

export const MeegoAuthStatusSchema = z
  .object({
    authenticated: z.boolean().catch(false),
    provider: z.string().catch(""),
    endpoint: z.string().catch(""),
    plugin_id: z.string().optional().catch(undefined),
    message: z.string().optional().catch(undefined),
  })
  .loose();

export const EMPTY_MEEGO_AUTH_STATUS: MeegoAuthStatus = {
  authenticated: false,
  provider: "",
  endpoint: "",
};

export const MeegoSpaceSchema = z
  .object({
    project_key: z.string().catch(""),
    simple_name: z.string().catch(""),
    name: z.string().catch(""),
    web_url: z.string().catch(""),
  })
  .loose();

export const MeegoSpaceListSchema = z
  .object({
    spaces: z.array(MeegoSpaceSchema).catch([]),
  })
  .loose();

export const MeegoWorkItemTypeSchema = z
  .object({
    type_key: z.string().catch(""),
    api_name: z.string().catch(""),
    name: z.string().catch(""),
  })
  .loose();

export const MeegoWorkItemTypeListSchema = z
  .object({
    types: z.array(MeegoWorkItemTypeSchema).catch([]),
  })
  .loose();

export const MeegoFieldOptionSchema = z
  .object({
    value: z.string().catch(""),
    label: z.string().catch(""),
  })
  .loose();

export const MeegoFieldDefSchema = z
  .object({
    field_key: z.string().catch(""),
    field_alias: z.string().optional().catch(undefined),
    field_name: z.string().catch(""),
    field_type_key: z.string().catch(""),
    value_generate_mode: z.string().optional().catch(undefined),
    options: z.array(MeegoFieldOptionSchema).optional().catch(undefined),
  })
  .loose();

export const MeegoFieldListSchema = z
  .object({
    fields: z.array(MeegoFieldDefSchema).catch([]),
  })
  .loose();

export const MeegoSprintSchema = z
  .object({
    id: z.string().catch(""),
    name: z.string().catch(""),
    type_key: z.string().catch(""),
    status_name: z.string().optional().catch(undefined),
    web_url: z.string().optional().catch(undefined),
  })
  .loose();

export const MeegoSprintListSchema = z
  .object({
    sprints: z.array(MeegoSprintSchema).catch([]),
  })
  .loose();

export const MeegoWorkItemSummarySchema = z
  .object({
    work_item_id: z.string().catch(""),
    name: z.string().catch(""),
    description: z.string().catch(""),
    work_item_type: z.string().optional().catch(undefined),
    status_key: z.string().catch(""),
    status_name: z.string().catch(""),
    priority_key: z.string().catch(""),
    priority_name: z.string().catch(""),
    updated_at: z.string().catch(""),
    web_url: z.string().catch(""),
  })
  .loose();

export const MeegoWorkItemSummaryListSchema = z
  .object({
    items: z.array(MeegoWorkItemSummarySchema).catch([]),
  })
  .loose();

export const MeegoRoleMemberSchema = z
  .object({
    role_key: z.string().catch(""),
    role_name: z.string().catch(""),
    user_key: z.string().catch(""),
    name: z.string().catch(""),
    email: z.string().catch(""),
  })
  .loose();

export const MeegoRawFieldValueSchema = z
  .object({
    field_key: z.string().catch(""),
    field_name: z.string().optional().catch(undefined),
    field_type_key: z.string().optional().catch(undefined),
    value: z.unknown().optional(),
    display_value: z.string().catch(""),
  })
  .loose();

export const MeegoWorkItemDetailSchema = z
  .object({
    work_item_id: z.string().catch(""),
    name: z.string().catch(""),
    description: z.string().catch(""),
    project_key: z.string().catch(""),
    simple_name: z.string().catch(""),
    project_name: z.string().catch(""),
    work_item_type: z.string().catch(""),
    flow_mode: z.string().catch(""),
    status_key: z.string().catch(""),
    status_name: z.string().catch(""),
    priority_key: z.string().optional().catch(undefined),
    priority_name: z.string().optional().catch(undefined),
    updated_at: z.string().catch(""),
    web_url: z.string().catch(""),
    creator_email: z.string().catch(""),
    role_members: z.array(MeegoRoleMemberSchema).catch([]),
    fields: z.array(MeegoRawFieldValueSchema).optional().catch(undefined),
  })
  .loose();

export const MeegoSampleResponseSchema = z
  .object({
    fields: z.array(MeegoFieldDefSchema).catch([]),
    sample: MeegoWorkItemDetailSchema.nullable().catch(null),
    suggested_mapping: MeegoFieldMappingSchema,
  })
  .loose();

export const EMPTY_MEEGO_SAMPLE_RESPONSE: MeegoSampleResponse = {
  fields: [],
  sample: null,
  suggested_mapping: {},
};

export const MeegoMemberMappingSchema = z
  .object({
    user_id: z.string().catch(""),
    user_name: z.string().catch(""),
    user_email: z.string().catch(""),
    meego_user_key: z.string().catch(""),
    meego_name: z.string().catch(""),
    source: z.enum(["auto", "manual", "unmapped"]).catch("unmapped"),
  })
  .loose();

export const MeegoMemberMappingListSchema = z
  .object({
    members: z.array(MeegoMemberMappingSchema).catch([]),
  })
  .loose();

export const MeegoSpaceBindingSchema = z
  .object({
    id: z.string().catch(""),
    workspace_id: z.string().catch(""),
    project_id: z.string().nullable().catch(null),
    meego_project_key: z.string().catch(""),
    meego_simple_name: z.string().catch(""),
    meego_space_name: z.string().catch(""),
    meego_web_url: z.string().catch(""),
    work_item_type_key: z.string().catch("story"),
    work_item_type_name: z.string().catch(""),
    mql_filter: z.string().catch(""),
    sync_limit: z.number().catch(50),
    poll_interval_seconds: z.number().catch(120),
    enabled: z.boolean().catch(true),
    sync_mode: MeegoSyncModeSchema,
    project_mapping_mode: MeegoProjectMappingModeSchema,
    sync_comments_inbound: z.boolean().catch(true),
    sync_comments_outbound: z.boolean().catch(false),
    sync_status_outbound: z.boolean().catch(false),
    status_mapping: MeegoStatusMappingSchema,
    field_mapping: MeegoFieldMappingSchema,
    last_synced_at: z.string().nullable().catch(null),
    last_sync_status: z.string().catch(""),
    last_sync_error: z.string().catch(""),
    webhook_path: z.string().catch(""),
    created_at: z.string().catch(""),
    updated_at: z.string().catch(""),
  })
  .loose();

export const EMPTY_MEEGO_SPACE_BINDING: MeegoSpaceBinding = {
  id: "",
  workspace_id: "",
  project_id: null,
  meego_project_key: "",
  meego_simple_name: "",
  meego_space_name: "",
  meego_web_url: "",
  work_item_type_key: "story",
  work_item_type_name: "",
  mql_filter: "",
  sync_limit: 50,
  poll_interval_seconds: 120,
  enabled: true,
  sync_mode: "manual",
  project_mapping_mode: "fixed",
  sync_comments_inbound: true,
  sync_comments_outbound: false,
  sync_status_outbound: false,
  status_mapping: {},
  field_mapping: {},
  last_synced_at: null,
  last_sync_status: "",
  last_sync_error: "",
  webhook_path: "",
  created_at: "",
  updated_at: "",
};

export const MeegoSpaceBindingListSchema = z
  .object({
    bindings: z.array(MeegoSpaceBindingSchema).catch([]),
  })
  .loose();

export const MeegoIssueLinkSchema = z
  .object({
    id: z.string().catch(""),
    workspace_id: z.string().catch(""),
    binding_id: z.string().catch(""),
    issue_id: z.string().catch(""),
    meego_project_key: z.string().catch(""),
    meego_work_item_type: z.string().catch(""),
    meego_work_item_id: z.string().catch(""),
    meego_web_url: z.string().catch(""),
    meego_flow_mode: z.string().catch(""),
    meego_status_key: z.string().catch(""),
    meego_status_name: z.string().catch(""),
    last_meego_updated_at: z.string().catch(""),
    last_synced_at: z.string().nullable().catch(null),
    last_sync_error: z.string().catch(""),
  })
  .loose();

export const MeegoIssueLinkResponseSchema = z
  .object({
    link: MeegoIssueLinkSchema.nullable().catch(null),
  })
  .loose();

export const MeegoSyncResultSchema = z
  .object({
    binding_id: z.string().catch(""),
    synced_issues: z.number().catch(0),
    created_issues: z.number().catch(0),
    updated_issues: z.number().catch(0),
    synced_comments: z.number().catch(0),
    issue_ids: z.array(z.string()).optional().catch(undefined),
    errors: z.array(z.string()).optional().catch(undefined),
  })
  .loose();

export const EMPTY_MEEGO_SYNC_RESULT: MeegoSyncResult = {
  binding_id: "",
  synced_issues: 0,
  created_issues: 0,
  updated_issues: 0,
  synced_comments: 0,
};

export const PushIssueStatusToMeegoResponseSchema = z
  .object({
    status: z.string().catch("ok"),
    target_status: z.string().catch(""),
  })
  .loose();

export const EMPTY_PUSH_ISSUE_STATUS_RESPONSE: PushIssueStatusToMeegoResponse = {
  status: "ok",
  target_status: "",
};

export const PushIssueCommentToMeegoResponseSchema = z
  .object({
    meego_comment_id: z.string().catch(""),
  })
  .loose();

export const EMPTY_PUSH_ISSUE_COMMENT_RESPONSE: PushIssueCommentToMeegoResponse = {
  meego_comment_id: "",
};

const SyncedPropertyBriefSchema = z
  .object({
    id: z.string().catch(""),
    name: z.string().catch(""),
    type: z.string().catch("text"),
  })
  .loose();

export const SyncMeegoBindingPropertiesResponseSchema = z
  .object({
    binding: MeegoSpaceBindingSchema,
    created_properties: z.array(SyncedPropertyBriefSchema).nullable().transform((v) => v ?? []).catch([]),
    linked_properties: z.array(SyncedPropertyBriefSchema).nullable().transform((v) => v ?? []).catch([]),
    skipped: z.array(z.string()).nullable().transform((v) => v ?? []).catch([]),
    resynced_issues: z.number().catch(0),
  })
  .loose();

export const EMPTY_SYNC_MEEGO_PROPERTIES_RESPONSE: SyncMeegoBindingPropertiesResponse = {
  binding: EMPTY_MEEGO_SPACE_BINDING,
  created_properties: [],
  linked_properties: [],
  skipped: [],
  resynced_issues: 0,
};

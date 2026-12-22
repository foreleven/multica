-- Meego (Feishu Project) workspace bindings, issue links, and comment links.
-- No foreign keys per repository migration rules; application layer enforces
-- workspace scoping and cleanup.

CREATE TABLE IF NOT EXISTS meego_space_binding (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id            UUID        NOT NULL,
    project_id              UUID,
    meego_project_key       TEXT        NOT NULL,
    meego_simple_name       TEXT        NOT NULL DEFAULT '',
    meego_space_name        TEXT        NOT NULL DEFAULT '',
    meego_web_url           TEXT        NOT NULL DEFAULT '',
    work_item_type_key      TEXT        NOT NULL DEFAULT 'story',
    work_item_type_name     TEXT        NOT NULL DEFAULT '',
    mql_filter              TEXT        NOT NULL DEFAULT '',
    sync_limit              INTEGER     NOT NULL DEFAULT 50,
    poll_interval_seconds   INTEGER     NOT NULL DEFAULT 120,
    enabled                 BOOLEAN     NOT NULL DEFAULT true,
    sync_comments_inbound   BOOLEAN     NOT NULL DEFAULT true,
    sync_comments_outbound  BOOLEAN     NOT NULL DEFAULT true,
    sync_status_outbound    BOOLEAN     NOT NULL DEFAULT true,
    status_mapping          JSONB       NOT NULL DEFAULT '{}'::jsonb,
    last_synced_at          TIMESTAMPTZ,
    last_sync_status        TEXT        NOT NULL DEFAULT '',
    last_sync_error         TEXT        NOT NULL DEFAULT '',
    created_by              UUID,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, meego_project_key, work_item_type_key)
);

CREATE TABLE IF NOT EXISTS meego_issue_link (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id            UUID        NOT NULL,
    binding_id              UUID        NOT NULL,
    issue_id                UUID        NOT NULL,
    meego_project_key       TEXT        NOT NULL,
    meego_work_item_type    TEXT        NOT NULL,
    meego_work_item_id      TEXT        NOT NULL,
    meego_web_url           TEXT        NOT NULL DEFAULT '',
    meego_flow_mode         TEXT        NOT NULL DEFAULT '',
    meego_status_key        TEXT        NOT NULL DEFAULT '',
    meego_status_name       TEXT        NOT NULL DEFAULT '',
    last_meego_updated_at   TEXT        NOT NULL DEFAULT '',
    last_sync_hash          TEXT        NOT NULL DEFAULT '',
    last_synced_at          TIMESTAMPTZ,
    last_sync_error         TEXT        NOT NULL DEFAULT '',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, meego_project_key, meego_work_item_id),
    UNIQUE (workspace_id, issue_id)
);

CREATE TABLE IF NOT EXISTS meego_comment_link (
    id                      UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id            UUID        NOT NULL,
    issue_id                UUID        NOT NULL,
    comment_id              UUID        NOT NULL,
    meego_work_item_id      TEXT        NOT NULL,
    meego_comment_id        TEXT        NOT NULL,
    direction               TEXT        NOT NULL DEFAULT 'inbound',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, meego_work_item_id, meego_comment_id),
    UNIQUE (workspace_id, comment_id)
);

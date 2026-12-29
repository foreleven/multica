-- Extend Meego integration with visual field mapping, sync mode selection,
-- project/sprint mapping mode, and per-member Meego user_key mapping so
-- OpenAPI plugin calls execute under the acting user's X-USER-KEY.

ALTER TABLE meego_space_binding
    ADD COLUMN IF NOT EXISTS field_mapping JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS sync_mode TEXT NOT NULL DEFAULT 'manual',
    ADD COLUMN IF NOT EXISTS project_mapping_mode TEXT NOT NULL DEFAULT 'fixed';

CREATE TABLE IF NOT EXISTS meego_member_mapping (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    UUID        NOT NULL,
    user_id         UUID        NOT NULL,
    meego_user_key  TEXT        NOT NULL,
    meego_email     TEXT        NOT NULL DEFAULT '',
    meego_name      TEXT        NOT NULL DEFAULT '',
    source          TEXT        NOT NULL DEFAULT 'auto',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, user_id)
);

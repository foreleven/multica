DROP TABLE IF EXISTS meego_member_mapping;

ALTER TABLE meego_space_binding
    DROP COLUMN IF EXISTS project_mapping_mode,
    DROP COLUMN IF EXISTS sync_mode,
    DROP COLUMN IF EXISTS field_mapping;

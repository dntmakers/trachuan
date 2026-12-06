-- +goose Up
ALTER TABLE run_item ADD COLUMN component_action text;
ALTER TABLE run_item ADD COLUMN component_scope_hash text;
ALTER TABLE run_item ADD COLUMN component_fetch_sha256 text;
ALTER TABLE run_item ADD CONSTRAINT run_item_component_action_check CHECK (
    component_action IS NULL OR (stage = 'extract' AND component_action IN ('present', 'absent', 'inactive'))
);
ALTER TABLE run_item ADD CONSTRAINT run_item_component_binding_check CHECK (
    (component_scope_hash IS NULL AND component_fetch_sha256 IS NULL)
    OR (component_action IS NOT NULL
        AND component_scope_hash IS NOT NULL AND component_scope_hash ~ '^[0-9a-f]{64}$'
        AND (component_fetch_sha256 IS NULL OR component_fetch_sha256 ~ '^[0-9a-f]{64}$'))
);

-- +goose Down
LOCK TABLE run_item IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM run_item WHERE component_action IS NOT NULL OR component_scope_hash IS NOT NULL OR component_fetch_sha256 IS NOT NULL) THEN
        RAISE EXCEPTION 'component planned actions prevent rollback';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE run_item DROP CONSTRAINT run_item_component_binding_check;
ALTER TABLE run_item DROP CONSTRAINT run_item_component_action_check;
ALTER TABLE run_item DROP COLUMN component_fetch_sha256;
ALTER TABLE run_item DROP COLUMN component_scope_hash;
ALTER TABLE run_item DROP COLUMN component_action;

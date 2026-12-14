-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE sso_attempt IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT 1 FROM sso_attempt WHERE outcome IS NOT NULL) THEN
        RAISE EXCEPTION 'historical SSO completions have unknown overrun status';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE sso_attempt ADD COLUMN overrun boolean NOT NULL DEFAULT false;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE sso_budget, sso_attempt IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT 1 FROM sso_attempt) OR EXISTS (SELECT 1 FROM sso_budget) THEN
        RAISE EXCEPTION 'cannot remove populated SSO overrun ledger';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE sso_attempt DROP COLUMN overrun;

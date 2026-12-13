-- +goose Up
CREATE TABLE sso_budget (
    scope text PRIMARY KEY CHECK (scope ~ '^(run:[1-9][0-9]{0,18}|(fixture|trial):[a-z0-9]+(-[a-z0-9]+)*)$' AND length(scope) <= 72 AND (scope LIKE 'run:%' OR length(split_part(scope, ':', 2)) <= 64)),
    max_attempts bigint NOT NULL CHECK (max_attempts > 0),
    max_bytes bigint NOT NULL CHECK (max_bytes > 0),
    attempts bigint NOT NULL DEFAULT 0 CHECK (attempts >= 0 AND attempts <= max_attempts),
    charged_bytes bigint NOT NULL DEFAULT 0 CHECK (charged_bytes >= 0 AND charged_bytes <= max_bytes),
    sends bigint NOT NULL DEFAULT 0 CHECK (sends >= 0 AND sends <= attempts),
    wire_bytes numeric NOT NULL DEFAULT 0 CHECK (wire_bytes >= 0),
    expanded_bytes numeric NOT NULL DEFAULT 0 CHECK (expanded_bytes >= 0),
    overrun boolean NOT NULL DEFAULT false,
    pauses bigint NOT NULL DEFAULT 0 CHECK (pauses >= 0 AND pauses <= attempts)
);

CREATE TABLE sso_attempt (
    id text PRIMARY KEY CHECK (id ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(id) <= 64),
    scope text NOT NULL REFERENCES sso_budget(scope),
    run_id bigint REFERENCES run(id),
    generation integer,
    stage text CHECK (stage IN ('discover', 'expand', 'fetch')),
    item_key text CHECK (item_key ~ '^[0-9a-f]{64}$'),
    session_id text NOT NULL CHECK (session_id ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(session_id) <= 64),
    route text NOT NULL CHECK (route IN ('robots', 'terms', 'faq', 'home', 'catalogue', 'history', 'act', 'sl', 'supplement', 'fragment')),
    purpose text NOT NULL CHECK (purpose IN ('policy', 'discovery', 'expansion', 'body', 'conditional', 'control', 'fallback')),
    retry_ordinal integer NOT NULL CHECK (retry_ordinal BETWEEN 0 AND 1),
    started_at timestamptz NOT NULL,
    max_bytes bigint NOT NULL CHECK (max_bytes > 0),
    sent boolean,
    status integer CHECK (status BETWEEN 100 AND 599),
    outcome text CHECK (outcome IN ('success', 'failure', 'refused', 'interrupted', 'denied')),
    elapsed_ns bigint CHECK (elapsed_ns >= 0),
    wire_bytes bigint CHECK (wire_bytes >= 0),
    expanded_bytes bigint CHECK (expanded_bytes >= 0),
    paused boolean,
    CHECK ((run_id IS NULL AND scope ~ '^(fixture|trial):' AND generation IS NULL AND stage IS NULL AND item_key IS NULL) OR
           (run_id IS NOT NULL AND scope = 'run:' || run_id::text AND generation IS NOT NULL AND generation >= 0 AND stage IS NOT NULL AND item_key IS NOT NULL)),
    CHECK ((sent IS NULL AND status IS NULL AND outcome IS NULL AND elapsed_ns IS NULL AND wire_bytes IS NULL AND expanded_bytes IS NULL AND paused IS NULL) OR
           (sent IS NOT NULL AND outcome IS NOT NULL AND elapsed_ns IS NOT NULL AND wire_bytes IS NOT NULL AND expanded_bytes IS NOT NULL AND paused IS NOT NULL AND
            (wire_bytes <= max_bytes AND expanded_bytes <= max_bytes - wire_bytes OR sent AND outcome IN ('failure','denied','interrupted'))))
);

CREATE INDEX sso_attempt_incomplete_scope_idx ON sso_attempt(scope) WHERE outcome IS NULL;
CREATE INDEX sso_attempt_run_id_idx ON sso_attempt(run_id) WHERE run_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE sso_budget, sso_attempt IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT 1 FROM sso_attempt) OR EXISTS (SELECT 1 FROM sso_budget) THEN
        RAISE EXCEPTION 'cannot remove populated SSO attempt ledger';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE sso_attempt;
DROP TABLE sso_budget;

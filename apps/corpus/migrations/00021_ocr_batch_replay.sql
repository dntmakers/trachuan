-- +goose Up
CREATE TABLE ocr_check_batch_replay (
    submission_id text PRIMARY KEY CHECK (submission_id ~ '^[0-9a-f]{32}$'),
    attempt_ids bigint[] NOT NULL CHECK (cardinality(attempt_ids) > 0 AND array_position(attempt_ids, NULL) IS NULL),
    account_fingerprint text NOT NULL CHECK (account_fingerprint ~ '^[0-9a-f]{32}$'),
    provider_job_id text CHECK (provider_job_id <> ''),
    provider_created_at timestamptz,
    create_capture_id text,
    candidate_job_id text CHECK (candidate_job_id <> ''),
    processing_status text CHECK (processing_status IN ('in_progress', 'canceling', 'ended')),
    last_processed_get_sequence bigint NOT NULL DEFAULT 0,
    last_applied_get_sequence bigint NOT NULL DEFAULT 0,
    binding_pending boolean NOT NULL DEFAULT true,
    CHECK (last_applied_get_sequence >= 0 AND last_processed_get_sequence >= last_applied_get_sequence),
    CHECK (binding_pending = (provider_job_id IS NULL)),
    CHECK ((provider_job_id IS NULL) = (provider_created_at IS NULL) AND (provider_job_id IS NULL) = (processing_status IS NULL)),
    CHECK (candidate_job_id IS NULL OR binding_pending)
);
CREATE UNIQUE INDEX ON ocr_check_batch_replay (provider_job_id) WHERE provider_job_id IS NOT NULL;
CREATE UNIQUE INDEX ON ocr_check_batch_replay (candidate_job_id) WHERE candidate_job_id IS NOT NULL;

CREATE TABLE ocr_check_batch_call (
    capture_id text PRIMARY KEY CHECK (capture_id ~ '^[0-9a-f]{32}$'),
    submission_id text NOT NULL REFERENCES ocr_check_batch_replay (submission_id),
    operation text NOT NULL CHECK (operation IN ('create', 'get')),
    get_sequence bigint CHECK (get_sequence > 0),
    disposition text NOT NULL DEFAULT 'pending' CHECK (disposition IN ('pending', 'applied', 'unusable', 'interrupted')),
    capture_sha256 text CHECK (capture_sha256 ~ '^[0-9a-f]{64}$'),
    applied_at timestamptz,
    reason text NOT NULL DEFAULT '' CHECK (reason ~ '^[a-z0-9_]{0,64}$'),
    CHECK ((operation = 'create') = (get_sequence IS NULL)),
    CHECK ((disposition = 'applied') = (applied_at IS NOT NULL)),
    CHECK ((disposition IN ('applied', 'unusable')) = (capture_sha256 IS NOT NULL)),
    CHECK ((disposition IN ('unusable', 'interrupted')) = (reason <> '')),
    UNIQUE (submission_id, get_sequence)
);
CREATE UNIQUE INDEX ocr_check_batch_call_one_create ON ocr_check_batch_call (submission_id) WHERE operation = 'create';
CREATE UNIQUE INDEX ocr_check_batch_call_one_pending ON ocr_check_batch_call (submission_id) WHERE disposition = 'pending';
CREATE INDEX ocr_check_attempt_submission_id ON ocr_check_attempt (submission_id, id);

-- +goose StatementBegin
CREATE FUNCTION ocr_check_batch_journal_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'OCR batch replay evidence is immutable';
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ocr_check_attempt_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target ocr_check_attempt%ROWTYPE;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.ocr_text_id, NEW.checker_id, NEW.mode, NEW.submission_id) IS DISTINCT FROM (OLD.ocr_text_id, OLD.checker_id, OLD.mode, OLD.submission_id) THEN
            RAISE EXCEPTION 'OCR attempt identity is immutable';
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        target := OLD;
    ELSE
        target := NEW;
    END IF;
    IF target.mode = 'batch' THEN
        PERFORM pg_advisory_xact_lock(21, hashtext(target.submission_id));
        IF EXISTS (SELECT 1 FROM ocr_check_batch_replay WHERE submission_id = target.submission_id) THEN
            RAISE EXCEPTION 'OCR batch replay membership is frozen';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ocr_check_batch_replay_membership() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(21, hashtext(NEW.submission_id));
    IF NOT NEW.binding_pending OR NEW.candidate_job_id IS NOT NULL OR NEW.create_capture_id IS NOT NULL
        OR NEW.last_processed_get_sequence <> 0 OR NEW.last_applied_get_sequence <> 0
        OR (SELECT array_agg(id ORDER BY id) FROM ocr_check_attempt WHERE submission_id = NEW.submission_id) IS DISTINCT FROM NEW.attempt_ids
        OR EXISTS (SELECT 1 FROM ocr_check_attempt WHERE submission_id = NEW.submission_id AND mode <> 'batch')
        OR (SELECT count(DISTINCT checker_id) FROM ocr_check_attempt WHERE submission_id = NEW.submission_id) <> 1
        OR (SELECT count(DISTINCT ocr_text_id) FROM ocr_check_attempt WHERE submission_id = NEW.submission_id) <> cardinality(NEW.attempt_ids)
        OR (SELECT count(DISTINCT batch_id) FROM ocr_check_attempt WHERE submission_id = NEW.submission_id) > 1 THEN
        RAISE EXCEPTION 'OCR batch replay membership differs from its submission';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ocr_check_batch_replay_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE'
        OR (NEW.submission_id, NEW.attempt_ids, NEW.account_fingerprint) IS DISTINCT FROM (OLD.submission_id, OLD.attempt_ids, OLD.account_fingerprint)
        OR (OLD.provider_job_id IS NOT NULL AND (NEW.provider_job_id, NEW.provider_created_at) IS DISTINCT FROM (OLD.provider_job_id, OLD.provider_created_at))
        OR (OLD.candidate_job_id IS NOT NULL AND NEW.provider_job_id IS NOT NULL AND NEW.provider_job_id <> OLD.candidate_job_id)
        OR (OLD.candidate_job_id IS NOT NULL AND NEW.candidate_job_id IS DISTINCT FROM OLD.candidate_job_id AND (NEW.candidate_job_id IS NOT NULL OR NEW.binding_pending))
        OR (OLD.create_capture_id IS NOT NULL AND NEW.create_capture_id IS DISTINCT FROM OLD.create_capture_id)
        OR NEW.last_processed_get_sequence NOT IN (OLD.last_processed_get_sequence, OLD.last_processed_get_sequence + 1)
        OR (NEW.last_applied_get_sequence <> OLD.last_applied_get_sequence AND NEW.last_applied_get_sequence <> NEW.last_processed_get_sequence)
        OR NEW.last_applied_get_sequence < OLD.last_applied_get_sequence
        OR (OLD.processing_status = 'canceling' AND NEW.processing_status NOT IN ('canceling', 'ended'))
        OR (OLD.processing_status = 'ended' AND NEW.processing_status <> 'ended') THEN
        RAISE EXCEPTION 'OCR batch replay transition is not allowed';
    END IF;
    IF OLD.create_capture_id IS NULL AND NEW.create_capture_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM ocr_check_batch_call WHERE capture_id = NEW.create_capture_id AND submission_id = NEW.submission_id AND operation = 'create'
    ) THEN
        RAISE EXCEPTION 'OCR batch replay Create capture is not allocated';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ocr_check_batch_call_allocation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    replay ocr_check_batch_replay%ROWTYPE;
BEGIN
    SELECT * INTO replay FROM ocr_check_batch_replay WHERE submission_id = NEW.submission_id FOR UPDATE;
    IF NOT FOUND OR NEW.disposition <> 'pending' OR (NEW.operation = 'get' AND (
        (replay.provider_job_id IS NULL AND replay.candidate_job_id IS NULL)
        OR replay.last_processed_get_sequence <> NEW.get_sequence - 1
        OR EXISTS (SELECT 1 FROM ocr_check_batch_call WHERE submission_id = NEW.submission_id AND get_sequence >= NEW.get_sequence)
    )) THEN
        RAISE EXCEPTION 'OCR batch call allocation is not allowed';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ocr_check_batch_call_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.disposition <> 'pending'
        OR (NEW.capture_id, NEW.submission_id, NEW.operation, NEW.get_sequence) IS DISTINCT FROM (OLD.capture_id, OLD.submission_id, OLD.operation, OLD.get_sequence) THEN
        RAISE EXCEPTION 'OCR batch call transition is not allowed';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER ocr_check_attempt_journal_frozen BEFORE INSERT OR UPDATE OR DELETE ON ocr_check_attempt
    FOR EACH ROW EXECUTE FUNCTION ocr_check_attempt_frozen();
CREATE TRIGGER ocr_check_batch_replay_journal_membership BEFORE INSERT ON ocr_check_batch_replay
    FOR EACH ROW EXECUTE FUNCTION ocr_check_batch_replay_membership();
CREATE TRIGGER ocr_check_batch_replay_journal_transition BEFORE UPDATE OR DELETE ON ocr_check_batch_replay
    FOR EACH ROW EXECUTE FUNCTION ocr_check_batch_replay_transition();
CREATE TRIGGER ocr_check_batch_replay_journal_truncate BEFORE TRUNCATE ON ocr_check_batch_replay
    FOR EACH STATEMENT EXECUTE FUNCTION ocr_check_batch_journal_immutable();
CREATE TRIGGER ocr_check_batch_call_journal_allocation BEFORE INSERT ON ocr_check_batch_call
    FOR EACH ROW EXECUTE FUNCTION ocr_check_batch_call_allocation();
CREATE TRIGGER ocr_check_batch_call_journal_transition BEFORE UPDATE OR DELETE ON ocr_check_batch_call
    FOR EACH ROW EXECUTE FUNCTION ocr_check_batch_call_transition();
CREATE TRIGGER ocr_check_batch_call_journal_truncate BEFORE TRUNCATE ON ocr_check_batch_call
    FOR EACH STATEMENT EXECUTE FUNCTION ocr_check_batch_journal_immutable();

-- +goose Down
LOCK TABLE ocr_check_batch_replay, ocr_check_batch_call, ocr_check_attempt IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM ocr_check_batch_replay) OR EXISTS (SELECT 1 FROM ocr_check_batch_call) THEN
        RAISE EXCEPTION 'OCR batch replay records prevent rollback';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER ocr_check_attempt_journal_frozen ON ocr_check_attempt;
DROP INDEX ocr_check_attempt_submission_id;
DROP TABLE ocr_check_batch_call;
DROP TABLE ocr_check_batch_replay;
DROP FUNCTION ocr_check_batch_call_transition();
DROP FUNCTION ocr_check_batch_call_allocation();
DROP FUNCTION ocr_check_batch_replay_transition();
DROP FUNCTION ocr_check_batch_replay_membership();
DROP FUNCTION ocr_check_attempt_frozen();
DROP FUNCTION ocr_check_batch_journal_immutable();

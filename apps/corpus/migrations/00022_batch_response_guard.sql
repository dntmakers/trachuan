-- +goose Up
CREATE TABLE public.batch_response_contract (
    singleton boolean NOT NULL PRIMARY KEY DEFAULT true CHECK (singleton),
    format_version integer NOT NULL CHECK (format_version = 2),
    reader_baseline_sequence bigint NOT NULL CHECK (reader_baseline_sequence > 0),
    enabling_release_sequence bigint NOT NULL CHECK (enabling_release_sequence > reader_baseline_sequence),
    enabling_commit text NOT NULL CHECK (enabling_commit ~ '^[0-9a-f]{40}$'),
    enabling_authorization_sha256 text NOT NULL CHECK (enabling_authorization_sha256 ~ '^[0-9a-f]{64}$'),
    recorded_at timestamptz NOT NULL
);

-- +goose StatementBegin
CREATE FUNCTION public.batch_response_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
    gated boolean;
    setting text;
BEGIN
    LOCK TABLE public.batch_response_contract IN SHARE MODE;
    SELECT EXISTS (SELECT 1 FROM public.batch_response_contract WHERE format_version = 2) INTO gated;
    setting := coalesce(current_setting('trachuan.batch_response_contract', true), '');
    IF setting NOT IN ('', '2') THEN
        RAISE EXCEPTION 'batch response setting_unknown';
    ELSIF NOT gated AND setting = '2' THEN
        RAISE EXCEPTION 'batch response gate_missing';
    ELSIF gated AND setting = '' THEN
        RAISE EXCEPTION 'batch response writer_stale';
    END IF;
    IF TG_LEVEL = 'STATEMENT' THEN
        RETURN NULL;
    ELSIF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.batch_response_contract_write() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
    setting text;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'batch response gate_immutable';
    END IF;
    setting := coalesce(current_setting('trachuan.batch_response_contract', true), '');
    IF setting = '' THEN
        RAISE EXCEPTION 'batch response writer_stale';
    ELSIF setting <> '2' THEN
        RAISE EXCEPTION 'batch response setting_unknown';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER batch_response_contract_insert BEFORE INSERT ON public.batch_response_contract
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_contract_write();
CREATE TRIGGER batch_response_contract_immutable BEFORE UPDATE OR DELETE ON public.batch_response_contract
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_contract_write();
CREATE TRIGGER batch_response_contract_truncate BEFORE TRUNCATE ON public.batch_response_contract
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_contract_write();

CREATE TRIGGER ocr_check_attempt_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON public.ocr_check_attempt
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER ocr_check_attempt_batch_response_truncate BEFORE TRUNCATE ON public.ocr_check_attempt
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER ocr_check_batch_replay_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON public.ocr_check_batch_replay
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER ocr_check_batch_replay_batch_response_truncate BEFORE TRUNCATE ON public.ocr_check_batch_replay
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER ocr_check_batch_call_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON public.ocr_check_batch_call
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER ocr_check_batch_call_batch_response_truncate BEFORE TRUNCATE ON public.ocr_check_batch_call
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER submission_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON public.submission
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER submission_batch_response_truncate BEFORE TRUNCATE ON public.submission
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER classification_attempt_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON public.classification_attempt
    FOR EACH ROW EXECUTE FUNCTION public.batch_response_guard();
CREATE TRIGGER classification_attempt_batch_response_truncate BEFORE TRUNCATE ON public.classification_attempt
    FOR EACH STATEMENT EXECUTE FUNCTION public.batch_response_guard();

-- +goose Down
LOCK TABLE public.batch_response_contract IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM public.batch_response_contract) THEN
        RAISE EXCEPTION 'batch response gate prevents rollback';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER classification_attempt_batch_response_truncate ON public.classification_attempt;
DROP TRIGGER classification_attempt_batch_response_guard ON public.classification_attempt;
DROP TRIGGER submission_batch_response_truncate ON public.submission;
DROP TRIGGER submission_batch_response_guard ON public.submission;
DROP TRIGGER ocr_check_batch_call_batch_response_truncate ON public.ocr_check_batch_call;
DROP TRIGGER ocr_check_batch_call_batch_response_guard ON public.ocr_check_batch_call;
DROP TRIGGER ocr_check_batch_replay_batch_response_truncate ON public.ocr_check_batch_replay;
DROP TRIGGER ocr_check_batch_replay_batch_response_guard ON public.ocr_check_batch_replay;
DROP TRIGGER ocr_check_attempt_batch_response_truncate ON public.ocr_check_attempt;
DROP TRIGGER ocr_check_attempt_batch_response_guard ON public.ocr_check_attempt;
DROP TABLE public.batch_response_contract;
DROP FUNCTION public.batch_response_contract_write();
DROP FUNCTION public.batch_response_guard();

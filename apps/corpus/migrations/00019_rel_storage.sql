-- +goose Up
ALTER TABLE run ADD COLUMN rel_storage_contract text NOT NULL DEFAULT 'legacy/1';

-- +goose StatementBegin
CREATE FUNCTION run_wide_rel_valid(country text, rel text) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE
        WHEN country !~ '^[a-z]{2}$'
          OR rel !~ '^[0-9]{8}_[1-9][0-9]*$'
          OR octet_length('corpus_' || country || '_' || rel) > 63
        THEN false
        WHEN substring(rel, 1, 4)::integer = 0
          OR substring(rel, 5, 2)::integer NOT BETWEEN 1 AND 12
          OR substring(rel, 7, 2)::integer < 1
        THEN false
        ELSE substring(rel, 7, 2)::integer <= EXTRACT(day FROM
            make_date(substring(rel, 1, 4)::integer, substring(rel, 5, 2)::integer, 1)
            + interval '1 month - 1 day')
    END;
$$;
-- +goose StatementEnd

ALTER TABLE run DROP CONSTRAINT run_rel_check;
ALTER TABLE run ADD CONSTRAINT run_rel_storage_check CHECK (
    (rel_storage_contract = 'legacy/1' AND rel ~ '^[0-9]{8}(_[0-9]{1,2})?$')
    OR (rel_storage_contract = 'law-rel-storage/1' AND run_wide_rel_valid(country, rel))
);

-- +goose StatementBegin
CREATE FUNCTION run_rel_storage_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.rel_storage_contract IS DISTINCT FROM OLD.rel_storage_contract THEN
        RAISE EXCEPTION 'run rel storage contract is immutable';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER run_rel_storage_immutable BEFORE UPDATE ON run
    FOR EACH ROW EXECUTE FUNCTION run_rel_storage_immutable();

-- +goose Down
LOCK TABLE run IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM run WHERE rel_storage_contract <> 'legacy/1') THEN
        RAISE EXCEPTION 'cannot downgrade while wide-mode runs exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER run_rel_storage_immutable ON run;
DROP FUNCTION run_rel_storage_immutable();
ALTER TABLE run DROP CONSTRAINT run_rel_storage_check;
ALTER TABLE run ADD CONSTRAINT run_rel_check CHECK (rel ~ '^[0-9]{8}(_[0-9]{1,2})?$');
ALTER TABLE run DROP COLUMN rel_storage_contract;
DROP FUNCTION run_wide_rel_valid(text, text);

CREATE TABLE release (singleton boolean PRIMARY KEY, schema_version integer NOT NULL);
INSERT INTO release VALUES (true, 10);
CREATE TABLE release_change_set (singleton boolean PRIMARY KEY, version integer NOT NULL, country text NOT NULL, release text NOT NULL, predecessor text, predecessor_identity_hash text, baseline boolean NOT NULL, document_added integer NOT NULL, document_removed integer NOT NULL, document_validity integer NOT NULL, provision_text integer NOT NULL, document_key integer NOT NULL, digest text NOT NULL, provision_validity bigint NOT NULL DEFAULT 1);
INSERT INTO release_change_set (singleton, version, country, release, predecessor, predecessor_identity_hash, baseline, document_added, document_removed, document_validity, provision_text, document_key, digest) VALUES (true, 2, 'vn', 'r', NULL, NULL, false, 1, 0, 0, 0, 0, '5cd56a066d47b1dabf20229f2343fdd242e6a1102374f3303238bdb5d27fae2a');
CREATE TABLE release_change (ordinal bigint PRIMARY KEY, kind text NOT NULL, key text, key2 text, payload text NOT NULL);
INSERT INTO release_change VALUES (1, 'document_added', NULL, NULL, '{}');

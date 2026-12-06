CREATE TABLE release (singleton boolean PRIMARY KEY, schema_version integer NOT NULL);
INSERT INTO release VALUES (true, 10);
CREATE TABLE release_change_set (singleton boolean PRIMARY KEY, version integer NOT NULL, country text NOT NULL, release text NOT NULL, predecessor text, predecessor_identity_hash text, baseline boolean NOT NULL, document_added integer NOT NULL, document_removed integer NOT NULL, document_validity integer NOT NULL, provision_text integer NOT NULL, document_key integer NOT NULL, provision_validity integer NOT NULL, digest text NOT NULL);
INSERT INTO release_change_set VALUES (true, 3, 'vn', 'r', NULL, NULL, false, 0, 0, 0, 0, 0, 1, 'cccdccb6aae8e284eab815fc4be12c139cccee8c1a70912cec6e2c84721471cf');
CREATE TABLE release_change (ordinal bigint PRIMARY KEY, kind text NOT NULL, key text, key2 text, payload text NOT NULL);
INSERT INTO release_change VALUES (1, 'provision_validity', NULL, NULL, '{}');

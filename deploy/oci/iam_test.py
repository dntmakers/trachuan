import json
import pathlib
import re
import unittest


EXPECTED_STATEMENTS = {
    'host_metrics': [
        "Allow dynamic-group trachuan-host to use metrics in compartment trachuan where target.metrics.namespace = 'trachuan_host'",
    ],
    'tfstate': [
        "Allow group trachuan-tfstate to read buckets in compartment trachuan where target.bucket.name = 'trachuan-tfstate'",
        "Allow group trachuan-tfstate to manage objects in compartment trachuan where target.bucket.name = 'trachuan-tfstate'",
    ],
    'smtp': [
        'Allow group trachuan-smtp to use email-family in compartment trachuan',
    ],
    'backup': [
        "Allow group trachuan-backup to read buckets in compartment trachuan where target.bucket.name = 'trachuan-backups'",
        "Allow group trachuan-backup to manage objects in compartment trachuan where target.bucket.name = 'trachuan-backups'",
    ],
    'releases': [
        "Allow group trachuan-release-upload to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        "Allow group trachuan-release-upload to manage objects in compartment trachuan where all {target.bucket.name = 'trachuan-releases', any {request.permission = 'OBJECT_CREATE', request.permission = 'OBJECT_OVERWRITE', request.permission = 'OBJECT_INSPECT', request.permission = 'OBJECT_READ'}}",
        "Allow group trachuan-release-verify to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        "Allow group trachuan-release-verify to read objects in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        "Allow group trachuan-sc365-release-read to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        "Allow group trachuan-sc365-release-read to read objects in compartment trachuan where target.bucket.name = 'trachuan-releases'",
    ],
    'release_lifecycle': [
        "Allow service objectstorage-${var.region} to manage object-family in compartment trachuan where all {any {target.bucket.name = 'trachuan-releases', target.bucket.name = 'trachuan-frameworks-releases'}, any {request.permission = 'BUCKET_INSPECT', request.permission = 'BUCKET_READ', request.permission = 'OBJECT_INSPECT', request.permission = 'OBJECT_DELETE'}}",
    ],
    'host_deploy': [
        "Allow dynamic-group trachuan-host to read secret-bundles in compartment trachuan where any { target.secret.name = 'google_client_secret', target.secret.name = 'smtp_username', target.secret.name = 'smtp_password', target.secret.name = 'account_keys', target.secret.name = 'cloudflared_tunnel_token', target.secret.name = 'server_admin_owner_email', target.secret.name = 'auth_admin_portal_db_password', target.secret.name = 'auth_runtime_db_password', target.secret.name = 'server_frameworks_key', target.secret.name = 'postgres_password', target.secret.name = 'auth_db_password', target.secret.name = 'corpus_reader_password', target.secret.name = 'activator_db_password', target.secret.name = 'backup_s3_key', target.secret.name = 'backup_s3_key_secret', target.secret.name = 'telegram_bot_token', target.secret.name = 'telegram_chat_id'}",
        "Allow dynamic-group trachuan-host to read objects in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        "Allow dynamic-group trachuan-host to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        'Allow dynamic-group trachuan-host to use log-content in compartment trachuan',
    ],
    'frameworks_releases': [
        "Allow group trachuan-release-upload to read buckets in compartment trachuan where target.bucket.name = 'trachuan-frameworks-releases'",
        "Allow group trachuan-release-upload to manage objects in compartment trachuan where all {target.bucket.name = 'trachuan-frameworks-releases', any {request.permission = 'OBJECT_CREATE', request.permission = 'OBJECT_OVERWRITE', request.permission = 'OBJECT_INSPECT', request.permission = 'OBJECT_READ'}}",
        "Allow group trachuan-frameworks-verify to read buckets in compartment trachuan where target.bucket.name = 'trachuan-frameworks-releases'",
        "Allow group trachuan-frameworks-verify to read objects in compartment trachuan where target.bucket.name = 'trachuan-frameworks-releases'",
        "Allow dynamic-group trachuan-host to read buckets in compartment trachuan where target.bucket.name = 'trachuan-frameworks-releases'",
        "Allow dynamic-group trachuan-host to read objects in compartment trachuan where target.bucket.name = 'trachuan-frameworks-releases'",
    ],
}


def assert_sc365_permissions(test, sources):
    statements = []
    for filename, source in sources.items():
        for token in re.finditer(r"\bstatements\b", source):
            line_start = source.rfind("\n", 0, token.start()) + 1
            test.assertEqual(source[line_start:token.start()].strip(), "", filename)
            assignment = re.match(r"[ \t]*=[ \t]*", source[token.end():])
            test.assertIsNotNone(assignment, filename)
            remaining = source[token.end() + assignment.end():].lstrip()
            try:
                value, end = json.JSONDecoder().raw_decode(remaining)
            except json.JSONDecodeError as exc:
                test.fail(f"{filename}: cannot parse statements: {exc}")
            test.assertIsInstance(value, list, filename)
            test.assertTrue(all(isinstance(item, str) for item in value), filename)
            test.assertEqual(remaining[end:].split("\n", 1)[0].strip(), "", filename)
            statements.extend(value)
    expected = [s for policy in EXPECTED_STATEMENTS.values() for s in policy]
    test.assertCountEqual(statements, expected)
    test.assertCountEqual(
        [s for s in statements if "trachuan-sc365-release-read" in s],
        [
            "Allow group trachuan-sc365-release-read to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
            "Allow group trachuan-sc365-release-read to read objects in compartment trachuan where target.bucket.name = 'trachuan-releases'",
        ],
    )


class Sc365ReleaseReadPolicyTest(unittest.TestCase):
    def setUp(self):
        self.sources = {p.name: p.read_text() for p in pathlib.Path(__file__).parent.glob("*.tf")}

    def test_group_has_only_release_bucket_read_permissions(self):
        assert_sc365_permissions(self, self.sources)

    def test_rejects_unexpected_statements(self):
        cases = {
            "interpolated group": 'statements = ["Allow group ${oci_identity_group.sc365_release_read.name} to manage objects in tenancy"]',
            "template directive": 'statements = ["Allow group trachuan-sc365-release-%{if true}read%{endif} to manage objects in tenancy"]',
            "comment before equals": 'statements /* comment */ = ["Allow group trachuan-sc365-release-read to manage objects in tenancy"]',
            "second file": 'statements = ["Allow group another-group to manage objects in tenancy"]',
            "multiline array": 'statements = [\n  "Allow group another-group to manage objects in tenancy"\n]',
            "variable": "statements = var.policies",
            "function": "statements = concat([], [])",
            "heredoc": "statements = <<EOF\nEOF",
        }
        for name, extra in cases.items():
            with self.subTest(name=name), self.assertRaises(AssertionError):
                assert_sc365_permissions(self, {**self.sources, "other.tf": extra})

    def test_accepts_multiline_snapshot(self):
        source = self.sources["iam.tf"]
        source = source.replace('statements     = ["Allow dynamic-group trachuan-host to use metrics', 'statements     = [\n"Allow dynamic-group trachuan-host to use metrics', 1)
        assert_sc365_permissions(self, {**self.sources, "iam.tf": source})


if __name__ == "__main__":
    unittest.main()

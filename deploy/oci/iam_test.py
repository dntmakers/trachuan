import json
import pathlib
import re
import unittest


class HostDeployPolicyTest(unittest.TestCase):
    def test_host_secret_reads_are_scoped_to_named_secrets(self):
        source = (pathlib.Path(__file__).parent / "iam.tf").read_text()
        policy = re.search(
            r'^resource "oci_identity_policy" "host_deploy"\s*\{(.*?)^\}',
            source,
            re.MULTILINE | re.DOTALL,
        )
        self.assertIsNotNone(policy)
        statements_match = re.search(
            r"(?m)^\s*statements\s*=\s*(\[.*\])\s*$", policy.group(1)
        )
        self.assertIsNotNone(statements_match)
        statements = json.loads(statements_match.group(1))
        expected_statements = {
            "Allow dynamic-group trachuan-host to read secret-bundles in compartment trachuan where any { target.secret.name = 'google_client_secret', target.secret.name = 'smtp_username', target.secret.name = 'smtp_password', target.secret.name = 'account_keys', target.secret.name = 'cloudflared_tunnel_token', target.secret.name = 'server_admin_owner_email', target.secret.name = 'server_frameworks_key', target.secret.name = 'postgres_password', target.secret.name = 'auth_db_password', target.secret.name = 'corpus_reader_password', target.secret.name = 'activator_db_password', target.secret.name = 'backup_s3_key', target.secret.name = 'backup_s3_key_secret', target.secret.name = 'telegram_bot_token', target.secret.name = 'telegram_chat_id'}",
            "Allow dynamic-group trachuan-host to read objects in compartment trachuan where target.bucket.name = 'trachuan-releases'",
            "Allow dynamic-group trachuan-host to read buckets in compartment trachuan where target.bucket.name = 'trachuan-releases'",
            "Allow dynamic-group trachuan-host to use log-content in compartment trachuan",
        }
        self.assertEqual(len(statements), 4)
        self.assertEqual(set(statements), expected_statements)


if __name__ == "__main__":
    unittest.main()

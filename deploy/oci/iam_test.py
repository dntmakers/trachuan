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
        secret_read = next(
            (statement for statement in statements if "read secret-bundles" in statement),
            None,
        )
        self.assertIsNotNone(secret_read)
        self.assertIn("where any {", secret_read)
        names = set(re.findall(r"target\.secret\.name = '([^']+)'", secret_read))
        self.assertTrue(
            {"cloudflared_tunnel_token", "server_admin_owner_email"}.issubset(names)
        )


if __name__ == "__main__":
    unittest.main()

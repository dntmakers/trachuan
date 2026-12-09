import json
from pathlib import Path
import tempfile
import unittest

from updater.deploy_secrets_state import SecretsState


class AdminSecretsStateTest(unittest.TestCase):
    def test_partitions_accept_only_their_own_records(self):
        with tempfile.TemporaryDirectory() as directory:
            for filename, allowed, rejected in (
                ('secrets-state.json', 'smtp_password', 'server_admin_owner_email'),
                ('portal-secrets-state.json', 'auth_admin_portal_db_password', 'smtp_password'),
                ('connector-secrets-state.json', 'cloudflared_tunnel_token', 'smtp_password'),
            ):
                path = Path(directory) / filename
                record = dict(versions={allowed: 1}, pending={}, held=False, last_success_at=None)
                path.write_text(json.dumps(record))
                self.assertEqual(SecretsState(path).data['versions'], {allowed: 1})
                record['pending'] = {rejected: 1}
                path.write_text(json.dumps(record))
                with self.subTest(filename=filename), self.assertRaises(ValueError):
                    SecretsState(path)

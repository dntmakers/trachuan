import json
import unittest

from updater.reopen_forward_test import ForwardFixture
from updater.portal_marker_test import PortalFixture


class VaultBlipExitTest(ForwardFixture, unittest.TestCase):
    def test_a_vault_failure_exits_1_while_result_json_stays_current_and_secrets_json_says_failed(self):
        self.vault_error = 'smtp_username'
        self.app.phases = ('secrets', 'images')
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()['status'], 'current')
        stored = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual((stored['status'], stored['kind']), ('failed', 'vault'))
        self.vault_error = None
        self.assertEqual(self.app.run(), 0)


class VaultOutranksWithheldTest(PortalFixture, unittest.TestCase):
    def stored_kind(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())['kind']

    def test_a_stored_vault_failure_keeps_its_result_while_a_not_due_run_recomputes_the_withheld_state(self):
        self.settle(consumed=True)
        self.vault_error = 'google_client_secret'
        self.reconcile.run(force=True)
        self.assertEqual(self.stored_kind(), 'vault')
        self.assertFalse(self.reconcile.due(False))
        helper = self.paths.libexec / 'ingress-hold.py'
        helper.write_bytes(helper.read_bytes() + b'\n')
        self.vault_error = None
        self.values['auth_admin_portal_db_password'] = b'synthetic-rotated-portal'
        self.versions['auth_admin_portal_db_password'] = 2
        self.reconcile.run()
        self.assertEqual(self.stored_kind(), 'vault')
        self.assertIsNotNone(self.reconcile.withheld)

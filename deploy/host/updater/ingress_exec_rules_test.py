import errno
import os
from unittest import mock

from . import deploy_ingress_exec_rules as rules
from .deploy_ingress_failures import describe
from .deploy_ingress_holds import Holds
from .ingress_exec_fixture import CLEARING, HELD, ExecFixture


class LedgerEraRulesTest(ExecFixture):
    def setUp(self):
        super().setUp()
        self.holds = Holds(self.root_fd, 0, self.group)
        self.addCleanup(self.holds.close)
        self.permit.write_bytes(b'{}\n')

    def ledger(self):
        self.ledger_path.write_bytes(b'{}\n')
        self.ledger_path.chmod(0o600)

    def set(self, name='deploy'):
        with self.acquire() as lock:
            rules.set_hold(self.holds, name, lock, root_fd=self.root_fd, owner=0, group=self.group)

    def test_hold_set_revokes_the_permit_when_a_ledger_exists(self):
        self.ledger()
        order = []
        real = rules.revoke_permit

        def revoke(*args):
            order.append(('revoke', self.marker.exists()))
            return real(*args)
        with mock.patch.object(rules, 'revoke_permit', revoke):
            self.set()
        self.assertEqual(order, [('revoke', False)])
        self.assertFalse(self.permit.exists())
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))

    def test_hold_set_without_a_ledger_keeps_legacy_behaviour(self):
        self.set('operator')
        self.assertTrue(self.permit.exists())
        self.assertEqual((self.state / 'holds/operator-hold').read_bytes(), HELD)

    def test_hold_set_still_holds_when_revocation_fails(self):
        self.ledger()
        os.chmod(self.root / 'run/trachuan-ingress', 0o777)
        with self.assertRaises(ValueError):
            self.set()
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))

    def test_a_failed_set_after_a_failed_revocation_keeps_both_failures_visible(self):
        self.ledger()
        os.chmod(self.root / 'run/trachuan-ingress', 0o777)
        with mock.patch.object(self.holds, 'set', side_effect=OSError(errno.EIO, 'marker link failed')), \
                self.assertRaises(OSError) as caught:
            self.set()
        self.assertEqual((caught.exception.args, str(caught.exception)), ((errno.EIO, 'marker link failed'), '[Errno 5] marker link failed'))
        self.assertRegex(describe(caught.exception), r'^\[Errno 5\] marker link failed; permit revocation failed: Unreadable\(')

    def test_unreadable_ledger_directory_counts_as_a_ledger(self):
        self.assertFalse(rules.ledger_exists(self.root_fd, 0))
        self.ledger()
        self.assertTrue(rules.ledger_exists(self.root_fd, 0))
        os.chmod(self.root / 'var/lib/trachuan-deploy', 0o777)
        self.assertTrue(rules.ledger_exists(self.root_fd, 0))

    def test_legacy_clearing_marker_is_closed_while_a_ledger_exists(self):
        self.marker.write_bytes(CLEARING)
        self.marker.chmod(0o644)
        self.assertTrue(rules.finishes_clear('deploy', self.root_fd, 0))
        self.assertTrue(rules.finishes_clear('operator', self.root_fd, 0))
        self.ledger()
        self.assertFalse(rules.finishes_clear('deploy', self.root_fd, 0))
        self.assertTrue(rules.finishes_clear('operator', self.root_fd, 0))
        self.assertTrue(rules.finishes_clear('restore', self.root_fd, 0))
        state = os.open(self.state, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, state)
        markers = os.open(self.state / 'holds', os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, markers)
        order = []
        real = rules.replace

        def replace(directory, name, data, temp=None, mode=0o644):
            order.append(os.path.samestat(os.fstat(directory), os.stat(self.state / 'holds')))
            return real(directory, name, data, temp, mode)
        with mock.patch.object(rules, 'replace', replace):
            rules.close_clearing(state, markers)
        self.assertEqual(order, [True, False])
        self.assertEqual((self.marker.read_bytes(), self.canonical.read_bytes()), (HELD, HELD))
        self.assertEqual((os.stat(self.marker).st_mode & 0o777, os.stat(self.canonical).st_mode & 0o777), (0o644, 0o644))

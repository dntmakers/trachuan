import os

from .deploy_ingress_exec_files import Effects
from .deploy_ingress_exec_services import Foreign, ProbeHeld, Stale, Superseded, aliases
from .ingress_exec_fixture import ALIAS_TABLE, ExecFixture, ref
from .ingress_exec_vectors import NEW, OLD, PENDING, STATE_NEW, STATE_OLD
GATE = dict(manifest='1' * 64, bundle='2' * 64, contracts=dict(sha256='3' * 64, bytes=10), floor='101')


class EffectsTest(ExecFixture):
    def setUp(self):
        super().setUp()
        for data in (OLD, NEW, PENDING, STATE_OLD, STATE_NEW):
            self.put(data)
        self.owned_calls, self.spent = [], []
        self.effects = Effects(self.root_fd, aliases(ALIAS_TABLE), self.stores.objects, self.services, 0, self.owned, self.spend)
        self.state_path = self.root / 'var/lib/trachuan-deploy/state.json'
        self.secret_path = self.root / 'var/lib/trachuan-deploy/secrets-state.json'

    def owned(self):
        self.owned_calls.append(self.state_path.read_bytes() if self.state_path.exists() else None)

    def spend(self):
        self.spent.append(self.secret_path.read_bytes() if self.secret_path.exists() else None)

    def seed(self, path, data, mode=0o600):
        path.write_bytes(data)
        os.chmod(path, mode)
        return os.stat(path).st_ino

    def file(self, before, after, target='state'):
        return dict(kind='file', target=target, before=None if before is None else ref(before), after=ref(after))

    def secret(self, before=OLD):
        return dict(kind='secrets', partition='public', before=None if before is None else ref(before), pending=ref(PENDING),
                    after=ref(NEW))

    def test_file_from_absence_and_from_before(self):
        self.assertEqual(self.effects.file(self.file(None, STATE_OLD)), 'applied')
        self.assertEqual((self.state_path.read_bytes(), os.stat(self.state_path).st_mode & 0o777), (STATE_OLD, 0o600))
        self.assertEqual(self.owned_calls, [None])
        self.assertEqual(self.effects.file(self.file(STATE_OLD, STATE_NEW)), 'applied')
        self.assertEqual(self.state_path.read_bytes(), STATE_NEW)
        inode = os.stat(self.state_path).st_ino
        self.assertEqual(self.effects.file(self.file(STATE_OLD, STATE_NEW)), 'present')
        self.assertEqual(os.stat(self.state_path).st_ino, inode)
        self.assertEqual((len(self.owned_calls), self.spent), (2, []))

    def test_file_in_a_third_state_is_never_overwritten(self):
        inode = self.seed(self.state_path, b'{"other":1}\n')
        for effect in (self.file(STATE_OLD, STATE_NEW), self.file(None, STATE_NEW)):
            with self.subTest(effect=effect['before']), self.assertRaises(Foreign):
                self.effects.file(effect)
        self.assertEqual((os.stat(self.state_path).st_ino, self.state_path.read_bytes()), (inode, b'{"other":1}\n'))
        os.unlink(self.state_path)
        with self.assertRaises(Foreign):
            self.effects.file(self.file(STATE_OLD, STATE_NEW))
        self.seed(self.state_path, STATE_OLD, 0o644)
        with self.assertRaises(Foreign):
            self.effects.file(self.file(STATE_OLD, STATE_NEW))
        self.assertEqual(self.state_path.read_bytes(), STATE_OLD)
        self.put(b'verify\n')
        os.rename(self.root / 'etc/trachuan', self.root / 'etc/moved')
        with self.assertRaises(Foreign):
            self.effects.file(self.file(None, b'verify\n', 'deploy-mode'))
        self.assertEqual(self.owned_calls, [])

    def test_stale_owner_writes_nothing(self):
        def stale():
            raise Stale('ledger changed')
        effects = Effects(self.root_fd, aliases(ALIAS_TABLE), self.stores.objects, self.services, 0, stale)
        self.seed(self.state_path, STATE_OLD)
        with self.assertRaises(Stale):
            effects.file(self.file(STATE_OLD, STATE_NEW))
        self.assertEqual(self.state_path.read_bytes(), STATE_OLD)

    def watch_reconcile(self):
        seen = []
        real = self.services.reconcile_secrets

        def reconcile(partition, pending):
            seen.append(self.secret_path.read_bytes())
            return real(partition, pending)
        self.services.reconcile_secrets = reconcile
        return seen

    def test_secret_from_before_persists_pending_before_reconciling(self):
        self.seed(self.secret_path, OLD)
        seen = self.watch_reconcile()
        self.assertEqual(self.effects.secrets(self.secret()), 'applied')
        self.assertEqual((seen, self.spent), ([PENDING], [OLD]))
        self.assertEqual(self.secret_path.read_bytes(), NEW)
        self.assertEqual([call[0] for call in self.services.calls], ['secrets_approved', 'reconcile_secrets', 'verify_secrets'])

    def test_secret_from_true_absence_and_from_pending(self):
        seen = self.watch_reconcile()
        self.assertEqual(self.effects.secrets(self.secret(None)), 'applied')
        self.seed(self.secret_path, PENDING)
        self.assertEqual(self.effects.secrets(self.secret()), 'applied')
        self.assertEqual(seen, [PENDING, PENDING])
        self.assertEqual(self.secret_path.read_bytes(), NEW)

    def test_secret_already_after_needs_live_proof(self):
        self.seed(self.secret_path, NEW)
        for _ in range(2):
            self.assertEqual(self.effects.secrets(self.secret()), 'present')
        self.assertEqual(self.spent, [])
        self.assertEqual([call[0] for call in self.services.calls], ['secrets_approved', 'verify_secrets'] * 2)
        self.services.verify_status = 'blocked'
        with self.assertRaises(Superseded):
            self.effects.secrets(self.secret())
        self.assertEqual(self.secret_path.read_bytes(), NEW)

    def test_secret_after_with_incomplete_reconciliation_reruns_the_protocol(self):
        self.seed(self.secret_path, NEW)
        seen = self.watch_reconcile()
        statuses = ['incomplete', 'complete']
        real = self.services.verify_secrets

        def verify(partition, after):
            self.services.verify_status = statuses.pop(0)
            return real(partition, after)
        self.services.verify_secrets = verify
        self.assertEqual(self.effects.secrets(self.secret()), 'applied')
        self.assertEqual(seen, [PENDING])
        self.assertEqual(self.secret_path.read_bytes(), NEW)

    def test_secret_refusals_leave_bytes_untouched(self):
        inode = self.seed(self.secret_path, b'{"other":1}\n')
        with self.assertRaises(Foreign):
            self.effects.secrets(self.secret())
        self.assertEqual(os.stat(self.secret_path).st_ino, inode)
        self.seed(self.secret_path, OLD)
        self.services.approved = False
        with self.assertRaises(Superseded):
            self.effects.secrets(self.secret())
        self.assertEqual(self.secret_path.read_bytes(), OLD)
        self.assertEqual([call[0] for call in self.services.calls], ['secrets_approved'] * 2)
        self.assertEqual(self.spent, [])

    def test_secret_failing_its_final_live_check_stays_pending(self):
        self.seed(self.secret_path, OLD)
        self.services.verify_status = 'incomplete'
        with self.assertRaises(ProbeHeld):
            self.effects.secrets(self.secret())
        self.assertEqual([call[0] for call in self.services.calls], ['secrets_approved', 'reconcile_secrets', 'verify_secrets'])
        self.assertEqual(self.secret_path.read_bytes(), NEW)

    def test_secret_blocked_after_reconciliation_is_superseded(self):
        self.seed(self.secret_path, OLD)
        self.services.verify_status = 'blocked'
        with self.assertRaises(Superseded):
            self.effects.secrets(self.secret())
        self.assertEqual([call[0] for call in self.services.calls], ['secrets_approved', 'reconcile_secrets', 'verify_secrets'])

    def test_probe_outcomes_are_not_live_state_mismatches(self):
        self.assertFalse(issubclass(ProbeHeld, Foreign) or issubclass(Foreign, ProbeHeld))
        self.assertFalse(issubclass(ProbeHeld, ValueError))
        self.assertFalse(issubclass(Superseded, (Foreign, ProbeHeld)) or issubclass(Foreign, Superseded))

    def test_unit_and_install_go_through_the_adapter_after_spending(self):
        unit, install = dict(kind='unit', action='reset-caddy', gate=GATE), dict(kind='install', gate=GATE)
        self.effects.unit(unit)
        self.effects.install(install)
        self.assertEqual(self.services.calls, [('unit', 'reset-caddy', GATE['manifest']), ('install', GATE['manifest'])])
        self.assertEqual(self.spent, [None, None])

    def test_install_leaves_spending_to_the_adapter(self):
        self.services.fail = ('install', OSError('retained release read failed'))
        with self.assertRaises(OSError):
            self.effects.install(dict(kind='install', gate=GATE))
        self.assertEqual(self.spent, [])

    def test_a_unit_after_an_install_of_the_same_gate_skips_the_installed_bundle_check(self):
        other = dict(GATE, floor='102')
        unit, install = dict(kind='unit', action='reload-manager', gate=GATE), dict(kind='install', gate=GATE)
        for effects, expected in (([install, unit], True), ([unit, install], False), ([dict(install, gate=other), unit], False),
                                  ([unit], False), ([dict(kind='unit', action='reset-caddy', gate=GATE), unit], False)):
            with self.subTest(effects=[effect['kind'] for effect in effects], expected=expected):
                self.services.after_install.clear()
                self.effects.run(effects, effects.index(unit))
                self.assertEqual(self.services.after_install, [expected])

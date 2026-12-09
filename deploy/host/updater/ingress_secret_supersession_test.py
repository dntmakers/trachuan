from . import deploy_ingress_codec as codec
from . import deploy_ingress_reducer as reducer
from .ingress_exec_failure_test import FailureVectors
from .ingress_exec_fixture import ref
from .ingress_exec_vectors import NEW, OLD, PENDING


GONE = 'backup_s3_key'
SECRETS = 'var/lib/trachuan-deploy/secrets-state.json'


def snapshot(versions, pending=None, last=None, held=False):
    return codec.canonical(dict(versions=versions, pending=pending or {}, last_success_at=last, held=held)) + b'\n'


def secret_effect(before=OLD, pending=PENDING, after=NEW):
    return dict(kind='secrets', partition='public', before=ref(before), pending=ref(pending), after=ref(after))


class SecretPolicyRelationTest(FailureVectors):
    def test_publication_drops_only_pending_names_that_left_the_policy(self):
        raw, _, _ = self.committed_held()
        before = snapshot({'google_client_secret': 1}, {GONE: 4})
        effect = secret_effect(before=before)
        with self.assertRaises(codec.Refused):
            self.repair(raw, [effect], extra=(before,))
        self.assertEqual(self.ledger_path.read_bytes(), raw)
        self.services.policy = self.services.policy - {GONE}
        intent = self.repair(raw, [effect], extra=(before,))
        self.seed_alias(SECRETS, before)
        result = self.executor().run(intent)
        self.assertEqual(result.status, 'committed')
        self.assertEqual((self.root / SECRETS).read_bytes(), NEW)


class SecretSupersessionTest(FailureVectors):
    def older(self):
        raw, _, _ = self.committed_held()
        self.seed_alias(SECRETS, OLD)
        older = self.repair(raw, [secret_effect()], label='older')
        self.services.approved = False
        self.assertEqual(self.executor('older').run(older).status, 'superseded')
        self.services.approved = True
        retained = self.roots()
        self.assertEqual(len(retained), 1)
        return retained[0]

    def roots(self):
        return codec.decode_ledger(self.ledger_path.read_bytes()).value()['state']['roots']

    def assert_discharged(self, result):
        self.assertEqual(result.status, 'committed')
        self.assertEqual(self.ledger_path.read_bytes(), result.ledger)
        self.assertEqual(self.roots(), [])
        self.assertIsNone(codec.decode_ledger(result.ledger).value()['wal'])

    def test_an_older_effect_left_at_before_or_after_discharges_before_the_newer_one_is_staged(self):
        name, last = 'google_client_secret', '2026-12-07T00:00:00Z'
        cases = (('before', OLD, snapshot({name: 1}, {name: 3}, held=True), snapshot({name: 3}, last=last)),
                 ('after', NEW, snapshot({name: 2}, {name: 3}, held=True), snapshot({name: 3}, last=last)))
        for label, live, pending, after in cases:
            with self.subTest(live=label):
                self.fresh()
                older = self.older()
                self.seed_alias(SECRETS, live)
                effect = secret_effect(before=live, pending=pending, after=after)
                with self.assertRaises(codec.Invalid) as raised:
                    self.repair(self.ledger_path.read_bytes(), [effect], label='newer', extra=(pending, after))
                self.assertEqual(str(raised.exception), 'public-secrets has more than one unresolved mutation')
                self.assert_discharged(self.executor('first').discharge())
                self.assertEqual((self.root / SECRETS).read_bytes(), live)
                newer = self.repair(self.ledger_path.read_bytes(), [effect], label='newer', extra=(pending, after))
                staged = newer.ledger.value()['state']['roots']
                self.assertEqual(len(staged), 1)
                self.assertNotIn(older, staged)
                self.assertEqual(self.executor('newer').run(newer).status, 'committed')
                self.assertEqual((self.root / SECRETS).read_bytes(), after)
                self.assertIn(('reconcile_secrets', 'public', pending), self.services.calls)
                self.assert_discharged(self.executor('second').discharge())

    def test_an_older_effect_left_at_pending_is_finished_by_the_chain_head_and_both_discharge_together(self):
        name, last = 'google_client_secret', '2026-12-07T00:00:00Z'
        pending, after = snapshot({name: 1}, {name: 3}, held=True), snapshot({name: 3}, last=last)
        older = self.older()
        self.seed_alias(SECRETS, PENDING)
        self.assertIsNone(self.executor('early').discharge())
        self.assertEqual(self.roots(), [older])
        newer = self.repair(self.ledger_path.read_bytes(), [secret_effect(before=PENDING, pending=pending, after=after)],
                            label='newer', extra=(pending, after))
        roots = newer.ledger.value()['state']['roots']
        self.assertEqual(len(roots), 2)
        self.assertIn(older, roots)
        self.assertEqual(self.executor('newer').run(newer).status, 'committed')
        self.assertEqual((self.root / SECRETS).read_bytes(), after)
        self.assertIn(('reconcile_secrets', 'public', pending), self.services.calls)
        source = self.ledger_path.read_bytes()
        with self.assertRaises(codec.Refused) as raised:
            self.repair(source, [secret_effect()], label='stale')
        self.assertEqual(str(raised.exception), 'only the newest secrets effect of a partition runs')
        committed = newer.ledger.raw
        while codec.decode_ledger(committed).value()['wal']['next'] < 1:
            committed = reducer.advance(committed, self.r).raw
        self.assert_discharged(self.executor('chain').discharge(committed))
        self.assertEqual((self.root / SECRETS).read_bytes(), after)

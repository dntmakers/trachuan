from contextlib import contextmanager, nullcontext
from unittest import mock

from .deploy_ingress_journal import Journal
from .ingress_exec_vectors import CLEARING, NEW, OLD, PENDING, STATE_NEW, STATE_OLD, Vectors, expected_commit, held


class Crash(BaseException):
    pass


def cuts(steps):
    found = [('publish', 1, 'before'), ('publish', 1, 'after')]
    for index in range(1, steps + 1):
        found += [('checkpoint', index, 'before'), ('checkpoint', index, 'after')]
    return found + [('commit', 1, 'before'), ('commit', 1, 'after')]


@contextmanager
def cut(method, index, when):
    real, count = getattr(Journal, method), [0]

    def wrapper(journal, *args):
        count[0] += 1
        hit = count[0] == index
        if hit and when == 'before':
            raise Crash(method)
        result = real(journal, *args)
        if hit and when == 'after':
            raise Crash(method)
        return result
    with mock.patch.object(Journal, method, wrapper):
        yield


class CrashReplayTest(Vectors):
    def fresh(self):
        self.doCleanups()
        self.setUp()

    def recover(self, intent, crash):
        expected = expected_commit(intent, self.r)
        with crash, self.assertRaises(Crash):
            self.executor('crashed').run(intent)
        result = self.executor('replay').replay()
        if result is None and (not self.ledger_path.exists() or self.ledger_path.read_bytes() != expected):
            result = self.executor('rerun').run(intent)
        self.assertEqual(self.ledger_path.read_bytes(), expected)
        self.assertTrue(result is None or result.status == 'committed')

    def each_cut(self, steps, prepare):
        for item in cuts(steps):
            with self.subTest(cut=item):
                self.fresh()
                intent, check = prepare()
                self.recover(intent, cut(*item))
                check()

    def test_initial_close_at_every_cut(self):
        def prepare():
            marker, canonical_pin = self.pins(), self.pins()

            def check():
                self.assertTrue(self.same(self.marker, marker) and self.same(self.canonical, canonical_pin))
            return self.initial(marker, canonical_pin), check
        self.each_cut(2, prepare)

    def test_pin_replacing_close_at_every_cut(self):
        def prepare():
            raw, marker, canonical_pin = self.committed_held()
            new = held(self.pins(), self.pins())

            def check():
                self.assertTrue(self.same(self.marker, new['marker']) and self.same(self.canonical, new['canonical']))
            return self.supersede(raw, new, dict(marker=marker, canonical=canonical_pin)), check
        self.each_cut(2, prepare)

    def test_manual_clear_at_every_cut(self):
        def prepare():
            raw, marker, canonical_pin = self.committed_held()

            def check():
                self.assertFalse(self.marker.exists() or self.canonical.exists())
            return self.manual_clear(raw, marker, canonical_pin, self.pins(CLEARING)), check
        self.each_cut(3, prepare)

    def work(self):
        raw, _, _ = self.committed_held()
        state_file = self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        secrets_file = self.seed_alias('var/lib/trachuan-deploy/secrets-state.json', OLD)

        def check():
            self.assertEqual((state_file.read_bytes(), secrets_file.read_bytes()), (STATE_NEW, NEW))
            self.assertEqual(self.services.held_during, [])
        return self.repair(raw, self.work_effects()), check

    def test_work_effects_at_every_cut(self):
        self.each_cut(4, self.work)

    def test_crash_after_pending_secret_write_replays_the_full_protocol(self):
        intent, check = self.work()
        seen = []

        def reconcile(partition, pending):
            seen.append((self.root / 'var/lib/trachuan-deploy/secrets-state.json').read_bytes())
            if len(seen) == 1:
                raise Crash('reconcile')
        self.services.reconcile_secrets = reconcile
        self.recover(intent, nullcontext())
        self.assertEqual(seen, [PENDING, PENDING])
        check()

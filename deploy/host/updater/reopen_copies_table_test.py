import unittest

from updater import deploy_ingress_owed as owed
from updater.ingress_owed_test import elect_with_owed, owed_record
from updater.reopen_state_table_test import Arranged, expected


KINDS = ('opening', 'verified', 'verified other boot', 'unsafe')


def merged(first, second):
    kinds = {first, second}
    for state in ('unsafe', 'opening'):
        if state in kinds:
            return state
    return 'verified' if kinds == {'verified'} else 'verified other boot'


class TwoCopiesTableTest(Arranged, unittest.TestCase):
    def put(self, path, kind):
        self.record(kind)
        if path != self.intent_file():
            path.write_bytes(self.intent_file().read_bytes())
            path.chmod(0o600)
            self.intent_file().unlink()

    def test_every_pair_of_copies_has_the_outcome_of_its_conservative_merge(self):
        run = self.paths.root / 'run/trachuan-ingress' / owed.INTENT
        for first in KINDS:
            for second in KINDS:
                for owed_present in (False, True):
                    row = (first, second, owed_present)
                    with self.subTest(row):
                        self.setUp()
                        run = self.paths.root / 'run/trachuan-ingress' / owed.INTENT
                        self.put(run, second)
                        self.put(self.intent_file(), first)
                        if owed_present:
                            elect_with_owed(self.paths)
                        self.secret_calls.clear()
                        self.app.phases = ('images',)
                        self.assertEqual(self.app.run(), 0)
                        self.assertEqual(self.result()['status'], 'current')
                        outcome = expected(merged(first, second), owed_present, False)
                        self.assertFalse(self.paths.hold.exists())
                        self.assertIsNone(owed.intent_state(self.paths))
                        self.assertFalse(self.intent_file().exists() or run.exists())
                        self.assertIsNone(owed_record(self.paths))
                        self.assertEqual(len(self.caddy_starts()), 0 if outcome in ('settle', 'nothing') else 1)
                        self.assertEqual(self.edge_probed(), outcome == 'reopen')


if __name__ == '__main__':
    unittest.main()

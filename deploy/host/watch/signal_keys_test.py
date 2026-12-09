from pathlib import Path
import tempfile
import unittest

from . import messages, signals, storage
from .signals_test import NOW, record


def everything():
    jobs = ('full', 'diff', 'verify', 'health', 'restore-check')
    deploy = dict(record('ok', release='v1', sequence=1), finished_at=NOW)
    return dict(deploy=deploy, release=record('ok'), frameworks=record('ok'), secrets=record('ok', success=NOW),
                backups={job: record('ok', success=NOW) for job in jobs}, ready=200, corpus='20990101',
                disk={'/': 10, '/srv/trachuan/data': 10}, memory=50, admin_enabled=True,
                admin_health=dict(version=1, checked_at=NOW, status='ok', reason='ready'),
                deploy_timer=True, deploying=False, deploy_timer_age=None)


class SignalKeysTest(unittest.TestCase):
    def setUp(self):
        self.state = signals.fresh()
        signals.observe(self.state, everything(), NOW)

    def test_observe_creates_exactly_the_keys_storage_accepts(self):
        self.assertEqual(set(self.state['signals']), storage.SIGNAL_KEYS)
        self.assertTrue(storage.valid_state(self.state))

    def test_the_state_round_trips_through_storage(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'state.json'
            storage.save(path, self.state)
            self.assertEqual(storage.load_state(path), self.state)

    def test_every_key_renders_with_a_footer_that_names_a_real_runbook(self):
        root = Path(__file__).resolve().parents[3]
        for key in sorted(self.state['signals']):
            with self.subTest(key=key):
                item = dict(key=key, kind='failure', priority=1, facts='', since=NOW, count=3, duration=0)
                text = messages.render(item, NOW)
                path = text.split(' · ')[-1].removesuffix('</i>')
                self.assertTrue((root / path).is_file(), path)
        for key, identity in (('release_live', ['v1', 1]), ('corpus_live', '20990101')):
            self.assertIn(key, self.state['events'])
            text = messages.render(dict(key=key, kind='event', priority=2, identity=identity), NOW)
            self.assertTrue((root / text.split(' · ')[-1].removesuffix('</i>')).is_file())


if __name__ == '__main__':
    unittest.main()

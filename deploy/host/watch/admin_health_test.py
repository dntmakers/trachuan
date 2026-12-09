import json
from pathlib import Path
import tempfile
import unittest

from . import messages, observations, signals, storage
from .signals_test import NOW, sample


class AdminHealthWatchTest(unittest.TestCase):
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.base = Path(self.work.name)
        self.root = self.base / 'state'
        (self.root / 'deploy').mkdir(parents=True)
        (self.root / 'backup').mkdir()
        self.host = self.base / 'host'
        self.host.mkdir()
        self.health = self.base / 'run/trachuan-admin/health.json'
        self.health.parent.mkdir(parents=True)
        self.health.write_text(json.dumps(dict(version=1, checked_at='2026-11-17T01:00:00Z',
                                               status='ok', reason='ready')))

    def collect(self, config, activity=lambda: 'inactive'):
        self.host.joinpath('server.env').write_text(config)
        return observations.collect(self.root, activity, lambda *args: (200, {'release': '20990101'}),
                                    lambda path: 20, lambda: 50,
                                    admin_config=self.host/'server.env', admin_health_path=self.health,
                                    timer=lambda: 'active', since=lambda: None)

    def test_disabled_and_absent_portal_produce_no_health_observation(self):
        self.health.unlink()
        self.assertIsNone(self.collect('').get('admin_health'))
        self.assertIsNone(self.collect('SERVER_ADMIN_ENABLED=false\n')['admin_health'])
        self.assertIsNone(self.collect('# disabled\nSERVER_ADMIN_ENABLED=false\n')['admin_health'])

    def test_enabled_health_is_read_with_fixed_schema(self):
        value = self.collect('SERVER_ADMIN_ENABLED=true\n')
        self.assertTrue(value['admin_enabled'])
        self.assertEqual(value['admin_health'], dict(version=1, checked_at=NOW, status='ok', reason='ready'))

    def test_enabled_health_errors_become_fixed_bad_observations(self):
        self.health.unlink()
        missing = self.collect('SERVER_ADMIN_ENABLED=true\n')['admin_health']
        self.assertEqual((missing['status'], missing['reason']), ('failed', 'configuration'))
        self.health.symlink_to(self.base/'missing-health')
        unreadable = self.collect('SERVER_ADMIN_ENABLED=true\n')['admin_health']
        self.assertEqual((unreadable['status'], unreadable['reason']), ('failed', 'configuration'))
        self.health.unlink()
        for raw in ('{', '[]', '{}', json.dumps(dict(version=True, checked_at='2026-11-17T01:00:00Z',
                                                       status='ok', reason='ready')),
                    json.dumps(dict(version=1, checked_at='2026-11-17T01:00:00Z', status='running', reason='ready')),
                    json.dumps(dict(version=1, checked_at='2026-11-17T01:00:00Z', status='ok', reason='unknown')),
                    json.dumps(dict(version=1, checked_at='2026-11-17T01:00:00+01:00', status='ok', reason='ready'))):
            self.health.write_text(raw)
            with self.subTest(raw=raw):
                health = self.collect('SERVER_ADMIN_ENABLED=true\n')['admin_health']
                self.assertEqual((health['status'], health['reason']), ('failed', 'configuration'))

    def test_missing_health_reaches_admin_alert_threshold(self):
        self.health.unlink()
        state = signals.fresh()
        for offset in (0, 60, 180):
            value = self.collect('SERVER_ADMIN_ENABLED=true\n')
            signals.observe(state, value, NOW+offset)
        item = state['signals']['admin_not_ready']
        self.assertTrue(item['firing'])
        self.assertEqual(item['facts'], 'configuration')

    def test_server_env_rejects_duplicate_invalid_and_unreadable_configuration(self):
        for config in ('SERVER_ADMIN_ENABLED=true\nSERVER_ADMIN_ENABLED=false\n',
                       'SERVER_ADMIN_ENABLED=1\n', 'SERVER_ADMIN_ENABLED =true\n', 'SERVER_ADMIN_ENABLED true\n'):
            with self.subTest(config=config), self.assertRaises(ValueError):
                self.collect(config)
        path = self.host/'server.env'
        path.unlink()
        path.symlink_to(self.base/'missing')
        with self.assertRaises(OSError):
            observations.admin_enabled(path)

    def test_deploy_skips_admin_health_read(self):
        self.health.unlink()
        value = self.collect('SERVER_ADMIN_ENABLED=true\n', lambda: 'activating')
        self.assertTrue(value['admin_enabled'])
        self.assertIsNone(value['admin_health'])

    def test_admin_signal_fires_after_three_bad_observations_over_three_minutes(self):
        state = signals.fresh()
        health = dict(version=1, checked_at=NOW, status='failed', reason='keys')
        data = sample() | {'admin_enabled': True, 'admin_health': health}
        for offset in (0, 60, 180):
            health['checked_at'] = NOW+offset
            signals.observe(state, data, NOW+offset)
        item = state['signals']['admin_not_ready']
        self.assertTrue(item['firing'])
        self.assertEqual(item['facts'], 'keys')
        self.assertEqual(item['count'], 3)

    def test_admin_health_stale_or_future_is_bad_and_held_is_indeterminate(self):
        for checked, status, expected in ((NOW-121, 'ok', 'bad'), (NOW+1, 'ok', 'bad'),
                                         (NOW, 'held', None)):
            state = signals.fresh()
            health = dict(version=1, checked_at=checked, status=status, reason='operator')
            signals.observe(state, sample() | {'admin_enabled': True, 'admin_health': health}, NOW)
            self.assertEqual(state['signals']['admin_not_ready']['previous'], expected)

    def test_held_between_failures_preserves_count_and_window_before_firing(self):
        state = signals.fresh()
        data = sample() | {'admin_enabled': True}
        for offset, status in ((0, 'failed'), (180, 'failed'), (210, 'held'), (240, 'failed')):
            data['admin_health'] = dict(version=1, checked_at=NOW+offset, status=status,
                                        reason='operator' if status == 'held' else 'keys')
            signals.observe(state, data, NOW+offset)
        item = state['signals']['admin_not_ready']
        self.assertTrue(item['firing'])
        self.assertEqual(item['count'], 3)
        self.assertEqual(item['since'], NOW)

    def test_fresh_ok_recovers_and_disable_removes_without_message(self):
        state = signals.fresh()
        failed = dict(version=1, checked_at=NOW, status='failed', reason='database')
        data = sample() | {'admin_enabled': True, 'admin_health': failed}
        for offset in (0, 60, 180):
            signals.observe(state, data, NOW+offset)
        failure = next(item for item in signals.due(state, NOW+180) if item['key'] == 'admin_not_ready')
        signals.accept(state, failure, NOW+180)
        good = dict(version=1, checked_at=NOW+240, status='ok', reason='ready')
        signals.observe(state, sample() | {'admin_enabled': True, 'admin_health': good}, NOW+240)
        recovery = signals.due(state, NOW+240)[0]
        self.assertEqual(recovery['kind'], 'recovery')
        signals.accept(state, recovery, NOW+240)
        for offset in (300, 360, 420, 480):
            failed['checked_at'] = NOW+offset
            signals.observe(state, data, NOW+offset)
        self.assertTrue(state['signals']['admin_not_ready']['firing'])
        signals.accept(state, next(item for item in signals.due(state, NOW+480)
                                   if item['key'] == 'admin_not_ready'), NOW+480)
        signals.observe(state, sample() | {'admin_enabled': False, 'admin_health': None}, NOW+540)
        self.assertNotIn('admin_not_ready', state['signals'])
        self.assertEqual(signals.due(state, NOW+540), [])

    def test_admin_reasons_and_public_readiness_are_independent(self):
        for reason in observations.ADMIN_REASONS:
            with self.subTest(reason=reason):
                state = signals.fresh()
                health = dict(version=1, checked_at=NOW, status='failed', reason=reason)
                signals.observe(state, sample() | {'ready': 200, 'admin_enabled': True,
                                                   'admin_health': health}, NOW)
                self.assertEqual(state['signals']['admin_not_ready']['facts'], reason)
                self.assertFalse(state['signals'].get('site', {}).get('firing', False))

    def test_first_admin_failure_waits_for_window_and_held_preserves_it(self):
        state = signals.fresh()
        failed = dict(version=1, checked_at=NOW, status='failed', reason='keys')
        data = sample() | {'admin_enabled': True, 'admin_health': failed}
        signals.observe(state, data, NOW)
        self.assertFalse(state['signals']['admin_not_ready']['firing'])
        health = data['admin_health']
        health['checked_at'] = NOW+60
        signals.observe(state, data, NOW+60)
        health['checked_at'] = NOW+180
        signals.observe(state, data, NOW+180)
        self.assertTrue(state['signals']['admin_not_ready']['firing'])
        held = dict(version=1, checked_at=NOW+240, status='held', reason='operator')
        signals.observe(state, sample() | {'admin_enabled': True, 'admin_health': held}, NOW+240)
        self.assertTrue(state['signals']['admin_not_ready']['firing'])
        self.assertIsNone(state['signals']['admin_not_ready']['previous'])

    def test_admin_message_uses_fixed_copy_reason_and_runbook(self):
        text = messages.render(dict(key='admin_not_ready', kind='failure', priority=1,
                                    facts='keys', since=NOW, count=3, duration=0), NOW)
        self.assertIn('admin not ready', text)
        self.assertIn('keys', text)
        self.assertIn('Action: Keep admin ingress held; check admin health and connector secret reconciliation.', text)
        self.assertEqual(text.splitlines()[3],
                         '<i>'+messages.clock(NOW)+' · admin-health · docs/runbooks/admin-portal.md</i>')
        recovery = messages.render(dict(key='admin_not_ready', kind='recovery', priority=2,
                                        facts='ready', since=NOW, count=3, duration=120), NOW)
        self.assertIn('System: Admin readiness recovered.', recovery)

    def test_admin_signal_window_and_delivery_state_survive_reloads(self):
        state = signals.fresh()
        path = self.base/'watch-state.json'
        for offset in (0, 60, 180):
            health = dict(version=1, checked_at=NOW+offset, status='failed', reason='holds')
            signals.observe(state, sample() | {'admin_enabled': True, 'admin_health': health}, NOW+offset)
            storage.save(path, state)
            state = storage.load_state(path)
        self.assertTrue(state['signals']['admin_not_ready']['firing'])
        failure = next(item for item in signals.due(state, NOW+180) if item['key'] == 'admin_not_ready')
        signals.accept(state, failure, NOW+180)
        storage.save(path, state)
        state = storage.load_state(path)
        self.assertFalse(any(item['key'] == 'admin_not_ready' for item in signals.due(state, NOW+181)))


if __name__ == '__main__':
    unittest.main()

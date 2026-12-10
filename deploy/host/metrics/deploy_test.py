from datetime import datetime, timezone
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location('deploy_publisher', Path(__file__).with_name('publish-metrics.py'))
publisher = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publisher)


class DeployMetricsTest(unittest.TestCase):
    def test_watch_stale_handles_all_results_without_losing_other_metrics(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        cases = [(None, 1), ('{', 1), ('[]', 1), ('{}', 1),
                 ('{"status":"ok","last_success_at":null}', 1),
                 ('{"status":"failed","last_success_at":"2026-01-01T23:59:00Z"}', 0),
                 ('{"status":"ok","last_success_at":"2026-01-01T23:00:01Z"}', 0),
                 ('{"status":"ok","last_success_at":"2026-01-01T23:00:00Z"}', 1),
                 ('{"status":"ok","last_success_at":"2026-01-01T22:59:59Z"}', 1),
                 ('{"status":"ok","last_success_at":"bad"}', 1),
                 ('{"status":"ok","last_success_at":"2026-01-01T23:59:00"}', 1),
                 ('{"status":"bogus","last_success_at":"2026-01-01T23:59:00Z"}', 1)]
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'watch.json'
            for raw, expected in cases:
                with self.subTest(raw=raw):
                    path.unlink(missing_ok=True)
                    if raw is not None:
                        path.write_text(raw)
                    with mock.patch.object(publisher, 'WATCH_RESULT', path, create=True), \
                         mock.patch.object(publisher, 'BACKUP_DIR', Path(directory)), \
                         mock.patch.object(publisher, 'DEPLOY_RESULT', Path(directory)/'missing'), \
                         mock.patch.object(publisher, 'SECRETS_RESULT', Path(directory)/'missing'), \
                         mock.patch.object(publisher, 'RELEASE_RESULT', Path(directory)/'missing'), \
                         mock.patch.object(publisher, 'filesystem', return_value=(25, 100)):
                        metrics = publisher.collect('test-host', now)
                    self.assertIn(('watch_stale', expected, {'host': 'test-host'}), metrics)
                    self.assertIn(('heartbeat', 1, {'host': 'test-host'}), metrics)
                    self.assertEqual(len([item for item in metrics if item[0] == 'filesystem_used_percent']), 2)

    def test_corpus_metrics_report_failure_and_waiting_age(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'release.json'
            self.assertEqual(publisher.release(path, now), [])
            for status in ('waiting', 'failed', 'ok', 'current', 'verified', 'skipped'):
                path.write_text(json.dumps(dict(status=status, waiting_since='2026-01-01T00:00:00Z')))
                self.assertEqual(publisher.release(path, now), [
                    ('release_failed', int(status == 'failed')),
                    ('release_waiting_age_seconds', 86400 if status == 'waiting' else 0),
                    ('release_integrity', 0)])
            path.write_text('{"status":"waiting"}')
            with self.assertRaises(ValueError):
                publisher.release(path, now)

    def test_release_metrics_carry_kind_dimension_for_law_and_frameworks(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            law = Path(directory) / 'release.json'
            frameworks = Path(directory) / 'release-frameworks.json'
            def collect():
                with mock.patch.object(publisher, 'RELEASE_RESULT', law), \
                     mock.patch.object(publisher, 'FRAMEWORKS_RESULT', frameworks), \
                     mock.patch.object(publisher, 'DEPLOY_RESULT', Path(directory) / 'missing'), \
                     mock.patch.object(publisher, 'SECRETS_RESULT', Path(directory) / 'missing'), \
                     mock.patch.object(publisher, 'WATCH_RESULT', Path(directory) / 'missing'), \
                     mock.patch.object(publisher, 'BACKUP_DIR', Path(directory)), \
                     mock.patch.object(publisher, 'filesystem', return_value=(25, 100)):
                    return [item for item in publisher.collect('test-host', now) if item[0].startswith('release_')]
            law.write_text(json.dumps(dict(status='ok')))
            self.assertEqual(collect(), [('release_failed', 0, {'host': 'test-host', 'kind': 'law'}),
                                         ('release_waiting_age_seconds', 0, {'host': 'test-host', 'kind': 'law'}),
                                         ('release_integrity', 0, {'host': 'test-host', 'kind': 'law'})])
            law.write_text(json.dumps(dict(status='failed')))
            frameworks.write_text(json.dumps(dict(status='waiting', waiting_since='2026-01-01T00:00:00Z')))
            self.assertEqual(collect(), [
                ('release_failed', 1, {'host': 'test-host', 'kind': 'law'}),
                ('release_waiting_age_seconds', 0, {'host': 'test-host', 'kind': 'law'}),
                ('release_integrity', 0, {'host': 'test-host', 'kind': 'law'}),
                ('release_failed', 0, {'host': 'test-host', 'kind': 'frameworks'}),
                ('release_waiting_age_seconds', 86400, {'host': 'test-host', 'kind': 'frameworks'}),
                ('release_integrity', 0, {'host': 'test-host', 'kind': 'frameworks'})])
            law.unlink()
            frameworks.write_text(json.dumps(dict(status='failed')))
            self.assertEqual(collect(), [('release_failed', 1, {'host': 'test-host', 'kind': 'frameworks'}),
                                         ('release_waiting_age_seconds', 0, {'host': 'test-host', 'kind': 'frameworks'}),
                                         ('release_integrity', 0, {'host': 'test-host', 'kind': 'frameworks'})])
            frameworks.write_text(json.dumps(dict(status='bogus')))
            with self.assertRaises(ValueError):
                collect()

    def test_release_integrity_is_one_while_the_list_is_not_empty(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'release.json'
            for integrity, expected in (([], 0), (['pointer_changed'], 1), (['record_rebuilt', 'adoption_failed'], 1)):
                with self.subTest(integrity=integrity):
                    path.write_text(json.dumps(dict(status='ok', integrity=integrity)))
                    self.assertEqual(dict(publisher.release(path, now))['release_integrity'], expected)
            path.write_text(json.dumps(dict(status='ok')))
            self.assertEqual(dict(publisher.release(path, now))['release_integrity'], 0)
            for bad in ('pointer_changed', [1], {'code': 1}):
                path.write_text(json.dumps(dict(status='ok', integrity=bad)))
                with self.subTest(bad=bad), self.assertRaises(ValueError):
                    publisher.release(path, now)

    def test_failure_statuses_and_last_success_are_published(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'result.json'
            self.assertEqual(publisher.deploy(path, now), [])
            for status in ('failed', 'rolled_back', 'stopped', 'ok', 'verified', 'skipped', 'bootstrapped', 'current'):
                with self.subTest(status=status):
                    path.write_text(json.dumps({'status': status, 'last_success_at': '2026-01-01T00:00:00Z'}))
                    self.assertEqual(publisher.deploy(path, now), [
                        ('deploy_failed', int(status in ('failed', 'rolled_back', 'stopped'))),
                        ('deploy_last_success_age_seconds', 86400),
                        ('deploy_release_floor', 0)])
            with mock.patch.object(publisher, 'DEPLOY_RESULT', path), \
                 mock.patch.object(publisher, 'BACKUP_DIR', Path(directory)), \
                 mock.patch.object(publisher, 'filesystem', return_value=(25, 100)):
                metrics = publisher.collect('test-host', now)
            self.assertIn(('deploy_failed', 0, {'host': 'test-host'}), metrics)

    def test_secrets_metrics_are_collected_with_success_age(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'secrets.json'
            for status in ('ok', 'current', 'failed', 'skipped'):
                path.write_text(json.dumps({'status': status, 'last_success_at': '2026-01-01T00:00:00Z'}))
                with mock.patch.object(publisher, 'SECRETS_RESULT', path), \
                     mock.patch.object(publisher, 'DEPLOY_RESULT', Path(directory) / 'missing'), \
                     mock.patch.object(publisher, 'BACKUP_DIR', Path(directory)), \
                     mock.patch.object(publisher, 'filesystem', return_value=(25, 100)):
                    metrics = publisher.collect('test-host', now)
                self.assertIn(('secrets_failed', int(status == 'failed'), {'host': 'test-host'}), metrics)
                self.assertIn(('secrets_last_success_age_seconds', 86400, {'host': 'test-host'}), metrics)

    def test_each_private_scope_has_an_unconfigured_gauge_when_the_list_is_valid(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        host = {'host': 'test-host'}
        cases = ((['portal', 'connector'], {'portal': 1, 'connector': 1}), (['connector'], {'portal': 0, 'connector': 1}),
                 ([], {'portal': 0, 'connector': 0}), (None, {}), (['portal', 'gateway'], {'portal': 1, 'connector': 0}),
                 ('portal', {}), (['portal', 'portal'], {}), ([1], {}), ([{}], {}), ({'portal': 1}, {}))
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'secrets.json'
            for scopes, expected in cases:
                with self.subTest(scopes=scopes):
                    value = {'status': 'current', 'last_success_at': '2026-01-01T00:00:00Z'}
                    if scopes is not None:
                        value['unconfigured'] = scopes
                    path.write_text(json.dumps(value))
                    with mock.patch.object(publisher, 'SECRETS_RESULT', path), \
                         mock.patch.object(publisher, 'DEPLOY_RESULT', Path(directory) / 'missing'), \
                         mock.patch.object(publisher, 'BACKUP_DIR', Path(directory)), \
                         mock.patch.object(publisher, 'filesystem', return_value=(25, 100)):
                        metrics = publisher.collect('test-host', now)
                    gauges = {dimensions['scope']: value for name, value, dimensions in metrics
                              if name == 'secrets_unconfigured'}
                    self.assertEqual(gauges, expected)
                    self.assertIn(('heartbeat', 1, host), metrics)
                    self.assertIn(('secrets_failed', 0, host), metrics)
                    self.assertIn(('secrets_last_success_age_seconds', 86400, host), metrics)
                    self.assertIn(('data_mounted', 0, host), metrics)

    def test_deploy_result_rejects_symlinks_oversize_and_unknown_status(self):
        now = datetime(2026, 1, 2, tzinfo=timezone.utc)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'result.json'
            path.write_bytes(b'x' * 65537)
            with self.assertRaises(ValueError):
                publisher.deploy(path, now)
            path.write_text('{"status":"invalid"}')
            with self.assertRaises(ValueError):
                publisher.deploy(path, now)
            link = path.with_name('link')
            link.symlink_to(path)
            with self.assertRaises(OSError):
                publisher.deploy(link, now)


if __name__ == '__main__':
    unittest.main()

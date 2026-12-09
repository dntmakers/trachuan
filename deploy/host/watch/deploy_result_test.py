from pathlib import Path
import tempfile
import unittest

from . import messages, signals, storage
from .signals_test import NOW, record, sample


KEY = 'deploy_result_stale'
BOUND = 3600
RUN_LIMIT = 3600
WINDOW = 900
BACKUP_LIMITS = dict(full=14430, diff=7230, verify=14430, health=330)
BACKUP_LIMITS['restore-check'] = 1230
WORST = BOUND + RUN_LIMIT + WINDOW + 120


def data(finished, timer=True, deploying=False, status='current', backups=None, since=None):
    deploy = None if finished is False else dict(record(status), finished_at=finished)
    return sample() | {'deploy': deploy, 'deploy_timer': timer, 'deploying': deploying, 'backups': backups or {},
                       'deploy_timer_age': since}


def backup(status, started):
    return dict(status=status, started_at=started, finished_at=None, last_success_at=None)


class DeployResultStaleTest(unittest.TestCase):
    def observe(self, state, value, offset):
        signals.observe(state, value, NOW + offset)

    def firing(self, state):
        return state['signals'][KEY]['firing']

    def first_firing(self, state, source, start, end, step=60):
        for offset in range(start, end, step):
            self.observe(state, source(offset), offset)
            if self.firing(state):
                return offset
        return None

    def test_fresh_result_with_active_timer_is_good(self):
        state = signals.fresh()
        for offset in (0, 300, 1800, BOUND):
            self.observe(state, data(NOW), offset)
        self.assertFalse(self.firing(state))
        self.assertEqual(state['signals'][KEY]['previous'], 'good')

    def test_stale_result_fires_after_the_window_of_consecutive_observations(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW), BOUND + 1, BOUND + 3000)
        self.assertEqual(at, BOUND + 1 + WINDOW)
        message = next(item for item in signals.due(state, NOW + at) if item['key'] == KEY)
        self.assertEqual((message['kind'], message['priority']), ('failure', 1))
        self.assertIn('No new deploy result for', message['facts'])

    def test_bound_is_strict_and_a_new_result_clears(self):
        state = signals.fresh()
        self.observe(state, data(NOW), BOUND)
        self.assertEqual(state['signals'][KEY]['previous'], 'good')
        at = self.first_firing(state, lambda offset: data(NOW), BOUND + 1, BOUND + 3000)
        signals.accept(state, next(item for item in signals.due(state, NOW + at) if item['key'] == KEY), NOW + at)
        self.observe(state, data(NOW + at), at + 60)
        self.assertFalse(self.firing(state))
        recovery = next(item for item in signals.due(state, NOW + at + 60) if item['key'] == KEY)
        self.assertEqual(recovery['kind'], 'recovery')

    def test_every_status_counts_as_advancing_only_through_finished_at(self):
        for status in ('failed', 'stopped', 'rolled_back', 'ok', 'skipped', 'current'):
            with self.subTest(status=status):
                state = signals.fresh()
                value = data(NOW, status=status)
                value['deploy']['started_at'] = NOW
                self.assertIsNotNone(self.first_firing(state, lambda offset: value, BOUND + 1, BOUND + 3000))

    def test_inactive_timer_is_indeterminate_and_keeps_state_without_reset(self):
        state = signals.fresh()
        self.observe(state, data(NOW), BOUND + 1)
        self.observe(state, data(NOW), BOUND + 61)
        count = state['signals'][KEY]['count']
        for offset in (BOUND + 121, BOUND + 181, BOUND + 3000):
            self.observe(state, data(NOW, timer=False), offset)
        item = state['signals'][KEY]
        self.assertEqual((item['previous'], item['count'], item['firing']), (None, count, False))
        self.assertGreater(item['since'], 0)

    def test_inactive_timer_keeps_a_firing_signal_and_its_facts(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW), BOUND + 1, BOUND + 3000)
        facts = state['signals'][KEY]['facts']
        self.observe(state, data(NOW, timer=False), at + 60)
        self.observe(state, data(NOW, deploying=True), at + 120)
        self.assertTrue(self.firing(state))
        self.assertEqual(state['signals'][KEY]['facts'], facts)

    def test_short_runs_every_five_minutes_do_not_reset_the_window(self):
        for length in (20, 45, 130, 250, 290):
            with self.subTest(length=length):
                state = signals.fresh()
                running = lambda offset: data(NOW, deploying=offset % 300 < length)
                at = self.first_firing(state, running, 60, 3 * 3600)
                self.assertIsNotNone(at)
                self.assertGreater(at, BOUND)
                self.assertLessEqual(at, WORST)

    def test_absent_result_fires_even_while_runs_overlap_every_observation(self):
        for length in (20, 130, 290):
            with self.subTest(length=length):
                state = signals.fresh()
                running = lambda offset: data(False, deploying=offset % 300 < length)
                self.assertEqual(self.first_firing(state, running, 0, 3 * 3600), BOUND)

    def test_back_to_back_hung_runs_fire_after_the_run_limit_and_the_window(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW, deploying=True), 60, 4 * 3600)
        self.assertGreater(at, BOUND + RUN_LIMIT)
        self.assertLessEqual(at, WORST)

    def test_a_hung_run_killed_without_a_successor_fires_after_the_window(self):
        state = signals.fresh()
        end = 300 + RUN_LIMIT
        running = lambda offset: data(NOW, deploying=300 <= offset < end)
        at = self.first_firing(state, running, 60, 3 * 3600)
        self.assertGreaterEqual(at, end)
        self.assertLessEqual(at, end + WINDOW + 60)

    def test_timer_resumed_then_a_long_first_activation_does_not_fire(self):
        resumed = 6000
        for length in (2400, RUN_LIMIT):
            with self.subTest(length=length):
                state = signals.fresh()
                for offset in range(60, resumed + length, 60):
                    active = offset >= resumed
                    value = data(NOW, timer=active, deploying=active, since=(offset - resumed) if active else None)
                    self.observe(state, value, offset)
                    self.assertFalse(self.firing(state), offset)
                self.observe(state, data(NOW + resumed + length, since=length), resumed + length + 60)
                self.assertFalse(self.firing(state))

    def fire_and_tell(self, state, finished=NOW):
        at = self.first_firing(state, lambda offset: data(finished), BOUND + 1, BOUND + 3000)
        signals.accept(state, next(item for item in signals.due(state, NOW + at) if item['key'] == KEY), NOW + at)
        return at

    def test_a_reactivated_timer_alone_never_clears_or_recovers_a_firing_alert(self):
        state = signals.fresh()
        at = self.fire_and_tell(state)
        for step, since in enumerate(range(0, 3 * BOUND, 300), 1):
            offset = at + 60 * step
            self.observe(state, data(NOW, since=since), offset)
            self.assertTrue(self.firing(state), since)
            self.assertEqual([item for item in signals.due(state, NOW + offset) if item['key'] == KEY], [])

    def test_an_absent_result_stays_firing_when_the_timer_age_becomes_known(self):
        state = signals.fresh()
        for offset in range(0, BOUND + 60, 60):
            self.observe(state, data(False), offset)
        self.assertTrue(self.firing(state))
        for since in (0, 600, 3000):
            self.observe(state, data(False, since=since), BOUND + 120 + since)
            self.assertTrue(self.firing(state))

    def test_a_real_write_clears_a_firing_alert_even_with_a_young_timer(self):
        state = signals.fresh()
        at = self.fire_and_tell(state)
        self.observe(state, data(NOW + at + 30, since=10), at + 60)
        self.assertFalse(self.firing(state))
        recovery = next(item for item in signals.due(state, NOW + at + 60) if item['key'] == KEY)
        self.assertEqual(recovery['kind'], 'recovery')

    def test_a_young_timer_is_grace_that_neither_advances_nor_resets_the_window(self):
        state = signals.fresh()
        self.observe(state, data(NOW), BOUND + 1)
        self.observe(state, data(NOW), BOUND + 61)
        before = dict(state['signals'][KEY])
        for offset in (BOUND + 121, BOUND + 181):
            self.observe(state, data(NOW, since=offset - BOUND - 100), offset)
        item = state['signals'][KEY]
        self.assertEqual((item['count'], item['elapsed'], item['since'], item['firing']),
                         (before['count'], before['elapsed'], before['since'], False))

    def test_resumed_timer_with_five_minute_runs_and_an_unwritten_result_fires_after_the_ceiling(self):
        resumed = 6000
        for length in (20, 130, 290):
            with self.subTest(length=length):
                state = signals.fresh()
                source = lambda offset: data(NOW, timer=offset >= resumed, deploying=offset >= resumed and offset % 300 < length,
                                             since=(offset - resumed) if offset >= resumed else None)
                at = self.first_firing(state, source, 60, 6 * 3600)
                self.assertIsNotNone(at)
                self.assertGreater(at, resumed + BOUND)
                self.assertLessEqual(at, resumed + WORST)

    def test_outage_then_a_long_first_activation_does_not_fire(self):
        state = signals.fresh()
        booted = 20000
        for offset in range(booted, booted + 2400, 60):
            self.observe(state, data(NOW, deploying=True, since=offset - booted), offset)
            self.assertFalse(self.firing(state), offset)

    def test_timer_resumed_and_every_run_hangs_fires_later_than_without_the_reset(self):
        resumed = 6000
        state = signals.fresh()
        source = lambda offset: data(NOW, timer=offset >= resumed, deploying=offset >= resumed,
                                     since=max(0, offset - resumed) if offset >= resumed else None)
        at = self.first_firing(state, source, 60, 6 * 3600)
        self.assertGreater(at, resumed + BOUND + RUN_LIMIT)
        self.assertLessEqual(at, resumed + WORST)

    def test_timer_reference_applies_to_an_absent_result_and_to_the_excuses(self):
        state = signals.fresh()
        self.assertIsNone(self.first_firing(state, lambda offset: data(False, deploying=True, since=offset),
                                            0, BOUND + RUN_LIMIT))
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(False, since=offset), 0, 3 * 3600)
        self.assertGreater(at, BOUND)
        self.assertLessEqual(at, BOUND + WINDOW + 60)

    def test_unusable_timer_reference_falls_back_to_the_result_age(self):
        state = signals.fresh()
        self.assertIsNotNone(self.first_firing(state, lambda offset: data(NOW, since=None), BOUND + 1, BOUND + 3000))

    def test_running_service_with_a_very_old_result_fires_after_the_run_limit(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW, deploying=True), 60, 4 * 3600)
        self.assertEqual(at, BOUND + RUN_LIMIT + 60 + WINDOW - (BOUND + RUN_LIMIT + 60) % 60)

    def test_running_backup_excuses_silence_until_the_unit_limit(self):
        state = signals.fresh()
        old = 10 * 3600
        for offset in range(old, old + 7200, 60):
            self.observe(state, data(NOW, backups={'full': backup('running', NOW + offset - 600)}), offset)
        item = state['signals'][KEY]
        self.assertEqual((item['firing'], item['previous'], item['count']), (False, None, 0))
        at = self.first_firing(state, lambda offset: data(NOW, backups={'full': backup('ok', NOW)}),
                               old + 7200, old + 7200 + 3000)
        self.assertEqual(at, old + 7200 + WINDOW)

    def test_a_backup_left_running_past_the_unit_limit_no_longer_excuses(self):
        state = signals.fresh()
        stuck = backup('running', NOW)
        at = self.first_firing(state, lambda offset: data(NOW, backups={'diff': stuck}), 60, 6 * 3600)
        self.assertIsNotNone(at)
        self.assertGreater(at, BACKUP_LIMITS['diff'])
        self.assertLessEqual(at, BACKUP_LIMITS['diff'] + WINDOW + 120)

    def test_each_backup_job_uses_its_own_unit_limit(self):
        for job, limit in BACKUP_LIMITS.items():
            with self.subTest(job=job):
                inside = data(NOW, backups={job: backup('running', NOW + 7200 + 10 * 3600 - limit + 60)})
                outside = data(NOW, backups={job: backup('running', NOW + 7200 + 10 * 3600 - limit - 60)})
                state = signals.fresh()
                self.observe(state, inside, 7200 + 10 * 3600)
                self.assertEqual(state['signals'][KEY]['previous'], None)
                self.observe(state, outside, 7200 + 10 * 3600 + 60)
                self.assertEqual(state['signals'][KEY]['previous'], 'bad')

    def test_backup_limits_match_the_unit_files(self):
        root = Path(__file__).resolve().parents[1] / 'systemd'
        self.assertEqual(signals.BACKUP_RUN_LIMITS, BACKUP_LIMITS)
        for job, limit in BACKUP_LIMITS.items():
            text = (root / f'trachuan-backup-{job}.service').read_text()
            self.assertIn(f'\nTimeoutStartSec={limit}\n', text, job)

    def test_backup_without_a_start_time_or_not_running_does_not_excuse(self):
        for job in (backup('running', None), backup('failed', NOW), backup('skipped', NOW), None):
            with self.subTest(job=job):
                state = signals.fresh()
                self.assertIsNotNone(self.first_firing(
                    state, lambda offset: data(NOW, backups={'full': job}), BOUND + 1, BOUND + 3000))

    def test_missing_result_with_active_timer_fires_after_the_bound_not_before(self):
        state = signals.fresh()
        for offset in range(0, BOUND, 60):
            self.observe(state, data(False), offset)
        self.assertFalse(self.firing(state))
        self.observe(state, data(False), BOUND)
        self.assertTrue(self.firing(state))

    def test_missing_result_with_inactive_timer_is_indeterminate(self):
        state = signals.fresh()
        for offset in (0, BOUND, BOUND * 2):
            self.observe(state, data(False, timer=False), offset)
        self.assertFalse(self.firing(state))
        self.assertIsNone(state['signals'][KEY]['previous'])

    def test_result_without_finished_time_counts_as_missing(self):
        state = signals.fresh()
        self.assertEqual(self.first_firing(state, lambda offset: data(None), 0, BOUND + 120), BOUND)

    def test_future_timestamp_fires_after_the_window_and_says_so(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW + offset + 5), 0, 3000)
        self.assertEqual(at, WINDOW)
        self.assertIn('future', state['signals'][KEY]['facts'])
        self.assertNotIn('-', state['signals'][KEY]['facts'])

    def test_a_single_future_observation_does_not_fire(self):
        state = signals.fresh()
        self.observe(state, data(NOW + 5), 0)
        self.observe(state, data(NOW + 60), 60)
        self.assertFalse(self.firing(state))

    def test_state_with_the_signal_round_trips_through_storage(self):
        for value in (data(NOW), data(NOW, timer=False), data(False)):
            state = signals.fresh()
            self.observe(state, value, BOUND + 1)
            self.assertIn(KEY, state['signals'])
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / 'state.json'
                storage.save(path, state)
                self.assertEqual(storage.load_state(path), state)

    def test_message_names_the_journal_the_backup_and_the_runbook(self):
        state = signals.fresh()
        at = self.first_firing(state, lambda offset: data(NOW), BOUND + 1, BOUND + 3000)
        message = next(item for item in signals.due(state, NOW + at) if item['key'] == KEY)
        text = messages.render(message, NOW + at)
        self.assertIn('deploy result stale', text)
        self.assertIn('journalctl -u trachuan-deploy.service', text)
        self.assertIn('backup or restore', text)
        self.assertNotIn('timer', messages.details(KEY)[1])
        self.assertIn('docs/runbooks/deploy-result-stale.md', text)

    def test_design_lists_the_signal_with_the_bound_and_its_runbook_exists(self):
        root = Path(__file__).resolve().parents[3]
        design = (root / 'docs/design/host-watch.md').read_text()
        row = next(line for line in design.splitlines() if line.startswith('| deploy result stale'))
        self.assertIn('over 1 h', row)
        self.assertIn('2 h 16 min', row)
        self.assertEqual(signals.DEPLOY_RESULT_BOUND, BOUND)
        self.assertEqual(signals.DEPLOY_RUN_LIMIT, RUN_LIMIT)
        self.assertEqual(signals.DEPLOY_RESULT_WINDOW, WINDOW)
        self.assertTrue((root / 'docs/runbooks' / messages.details(KEY)[3]).is_file())
        self.assertIn(messages.details(KEY)[3], (root / 'docs/runbooks/README.md').read_text())


if __name__ == '__main__':
    unittest.main()

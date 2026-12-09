from contextlib import ExitStack, redirect_stderr
import errno
import io
import json
import os
from pathlib import Path
import shutil
import unittest
from unittest import mock

from updater import activation_test as fixture
from updater import deploy_io
from updater import deploy_ingress_edges as edges
from updater import deploy_result
from updater import main
from updater import proof
from updater.deploy_state import State
from updater.run_test import RunTest
from updater.closing_record_test import Ordered
from updater.deploy_io import NotSynced, canonical, stop
from updater.deploy_result import Result, ResultUnwritable

CODES = (errno.ENOSPC, errno.EROFS, errno.EDQUOT)
BOOTSTRAP = 'bootstrap may be required'
REAL_OPEN = os.open
REAL_ATOMIC = deploy_result.atomic
RUNBOOK = Path(__file__).resolve().parents[3] / 'docs' / 'runbooks' / 'deploy.md'


class FullDisk:
    def __init__(self, paths, code, result=True, log=True, until=None):
        self.paths, self.code, self.result, self.log, self.until = paths, code, result, log, until
        self.atomic, self.opened = [], []

    def failing(self):
        return self.until is None or self.until()

    def error(self, path):
        error = OSError(self.code, os.strerror(self.code))
        error.filename = str(path)
        return error

    def replace(self, path, data, mode=0o600):
        self.atomic.append(Path(path))
        if self.result and self.failing():
            raise self.error(path)
        REAL_ATOMIC(path, data, mode)

    def open(self, path, *args, **kwargs):
        if Path(path) == self.paths.log:
            self.opened.append(Path(path))
            if self.log and self.failing():
                raise self.error(path)
        return REAL_OPEN(path, *args, **kwargs)

    def __enter__(self):
        self.stack = ExitStack()
        self.stack.enter_context(mock.patch.object(deploy_result, 'atomic', self.replace))
        self.stack.enter_context(mock.patch.object(deploy_result.os, 'open', self.open))
        return self

    def __exit__(self, *exc):
        return self.stack.__exit__(*exc)


def lines(errors):
    return errors.splitlines()


class ResultUnwritableTest(Ordered, unittest.TestCase):
    def main(self, argv='run', **updater):
        errors = io.StringIO()
        with mock.patch.object(main, 'Paths', return_value=self.paths), \
             mock.patch.object(main, 'Updater', **(updater or dict(return_value=self.app))), \
             mock.patch.object(main.os, 'geteuid', return_value=0), \
             mock.patch.object(main.os, 'umask'), \
             mock.patch.object(main, 'trusted'), \
             mock.patch.object(main.sys, 'argv', ['trachuan-deploy', argv]), \
             redirect_stderr(errors):
            self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
            self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
            self.paths.backup_lock.touch()
            code = main.main()
        return code, errors.getvalue()

    def failing_images(self):
        self.app.phases = ('images',)

        def reject(*args):
            self.app.step = 'images'
            raise ValueError('release rejected')
        self.app.images = reject

    def stored(self):
        return json.loads(self.paths.result.read_bytes())

    def test_a_run_whose_result_cannot_be_written_names_the_disk_not_bootstrap(self):
        for code in CODES:
            with self.subTest(errno=code):
                self.failing_images()
                before = self.paths.result.read_bytes() if self.paths.result.exists() else None
                with FullDisk(self.paths, code) as disk:
                    status, errors = self.main()
                self.assertEqual(status, 1)
                self.assertIn('deploy: result not written: %s: %s\n' % (os.strerror(code), self.paths.result), errors)
                self.assertIn('deploy: failed at step images: release rejected\n', errors)
                self.assertNotIn(BOOTSTRAP, errors)
                after = self.paths.result.read_bytes() if self.paths.result.exists() else None
                self.assertEqual(after, before)
                self.assertTrue(disk.atomic)

    def test_every_write_is_attempted_once_and_a_run_makes_a_bounded_number_of_attempts(self):
        self.failing_images()
        publishes = []
        real = Result.publish

        def counted(result, value):
            publishes.append(value)
            return real(result, value)
        with mock.patch.object(Result, 'publish', counted), FullDisk(self.paths, errno.ENOSPC) as disk:
            status, errors = self.main()
        self.assertEqual(status, 1)
        self.assertEqual(len(disk.atomic), len(publishes))
        self.assertLessEqual(len(disk.atomic), 3)
        self.assertEqual(disk.opened, [])

    def test_each_failed_write_raises_its_own_error_and_a_write_that_can_succeed_lands(self):
        result = Result(self.paths.result, self.paths.log)
        space = []
        with FullDisk(self.paths, errno.ENOSPC, until=lambda: not space) as disk:
            errors = []
            for message in ('first', 'second'):
                with self.assertRaises(ResultUnwritable) as caught:
                    result.write('failed', 'images', message)
                errors.append(caught.exception)
            space.append(1)
            result.write('failed', 'images', 'third')
        self.assertEqual([error.value['message'] for error in errors], ['first', 'second'])
        self.assertIsNot(errors[0], errors[1])
        self.assertEqual(len(disk.atomic), 3)
        self.assertEqual(self.stored()['message'], 'third')

    def test_a_log_only_failure_fails_the_run_and_the_result_names_the_log(self):
        self.app.phases = ('images',)

        def images(state, directory, mode, result):
            self.app.step = 'images'
            result.write('ok', 'complete', 'release activated')
        self.app.images = images
        with FullDisk(self.paths, errno.ENOSPC, result=False) as disk:
            status, errors = self.main()
        log = 'log not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.log)
        self.assertEqual(status, 1)
        lost = log + '; intended ok: release activated'
        self.assertEqual(lines(errors), ['deploy: ' + log, 'deploy: failed at step complete: ' + lost])
        self.assertEqual((self.stored()['status'], self.stored()['step'], self.stored()['message']),
                         ('failed', 'complete', lost))
        self.assertGreaterEqual(len(disk.opened), 2)

    def test_a_noop_whose_result_cannot_be_written_says_what_it_meant_to_write(self):
        self.app.phases = ('images',)

        def images(state, directory, mode, result):
            self.app.step = 'manifest'
            result.write('current', 'noop', 'manifest already seen')
        self.app.images = images
        with FullDisk(self.paths, errno.ENOSPC):
            status, errors = self.main()
        cause = 'result not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.result)
        self.assertEqual(status, 1)
        self.assertEqual(lines(errors), ['deploy: ' + cause,
                                         'deploy: failed at step noop: %s; intended current: manifest already seen' % cause])

    def test_a_warning_never_comes_last_when_the_log_cannot_be_written(self):
        self.app.phases = ('images',)

        def images(state, directory, mode, result):
            self.app.step = 'activate'
            result.write('ok', 'complete', 'release activated')
        self.app.images = images
        self.paths.result.parent.mkdir(parents=True, exist_ok=True)
        self.paths.result.write_bytes(b'{broken')
        with FullDisk(self.paths, errno.ENOSPC, result=False):
            status, errors = self.main()
        log = 'log not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.log)
        self.assertEqual(lines(errors), ['deploy: ' + log, 'deploy: failed at step complete: %s; intended ok: release activated' % log])
        self.assertEqual(self.stored()['step'], 'complete')

    def test_a_warning_follows_the_result_line_in_the_log(self):
        self.paths.result.parent.mkdir(parents=True, exist_ok=True)
        self.paths.result.write_bytes(b'{broken')
        Result(self.paths.result, self.paths.log).write('failed', 'images', 'release rejected')
        rows = [json.loads(line) for line in self.paths.log.read_text().splitlines()]
        self.assertEqual([row['step'] for row in rows], ['images', 'result'])
        self.assertEqual(rows[1]['level'], 'warning')

    def test_a_log_failure_leaves_the_result_writable(self):
        result = Result(self.paths.result, self.paths.log)
        with FullDisk(self.paths, errno.ENOSPC, result=False):
            for message in ('first', 'second'):
                with self.assertRaises(ResultUnwritable) as caught:
                    result.write('failed', 'images', message)
                self.assertEqual(caught.exception.what, 'log')
                self.assertEqual(self.stored()['message'], message)

    def test_a_close_after_the_first_failure_is_stated_in_the_last_line(self):
        self.addCleanup(stop.clear)
        self.app.phases = ('images',)

        def images(state, directory, mode, result):
            self.app.step = 'activate'
            edges.edge_started(self.app.host)
            self.caddy('start')
            stop.request()
            result.write('ok', 'complete', 'release activated')
        self.app.images = images
        first, second = self.unholdable()
        with first, second, FullDisk(self.paths, errno.ENOSPC):
            status, errors = self.main()
        self.assertEqual(status, 1)
        self.assertEqual(lines(errors)[0][:len('deploy: result not written')], 'deploy: result not written')
        self.assertIn('ingress close failed: ingress hold failed; reopen record kept', lines(errors)[-1])
        self.assertFalse(self.caddy_open())

    def test_a_result_that_was_replaced_but_not_synced_says_so(self):
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(deploy_io, 'sync_dir', side_effect=OSError(errno.EIO, os.strerror(errno.EIO))):
            with self.assertRaises(ResultUnwritable) as caught:
                result.write('failed', 'images', 'release rejected')
        self.assertEqual(str(caught.exception), 'result written but not synced: %s: %s' % (
            os.strerror(errno.EIO), self.paths.result))
        self.assertEqual(self.stored()['message'], 'release rejected')

    def test_a_log_line_that_was_written_but_not_synced_says_so(self):
        result = Result(self.paths.result, self.paths.log)
        with mock.patch.object(deploy_result.os, 'fsync', side_effect=OSError(errno.EIO, os.strerror(errno.EIO))):
            with self.assertRaises(ResultUnwritable) as caught:
                result.append(dict(step='x', message='y'))
        self.assertEqual(str(caught.exception), 'log written but not synced: %s: %s' % (
            os.strerror(errno.EIO), self.paths.log))

    def test_a_missing_state_directory_prints_the_real_reason(self):
        self.failing_images()
        shutil.rmtree(self.paths.result.parent)
        status, errors = self.main()
        self.assertEqual(status, 1)
        self.assertEqual(lines(errors)[0], 'deploy: result not written: %s: %s' % (
            os.strerror(errno.ENOENT), self.paths.result))
        self.assertNotIn(BOOTSTRAP, errors)

    def test_a_configuration_failure_with_a_full_disk_reads_both(self):
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(b'{invalid')
        with FullDisk(self.paths, errno.ENOSPC):
            status, errors = self.main(side_effect=ValueError('policy'))
        self.assertEqual(status, 1)
        self.assertEqual(lines(errors), [
            'deploy: result not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.result),
            'deploy: failed at step configuration: ' + main.CONFIGURATION,
            'deploy: ' + main.CONFIGURATION])

    def test_a_proof_whose_log_cannot_be_written_exits_with_the_reason(self):
        failure = ResultUnwritable('log', '/var/log/trachuan/deploy.log', OSError(errno.ENOSPC, os.strerror(errno.ENOSPC)), {})
        with mock.patch.object(proof, 'run', side_effect=failure), \
             mock.patch.object(proof.os, 'geteuid', return_value=0), \
             self.assertRaises(SystemExit) as caught:
            proof.main(['image'])
        self.assertEqual(caught.exception.code, 'deploy proof: log not written: No space left on device: '
                         '/var/log/trachuan/deploy.log; keep verify mode')


class RunbookQuotesTest(unittest.TestCase):
    def test_the_runbook_quotes_every_template_as_the_message_formats_it(self):
        text = ' '.join(RUNBOOK.read_text().split())
        for what in ('result', 'log'):
            for kind in (OSError, NotSynced):
                message = str(ResultUnwritable(what, '<path>', kind(errno.EIO, '<reason>'), {}))
                with self.subTest(message):
                    self.assertIn('`deploy: %s`' % message, text)


    def test_the_runbook_names_the_linux_reasons(self):
        text = RUNBOOK.read_text()
        for reason in ('No space left on device', 'Read-only file system', 'Disk quota exceeded',
                       'No such file or directory'):
            self.assertIn('`%s`' % reason, text)


class ActivationWriteFailureTest(RunTest):
    def activate(self, **disk):
        self.paths.mode.write_text('activate\n')
        errors = io.StringIO()
        with redirect_stderr(errors), \
                mock.patch.object(main, 'Paths', return_value=self.paths), \
                mock.patch.object(main, 'Updater', return_value=self.app), \
                mock.patch.object(main.os, 'geteuid', return_value=0), \
                mock.patch.object(main.os, 'umask'), mock.patch.object(main, 'trusted'), \
                mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'run']), \
                FullDisk(self.paths, errno.ENOSPC, **disk):
            code = main.main()
        data = State(self.state.path).data
        self.assertEqual((data['active'], data['journal']['status']), (self.new.hash, 'activated'))
        return code, lines(errors.getvalue())

    def test_a_result_lost_after_an_activation_says_the_release_activated(self):
        code, errors = self.activate()
        cause = 'result not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.result)
        self.assertEqual(code, 1)
        self.assertEqual(errors, ['deploy: ' + cause,
                                  'deploy: failed at step complete: %s; intended ok: release activated' % cause])
        self.assertFalse(self.paths.result.exists())

    def test_a_log_lost_after_an_activation_is_stored_the_same_way(self):
        code, errors = self.activate(result=False)
        cause = 'log not written: %s: %s' % (os.strerror(errno.ENOSPC), self.paths.log)
        message = '%s; intended ok: release activated' % cause
        self.assertEqual(code, 1)
        self.assertEqual(errors, ['deploy: ' + cause, 'deploy: failed at step complete: ' + message])
        stored = json.loads(self.paths.result.read_bytes())
        self.assertEqual((stored['status'], stored['step'], stored['message']), ('failed', 'complete', message))


class ConfigurationLeadTest(fixture.ActivationFixture, unittest.TestCase):
    def run_main(self, host):
        self.paths.lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(b'{invalid')
        self.state.path.write_bytes(canonical(dict(json.loads(self.state.path.read_bytes()), contracts=None)))
        errors = io.StringIO()
        with mock.patch.object(main, 'Paths', return_value=self.paths), \
             mock.patch.object(main, 'Host', **host), \
             mock.patch.object(main.os, 'geteuid', return_value=0), \
             mock.patch.object(main.os, 'umask'), \
             mock.patch.object(main, 'trusted'), \
             mock.patch.object(main.sys, 'argv', ['trachuan-deploy', 'run']), \
             FullDisk(self.paths, errno.ENOSPC), redirect_stderr(errors):
            code = main.main()
        return code, lines(errors.getvalue())

    def test_a_contract_failure_with_a_full_disk_states_the_close(self):
        code, errors = self.run_main(dict(return_value=self.host))
        self.assertEqual(code, 1)
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(errors[1], 'deploy: failed at step configuration: ' + main.CONFIGURATION + '; caddy stopped')
        self.assertEqual(errors[-1], 'deploy: ' + main.CONFIGURATION)

    def test_a_contract_failure_with_an_unreachable_host_states_that_caddy_may_serve(self):
        code, errors = self.run_main(dict(side_effect=OSError('host')))
        self.assertEqual(code, 1)
        self.assertEqual(errors[1], 'deploy: failed at step configuration: ingress close failed: ingress hold failed; '
                         + main.CONFIGURATION)

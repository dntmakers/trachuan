from updater.user_command_test import installed
from updater.test_user_support import fake_runner
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from updater.corpus_verify_test import manifest
from updater.deploy_corpus_database import Database
from updater.deploy_corpus_lock import AdvisoryLock
from updater.deploy_host import Host
from updater.deploy_io import CommandError, StopRequested
from updater.deploy_release_target import LockBusy, LockLost, LockUnavailable, Unreachable
from updater.deploy_store import Paths


CHECK = 'SELECT 1;'


def database_of(args):
    return args[args.index('-d') + 1] if '-d' in args else None


class SessionFaultTest(unittest.TestCase):
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.calls, self.failures = [], {}
        self.db = Database(Host(Paths(Path(self.work.name)), self.runner), {})
        self.db.holder = mock.Mock()
        self.db.holder.poll.return_value = None
        self.db.backend = 77
        self.m = manifest()
        self.row = dict(operation_id='e' * 32, country='vn', rel=self.m['rel'], mode='new',
                        database_name=self.m['database'], manifest_hash='a' * 64, dump_sha256=self.m['dump']['sha256'],
                        expected_active_db='corpus_vn_20990101_1', manifest=self.m, step='creating', oid=None)

    @fake_runner(sees_connect_check=True)
    def runner(self, args, **kwargs):
        self.calls.append((args, (kwargs.get('input') or b'').decode()))
        database, check = database_of(args), (kwargs.get('input') or b'').decode().endswith(CHECK)
        failure = self.failures.get((database, 'check' if check else 'statement'), self.failures.get(database))
        if isinstance(failure, Exception):
            raise failure
        if failure is not None:
            raise CommandError('command failed', returncode=failure, detail='psql: exit ' + str(failure))
        text = (kwargs.get('input') or b'').decode()
        if 'pg_terminate_backend' in text:
            return b'0\nf\n'
        if 'DROP DATABASE' in text:
            return b'f\n'
        if 'json_object_agg(d.datname' in text:
            return b'{}'
        if 'AS target_oid' in text:
            return b'16400\n'
        if 'get_userbyid(datdba)' in text:
            return b'activator\n'
        if '-U' in args and args[args.index('-U') + 1] == 'auth_owner':
            return b'[]'
        return b'f\n'

    def activator_sessions(self):
        return [(args, text) for args, text in self.calls if '-U' in args and args[args.index('-U') + 1] == 'activator']

    def test_every_activator_catalog_statement_runs_from_postgres(self):
        self.db.catalog()
        self.db.clear_leftovers()
        self.db.other_superuser()
        self.db.exists(self.m['database'])
        self.db.connections(self.m['database'])
        self.db.owned(self.m['database'])
        self.db.drop_database(self.m['database'], 16400)
        self.db.make(self.row)
        sessions = self.activator_sessions()
        self.assertGreater(len(sessions), 8)
        for args, text in sessions:
            with self.subTest(text=text[:60]):
                self.assertEqual(database_of(args), 'postgres')
                self.assertIn('PGOPTIONS=-c search_path=pg_catalog', args)
        self.assertTrue(any('CREATE DATABASE "' + self.m['database'] + '" TEMPLATE template0;' in text
                            for _, text in sessions))
        self.assertFalse(any('createdb' in args for args, _ in self.calls))

    def test_no_activator_statement_may_name_auth(self):
        with self.assertRaises(ValueError):
            self.db.query('SELECT 1;', 'auth')
        self.assertEqual(self.calls, [])

    def test_a_catalog_session_that_cannot_connect_is_a_wait(self):
        self.failures = {'postgres': 2}
        for action in (self.db.catalog, self.db.other_superuser, self.db.clear_leftovers,
                       lambda: self.db.exists(self.m['database']), lambda: self.db.make(self.row)):
            with self.subTest(action=action), self.assertRaises(Unreachable):
                action()

    def test_other_catalog_failures_stay_command_errors(self):
        self.failures = {'postgres': 3}
        with self.assertRaises(CommandError):
            self.db.catalog()


    def sent(self, database, check=None):
        return [args for args, text in self.calls if database_of(args) == database
                and (check is None or text.endswith(CHECK) == check)]

    def statement(self, text='SELECT 2;'):
        return self.db.on_target(dict(self.row, oid=16400), text)

    def test_a_target_that_cannot_connect_waits_when_postgres_cannot_either(self):
        target = self.m['database']
        self.failures = {target: 2, 'postgres': 2}
        with self.assertRaisesRegex(Unreachable, 'activator session unavailable') as caught:
            self.statement()
        self.assertIsInstance(caught.exception.__cause__, CommandError)
        self.assertEqual(len(self.sent(target, check=True)), 1)
        self.assertEqual(self.sent(target, check=False), [])
        self.assertEqual(len(self.sent('postgres')), 1)
        self.assertNotIn('PGPASSWORD', str(caught.exception))

    def test_a_target_that_cannot_connect_keeps_its_error_when_postgres_answers(self):
        target = self.m['database']
        self.failures = {target: 2}
        with self.assertRaises(CommandError) as caught:
            self.statement()
        self.assertEqual(caught.exception.returncode, 2)
        self.assertEqual(self.sent(target, check=False), [])
        self.assertEqual(len(self.sent('postgres')), 1)

    def test_a_target_that_cannot_connect_keeps_its_error_when_the_probe_fails_otherwise(self):
        target = self.m['database']
        self.failures = {target: 2, 'postgres': 3}
        with self.assertRaises(CommandError) as caught:
            self.statement()
        self.assertEqual(caught.exception.returncode, 2)
        self.assertEqual(self.sent(target, check=False), [])

    def test_any_other_connect_check_failure_is_the_target_error_without_a_probe(self):
        target = self.m['database']
        for code in (1, 3):
            self.failures = {target: code}
            self.calls.clear()
            with self.subTest(code=code), self.assertRaises(CommandError) as caught:
                self.statement()
            self.assertEqual(caught.exception.returncode, code)
            self.assertEqual(self.sent('postgres'), [])
            self.assertEqual(self.sent(target, check=False), [])

    def test_a_statement_that_fails_after_a_connect_check_is_never_a_wait(self):
        target = self.m['database']
        for probe in (None, 2):
            self.failures = {(target, 'statement'): 2, 'postgres': probe}
            self.calls.clear()
            with self.subTest(probe=probe), self.assertRaises(CommandError) as caught:
                self.statement()
            self.assertNotIsInstance(caught.exception, Unreachable)
            self.assertEqual(caught.exception.returncode, 2)
            self.assertEqual(len(self.sent(target, check=False)), 1)
            self.assertEqual(self.sent('postgres'), [])

    def test_a_target_statement_runs_after_a_connect_check_that_succeeds(self):
        self.assertEqual(self.statement(), 'f')
        self.assertEqual([text.endswith(CHECK) for _, text in self.calls
                          if database_of(_) == self.m['database']], [True, False])
        self.assertEqual(self.sent('postgres'), [])

    def test_the_connect_check_the_statement_and_the_probe_share_role_and_options(self):
        target = self.m['database']
        self.failures = {(target, 'check'): 2}
        with self.assertRaises(CommandError):
            self.statement()
        self.failures = {}
        self.statement()
        check, statement = self.sent(target, check=True)[0], self.sent(target, check=False)[0]
        probe = self.sent('postgres')[0]
        for args in (statement, probe):
            self.assertEqual(args[:args.index('-d')], check[:check.index('-d')])
        self.assertEqual(statement[statement.index('-d') + 1:], check[check.index('-d') + 1:])

    def test_an_interrupted_call_is_never_a_wait_or_a_retry(self):
        target = self.m['database']
        stopped = CommandError('command failed', returncode=2)
        stopped.__cause__ = InterruptedError('updater interrupted')
        cases = (('check', {(target, 'check'): stopped}, stopped, 1),
                 ('check stop', {(target, 'check'): StopRequested('x')}, None, 1),
                 ('probe', {(target, 'check'): 2, 'postgres': stopped}, stopped, 2),
                 ('probe stop', {(target, 'check'): 2, 'postgres': StopRequested('x')}, None, 2),
                 ('statement', {(target, 'statement'): stopped}, stopped, 2),
                 ('statement stop', {(target, 'statement'): StopRequested('x')}, None, 2))
        for label, failures, error, count in cases:
            self.failures = failures
            self.calls.clear()
            with self.subTest(label=label):
                if error is None:
                    with self.assertRaises(StopRequested):
                        self.statement()
                else:
                    with self.assertRaises(CommandError) as caught:
                        self.statement()
                    self.assertIs(caught.exception, error)
                self.assertEqual(len(self.calls), count)

    def test_the_catalog_for_reconciling_is_read_from_postgres_without_the_lock(self):
        self.db.holder, self.db.backend = None, None
        self.assertEqual(self.db.catalog(locked=False), {})
        args, text = self.activator_sessions()[0]
        self.assertEqual(database_of(args), 'postgres')
        self.assertIn('PGOPTIONS=-c search_path=pg_catalog', args)
        self.assertIn('FROM pg_catalog.pg_database d', text)
        for word in ('public.', 'corpus_release', 'release_journal', 'retired_release', 'frameworks_release'):
            self.assertNotIn(word, text)
        with self.assertRaises(LockLost):
            self.db.catalog()
        self.failures = {'postgres': 2}
        with self.assertRaises(Unreachable):
            self.db.catalog(locked=False)

    def test_a_lost_lock_is_a_wait_before_any_session(self):
        self.db.holder.poll.return_value = 1
        for action in (self.db.catalog, lambda: self.db.verify_target(dict(self.row, oid=16400))):
            with self.subTest(action=action), self.assertRaises(LockLost):
                action()
        self.db.holder = None
        with self.assertRaises(LockLost):
            self.db.catalog()
        self.db.holder, self.db.backend = mock.Mock(), None
        self.db.holder.poll.return_value = None
        with self.assertRaises(LockLost):
            self.db.clear_leftovers()
        self.assertEqual(self.calls, [])


class LockSessionTest(unittest.TestCase):
    def enter(self, reads, code=None, broken=False):
        db = Database(Host(Paths()), {})
        process = mock.Mock()
        process.poll.return_value = None
        process.wait.return_value = code
        if broken:
            process.stdin.write.side_effect = BrokenPipeError()
        selector = mock.MagicMock()
        selector.__enter__.return_value.select.return_value = [(None, None)]
        with installed(), mock.patch('updater.deploy_corpus_lock.subprocess.Popen', return_value=process), \
             mock.patch('updater.deploy_corpus_lock.selectors.DefaultSelector', return_value=selector), \
             mock.patch('updater.deploy_corpus_lock.os.read', side_effect=reads):
            try:
                with AdvisoryLock(db):
                    return 'held'
            finally:
                self.statements = [call.args[0] for call in process.stdin.write.call_args_list]

    def test_a_refused_connection_is_an_unavailable_lock(self):
        with self.assertRaisesRegex(LockUnavailable, 'activator cannot connect to auth'):
            self.enter([b''], code=2)
        with self.assertRaises(LockUnavailable):
            self.enter([b''], code=2, broken=True)

    def test_other_early_exits_stay_command_errors(self):
        for code in (1, 3, None):
            with self.subTest(code=code), self.assertRaises(CommandError):
                self.enter([b''], code=code)

    def test_a_lock_an_activator_session_holds_is_busy(self):
        for answer in (b'1|1\n', b'0|0\n'):
            with self.subTest(answer=answer), self.assertRaisesRegex(LockBusy, 'activation advisory lock busy'):
                self.enter([b'f|4242\n', answer])

    def test_a_lock_another_role_holds_is_unavailable(self):
        for answer in (b'1|0\n', b'2|1\n'):
            with self.subTest(answer=answer), self.assertRaisesRegex(LockUnavailable, 'held by another role'):
                self.enter([b'f|4242\n', answer])

    def test_a_malformed_holder_answer_is_a_command_error(self):
        for answer in (b'x\n', b'1|\n', b'1|1|1\n'):
            with self.subTest(answer=answer), self.assertRaises(CommandError):
                self.enter([b'f|4242\n', answer])

    def test_the_holder_query_reads_only_the_catalog(self):
        with self.assertRaises(LockBusy):
            self.enter([b'f|4242\n', b'1|1\n'])
        holder = self.statements[1].decode()
        for word in ('pg_catalog.pg_locks', 'pg_catalog.pg_stat_activity', 'session_user', "'advisory'",
                     "pg_catalog.hashtextextended('activation',0)", 'pg_catalog.current_database()', 'l.granted'):
            self.assertIn(word, holder)
        for word in ('public.', 'corpus_release', 'release_journal', 'auth_owner'):
            self.assertNotIn(word, holder)

    def test_a_free_lock_is_held(self):
        self.assertEqual(self.enter([b't|4242\n']), 'held')
        self.assertEqual(len(self.statements), 1)


if __name__ == '__main__':
    unittest.main()

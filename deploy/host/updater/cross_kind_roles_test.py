import json
import unittest
from unittest import mock

from updater import activation_reconcile_test as reconcile
from updater.database_guard_test import LAW_NAME, LawFixture
from updater.deploy_activation_reconcile import Records
from updater.deploy_activation_record import stamp
from updater.deploy_corpus_activate import Activation
from updater.deploy_corpus_database import Database
from updater.deploy_corpus_kind import FRAMEWORKS, LAW
from updater.deploy_corpus_lock import AdvisoryLock
from updater.deploy_release_target import Waiting
from updater.deploy_roles import Roles
from updater.frameworks_steps_test import StepsFixture
from updater.frameworks_verify_test import rules
from updater.test_user_support import fake_runner
from updater.user_command_test import installed, PREFIX


SPLIT_SECRET = 'PGPASSWORD=$(cat /run/secrets/frameworks_activator_db_password)'


def lock_args(db):
    process = mock.Mock()
    selector = mock.MagicMock()
    selector.__enter__.return_value.select.return_value = [(None, None)]
    with installed(), mock.patch('updater.deploy_corpus_lock.subprocess.Popen', return_value=process) as start, \
            mock.patch('updater.deploy_corpus_lock.selectors.DefaultSelector', return_value=selector), \
            mock.patch('updater.deploy_corpus_lock.os.read', return_value=b't|4242\n'):
        with AdvisoryLock(db):
            pass
    return start.call_args.args[0]


class SplitFrameworksFixture(StepsFixture):
    def setUp(self):
        super().setUp()
        self.host = self.db.host
        self.host.roles = Roles('split')
        self.db = Database(self.host, rules(), FRAMEWORKS)
        self.db.holder = mock.Mock()
        self.db.holder.poll.return_value = None
        self.db.backend = 77
        self.steps = FRAMEWORKS.steps(self.db)
        self.responses['owner'] = b'frameworks_activator\n'

    def logins(self):
        return [(args[args.index('-U') + 1], ' '.join(args)) for _, args, _ in self.calls if '-U' in args]


class SplitFrameworksClientTest(SplitFrameworksFixture, unittest.TestCase):
    def test_every_frameworks_client_uses_its_own_login_and_secret(self):
        self.steps.restore(self.row, '/synthetic/dump', 'image')
        self.steps.validate(self.row)
        self.steps.smoke(self.row, 'image')
        self.db.drop_database(self.name, 16400)
        self.db.clear_leftovers()
        logins = [(role, joined) for role, joined in self.logins() if role != 'auth_owner' and role != 'postgres']
        self.assertTrue(logins)
        for role, joined in logins:
            with self.subTest(command=joined[:80]):
                self.assertEqual(role, 'frameworks_activator')
                self.assertIn(SPLIT_SECRET, joined)
                self.assertNotIn('activator_db_password)', joined.replace('frameworks_activator_db_password)', ''))

    def test_frameworks_clients_refuse_law_and_auth_databases_before_a_process(self):
        for value in (LAW_NAME, 'auth', 'template1'):
            for action in (lambda: self.db.query('SELECT 1;', value),
                           lambda: self.host.restore_psql('frameworks', value, 'SELECT 1;')):
                with self.subTest(value=value):
                    self.calls.clear()
                    with self.assertRaises(ValueError):
                        action()
                    self.assertEqual(self.calls, [])

    def test_ownership_checks_name_the_frameworks_login(self):
        self.assertTrue(self.db.owned(self.name))
        self.responses['owner'] = b'activator\n'
        self.assertFalse(self.db.owned(self.name))

    def test_role_settings_and_catalog_check_name_the_frameworks_login(self):
        self.steps.check_catalog(self.row, 'image', False)
        text = self.sql('check')
        self.assertIn("'role frameworks_activator'", text)
        self.assertNotIn("'role activator'", text)
        self.assertIn('pg_catalog.pg_get_userbyid(s.setrole)', text)
        for login in ('frameworks_activator', 'corpus_reader', 'postgres'):
            self.assertIn("'" + login + "'", text)

    def test_restore_runs_as_the_frameworks_login(self):
        self.db.load(self.row, '/synthetic/dump', '/run/pgbackrest/corpus-x.list')
        args, _ = self.call('pg_restore')
        self.assertEqual(args[args.index('-U') + 1], 'frameworks_activator')
        self.assertIn('--no-comments', args)


PRIVATE = (('ALLOW_CONNECTIONS false', 'create-private'), ('ALLOW_CONNECTIONS true', 'open'),
           ('OWNER TO', 'handoff'), ('DROP DATABASE "', 'drop-private'))


class SplitCreateFixture(SplitFrameworksFixture):
    def setUp(self):
        super().setUp()
        self.responses.update(open=b'opened\n', handoff=b'handed\n')
        self.responses['create-private'] = b''
        self.responses['drop-private'] = b''
        original = self.host.runner

        @fake_runner
        def runner(args, **kwargs):
            text = (kwargs.get('input') or b'').decode()
            for marker, name in PRIVATE:
                if marker in text:
                    self.calls.append((name, args, kwargs))
                    if name in self.failures:
                        raise self.failures[name]
                    value = self.responses[name]
                    return value.pop(0) if isinstance(value, list) else value
            return original(args, **kwargs)
        self.host.runner = runner

    def existing(self, owner, oid=16400):
        self.responses['catalog'] = json.dumps({self.name: dict(oid=oid, owner=owner)}).encode()

    def assert_superuser_in_postgres(self, name):
        args, _ = self.call(name)
        self.assertIn('/usr/local/bin/postgres-admin.sh', args)
        self.assertEqual(args[args.index('-U') + 1], 'postgres')
        self.assertEqual(args[args.index('-d') + 1], 'postgres')


class SplitCreateTest(SplitCreateFixture, unittest.TestCase):
    def test_postgres_creates_privately_then_hands_off_as_the_last_privileged_step(self):
        self.steps.create(self.row)
        names = self.names()
        order = ['create-private', 'target-oid', 'open', 'configure', 'handoff', 'owner', 'effective']
        self.assertEqual([names.index(name) for name in order], sorted(names.index(name) for name in order))
        self.assertNotIn('createdb', names)
        self.assertEqual(names[-1], 'effective')
        target = '"' + self.name + '"'
        self.assert_superuser_in_postgres('create-private')
        self.assertIn('CREATE DATABASE ' + target + ' TEMPLATE template0 ALLOW_CONNECTIONS false;', self.sql('create-private'))
        self.assert_superuser_in_postgres('open')
        text = self.sql('open')
        self.assertLess(text.index('REVOKE ALL ON DATABASE ' + target + ' FROM PUBLIC;'),
                        text.index('ALTER DATABASE ' + target + ' ALLOW_CONNECTIONS true;'))
        self.assertIn("d.datname='" + self.name + "' AND d.oid=16400::pg_catalog.oid", text)
        self.assertIn("pg_catalog.pg_get_userbyid(d.datdba)='postgres'", text)
        self.assertIn("pg_catalog.pg_get_userbyid(d.datdba)='postgres'", self.sql('configure'))
        self.assert_superuser_in_postgres('handoff')
        self.assertIn('ALTER DATABASE ' + target + ' OWNER TO "frameworks_activator";', self.sql('handoff'))
        self.assertIn("d.oid=16400::pg_catalog.oid", self.sql('handoff'))
        self.assertIn("pg_catalog.pg_get_userbyid(d.datdba)='postgres'", self.sql('handoff'))
        self.assertIn("pg_catalog.pg_get_userbyid(d.datdba)='frameworks_activator'", self.sql('effective'))
        args, _ = self.call('effective')
        self.assertEqual(args[args.index('-U') + 1], 'frameworks_activator')

    def test_a_target_that_moved_identity_before_opening_or_handoff_is_refused(self):
        for name in ('open', 'handoff'):
            with self.subTest(step=name):
                self.calls.clear()
                self.responses[name] = b'target-identity-differs\n'
                with self.assertRaisesRegex(ValueError, '^activation target database identity changed$'):
                    self.steps.create(self.row)
                self.assertNotIn('effective', self.names())
                self.responses.update(open=b'opened\n', handoff=b'handed\n')

    def test_handoff_waits_while_the_target_has_client_connections(self):
        self.responses['connections'] = b't\n'
        with self.assertRaisesRegex(Waiting, 'activation target has connections'):
            self.steps.create(self.row)
        self.assertNotIn('handoff', self.names())

    def test_crash_before_the_oid_drops_only_a_closed_postgres_owned_target(self):
        del self.row['oid']
        self.existing('postgres')
        self.steps.create(dict(self.row, oid=None))
        self.assert_superuser_in_postgres('drop-private')
        text = self.sql('drop-private')
        self.assertIn('NOT d.datallowconn', text)
        self.assertIn("pg_catalog.pg_get_userbyid(d.datdba)='postgres'", text)
        self.assertIn('d.oid=16400::pg_catalog.oid', text)
        self.assertLess(self.names().index('drop-private'), self.names().index('create-private'))

    def test_recorded_postgres_owned_target_is_replaced_from_postgres(self):
        self.existing('postgres')
        self.steps.create(self.row)
        self.assertNotIn('NOT d.datallowconn', self.sql('drop-private'))
        self.assertLess(self.names().index('drop-private'), self.names().index('create-private'))

    def test_handed_off_target_is_dropped_by_its_restore_login(self):
        self.existing('frameworks_activator')
        self.steps.create(self.row)
        args, kwargs = self.call('drop')
        self.assertEqual(args[args.index('-U') + 1], 'frameworks_activator')
        self.assertIn('d.oid=16400::pg_catalog.oid', kwargs['input'].decode())
        self.assertNotIn('drop-private', self.names())

    def test_a_postgres_owned_target_that_survives_its_drop_waits(self):
        self.existing('postgres')
        self.responses['exists'] = b't\n'
        with self.assertRaisesRegex(Waiting, 'leftover database in use'):
            self.steps.create(self.row)
        self.assertNotIn('create-private', self.names())

    def test_foreign_owner_moved_oid_protection_or_connections_wait_without_a_drop(self):
        cases = (('activator', 16400, {}, 'activation target owner differs'),
                 ('corpus_reader', 16400, {}, 'activation target owner differs'),
                 ('postgres', 16999, {}, 'activation target identity differs'),
                 ('frameworks_activator', 16999, {}, 'activation target identity differs'),
                 ('postgres', 16400, dict(protected=json.dumps([self.name]).encode()), 'activation target is protected'),
                 ('postgres', 16400, dict(connections=b't\n'), 'activation target has connections'))
        original = dict(self.responses)
        for owner, oid, change, reason in cases:
            with self.subTest(owner=owner, oid=oid, reason=reason):
                self.calls.clear()
                self.responses = dict(original, **change)
                self.existing(owner, oid)
                with self.assertRaisesRegex(Waiting, '^' + reason + '$'):
                    self.steps.create(self.row)
                for name in ('drop', 'drop-private', 'create-private', 'configure', 'handoff'):
                    self.assertNotIn(name, self.names())


class SplitDiscardTest(SplitCreateFixture, unittest.TestCase):
    def test_abort_style_discard_drops_a_recorded_postgres_owned_target_from_postgres(self):
        self.db.discard(self.name, dict(oid=16400, owner='postgres'), 16400)
        self.assert_superuser_in_postgres('drop-private')
        self.assertNotIn('NOT d.datallowconn', self.sql('drop-private'))

    def test_discard_without_a_recorded_oid_requires_closed_connections(self):
        self.db.discard(self.name, dict(oid=16400, owner='postgres'), None)
        self.assertIn('NOT d.datallowconn', self.sql('drop-private'))

    def test_discard_never_touches_a_foreign_owner(self):
        with self.assertRaisesRegex(Waiting, '^activation target owner differs$'):
            self.db.discard(self.name, dict(oid=16400, owner='activator'), 16400)
        self.assertEqual(self.calls, [])

    def test_legacy_map_never_drops_from_postgres(self):
        self.host.roles = Roles('legacy')
        db = Database(self.host, rules(), FRAMEWORKS)
        db.holder, db.backend = self.db.holder, 77
        self.assertEqual(db.creators, ('activator',))
        with self.assertRaisesRegex(Waiting, '^activation target owner differs$'):
            db.discard(self.name, dict(oid=16400, owner='postgres'), 16400)
        self.assertNotIn('drop-private', self.names())


class SplitLockTest(SplitFrameworksFixture, unittest.TestCase):
    def test_split_lock_is_held_by_a_tagged_auth_owner_session(self):
        args = lock_args(self.db)
        self.assertEqual(args[:len(PREFIX) + 1], PREFIX + ['/usr/bin/podman'])
        joined = ' '.join(args)
        self.assertIn('PGPASSWORD=$(cat /run/secrets/auth_db_password)', joined)
        self.assertEqual(args[args.index('-U') + 1], 'auth_owner')
        self.assertEqual(args[args.index('-d') + 1], 'auth')
        self.assertIn('PGAPPNAME=trachuan-updater-lock', args)
        self.assertIn('idle_session_timeout=0', joined)

    def test_legacy_lock_is_unchanged(self):
        self.host.roles = Roles('legacy')
        args = lock_args(Database(self.host, rules(), FRAMEWORKS))
        self.assertEqual(args[:len(PREFIX) + 1], PREFIX + ['/usr/bin/podman'])
        self.assertEqual(args[args.index('-U') + 1], 'activator')
        self.assertIn('PGPASSWORD=$(cat /run/secrets/activator_db_password)', ' '.join(args))
        self.assertFalse(any(arg.startswith('PGAPPNAME=') for arg in args))


class SplitLawTest(LawFixture, unittest.TestCase):
    def test_law_keeps_activator_in_the_split_map(self):
        self.host.roles = Roles('split')
        db = Database(self.host, {'extensions': ['vector', 'ltree']}, LAW)
        self.assertEqual(db.role.name, 'activator')
        db.holder, db.backend = self.db.holder, 77
        db.query('SELECT 1;')
        args = self.calls[-1]
        self.assertEqual(args[args.index('-U') + 1], 'activator')
        with self.assertRaises(ValueError):
            db.query('SELECT 1;', 'frameworks_20990102')

    def test_split_provisioning_needs_both_restore_secrets(self):
        self.host.roles = Roles('split')
        self.assertTrue(self.host.provision_activator())
        checked = [args[-1] for args in self.calls if args[-3:-1] == ['test', '-r']]
        self.assertIn('/run/secrets/activator_db_password', checked)
        self.assertIn('/run/secrets/frameworks_activator_db_password', checked)

    def test_legacy_provisioning_checks_only_the_activator_secret(self):
        self.assertTrue(self.host.provision_activator())
        checked = [args[-1] for args in self.calls if args[-3:-1] == ['test', '-r']]
        self.assertNotIn('/run/secrets/frameworks_activator_db_password', checked)


class RecordOwnerTest(reconcile.Fixture):
    NAME = 'frameworks_20261118'

    def frameworks_records(self, mode):
        records = Records(self.root, FRAMEWORKS, self.state, lambda: self.now, self.notes.append)
        records.roles = Roles(mode)
        return records

    def test_active_frameworks_database_must_belong_to_the_mapped_login(self):
        for mode, owner, cleared in (('split', 'activator', True), ('split', 'frameworks_activator', False),
                                     ('legacy', 'activator', False), ('legacy', 'frameworks_activator', True)):
            with self.subTest(mode=mode, owner=owner):
                records = self.frameworks_records(mode)
                records.own.data = dict(version=1, active=dict(database=self.NAME, oid=100, manifest_hash='a' * 64,
                                                               dump_sha256=reconcile.DUMP),
                                        retired=[], operation=None, alerts={})
                records.check_active(records.own, {self.NAME: dict(oid=100, owner=owner)})
                self.assertEqual(records.own.data['active'] is None, cleared)

    def test_activation_syncs_the_database_map_into_the_records(self):
        records = self.frameworks_records('legacy')
        database = mock.Mock(roles=Roles('split'))
        database.role = Roles('split').restore('frameworks')
        engine = Activation(database, FRAMEWORKS, records)
        self.assertEqual(records.roles.mode, 'split')
        self.assertEqual(engine.owner, 'frameworks_activator')

    def test_retained_choice_and_abort_use_the_mapped_owner(self):
        records = self.frameworks_records('split')
        database = mock.Mock(roles=Roles('split'))
        database.role = Roles('split').restore('frameworks')
        database.connections.return_value = False
        database.creators = ('frameworks_activator', 'postgres')
        engine = Activation(database, FRAMEWORKS, records)
        records.own.data = dict(version=1, active=None, operation=None, alerts={},
                                retired=[dict(database=self.NAME, oid=90, dump_sha256=reconcile.DUMP,
                                              retired_at=stamp(self.now))])
        manifest = dict(database=self.NAME, dump=dict(sha256=reconcile.DUMP), previous=None)
        catalog = {self.NAME: dict(oid=90, owner='frameworks_activator')}
        self.assertEqual(engine.choose(manifest, 'frameworks_20261116', catalog), ('retained', 90))
        catalog = {self.NAME: dict(oid=90, owner='activator')}
        with self.assertRaises(Exception):
            engine.choose(manifest, 'frameworks_20261116', catalog)

    def test_new_choice_accepts_only_a_leftover_the_map_can_replace(self):
        records = self.frameworks_records('split')
        database = mock.Mock(roles=Roles('split'), creators=('frameworks_activator', 'postgres'))
        database.role = Roles('split').restore('frameworks')
        database.connections.return_value = False
        engine = Activation(database, FRAMEWORKS, records)
        records.own.data = dict(version=1, active=None, operation=None, alerts={}, retired=[])
        manifest = dict(database=self.NAME, dump=dict(sha256=reconcile.DUMP), previous=None)
        for owner in ('postgres', 'frameworks_activator'):
            with self.subTest(owner=owner):
                self.assertEqual(engine.choose(manifest, None, {self.NAME: dict(oid=5, owner=owner)}), ('new', None))
        for owner in ('activator', 'corpus_reader', 'auth_owner'):
            with self.subTest(owner=owner), self.assertRaisesRegex(ValueError, 'target already exists'):
                engine.choose(manifest, None, {self.NAME: dict(oid=5, owner=owner)})


if __name__ == '__main__':
    unittest.main()

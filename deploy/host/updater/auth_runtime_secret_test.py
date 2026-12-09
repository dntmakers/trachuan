import json
from pathlib import Path
import unittest

from updater import secrets_test as fixture
from updater.deploy_secret_scope import ingress_scope
from updater.deploy_secrets import derived
from updater.deploy_secrets_runtime import InvalidPassword, PASSWORDS, password_form
from updater.deploy_secrets_state import SecretsState
from updater.deploy_vault import names

PASSWORD = 'auth_runtime_db_password'
URL = 'auth_runtime_database_url'
OWNER_URL = 'auth_owner_database_url'
SYNTHETIC = b'synthetic-runtime:/?#@ %'
ENCODED = b'synthetic-runtime%3A%2F%3F%23%40%20%25'
BAD_FORMS = (b'', b'a' * 1025, b'line\nbreak', b'carriage\rreturn', b'nul\0byte', b'\xff\xfe', b'trailing\n')


class RuntimeSecretFixture(fixture.SecretsFixture):
    def setUp(self):
        super().setUp()
        self.rules['secrets'].append(PASSWORD)
        self.values[PASSWORD] = SYNTHETIC

    def creates(self):
        return [args[-2] for args, _, _ in self.secret_calls if args[:3] == ['podman', 'secret', 'create']]

    def fetched(self):
        return [args[-1] for args, _, _ in self.secret_calls if any('deploy_vault.py' in arg for arg in args)]

    def written(self):
        found = b''
        for path in self.paths.state.rglob('*'):
            if path.is_file():
                found += path.read_bytes()
        for path in (self.paths.result, self.paths.result.with_name('secrets.json'), self.paths.log):
            if path.exists():
                found += path.read_bytes()
        return found


class PasswordFormTest(unittest.TestCase):
    def test_every_url_source_password_is_checked_and_no_other_name(self):
        self.assertEqual(set(PASSWORDS), {'auth_db_password', 'corpus_reader_password', 'auth_admin_portal_db_password', PASSWORD})

    def test_accepts_one_to_1024_bytes_of_utf8_without_nul_cr_or_lf(self):
        for value in (b'a', b'a' * 1024, 'mậ t khẩu'.encode(), SYNTHETIC, b' leading and trailing '):
            with self.subTest(size=len(value)):
                self.assertEqual(password_form(value), value)

    def test_refuses_every_other_form_without_echoing_it(self):
        for value in BAD_FORMS + (None, 'text', 7):
            with self.subTest(value=repr(value)[:20]):
                with self.assertRaises(InvalidPassword) as error:
                    password_form(value)
                self.assertEqual(str(error.exception), 'invalid password form')

    def test_unicode_two_byte_boundary_counts_bytes(self):
        self.assertEqual(password_form('ậ'.encode() * 341), 'ậ'.encode() * 341)
        with self.assertRaises(InvalidPassword):
            password_form('ậ'.encode() * 342)


class RuntimeSecretContractTest(unittest.TestCase):
    def test_vault_allowlist_names_the_runtime_password(self):
        self.assertIn(PASSWORD, names())

    def test_signed_policy_lists_exactly_the_fetchable_secrets(self):
        policy = json.loads((Path(__file__).parents[1] / 'deploy-policy.json').read_text())
        self.assertEqual(set(policy['secrets']), set(names()))
        self.assertEqual(len(policy['secrets']), len(set(policy['secrets'])))

    def test_the_secrets_phase_derives_no_runtime_or_owner_url(self):
        self.assertEqual(derived(PASSWORD, SYNTHETIC), {})
        self.assertEqual(set(derived('auth_db_password', b'x')), {'server_auth_database_url'})

    def test_no_state_file_may_record_the_runtime_password(self):
        with self.assertRaises(ValueError):
            from updater.deploy_secrets_state import loaded
            loaded('secrets-state.json', json.dumps(dict(versions={PASSWORD: 1}, pending={}, last_success_at=None, held=False)).encode())
        for field in ('versions', 'pending'):
            for filename in ('secrets-state.json', 'portal-secrets-state.json', 'connector-secrets-state.json'):
                data = dict(versions={}, pending={}, last_success_at=None, held=False)
                data[field] = {PASSWORD: 1}
                with self.subTest(file=filename, field=field), self.assertRaises(ValueError):
                    from updater.deploy_secrets_state import loaded
                    loaded(filename, json.dumps(data).encode())


class RuntimeSecretReconcileTest(RuntimeSecretFixture, unittest.TestCase):
    def test_the_normal_reconcile_never_fetches_or_records_the_runtime_password(self):
        self.assertTrue(self.reconcile.run(force=True))
        self.assertNotIn(PASSWORD, self.fetched())
        self.assertNotIn(PASSWORD, self.installed)
        self.assertNotIn(URL, self.installed)
        self.assertNotIn(PASSWORD, self.secret_state().data['versions'])
        self.assertNotIn(PASSWORD.encode(), (self.paths.state / 'secrets-state.json').read_bytes())
        self.assertEqual(self.creates(), [])

    def test_the_fallback_names_for_a_closing_failure_exclude_the_runtime_password(self):
        self.reconcile.data = None
        self.assertNotIn(PASSWORD, self.reconcile.default_names())

    def test_a_vault_outage_for_the_runtime_password_never_affects_the_timer_run(self):
        self.vault_error = PASSWORD
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'current')

    def test_a_url_source_password_that_fails_the_form_check_is_a_fetch_failure(self):
        sources = ('auth_db_password', 'corpus_reader_password')
        for name in sources:
            for bad in BAD_FORMS:
                with self.subTest(name=name, value=repr(bad)[:12]):
                    self.setUp()
                    self.reconcile.data['versions'] = dict(self.versions, **{PASSWORD: 1})
                    del self.reconcile.data['versions'][PASSWORD]
                    self.reconcile.storage.save()
                    self.values[name] = bad
                    self.versions[name] = 2
                    before = dict(self.installed)
                    self.assertTrue(self.reconcile.run(force=True))
                    self.assertTrue(self.reconcile.failed)
                    self.assertEqual(self.installed, before)
                    self.assertEqual(self.creates(), [])
                    self.assertEqual(self.restarts(), [])
                    result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
                    self.assertEqual((result['status'], result['kind']), ('failed', 'vault'))
                    self.assertEqual(result['message'], name + ': InvalidPasswordForm')
                    self.assertNotIn(bad if len(bad) > 3 else b'\0not-present\0', self.written())

    def test_other_reconcile_failures_keep_their_own_code(self):
        self.values['smtp_password'] = b''
        self.versions['smtp_password'] = 2
        self.assertTrue(self.reconcile.run(force=True))
        result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual(result['message'], 'smtp_password: ReconcileError')

    def test_the_portal_password_is_checked_in_its_private_partition(self):
        self.portal()
        self.values['auth_admin_portal_db_password'] = b'bad\npassword'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertNotIn('auth_admin_portal_db_password', self.installed)
        self.assertNotIn(b'bad\npassword', self.written())
        self.assertIn(b'auth_admin_portal_db_password: InvalidPasswordForm',
                      self.paths.result.with_name('secrets.json').read_bytes())

    def test_secrets_that_are_not_url_sources_keep_any_bytes(self):
        self.values['account_keys'] = b'first\nsecond\n'
        self.values['smtp_password'] = b''.join(bytes([i]) for i in range(1, 40))
        self.versions['account_keys'] = self.versions['smtp_password'] = 2
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.installed['account_keys'], b'first\nsecond\n')


class RecreateTest(RuntimeSecretFixture, unittest.TestCase):
    def consume(self):
        migrate = self.paths.quadlet / 'trachuan-migrate.container'
        migrate.write_text(migrate.read_text().replace('Secret=server_auth_database_url,type=env', 'Secret=' + OWNER_URL + ',type=env'))
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace('[Container]\n', '[Container]\nSecret=' + URL + ',type=env,target=U\n', 1))
        self.installed[PASSWORD] = SYNTHETIC

    def position(self, predicate):
        return next(index for index, (args, _, _) in enumerate(self.secret_calls) if predicate(args))

    def test_an_owner_password_rotation_rewrites_the_owner_url_before_the_migrate_unit(self):
        self.consume()
        self.changed('auth_db_password')
        self.values['auth_db_password'] = b'synthetic-rotated-owner'
        self.assertTrue(self.reconcile.run())
        owner = self.position(lambda args: args[:3] == ['podman', 'secret', 'create'] and args[-2] == OWNER_URL)
        unit = self.position(lambda args: args[-1:] == ['trachuan-migrate.service'] and 'start' in args)
        runtime = self.position(lambda args: args[:3] == ['podman', 'secret', 'create'] and args[-2] == URL)
        self.assertLess(owner, unit)
        self.assertLess(unit, runtime)
        self.assertEqual(self.installed[OWNER_URL], b'postgres://auth_owner:synthetic-rotated-owner@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256')
        self.assertEqual(self.secret_state().data['versions'].get(PASSWORD), None)
        self.assertEqual(self.secret_state().data['pending'], {})

    def test_an_ordinary_public_rotation_serves_with_a_matching_runtime_url(self):
        self.consume()
        self.changed()
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.installed[URL], b'postgres://auth_runtime:' + ENCODED + b'@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256')
        self.assertTrue(any('trachuan-server.service' in args for args in self.restarts()))
        self.assertLess(self.position(lambda args: args[:3] == ['podman', 'secret', 'create'] and args[-2] == URL),
                        self.position(lambda args: 'start' in args and 'trachuan-server.service' in args))

    def test_an_interrupted_recreate_stays_pending_and_the_next_run_repeats_the_migration(self):
        self.consume()
        self.changed('auth_db_password')
        self.values['auth_db_password'] = b'synthetic-rotated-owner'
        self.fail_create = URL
        self.assertFalse(self.reconcile.run())
        self.assertIn('auth_db_password', self.secret_state().data['pending'])
        self.assertTrue(self.paths.hold.exists())
        self.fail_create = None
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.secret_state().data['pending'], {})
        self.assertIn(URL, self.installed)

    def test_a_recreate_on_a1_hosts_never_reads_a_runtime_password(self):
        self.installed[PASSWORD] = b'bad\npassword'
        self.changed()
        self.assertTrue(self.reconcile.run())
        self.assertFalse(any(args[:3] == ['podman', 'secret', 'inspect'] and args[-1] == PASSWORD
                             for args, _, _ in self.secret_calls))
        self.assertNotIn(URL, self.installed)


class RuntimeSecretScopeTest(RuntimeSecretFixture, unittest.TestCase):
    def declare(self, unit, url):
        path = self.paths.quadlet / ('trachuan-' + unit + '.container')
        path.write_text(path.read_text().replace('[Container]\n', '[Container]\nSecret=' + url + ',type=env,target=X\n', 1))

    def test_unconsumed_runtime_password_never_closes_ingress(self):
        self.assertEqual(ingress_scope(self.paths.quadlet, {PASSWORD}), 'none')

    def test_a_unit_declaring_the_runtime_url_makes_its_password_public(self):
        self.declare('server', URL)
        self.assertEqual(ingress_scope(self.paths.quadlet, {PASSWORD}), 'public')

    def test_a_unit_declaring_the_owner_url_makes_the_owner_password_public(self):
        migrate = self.paths.quadlet / 'trachuan-migrate.container'
        migrate.write_text(migrate.read_text().replace('Secret=server_auth_database_url,type=env', 'Secret=' + OWNER_URL + ',type=env'))
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace('Secret=server_auth_database_url,type=env,target=SERVER_AUTH_DATABASE_URL\n', ''))
        for path in self.paths.quadlet.glob('*.container'):
            if path.name != 'trachuan-postgres.container':
                path.write_text('\n'.join(line for line in path.read_text().splitlines() if 'auth_db_password' not in line) + '\n')
        postgres = self.paths.quadlet / 'trachuan-postgres.container'
        postgres.write_text('\n'.join(line for line in postgres.read_text().splitlines() if 'auth_db_password' not in line) + '\n')
        self.assertEqual(ingress_scope(self.paths.quadlet, {'auth_db_password'}), 'public')

    def test_the_state_file_membership_excludes_the_runtime_password(self):
        state = SecretsState(self.paths.state / 'secrets-state.json')
        state.data['pending'][PASSWORD] = 1
        with self.assertRaises(ValueError):
            state.save()


if __name__ == '__main__':
    unittest.main()

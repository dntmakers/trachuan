import shutil
import unittest
from unittest import mock

from updater import secret_presence_test as presence
from updater.deploy_activate import Activator
from updater.deploy_io import CommandError
from updater.deploy_secrets import Secrets
from updater.deploy_state import State

PASSWORD = 'auth_runtime_db_password'
URL = 'auth_runtime_database_url'
OWNER_URL = 'auth_owner_database_url'
SYNTHETIC = b'synthetic-runtime:/?#@ %'
CONSUMING = {'quadlet/trachuan-server.container': (
    b'[Container]\nSecret=server_auth_database_url,type=env,target=D\nSecret=auth_runtime_database_url,type=env,target=U\n'
    b'[Service]\nRestart=on-failure\n')}


class AdmitCase(presence.SecretPresenceTest):
    def setUp(self):
        super().setUp()
        self.app.rules['secrets'].append(PASSWORD)
        self.values[PASSWORD] = SYNTHETIC
        self.versions[PASSWORD] = 1
        self.installed[PASSWORD] = b'synthetic-old-runtime'
        self.signed_current()
        shutil.rmtree(self.paths.state / 'presence-16')
        self.target = self.with_units(16, dict(presence.UNITS, **CONSUMING))
        self.app.registry.fetch.return_value = self.target.directory
        self.secret_calls.clear()

    def runtime_fetches(self):
        return [args for args, _, _ in self.secret_calls if any('deploy_vault.py' in arg for arg in args) and args[-1] == PASSWORD]

    def assert_no_value(self):
        for path in (self.paths.result, self.paths.result.with_name('secrets.json'), self.paths.log, self.state.path,
                     self.paths.state / 'secrets-state.json'):
            if path.exists():
                for value in (SYNTHETIC, b'synthetic-old-runtime', b'postgres://auth_runtime:'):
                    self.assertNotIn(value, path.read_bytes())
        for args, _, _ in self.secret_calls:
            self.assertNotIn(SYNTHETIC, ' '.join(args).encode())

    def refused(self, message):
        self.assertEqual(self.app.run(), 1)
        state = State(self.state.path)
        self.assertEqual(state.data['active'], self.old.hash)
        self.assertIsNone(state.data['journal'])
        self.assertEqual(self.result()[:3], ('failed', 'secrets', message))
        self.assertEqual(self.changes(), [])
        self.assertEqual(State(self.state.path).data['accepted']['image']['16'], {'hash': self.target.hash, 'status': 'pending'})
        self.assert_no_value()


for _name in dir(presence.SecretPresenceTest):
    if _name.startswith('test_'):
        setattr(AdmitCase, _name, None)


class ForwardTest(AdmitCase):
    def test_a_consuming_candidate_reads_the_current_vault_version_and_writes_the_podman_password(self):
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(len(self.runtime_fetches()), 1)
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)
        fetch = next(args for args in self.runtime_fetches())
        self.assertEqual(fetch[-1], PASSWORD)
        self.assert_no_value()

    def test_no_state_file_records_the_password_or_its_version(self):
        self.assertEqual(self.app.run(), 0)
        for path in self.paths.state.glob('*secrets-state.json'):
            self.assertNotIn(PASSWORD.encode(), path.read_bytes())

    def test_the_password_is_written_before_the_journal_opens(self):
        self.app.run()
        written = next(i for i, (args, _, _) in enumerate(self.secret_calls) if args[-2:] == [PASSWORD, '-'])
        first_change = next(i for i, (args, _, _) in enumerate(self.secret_calls) if self.change(args))
        self.assertLess(written, first_change)

    def test_unchanged_bytes_are_not_written_again(self):
        self.installed[PASSWORD] = SYNTHETIC
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(any(args[-2:] == [PASSWORD, '-'] for args, _, _ in self.secret_calls))

    def test_a_candidate_that_does_not_consume_the_login_never_fetches_it(self):
        plain = self.with_units(17)
        self.app.registry.fetch.return_value = plain.directory
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.runtime_fetches(), [])
        self.assertEqual(self.installed[PASSWORD], b'synthetic-old-runtime')

    def test_a_candidate_naming_only_the_owner_url_never_fetches_the_runtime_password(self):
        owner = self.with_units(17, dict(presence.UNITS, **{'quadlet/trachuan-migrate.container': (
            b'[Container]\nSecret=auth_owner_database_url,type=env,target=U\n')}))
        self.app.registry.fetch.return_value = owner.directory
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.runtime_fetches(), [])

    def test_vault_unreadable_refuses_before_the_journal_even_with_a_podman_password(self):
        self.vault_error = PASSWORD
        self.refused('secret unreadable: ' + PASSWORD)
        self.assertEqual(self.installed[PASSWORD], b'synthetic-old-runtime')

    def test_the_refusal_repeats_on_every_timer_run_and_recovers_when_vault_does(self):
        self.vault_error = PASSWORD
        self.refused('secret unreadable: ' + PASSWORD)
        self.refused('secret unreadable: ' + PASSWORD)
        self.vault_error = None
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)

    def test_every_invalid_vault_value_is_refused_before_any_write(self):
        for bad in (b'', b'a' * 1025, b'line\nbreak', b'carriage\rreturn', b'nul\0byte', b'\xff\xfe'):
            with self.subTest(value=repr(bad)[:14]):
                self.setUp()
                self.values[PASSWORD] = bad
                self.refused('secret invalid: ' + PASSWORD)
                self.assertEqual(self.installed[PASSWORD], b'synthetic-old-runtime')

    def test_a_policy_without_the_name_refuses_the_consuming_candidate(self):
        self.app.rules['secrets'].remove(PASSWORD)
        self.refused('secret missing: ' + PASSWORD)

    def test_a_present_password_that_cannot_be_read_is_replaced_from_vault(self):
        self.installed[PASSWORD] = b'\xff\xfe'
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)
        self.assert_no_value()

    def test_a_podman_read_failure_for_the_present_password_is_replaced_from_vault(self):
        real = self.app.host.secret_value
        def unreadable(name):
            if name == PASSWORD and self.installed[PASSWORD] != SYNTHETIC:
                raise CommandError('podman could not read it', returncode=125)
            return real(name)
        with mock.patch.object(self.app.host, 'secret_value', side_effect=unreadable):
            self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)

    def test_a_replacement_that_also_fails_still_refuses(self):
        self.installed[PASSWORD] = b'\xff\xfe'
        self.fail_create = PASSWORD
        self.refused('secret unreadable: ' + PASSWORD)

    def test_a_failed_podman_write_refuses(self):
        self.fail_create = PASSWORD
        self.refused('secret unreadable: ' + PASSWORD)

    def test_an_absent_podman_password_is_created_from_the_current_vault_version(self):
        del self.installed[PASSWORD]
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)

    def test_admit_alone_is_idempotent(self):
        phase = Secrets(self.state, self.host, self.app.rules)
        self.assertIsNone(phase.admit(self.target.files))
        self.secret_calls.clear()
        self.assertIsNone(phase.admit(self.target.files))
        self.assertFalse(any(args[:3] == ['podman', 'secret', 'create'] for args, _, _ in self.secret_calls))


class RollbackTest(AdmitCase):
    def rollback_to_consuming(self):
        previous = self.with_units(13, dict(presence.UNITS, **CONSUMING))
        self.state = State.bootstrap(self.state.path, previous.hash, 13, 7, previous.manifest['host_bundle']['sha256'])
        self.store.retain(previous)
        self.state.accept('image', self.new.hash, 15)
        Activator(self.state, self.store, self.host).activate(self.new)
        self.rollback_artifact(self.new.hash, previous.hash)
        self.secret_calls.clear()
        return previous

    def test_a_target_that_consumes_the_login_uses_the_present_password_and_never_fetches(self):
        self.installed[PASSWORD] = SYNTHETIC
        self.rollback_to_consuming()
        self.app.run()
        self.assertEqual(self.result()[:3], ('ok', 'rollback', 'authorized rollback activated'))
        self.assertEqual(self.runtime_fetches(), [])
        self.assertEqual(self.installed[PASSWORD], SYNTHETIC)

    def test_a_rollback_succeeds_while_the_runtime_secret_is_unreadable_in_vault(self):
        self.installed[PASSWORD] = SYNTHETIC
        self.vault_error = PASSWORD
        self.rollback_to_consuming()
        self.app.run()
        self.assertEqual(self.result()[:3], ('ok', 'rollback', 'authorized rollback activated'))

    def test_a_missing_present_password_refuses_the_rollback_by_the_source_name(self):
        del self.installed[PASSWORD]
        self.rollback_to_consuming()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()[1:3], ('secrets', 'secret missing: ' + PASSWORD))
        self.assertEqual(self.changes(), [])

    def test_an_invalid_present_password_refuses_the_rollback(self):
        self.installed[PASSWORD] = b'bad\npassword'
        self.rollback_to_consuming()
        self.assertEqual(self.app.run(), 1)
        self.assertEqual(self.result()[1:3], ('secrets', 'secret invalid: ' + PASSWORD))
        self.assertEqual(self.changes(), [])

    def test_the_urls_a_target_declares_count_as_present_when_their_source_is_valid(self):
        phase = Secrets(self.state, self.host, self.app.rules)
        both = dict(presence.UNITS, **{'quadlet/trachuan-server.container': (
            b'[Container]\nSecret=auth_runtime_database_url,type=env,target=U\nSecret=auth_owner_database_url,type=env,target=O\n')})
        files = self.with_units(18, both).files
        self.installed[PASSWORD] = SYNTHETIC
        self.assertNotIn(URL, self.installed)
        self.assertNotIn(OWNER_URL, self.installed)
        self.assertIsNone(phase.missing(files))
        del self.installed['auth_db_password']
        self.assertEqual(phase.missing(files), 'auth_db_password')
        self.assertEqual(phase.reason, 'missing')

    def test_reports_use_the_source_password_name_for_every_failure(self):
        phase = Secrets(self.state, self.host, self.app.rules)
        files = self.target.files
        for value, reason in ((None, 'missing'), (b'bad\nvalue', 'invalid')):
            with self.subTest(reason=reason):
                if value is None:
                    self.installed.pop(PASSWORD, None)
                else:
                    self.installed[PASSWORD] = value
                self.assertEqual(phase.missing(files), PASSWORD)
                self.assertEqual(phase.reason, reason)

    def test_a1_and_b_hosts_with_no_runtime_secret_activate_a_plain_candidate(self):
        del self.installed[PASSWORD]
        plain = self.with_units(17)
        self.app.registry.fetch.return_value = plain.directory
        self.assertEqual(self.app.run(), 0)
        self.assertNotIn(PASSWORD, self.installed)


if __name__ == '__main__':
    unittest.main()

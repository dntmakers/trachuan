from updater.test_user_support import fake_runner
import base64
import json
import os
from pathlib import Path
import shutil
from unittest import mock
import unittest

from updater import activation_test as fixture
from updater.deploy_io import CommandError
from updater.deploy_state import State
from updater.deploy_secrets_state import SecretsState
from updater.deploy_secrets import Secrets, consumers


class SecretsFixture(fixture.ActivationFixture):
    def setUp(self):
        super().setUp()
        self.rules['vault_id'] = 'ocid1.vault.oc1.ap-singapore-1.synthetic'
        self.rules['region'] = 'ap-singapore-1'
        self.rules['secrets'] = ['google_client_secret', 'smtp_username', 'smtp_password',
                                'account_keys', 'server_frameworks_key', 'postgres_password',
                                'auth_db_password', 'corpus_reader_password', 'activator_db_password',
                                'backup_s3_key', 'backup_s3_key_secret']
        self.values = {name: b'synthetic-' + name.encode() for name in self.rules['secrets']}
        self.values['auth_db_password'] = b'synthetic:/?#@ %'
        self.versions = dict.fromkeys(self.values, 1)
        self.installed = dict(self.values, server_auth_database_url=b'existing-url',
                              server_corpus_database_url=b'existing-corpus-url')
        self.vault_error = None
        self.fail_create = None
        self.secret_calls = []
        for path in (Path(__file__).parents[1] / 'quadlet').glob('*.container'):
            self.paths.quadlet.joinpath(path.name).write_bytes(path.read_bytes())
        self.host.runner = self.secret_runner
        def candidate():
            from types import SimpleNamespace
            files = {'quadlet/' + path.name: path.read_bytes() for path in self.paths.quadlet.glob('*.container')}
            return SimpleNamespace(files=files, manifest={'images': {}, 'upstream': {}})
        self.host.installed_candidate = candidate
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: 10000)

    @fake_runner
    def secret_runner(self, args, input=None, **kwargs):
        self.secret_calls.append((args, input, kwargs))
        if len(args) > 2 and Path(args[2]).name == 'deploy_vault.py':
            name = args[-1]
            if name == self.vault_error:
                raise CommandError('synthetic secret value must not escape', code='NotAuthorizedOrNotFound')
            return name.encode() + b'\0' + str(self.versions[name]).encode() + b'\0' + base64.b64encode(self.values[name]) + b'\0'
        if args[:3] == ['podman', 'secret', 'exists']:
            if args[-1] not in self.installed:
                raise CommandError('missing', returncode=1)
            return b''
        if args[:3] == ['podman', 'container', 'exists']:
            raise CommandError('missing', returncode=1)
        if args[:3] == ['podman', 'secret', 'inspect']:
            value = self.installed[args[-1]]
            if '--format' in args:
                return value + b'\n'
            return json.dumps([{'SecretData': value.decode('utf-8')}]).encode() + b'\n'
        if args[:3] == ['podman', 'secret', 'create']:
            if args[-2] == self.fail_create:
                raise CommandError('synthetic secret value must not escape')
            self.installed[args[-2]] = input
            return b'synthetic-id\n'
        return self.runner(args, input=input, **kwargs)

    def trust(self):
        self.paths.trusted_owner = os.getuid()
        self.paths.trusted_group = self.paths.root.stat().st_gid
        self.paths.libexec.mkdir(parents=True, exist_ok=True)
        self.paths.libexec.chmod(0o755)
        shutil.copyfile(Path(__file__).parents[1] / 'ingress-hold.py', self.paths.libexec / 'ingress-hold.py')
        (self.paths.libexec / 'ingress-hold.py').chmod(0o755)
        (self.paths.holds_state / 'holds').mkdir(parents=True, exist_ok=True)
        (self.paths.holds_state / 'holds').chmod(0o755)
        self.paths.holds_lock.parent.mkdir(parents=True, exist_ok=True)

    def portal(self, consumed=False):
        self.trust()
        names = ['auth_admin_portal_db_password', 'server_admin_owner_email']
        self.rules['secrets'].extend(names)
        self.values.update(auth_admin_portal_db_password=b'synthetic-portal:/?', server_admin_owner_email=b'owner@example.test')
        self.versions.update(dict.fromkeys(names, 1))
        self.order = []
        self.provision_error = None
        def provision(allowed):
            self.order.append(('provision', allowed, 'auth_admin_portal_db_password' in self.installed,
                               'auth_admin_portal_database_url' in self.installed))
            if self.provision_error:
                raise self.provision_error
        patch = mock.patch.object(self.host, 'provision_admin_portal', side_effect=provision)
        patch.start()
        self.addCleanup(patch.stop)
        if consumed:
            server = self.paths.quadlet / 'trachuan-server.container'
            server.write_text(server.read_text().replace(
                '[Container]\n', '[Container]\nSecret=auth_admin_portal_database_url,type=env,target=SERVER_ADMIN_AUTH_DATABASE_URL\n', 1))

    def secrets_status(self):
        return json.loads(self.paths.result.with_name('secrets.json').read_bytes())['status']

    def private_state(self, scope):
        return SecretsState(self.paths.state / (scope + '-secrets-state.json'))

    def marker(self, scope):
        return self.paths.holds_state / 'holds' / (scope + '-secret-hold')

    def versions_recorded(self):
        return self.secret_state().data['versions']

    def secret_state(self):
        return SecretsState(self.paths.state / 'secrets-state.json')

    def changed(self, name='google_client_secret'):
        self.reconcile.data['versions'] = dict(self.versions)
        self.reconcile.storage.save()
        self.versions[name] = 2

    def restarts(self):
        return [args for args, _, _ in self.secret_calls if 'systemctl' in args]

    def assert_safe(self):
        for path in (self.paths.result, self.paths.result.with_name('secrets.json'), self.paths.log, self.state.path,
                     self.paths.state / 'secrets-state.json'):
            if path.exists():
                for value in self.values.values():
                    self.assertNotIn(value, path.read_bytes())
                self.assertNotIn(b'synthetic secret value must not escape', path.read_bytes())
        for args, _, _ in self.secret_calls:
            for value in self.values.values():
                self.assertNotIn(value, ' '.join(args).encode())


class SecretsTest(SecretsFixture, unittest.TestCase):
    def test_portal_password_derives_scram_only_url(self):
        from updater.deploy_secrets import derived
        self.assertEqual(derived('auth_admin_portal_db_password', b'synthetic:/?#@ %'), {
            'auth_admin_portal_database_url': b'postgres://auth_admin_portal:synthetic%3A%2F%3F%23%40%20%25@127.0.0.1:5432/auth?sslmode=disable&require_auth=scram-sha-256',
        })

    def test_private_secret_scope_tracks_rendered_consumers(self):
        from updater.deploy_secret_scope import ingress_scope
        portal = {'auth_admin_portal_db_password'}
        connector = {'cloudflared_tunnel_token'}
        self.assertEqual(ingress_scope(self.paths.quadlet, portal), 'portal')
        self.assertEqual(ingress_scope(self.paths.quadlet, connector), 'connector')
        postgres = self.paths.quadlet / 'trachuan-postgres.container'
        postgres.write_text('\n'.join(line for line in postgres.read_text().splitlines()
                                      if not line.startswith('Secret=activator_db_password,')))
        self.assertEqual(ingress_scope(self.paths.quadlet, {'activator_db_password'}), 'none')
        self.paths.quadlet.joinpath('trachuan-server.container').write_text(
            '[Container]\nSecret=auth_admin_portal_database_url,type=env,target=URL\n')
        self.assertEqual(ingress_scope(self.paths.quadlet, portal), 'public')

    def test_scope_rejects_rendered_unit_that_disagrees_with_signed_candidate(self):
        from types import SimpleNamespace
        from updater.deploy_secret_scope import ingress_scope
        files = {'quadlet/' + path.name: path.read_bytes() for path in self.paths.quadlet.glob('*.container')}
        candidate = SimpleNamespace(files=files, manifest={'images': {}, 'upstream': {}})
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text() + '\nSecret=auth_admin_portal_database_url,type=env,target=X\n')
        with self.assertRaises(ValueError):
            ingress_scope(self.paths.quadlet, {'auth_admin_portal_db_password'}, candidate)

    def test_missing_portal_secret_does_not_block_public_rotation(self):
        self.rules['secrets'].extend(['auth_admin_portal_db_password', 'server_admin_owner_email'])
        self.values.update(auth_admin_portal_db_password=b'portal-password', server_admin_owner_email=b'owner@example.test')
        self.versions.update(auth_admin_portal_db_password=1, server_admin_owner_email=1)
        self.vault_error = 'auth_admin_portal_db_password'
        self.installed['google_client_secret'] = b'old-public-value'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.installed['google_client_secret'], self.values['google_client_secret'])
        self.assertFalse((self.paths.state / 'portal-secrets-state.json').exists())
        self.assertNotIn('auth_admin_portal_db_password', self.installed)
        self.assertNotIn('server_admin_owner_email', self.installed)

    def test_adoption_equal_records_without_restart_or_replacement(self):
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.versions_recorded(), self.versions)
        self.assertEqual(self.restarts(), [])
        self.assertFalse(any('create' in args for args, _, _ in self.secret_calls))

    def test_adoption_reads_json_without_template_newline(self):
        name = 'google_client_secret'
        value = self.values[name]
        self.assertFalse(value.endswith(b'\n'))
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.versions_recorded()[name], self.versions[name])
        self.assertEqual(self.restarts(), [])
        inspect = [args for args, _, _ in self.secret_calls if args[:3] == ['podman', 'secret', 'inspect']]
        self.assertTrue(inspect)
        self.assertTrue(all(args == ['podman', 'secret', 'inspect', '--showsecret', args[-1]] for args in inspect))
        self.assertEqual(json.loads(self.secret_runner(inspect[0]))[0]['SecretData'].encode(), value)
        self.assertEqual(self.secret_runner(['podman', 'secret', 'inspect', '--showsecret',
                                             '--format', '{{.SecretData}}', name]), value + b'\n')

    def test_adoption_preserves_account_key_whitespace_exactly(self):
        name = 'account_keys'
        value = b' synthetic-account-key\n'
        self.values[name] = value
        self.installed[name] = value
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.restarts(), [])
        self.assertEqual(self.installed[name], value)
        self.assert_safe()

    def test_adoption_replaces_extra_or_missing_newlines(self):
        name = 'account_keys'
        for current, installed in ((b'synthetic-key', b'synthetic-key\n'),
                                   (b'synthetic-key\n', b'synthetic-key')):
            with self.subTest(newline=current.endswith(b'\n')):
                self.setUp()
                self.values[name] = current
                self.installed[name] = installed
                self.assertTrue(self.reconcile.run())
                self.assertEqual(self.installed[name], current)
                self.assertTrue(self.restarts())
                self.assert_safe()

    def test_adoption_different_replaces_and_recreates_consumer_before_commit(self):
        self.installed['google_client_secret'] = b'different-synthetic'
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.installed['google_client_secret'], self.values['google_client_secret'])
        self.assertTrue(any('trachuan-server.service' in args for args in self.restarts()))
        self.assertEqual(self.versions_recorded(), self.versions)

    def test_version_change_replaces_even_equal_value(self):
        self.changed()
        self.assertTrue(self.reconcile.run())
        self.assertTrue(any(args[-2:] == ['google_client_secret', '-'] for args, _, _ in self.secret_calls))
        self.assertEqual(self.versions_recorded()['google_client_secret'], 2)

    def test_missing_base_and_derived_each_trigger_replacement(self):
        for missing in ('auth_db_password', 'server_auth_database_url'):
            with self.subTest(missing=missing):
                self.setUp()
                self.reconcile.data['versions'] = dict(self.versions)
                self.reconcile.storage.save()
                del self.installed[missing]
                self.assertTrue(self.reconcile.run())
                self.assertEqual(self.installed['server_auth_database_url'],
                                 b'postgres://auth_owner:synthetic%3A%2F%3F%23%40%20%25@127.0.0.1:5432/auth?sslmode=disable')
                self.assertTrue(any('trachuan-postgres.service' in args for args in self.restarts()))

    def test_corpus_url_preserves_database_placeholder_and_quotes_password(self):
        self.changed('corpus_reader_password')
        self.values['corpus_reader_password'] = b'synthetic:/?#@ %'
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.installed['server_corpus_database_url'],
                         b'postgres://corpus_reader:synthetic%3A%2F%3F%23%40%20%25@127.0.0.1:5432/{database}?sslmode=disable')

    def test_half_done_stays_pending_and_retry_does_not_adopt(self):
        self.changed('auth_db_password')
        self.fail_create = 'server_auth_database_url'
        self.assertFalse(self.reconcile.run())
        state = State(self.state.path)
        self.assertEqual(self.secret_state().data['versions']['auth_db_password'], 1)
        self.assertIn('auth_db_password', self.secret_state().data['pending'])
        self.assertTrue(self.paths.hold.exists())
        self.fail_create = None
        self.reconcile = Secrets(state, self.host, self.rules, clock=lambda: 10001)
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.versions_recorded()['auth_db_password'], 2)
        self.assertFalse(self.paths.hold.exists())

    def test_crash_keeps_pending_metadata_without_changing_image_state(self):
        self.changed('auth_db_password')
        before = self.state.path.read_bytes()
        runner = self.host.runner
        @fake_runner
        def interrupted_create(args, **kwargs):
            if args[:3] == ['podman', 'secret', 'create'] and args[-2] == 'server_auth_database_url':
                raise fixture.Crash()
            return runner(args, **kwargs)
        with mock.patch.object(self.host, 'runner', side_effect=interrupted_create):
            with self.assertRaises(fixture.Crash):
                self.reconcile.run()
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertEqual(self.secret_state().data['pending'], {'auth_db_password': 2})
        self.assertEqual(self.secret_state().data['versions']['auth_db_password'], 1)
        self.reconcile = Secrets(State(self.state.path), self.host, self.rules, clock=lambda: 10001)
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertEqual(self.secret_state().data['pending'], {})
        self.assertEqual(self.versions_recorded()['auth_db_password'], 2)
        self.assert_safe()

    def test_sdk_failure_keeps_every_current_value_and_names_code_without_values(self):
        self.changed()
        before = dict(self.installed)
        self.vault_error = 'smtp_password'
        self.assertTrue(self.reconcile.run())
        self.assertTrue(self.reconcile.failed)
        self.assertEqual(self.installed, before)
        result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual(result['status'], 'failed')
        self.assertEqual(result['step'], 'secrets')
        self.assertIn('smtp_password', result['message'])
        self.assertIn('NotAuthorizedOrNotFound', result['message'])
        self.assertEqual(self.restarts(), [])
        self.assert_safe()

    def test_replacement_values_and_urls_only_travel_in_stdin(self):
        self.changed('auth_db_password')
        self.assertTrue(self.reconcile.run())
        self.assert_safe()
        for args, data, _ in self.secret_calls:
            if data and args[:3] == ['podman', 'secret', 'create']:
                self.assertEqual(args[-1], '-')
                self.assertNotIn(data, ' '.join(args).encode())

    def test_consumers_are_read_from_rendered_secret_lines(self):
        self.paths.quadlet.joinpath('trachuan-web.container').write_text(
            '[Container]\nSecret=google_client_secret,type=env,target=SYNTHETIC\n')
        self.assertEqual(consumers(self.paths.quadlet, {'google_client_secret'}), {'server', 'web'})
        self.changed()
        self.assertTrue(self.reconcile.run())
        self.assertTrue(any('trachuan-web.service' in args for args in self.restarts()))

    def test_postgres_wait_check_prewarm_loopback_then_edge(self):
        self.changed('backup_s3_key')
        self.assertTrue(self.reconcile.run())
        calls = self.secret_calls
        restart = next(i for i, (args, _, _) in enumerate(calls) if 'restart' in args and 'trachuan-postgres.service' in args)
        wait = next(i for i, (args, _, _) in enumerate(calls) if '/usr/local/bin/wait-postgres.sh' in args)
        check = next(i for i, (args, _, _) in enumerate(calls) if 'pgbackrest' in args)
        prewarm = next(i for i, (_, data, _) in enumerate(calls) if data and b'pg_prewarm' in data)
        ready = next(i for i, (args, _, _) in enumerate(calls) if args[-1] == 'http://127.0.0.1:8080/readyz')
        edge = next(i for i, (args, _, _) in enumerate(calls) if args[-1] == 'https://trachuan.vn/')
        self.assertEqual(sorted((restart, wait, check, prewarm, ready, edge)), [restart, wait, check, prewarm, ready, edge])

    def test_cadence_and_forced_activation(self):
        self.assertTrue(self.reconcile.run())
        self.secret_calls.clear()
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: 13599)
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.secret_calls, [])
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.secret_calls)
        self.secret_calls.clear()
        self.reconcile = Secrets(self.state, self.host, self.rules, clock=lambda: 17199)
        self.assertTrue(self.reconcile.run())
        self.assertTrue(self.secret_calls)

    def test_placeholder_disables_only_secrets_and_no_sdk_call(self):
        self.rules['vault_id'] = 'ocid1.vault.REPLACE'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.reconcile.failed)
        self.assertEqual(self.secret_calls, [])

    def test_unconsumed_public_partition_failure_does_not_close_ingress(self):
        postgres = self.paths.quadlet / 'trachuan-postgres.container'
        postgres.write_text('\n'.join(line for line in postgres.read_text().splitlines()
                                      if not line.startswith('Secret=activator_db_password,')) + '\n')
        self.changed('activator_db_password')
        self.fail_create = 'activator_db_password'
        self.assertFalse(self.reconcile.run())
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.restarts())

    def test_unconsumed_secret_retry_releases_only_its_own_hold(self):
        self.changed('activator_db_password')
        self.fail_create = 'activator_db_password'
        self.assertFalse(self.reconcile.run())
        self.assertTrue(self.paths.hold.exists())
        self.fail_create = None
        self.assertTrue(self.reconcile.run())
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.versions_recorded()['activator_db_password'], 2)

    def test_sdk_failure_with_pending_blocks_images_and_keeps_hold(self):
        self.changed()
        self.fail_create = 'google_client_secret'
        self.assertFalse(self.reconcile.run())
        self.vault_error = 'smtp_password'
        self.assertFalse(self.reconcile.run())
        self.assertTrue(self.paths.hold.exists())

    def test_edge_failure_keeps_the_hold_and_the_committed_rotation(self):
        self.changed()
        runner = self.host.runner
        @fake_runner
        def fail_edge(args, **kwargs):
            if args[-1] == 'https://trachuan.vn/':
                raise CommandError('synthetic edge failure')
            return runner(args, **kwargs)
        self.host.runner = fail_edge
        self.assertTrue(self.reconcile.run())
        self.assertEqual(self.versions_recorded()['google_client_secret'], 2)
        self.assertEqual(self.secret_state().data['pending'], {})
        self.assertTrue(self.paths.hold.exists())

    def test_missing_rendered_unit_fails_before_replacement(self):
        self.changed()
        self.paths.quadlet.joinpath('trachuan-server.container').unlink()
        self.assertTrue(self.reconcile.run())
        self.assertTrue(self.reconcile.failed)
        self.assertFalse(any('create' in args for args, _, _ in self.secret_calls))
        self.assertEqual(self.versions_recorded().get('google_client_secret'), 1)

    def test_failed_completion_save_keeps_pending_and_blocks_images(self):
        self.changed()
        self.state.save()
        save = self.reconcile.storage.save
        def fail_completion():
            if not self.reconcile.data['pending']:
                raise OSError('synthetic completion failure')
            save()
        with mock.patch.object(self.reconcile.storage, 'save', side_effect=fail_completion):
            self.assertFalse(self.reconcile.run())
        self.assertEqual(self.versions_recorded()['google_client_secret'], 1)
        self.assertTrue(self.secret_state().data['pending'])
        self.assertTrue(self.paths.hold.exists())

    def test_caddy_stop_failure_still_reports_pending_without_escaping(self):
        self.changed()
        runner = self.host.runner
        @fake_runner
        def fail_stop(args, **kwargs):
            if 'stop' in args and 'trachuan-caddy.service' in args:
                raise CommandError('synthetic stop failed')
            return runner(args, **kwargs)
        self.host.runner = fail_stop
        self.assertFalse(self.reconcile.run())
        self.assertTrue(self.secret_state().data['pending'])
        self.assertTrue(self.paths.hold.exists())

    def test_an_existing_hold_is_reopened_once_readiness_passes(self):
        self.changed()
        self.paths.hold.touch()
        self.assertTrue(self.reconcile.run())
        self.assertFalse(self.paths.hold.exists())
        self.assertTrue(any('start' in args and 'trachuan-caddy.service' in args for args in self.restarts()))


class PrivateSecretsTest(SecretsFixture, unittest.TestCase):
    def public_commands(self):
        return [args for args, _, _ in self.secret_calls if 'systemctl' in args or args[:1] == ['curl']]

    def test_first_portal_provisioning_precedes_url_without_public_commands(self):
        self.portal()
        self.host.holds().set_hold('operator')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.order, [('provision', True, True, False)])
        self.assertEqual(self.installed['auth_admin_portal_database_url'],
                         b'postgres://auth_admin_portal:synthetic-portal%3A%2F%3F@127.0.0.1:5432/auth'
                         b'?sslmode=disable&require_auth=scram-sha-256')
        self.assertEqual(self.public_commands(), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.private_state('portal').data['versions'],
                         {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1})
        self.assertNotIn('auth_admin_portal_db_password', self.secret_state().data['versions'])
        self.assertFalse(self.reconcile.failed)
        self.assertNotEqual(self.secrets_status(), 'failed')
        self.assert_safe()

    def test_unconsumed_portal_provisioning_needs_operator_hold(self):
        self.portal()
        self.provision_error = CommandError('synthetic', code='OperatorHoldRequired')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.order, [('provision', False, True, False)])
        self.assertNotIn('auth_admin_portal_database_url', self.installed)
        self.assertEqual(self.marker('portal').read_bytes(), b'held\n')
        self.assertEqual(self.private_state('portal').data['pending'],
                         {'auth_admin_portal_db_password': 1, 'server_admin_owner_email': 1})
        self.assertEqual(self.public_commands(), [])
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'failed')
        result = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual((result['status'], result['message']), ('failed', 'portal: provisioning: OperatorHoldRequired'))
        self.provision_error = None
        self.host.holds().set_hold('operator')
        self.assertTrue(self.reconcile.run())
        self.assertIn('auth_admin_portal_database_url', self.installed)
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.private_state('portal').data['pending'], {})

    def test_unchanged_portal_versions_provision_on_every_run(self):
        self.portal()
        self.host.holds().set_hold('operator')
        self.assertTrue(self.reconcile.run(force=True))
        self.secret_calls.clear()
        self.assertTrue(self.reconcile.run())
        self.assertEqual(len(self.order), 2)
        self.assertFalse(any(args[:3] == ['podman', 'secret', 'create'] for args, _, _ in self.secret_calls))
        self.assertFalse(self.marker('portal').exists())

    def test_failed_idempotent_check_holds_portal_only(self):
        self.portal()
        self.host.holds().set_hold('operator')
        self.assertTrue(self.reconcile.run(force=True))
        self.provision_error = CommandError('synthetic')
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.marker('portal').read_bytes(), b'held\n')
        self.assertFalse(self.paths.hold.exists())
        self.provision_error = None
        self.assertTrue(self.reconcile.run())
        self.assertFalse(self.marker('portal').exists())

    def test_consumed_portal_url_replacement_follows_public_rule(self):
        self.portal(consumed=True)
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.order, [('provision', False, True, False)])
        restarts = self.restarts()
        self.assertTrue(any('stop' in args and 'trachuan-caddy.service' in args for args in restarts))
        self.assertTrue(any('start' in args and 'trachuan-server.service' in args for args in restarts))
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self.marker('portal').exists())

    def test_consumed_portal_pending_is_committed_before_caddy_reopens(self):
        self.portal(consumed=True)
        runner = self.host.runner
        @fake_runner
        def checked(args, **kwargs):
            if 'start' in args and 'trachuan-caddy.service' in args:
                self.assertEqual(self.private_state('portal').data['pending'], {})
            return runner(args, **kwargs)
        self.host.runner = checked
        self.assertTrue(self.reconcile.run(force=True))

    def test_consumed_portal_failure_keeps_public_hold(self):
        self.portal(consumed=True)
        self.fail_create = 'auth_admin_portal_database_url'
        self.assertFalse(self.reconcile.run(force=True))
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.marker('portal').read_bytes(), b'held\n')
        self.assertTrue(self.reconcile.failed)

    def test_portal_rotation_stops_connector_before_held_verification(self):
        self.portal()
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        events = []
        with mock.patch.object(self.host, 'stop_connector', side_effect=lambda: events.append('stop')), \
             mock.patch.object(self.host, 'verify_connector', side_effect=lambda candidate, held: events.append(held)), \
             mock.patch.object(self.host, 'start_connector'):
            self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(events, ['stop', True, False])

    def test_portal_clear_starts_connector_when_last_hold_is_removed(self):
        self.portal()
        self.host.holds().set_hold('operator')
        self.assertTrue(self.reconcile.run(force=True))
        self.host.holds().clear_hold('operator')
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        self.marker('portal').write_bytes(b'held\n')
        self.marker('portal').chmod(0o644)
        with mock.patch.object(self.host, 'verify_connector', side_effect=ValueError('unverified')):
            self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('portal').exists())
        with mock.patch.object(self.host, 'verify_connector') as verify, \
             mock.patch.object(self.host, 'start_connector') as start:
            self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual([call.kwargs['held'] for call in verify.call_args_list], [True, False])
        start.assert_called_once()

    def test_a_missing_connector_token_without_a_trace_is_not_configured_and_keeps_public_running(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.vault_error = 'cloudflared_tunnel_token'
        self.assertTrue(self.reconcile.run(force=True))
        self.assertFalse(self.marker('connector').exists())
        self.assertEqual(self.public_commands(), [])
        self.assertFalse(self.reconcile.failed)
        self.assertEqual(self.secrets_status(), 'current')
        self.assertIn('connector: not configured', json.loads(
            self.paths.result.with_name('secrets.json').read_bytes())['message'])
        self.assertIsNone(self.reconcile.missing({'quadlet/trachuan-cloudflared.container':
                                                  b'[Container]\nSecret=cloudflared_tunnel_token,type=mount\n'}))

    def test_connector_running_identity_failure_refences_after_start(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        def verify(candidate, held):
            if not held:
                raise ValueError('running image mismatch')
        with mock.patch.object(self.host, 'verify_connector', side_effect=verify), \
             mock.patch.object(self.host, 'start_connector') as start:
            self.assertTrue(self.reconcile.run(force=True))
        start.assert_called_once()
        self.assertTrue(self.marker('connector').exists())
        self.assertEqual(self.secrets_status(), 'failed')

    def test_connector_invalid_hold_state_refuses_commit_and_start(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        holds = self.host.holds()
        with mock.patch.object(self.host, 'holds', return_value=holds), \
             mock.patch.object(holds, 'check', return_value=255), \
             mock.patch.object(self.host, 'verify_connector') as verify, \
             mock.patch.object(self.host, 'start_connector') as start:
            self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(self.marker('connector').exists())
        self.assertEqual(self.private_state('connector').data['pending'], {'cloudflared_tunnel_token': 1})
        verify.assert_not_called()
        start.assert_not_called()

    def test_connector_verification_failure_keeps_marker(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        with mock.patch.object(self.host, 'verify_connector', side_effect=ValueError('unverified'), create=True) as verify:
            self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(verify.call_count, 1)
        self.assertTrue(verify.call_args.kwargs['held'])
        self.assertIn('quadlet/trachuan-cloudflared.container', verify.call_args.args[0].files)
        self.assertTrue(self.marker('connector').exists())
        self.assertEqual(self.secrets_status(), 'failed')

    def test_connector_token_without_connector_bundle_proves_absence(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.assertTrue(self.reconcile.run(force=True))
        self.assertEqual(self.installed['cloudflared_tunnel_token'], b'synthetic-token')
        self.assertTrue(any(args[:4] == ['podman', 'container', 'exists', 'trachuan-cloudflared']
                            for args, _, _ in self.secret_calls))
        self.assertEqual(self.public_commands(), [])
        self.assertFalse(self.marker('connector').exists())
        self.assertEqual(self.private_state('connector').data['versions'], {'cloudflared_tunnel_token': 1})

    def test_held_connector_rotation_stops_only_connector_and_stays_stopped(self):
        self.trust()
        self.rules['secrets'].append('cloudflared_tunnel_token')
        self.values['cloudflared_tunnel_token'] = b'synthetic-token'
        self.versions['cloudflared_tunnel_token'] = 1
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')
        self.host.holds().set_hold('operator')
        (self.paths.holds_state / 'holds' / 'operator-hold').write_bytes(b'held\n')
        (self.paths.holds_state / 'holds' / 'operator-hold').chmod(0o644)
        with mock.patch.object(self.host, 'verify_connector') as verify:
            self.assertTrue(self.reconcile.run(force=True))
        self.assertTrue(verify.call_args.kwargs['held'])
        self.assertEqual(self.public_commands(), [['systemctl', '--user', 'stop', 'trachuan-cloudflared.service']])
        self.assertFalse(self.marker('connector').exists())
        self.assertEqual(self.installed['cloudflared_tunnel_token'], b'synthetic-token')


class PortalPendingTest(SecretsFixture, unittest.TestCase):
    def test_only_consumed_portal_pending_withholds_public_recovery(self):
        from updater import deploy_run
        self.paths.policy.parent.mkdir(parents=True, exist_ok=True)
        self.paths.policy.write_bytes(fixture.canonical(self.rules))
        app = deploy_run.Updater(self.paths, self.secret_runner)
        app.host.installed_candidate = self.host.installed_candidate
        path = self.paths.state / 'portal-secrets-state.json'
        path.write_text(json.dumps(dict(versions={}, pending={'auth_admin_portal_db_password': 1},
                                        held=False, last_success_at=None)))
        self.assertFalse(app.secret_pending())
        path.write_bytes(b'{')
        self.assertFalse(app.secret_pending())
        self.assertFalse(self.paths.hold.exists())
        path.write_text(json.dumps(dict(versions={}, pending={'auth_admin_portal_db_password': 1},
                                        held=False, last_success_at=None)))
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text() + '\n[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n')
        self.assertTrue(app.secret_pending())
        path.write_bytes(b'{')
        self.assertTrue(app.secret_pending())
        self.assertTrue(self.paths.hold.exists())


if __name__ == '__main__':
    unittest.main()


class RetiredSecretStateTest(unittest.TestCase):
    def test_retired_name_is_pruned_and_unknown_name_still_fails(self):
        import json
        import tempfile

        from updater.deploy_secrets_state import SecretsState

        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'secrets-state.json'
            path.write_text(json.dumps(dict(
                versions={'smtp_password': 2, 'server_signup_emails': 3},
                pending={}, last_success_at=None, held=False)))
            state = SecretsState(path)
            self.assertEqual(state.data['versions'], {'smtp_password': 2})
            for versions, pending in (({'server_signup_emails': None}, {}), ({}, {'server_signup_emails': 4})):
                path.write_text(json.dumps(dict(versions=versions, pending=pending, last_success_at=None, held=False)))
                with self.assertRaises(ValueError):
                    SecretsState(path)
            path.write_text(json.dumps(dict(
                versions={'unexpected_secret': 1}, pending={}, last_success_at=None, held=False)))
            with self.assertRaises(ValueError):
                SecretsState(path)

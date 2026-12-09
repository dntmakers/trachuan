import json
import os
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest import mock

from updater import deploy_ingress_owed as owed
from updater import deploy_host, deploy_host_holds
from updater import deploy_run as run_module
from updater import ingress_bootstrap_test as base
from updater.deploy_host import pins
from updater.deploy_io import CommandError
from updater.deploy_secrets_state import SecretsState
from updater.deploy_state import State
from updater.deploy_user import UserCommand
from updater.ingress_host_fixture import TINY
from updater.test_user_support import fake_argv


START = base.START
STOPPED = 'caddy start skipped: deploy journal stopped; next: when the updater stops, in the deploy runbook'
QUADLET = Path(base.__file__).resolve().parents[1] / 'quadlet'
CADDY_INPUTS = ('Caddyfile', 'client-address-log.sh', 'wait-healthy.sh')


class ClosedStartTest(base.BootstrapIngressTest):
    def journal(self, status, mode=True):
        path = self.paths.state / 'state.json'
        State.bootstrap(path, self.target.hash, self.target.manifest['sequence'], self.schema,
                        self.target.manifest['host_bundle']['sha256'])
        state = State(path)
        state.data['journal'] = dict(target='e' * 64, previous=self.target.hash, baseline=self.schema,
                                     restart_postgres=False, status=status, step='images', authorization=None)
        state.save()
        if mode:
            self.paths.mode.write_text('verify\n')
            self.paths.mode.chmod(0o644)

    def pending(self, name, value):
        path = self.paths.state / name
        if name == 'portal-secrets-state.json':
            path.write_text(json.dumps(dict(versions={}, pending=value, held=False, last_success_at=None)))
            return
        secrets = SecretsState(path)
        secrets.data['pending'] = value
        secrets.save()

    def bootstrapped(self, sequence):
        self.surviving_state(self.target, sequence, self.schema)
        self.paths.mode.write_text('verify\n')
        self.paths.mode.chmod(0o644)

    def rendered_units(self):
        units = {'quadlet/' + path.name: path.read_bytes() for path in QUADLET.glob('*.container')}
        volumes = {'quadlet/' + path.name: path.read_bytes() for path in QUADLET.glob('*.volume')}
        inputs = {name: (QUADLET.parent / name).read_bytes() for name in CADDY_INPUTS}
        extra = {'ingress-hold.py': self.helper, **{'updater/' + name: data for name, data in TINY.items()}, **units,
                 **volumes, **inputs}
        self.target = self.advertised(21, b'target', extra)
        for name, data in inputs.items():
            self.paths.host.joinpath(name).write_bytes(data)
        self.paths.host.joinpath('quadlet').mkdir(exist_ok=True)
        self.paths.host.joinpath('quadlet/trachuan-caddy.container').write_bytes(units['quadlet/trachuan-caddy.container'])
        for name, data in volumes.items():
            (self.paths.quadlet / name[len('quadlet/'):]).write_bytes(data)
        for target in ('updater.deploy_host_caddy.account', 'updater.deploy_host_admin.account'):
            patch = mock.patch(target, return_value=SimpleNamespace(uid=os.getuid()))
            patch.start()
            self.addCleanup(patch.stop)
        self.paths.host.joinpath('images.env').write_bytes(pins(self.target.manifest))
        for name in ('server.env', 'web.env'):
            self.paths.host.joinpath(name).write_bytes(self.target.files[name])
        self.app.registry.find.return_value = self.target.directory
        images = dict(self.target.manifest['images'], **self.target.manifest['upstream'])
        for name, template in units.items():
            for image, value in images.items():
                template = template.replace(('@' + image.upper() + '_IMAGE@').encode(), value.encode())
            (self.paths.quadlet / name[len('quadlet/'):]).write_bytes(template.rstrip(b'\n') + b'\n')

    def assert_skipped(self, message):
        mode = self.paths.mode.read_bytes() if self.paths.mode.exists() else None
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertNotIn(START, self.commands())
        self.assertEqual((self.step(), self.message()), ('verify', message))
        self.assertEqual(self.warnings('election'), ['caddy start skipped: ingress closed'])
        self.assertFalse(self.election.exists())
        self.assertEqual(self.paths.mode.read_bytes() if self.paths.mode.exists() else None, mode)

    def test_an_open_journal_or_a_pending_public_secret_never_gets_a_bootstrap_start(self):
        cases = [('journal ' + status, lambda status=status: self.journal(status), cause)
                 for status, cause in (('started', 'deploy journal open'), ('recovering', 'deploy journal open'))]
        cases += [('journal stopped', lambda: self.journal('stopped'), None),
                  ('public secret pending', lambda: (self.bootstrapped(20),
                                                     self.pending('secrets-state.json', {'google_client_secret': 2})),
                   'public secret pending')]
        for label, prepare, cause in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.calls.clear()
                self.assert_skipped(STOPPED if cause is None else 'caddy start skipped: %s; next: trachuan-deploy run' % cause)

    def test_a_rendered_server_unit_that_differs_from_the_candidate_keeps_ingress_held(self):
        self.rendered_units()
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text().replace('[Container]\n', '[Container]\nSecret=auth_runtime_database_url,type=env,target=X\n', 1))
        self.calls.clear()
        self.assert_skipped('caddy start skipped: rendered units differ from the bootstrap candidate; next: fix it, then rerun bootstrap')
        self.assertFalse(self._edge_running['caddy'])

    def test_a_missing_rendered_unit_keeps_ingress_held(self):
        self.rendered_units()
        (self.paths.quadlet / 'trachuan-server.container').unlink()
        self.calls.clear()
        self.assert_skipped('caddy start skipped: rendered units differ from the bootstrap candidate; next: fix it, then rerun bootstrap')

    def test_an_open_journal_or_pending_secret_reports_its_own_reason_before_the_unit_comparison(self):
        self.rendered_units()
        server = self.paths.quadlet / 'trachuan-server.container'
        server.write_text(server.read_text() + '# differs\n')
        self.journal('started')
        self.calls.clear()
        self.assert_skipped('caddy start skipped: deploy journal open; next: trachuan-deploy run')

    def test_a_matching_rendered_set_starts_caddy(self):
        self.rendered_units()
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.commands().count(START), 1)

    def test_a_skipped_start_fails_the_bootstrap_even_when_caddy_already_runs(self):
        for label, prepare, message in (
                ('journal', lambda: self.journal('started'), 'caddy start skipped: deploy journal open; next: trachuan-deploy run'),
                ('hold', lambda: self.app.host.hold(),
                 'caddy start skipped: deploy hold; next: trachuan-deploy hold clear deploy, then rerun bootstrap')):
            with self.subTest(label):
                self.setUp()
                prepare()
                self.runner(UserCommand('systemctl', ('--user', 'start', 'trachuan-caddy.service')))
                self.calls.clear()
                self.assert_skipped(message)
                self.assertTrue(self._edge_running['caddy'])

    def test_pending_secrets_are_classified_against_the_bootstrap_candidate(self):
        cases = (('portal', 'portal-secrets-state.json', {'auth_admin_portal_db_password': 2}, False),
                 ('connector', 'connector-secrets-state.json', {'cloudflared_tunnel_token': 1}, False),
                 ('public', 'secrets-state.json', {'google_client_secret': 2}, True))
        for label, name, value, closed in cases:
            with self.subTest(label):
                self.setUp()
                self.rendered_units()
                self.bootstrapped(21)
                self.pending(name, value)
                self.calls.clear()
                if closed:
                    self.assert_skipped('caddy start skipped: public secret pending; next: trachuan-deploy run')
                    self.assertTrue(self.paths.hold.exists())
                    continue
                self.assertEqual(self.run_bootstrap(), 0, self.message())
                self.assertEqual(self.commands().count(START), 1)
                self.assertFalse(self.paths.hold.exists())

    def test_without_state_a_pending_public_secret_bootstraps_held_and_writes_the_state(self):
        self.rendered_units()
        self.pending('secrets-state.json', {'google_client_secret': 2})
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual((result['status'], result['step'], result['message']),
                         ('failed', 'verify', 'caddy start skipped: public secret pending; next: trachuan-deploy run'))
        self.assertNotIn(START, self.commands())
        self.assertIn(base.TIMER, self.commands())
        self.assertTrue(self.paths.hold.exists())
        self.assertFalse(self._edge_running['caddy'])
        self.assertEqual(State(self.paths.state / 'state.json').data['active'], self.target.hash)
        self.assertEqual(self.paths.mode.read_text(), 'verify\n')

    def test_a_held_bootstrap_whose_hold_write_failed_keeps_its_opening_record(self):
        self.rendered_units()
        self.pending('secrets-state.json', {'google_client_secret': 2})
        failing = (mock.patch.object(deploy_host_holds.HostHolds, 'set_hold', side_effect=OSError(28, 'no space')),
                   mock.patch.object(deploy_host, 'hold_canonical_absent', side_effect=OSError(28, 'no space')))
        for patch in failing:
            patch.start()
            self.addCleanup(patch.stop)
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.message(), 'ingress close failed: ingress hold failed; reopen record kept; '
                         'caddy start skipped: public secret pending; next: trachuan-deploy run')
        self.assertFalse(self.paths.hold.exists())
        self.assertFalse(self._edge_running['caddy'])
        self.assertEqual(owed.intent_state(self.paths), 'opening')
        self.assertTrue((self.paths.state / 'state.json').exists())

    def held_bootstrap_refused(self, prepare, reason):
        self.rendered_units()
        self.pending('secrets-state.json', {'google_client_secret': 2})
        prepare()
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('verify', reason))
        self.assertFalse((self.paths.state / 'state.json').exists() or self.paths.mode.exists())

    def test_a_held_bootstrap_verifies_the_signed_caddy_inputs_and_the_loaded_unit(self):
        cases = (('changed Caddyfile', lambda: self.paths.host.joinpath('Caddyfile').write_bytes(b':80\n'),
                  'held caddy config mismatch'),
                 ('container drop-in', lambda: (self.paths.quadlet / 'trachuan-caddy.container.d').mkdir(),
                  'caddy drop-in present'),
                 ('service drop-in', lambda: (self.paths.user_units / 'trachuan-caddy.service.d').mkdir(parents=True),
                  'caddy drop-in present'),
                 ('stale loaded unit', lambda: self.unit_override.update(NeedDaemonReload=True), 'held caddy loaded unit mismatch'),
                 ('operator drop-in loaded', lambda: self.unit_override.update(
                     DropInPaths=['/etc/systemd/user/trachuan-caddy.service.d/override.conf']), 'held caddy loaded unit mismatch'),
                 ('another source', lambda: self.unit_override.update(SourcePath='/elsewhere'), 'held caddy loaded unit mismatch'))
        for label, prepare, reason in cases:
            with self.subTest(label):
                self.setUp()
                self.held_bootstrap_refused(prepare, reason)

    def test_a_hand_written_images_env_in_any_order_with_comments_passes_both_checks(self):
        def reordered():
            lines = pins(self.target.manifest).decode().splitlines()
            self.paths.host.joinpath('images.env').write_text('# written by hand\n' + '\n'.join(reversed(lines)) + '\n\n')
        self.rendered_units()
        self.pending('secrets-state.json', {'google_client_secret': 2})
        reordered()
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.message(), 'caddy start skipped: public secret pending; next: trachuan-deploy run')
        self.assertTrue((self.paths.state / 'state.json').exists())

    def test_an_images_env_with_an_image_the_manifest_lacks_fails_the_installed_release_check(self):
        pinned = self.paths.host / 'images.env'
        pinned.write_bytes(pinned.read_bytes() + b'CLOUDFLARED_IMAGE=example.test/tunnel@sha256:' + b'e' * 64 + b'\n')
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertIn('bootstrap images or PostgreSQL unit do not match manifest', self.message())
        self.assertNotIn(START, self.commands())

    def test_the_installed_release_check_names_why_images_env_was_refused(self):
        pinned = self.paths.host / 'images.env'
        for label, prepare, cause in (
                ('directory', lambda: (pinned.unlink(), pinned.mkdir()), 'images.env is not a readable regular file'),
                ('duplicate', lambda: pinned.write_bytes(pinned.read_bytes() * 2), 'duplicate ')):
            with self.subTest(label):
                self.setUp()
                pinned = self.paths.host / 'images.env'
                prepare()
                self.assertEqual(self.run_bootstrap(), 1)
                self.assertIn('bootstrap images or PostgreSQL unit do not match manifest: ' + cause, self.message())

    def test_a_changed_postgresql_unit_fails_the_installed_release_check(self):
        self.paths.postgres_unit.write_bytes(b'changed\n')
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual(self.message(), 'bootstrap images or PostgreSQL unit do not match manifest')
        self.assertNotIn(START, self.commands())

    def test_a_rendered_connector_the_signed_bundle_lacks_fails_the_bootstrap(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')
        self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()),
                         ('verify', 'caddy start skipped: rendered units differ from the bootstrap candidate; next: fix it, then rerun bootstrap'))
        self.assertNotIn(START, self.commands())
        self.assertFalse((self.paths.state / 'state.json').exists())


class RecordAfterBootstrapTest(base.BootstrapIngressTest):
    def test_a_completed_bootstrap_removes_the_reopen_record(self):
        owed.intend(self.paths)
        self.assertEqual(self.run_bootstrap(), 0)
        self.assertIsNone(owed.intent_state(self.paths))

    def test_a_bootstrap_that_fails_before_its_last_closing_step_keeps_the_record(self):
        cases = (('confirm', lambda: mock.patch.object(self.app.host, 'probe', side_effect=ValueError('edge probe failed'))),
                 ('live schema', lambda: mock.patch.object(self.app.host, 'schema', return_value=self.schema + 1)))
        for label, patch in cases:
            with self.subTest(label):
                self.setUp()
                self.surviving_state(self.target, 20, self.schema)
                owed.intend(self.paths)
                with patch():
                    self.assertEqual(self.run_bootstrap(), 1)
                self.assertTrue(self.paths.hold.exists() or owed.intent_state(self.paths) == 'opening')
                self.assertEqual(owed.intent_state(self.paths), 'opening')


    def test_a_record_that_cannot_be_removed_after_verification_fails_at_finalize_and_keeps_caddy(self):
        owed.intend(self.paths)
        with mock.patch.object(owed, 'abandon_intent', side_effect=OSError('read-only')):
            self.assertEqual(self.run_bootstrap(), 1)
        self.assertEqual((self.step(), self.message()), ('finalize', 'reopen record unremovable'))
        self.assertEqual(self.commands().count(START), 1)
        self.assertNotIn(base.STOP, self.commands())
        self.assertTrue(self._edge_running['caddy'])
        self.assert_elected()
        self.assertEqual(owed.intent_state(self.paths), 'opening')


class FinalizeFailureTest(ClosedStartTest):
    def failures(self):
        def timer(args, **kwargs):
            if fake_argv(args) == base.TIMER:
                self.timer_attempts += 1
                raise CommandError('timer enable failed', returncode=1)
            return self.runner(args, **kwargs)
        self.timer_attempts = 0
        return (('retain', lambda: mock.patch.object(self.app.store, 'retain', side_effect=OSError('retain failed'))),
                ('mode write', lambda: mock.patch.object(run_module, 'atomic', side_effect=OSError('mode write failed'))),
                ('state write', lambda: mock.patch.object(run_module, 'atomic', side_effect=[None, OSError('state write failed')])),
                ('timer', lambda: mock.patch.object(self.app, 'runner', side_effect=timer)))

    def test_a_finalize_failure_after_the_record_removal_leaves_caddy_verified_open(self):
        for label, patch in self.failures():
            with self.subTest(label):
                self.setUp()
                owed.intend(self.paths)
                with patch():
                    self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual(self.step(), 'finalize')
                self.assertEqual(self.timer_attempts, 1 if label == 'timer' else 0)
                self.assertTrue(self._edge_running['caddy'])
                self.assertFalse(self.paths.hold.exists())
                self.assertIsNone(owed.intent_state(self.paths))

    def test_a_finalize_failure_of_a_held_bootstrap_keeps_the_hold_and_a_rerun_completes_held(self):
        for label, patch in self.failures():
            with self.subTest(label):
                self.setUp()
                self.rendered_units()
                self.pending('secrets-state.json', {'google_client_secret': 2})
                with patch():
                    self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual(self.step(), 'finalize')
                self.assertTrue(self.paths.hold.exists())
                self.assertFalse(self._edge_running['caddy'])
                self.assertEqual(base.TIMER in self.commands(), False)
                self.calls.clear()
                self.assertEqual(self.run_bootstrap(), 1)
                self.assertEqual(self.message(), 'caddy start skipped: public secret pending; next: trachuan-deploy run')
                self.assertTrue(self.paths.hold.exists() and (self.paths.state / 'state.json').exists())
                self.assertEqual(self.paths.mode.read_text(), 'verify\n')
                self.assertIn(base.TIMER, self.commands())

def load_tests(loader, tests, pattern):
    suite = unittest.TestSuite()
    for case in (ClosedStartTest, RecordAfterBootstrapTest, FinalizeFailureTest):
        suite.addTests(case(name) for name in vars(case) if name.startswith('test_'))
    return suite


if __name__ == '__main__':
    unittest.main()

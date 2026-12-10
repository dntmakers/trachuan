import json
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest import mock

from updater import deploy_secrets_partition as partition
from updater.deploy_host_holds import HostHolds
from updater.deploy_io import CommandError
from updater.deploy_result import Result
from updater.reopen_forward_test import ForwardFixture
from updater.secrets_ready_test import ReadyFixture
from updater.secret_unconfigured_test import PORTAL, PRIVATE, QUIET, TEMPLATES, TOKEN, UnconfiguredFixture, install
from updater.test_user_support import fake_argv


CONNECTOR_UNIT = {'quadlet/trachuan-cloudflared.container': b'[Container]\nSecret=cloudflared_tunnel_token,type=mount\n'}
PORTAL_URL = {'quadlet/trachuan-server.container': b'[Container]\nSecret=auth_admin_portal_database_url,type=env,target=X\n'}
OWNER_EMAIL = {'quadlet/trachuan-server.container': b'[Container]\nSecret=server_admin_owner_email,type=mount\n'}


def bundle(extra):
    files = {'quadlet/' + path.name: path.read_bytes() for path in TEMPLATES.glob('*.container')}
    files.update(extra)
    return files


class CandidateMarkerTest(UnconfiguredFixture, unittest.TestCase):
    def configure_connector(self):
        self.absent.discard(TOKEN)
        self.values[TOKEN] = b'synthetic-token'
        self.versions[TOKEN] = 1

    def assert_start_guarded(self):
        (self.paths.quadlet / 'trachuan-cloudflared.container').write_bytes(CONNECTOR_UNIT['quadlet/trachuan-cloudflared.container'])
        self.secret_calls.clear()
        self.host.start_connector_if_clear()
        self.assertEqual(self.starts(), [])
        self.marker('connector').unlink()
        self.host.start_connector_if_clear()
        self.assertEqual(len(self.starts()), 1)

    def starts(self):
        return [args for args in self.connector_commands() if args[:3] == ['systemctl', '--user', 'start']]

    def test_an_admitted_candidate_that_ships_the_connector_sets_its_marker(self):
        self.assertTrue(self.run_once(force=True))
        self.assertIsNone(self.reconcile.missing(bundle({})))
        self.assertEqual(self.private_files(), [])
        self.assertIsNone(self.reconcile.missing(bundle(CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['connector-secret-hold'])
        self.assert_start_guarded()

    def test_a_refused_candidate_sets_no_marker_and_the_old_release_stays_quiet(self):
        for files, name in ((PORTAL_URL, 'auth_admin_portal_database_url'), (OWNER_EMAIL, PORTAL[1])):
            with self.subTest(name):
                self.setUp()
                self.assertTrue(self.run_once(force=True))
                self.assertEqual(self.reconcile.missing(bundle(dict(files, **CONNECTOR_UNIT))), name)
                self.assertEqual(self.private_files(), [])
                for offset in (300, 3600):
                    self.now += offset
                    self.assertTrue(self.run_once())
                    self.assert_quiet()

    def test_an_admitted_candidate_declaring_the_owner_email_sets_the_portal_marker(self):
        self.installed[PORTAL[1]] = b'owner@example.test'
        self.assertTrue(self.run_once(force=True))
        self.assert_failed('portal', PORTAL[0] + ': NotAuthorizedOrNotFound')
        self.assertIsNone(self.reconcile.missing(bundle(OWNER_EMAIL)))
        self.assertTrue(self.marker('portal').exists())

    def test_an_inconclusive_connector_answer_gives_an_admitted_candidate_the_marker(self):
        self.answers[TOKEN] = 'InternalServerError'
        self.assertTrue(self.run_once(force=True))
        self.assert_failed('connector', TOKEN + ': InternalServerError')
        self.assertEqual(self.private_files(), [])
        self.assertIsNone(self.reconcile.missing(bundle(CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['connector-secret-hold'])
        self.assert_start_guarded()

    def test_a_failed_public_read_gives_an_admitted_candidate_the_marker(self):
        self.answers['smtp_password'] = 'InternalServerError'
        self.assertTrue(self.run_once(force=True))
        self.assertEqual(self.stored()['kind'], 'vault')
        self.assertNotIn('unconfigured', self.stored())
        self.assertIsNone(self.reconcile.missing(bundle(CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['connector-secret-hold'])

    def test_a_connector_that_reconciled_in_this_run_gets_no_marker(self):
        self.configure_connector()
        self.assertTrue(self.run_once(force=True))
        self.assertEqual(self.stored()['unconfigured'], ['portal'])
        self.assertIsNone(self.reconcile.missing(bundle(CONNECTOR_UNIT)))
        self.assertFalse(self.marker('connector').exists())

    def test_a_configured_connector_that_failed_this_run_gets_the_marker(self):
        self.configure_connector()
        self.assertTrue(self.run_once(force=True))
        self.answers[TOKEN] = 'InternalServerError'
        self.assertTrue(self.run_once(force=True))
        self.assert_failed('connector', TOKEN + ': InternalServerError')
        self.assertFalse(self.marker('connector').exists())
        self.assertIsNone(self.reconcile.missing(bundle(CONNECTOR_UNIT)))
        self.assertTrue(self.marker('connector').exists())

    def test_a_claim_without_a_secrets_run_marks_every_consumed_scope(self):
        partition.claim(self.host, bundle({}))
        self.assertEqual(self.private_files(), [])
        partition.claim(self.host, bundle(dict(OWNER_EMAIL, **CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['portal-secret-hold', 'connector-secret-hold'])

    def test_the_bootstrap_claim_skips_a_configured_partition(self):
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions={PORTAL[0]: 1}, pending={}, held=False, last_success_at=None)))
        partition.claim_bootstrap(self.host, bundle(dict(OWNER_EMAIL, **CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['portal-secrets-state.json', 'connector-secret-hold'])

    def test_a_marker_write_that_fails_part_way_keeps_the_markers_already_written(self):
        real = HostHolds.set_private

        def second_fails(holds, name, record):
            if name == 'connector-secret':
                raise OSError('holds unwritable')
            return real(holds, name, record)
        with mock.patch.object(HostHolds, 'set_private', autospec=True, side_effect=second_fails):
            with self.assertRaises(OSError):
                partition.claim_bootstrap(self.host, bundle(dict(OWNER_EMAIL, **CONNECTOR_UNIT)))
        self.assertEqual(self.private_files(), ['portal-secret-hold'])

    def test_an_unreadable_candidate_unit_is_refused_and_sets_no_marker(self):
        self.assertTrue(self.run_once(force=True))
        with self.assertRaises(ValueError):
            self.reconcile.missing(bundle({'quadlet/trachuan-cloudflared.container': b'\xff\xfe'}))
        self.assertEqual(self.private_files(), [])


class PortalCommitTest(ReadyFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        self.portal(consumed=True)
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text(
            '[Container]\nSecret=cloudflared_tunnel_token,type=mount\n')
        patch = mock.patch.object(self.host, 'verify_connector')
        patch.start()
        self.addCleanup(patch.stop)
        names = dict.fromkeys(PORTAL, 1)
        for name in PORTAL:
            self.installed[name] = self.values[name]
        self.installed['auth_admin_portal_database_url'] = b'existing-url'
        (self.paths.state / 'portal-secrets-state.json').write_text(json.dumps(dict(
            versions=names, pending={}, held=False, last_success_at=None)))
        self.marker('portal').write_bytes(b'held\n')

    def test_a_portal_that_committed_before_the_connector_start_failed_is_reconciled(self):
        self.fail_at = 'connector'
        self.reconcile.run(force=True)
        self.assertEqual(self.result()['message'], 'connector: connector: ReconcileError')
        self.assertFalse(self.marker('portal').exists())
        self.assertEqual(self.reconcile.reconciled, {'portal'})
        self.assertIsNone(self.reconcile.missing(bundle(dict(PORTAL_URL))))
        self.assertFalse(self.marker('portal').exists())


class UpdaterCandidateTest(ForwardFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        install(self.paths.host / 'quadlet')
        self.trust()
        self.app.rules['secrets'].extend(PRIVATE)
        self.app.hash, self.app.manifest = 'a' * 64, {'release': 'synthetic', 'sequence': 9}

    def runner_with_fault(self, args, input=None, **kwargs):
        argv = fake_argv(args)
        if len(argv) > 2 and Path(argv[2]).name == 'deploy_vault.py' and argv[-1] in PRIVATE:
            raise CommandError('synthetic', code='NotAuthorizedOrNotFound')
        if 'psql' in argv and input is not None and b'pg_roles' in input:
            return b'0\n'
        return super().runner_with_fault(args, input=input, **kwargs)

    def admit(self, files, forward):
        result = Result(self.paths.result, self.paths.log)
        candidate = SimpleNamespace(files=bundle(files), directory=self.paths.state, manifest={})
        admitted = self.app.secrets(self.state, self.paths.state, 'activate', result, force=True,
                                    candidate=candidate, forward=forward)
        return admitted, result

    def marker(self):
        return self.paths.holds_state / 'holds' / 'connector-secret-hold'

    def test_forward_and_rollback_candidates_that_ship_the_connector_get_the_marker(self):
        for forward in (True, False):
            with self.subTest(forward=forward):
                self.marker().unlink(missing_ok=True)
                admitted, _ = self.admit(CONNECTOR_UNIT, forward)
                self.assertTrue(admitted)
                self.assertTrue(self.marker().exists())

    def test_a_refused_forward_candidate_sets_no_marker(self):
        admitted, result = self.admit(dict(PORTAL_URL, **CONNECTOR_UNIT), True)
        self.assertFalse(admitted)
        self.assertEqual(result.written['message'], 'secret missing: auth_admin_portal_database_url')
        self.assertFalse(self.marker().exists())
        secrets = json.loads(self.paths.result.with_name('secrets.json').read_bytes())
        self.assertEqual((secrets['status'], secrets['message']), ('current', QUIET))


if __name__ == '__main__':
    unittest.main()

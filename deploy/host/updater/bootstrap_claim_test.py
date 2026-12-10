import dataclasses
import json
import unittest
from unittest import mock

from updater import bootstrap_closed_start_test as closed
from updater import ingress_bootstrap_test as base
from updater.deploy_host import pins
from updater.host_connector_verifier_test import TEMPLATE
from updater.test_user_support import fake_argv


START = base.START
REFERENCE = 'docker.io/cloudflare/cloudflared@sha256:' + 'a' * 64
UNIT = 'quadlet/trachuan-cloudflared.container'


class BootstrapClaimTest(base.BootstrapIngressTest):
    rendered_units = closed.ClosedStartTest.rendered_units

    def setUp(self):
        super().setUp()
        self.seen = []
        self.rendered_units()
        self.before = self.projection.read_bytes() if self.projection.exists() else None

    def gated(self, args, **kwargs):
        if fake_argv(args) == START:
            self.seen.append(sorted(path.name for path in self.markers()))
        return super().gated(args, **kwargs)

    def markers(self):
        holds = self.paths.holds_state / 'holds'
        return [path for path in holds.glob('*-secret-hold')] if holds.is_dir() else []

    def ship(self, template):
        manifest = json.loads(json.dumps(self.target.manifest))
        manifest['upstream']['cloudflared'] = REFERENCE
        files = dict(self.target.files, **{UNIT: template})
        candidate = dataclasses.replace(self.target, manifest=manifest, files=files)
        self.paths.host.joinpath('images.env').write_bytes(pins(manifest))
        rendered = template.replace(b'@CLOUDFLARED_IMAGE@', REFERENCE.encode()).rstrip(b'\n') + b'\n'
        (self.paths.quadlet / 'trachuan-cloudflared.container').write_bytes(rendered)
        patch = mock.patch('updater.deploy_run.Candidate.read', return_value=candidate)
        patch.start()
        self.addCleanup(patch.stop)
        return candidate

    def test_a_connector_bundle_with_the_token_absent_is_marked_before_caddy_starts(self):
        self.ship(TEMPLATE)
        verify = mock.patch.object(self.app.host, 'verify_connector')
        held = verify.start()
        self.addCleanup(verify.stop)
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.seen, [['connector-secret-hold']])
        self.assertEqual(held.call_args.args[1], True)
        self.calls.clear()
        self.app.host.start_connector_if_clear()
        self.assertNotIn(['systemctl', '--user', 'start', 'trachuan-cloudflared.service'], self.commands())

    def test_the_shipped_bundle_sets_no_marker(self):
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.seen, [[]])
        self.assertEqual(self.markers(), [])

    def test_a_rebootstrap_leaves_a_configured_partition_to_its_own_reconciliation(self):
        self.ship(TEMPLATE)
        (self.paths.state / 'connector-secrets-state.json').write_text(json.dumps(dict(
            versions={'cloudflared_tunnel_token': 1}, pending={}, held=False, last_success_at=None)))
        verify = mock.patch.object(self.app.host, 'verify_connector')
        held = verify.start()
        self.addCleanup(verify.stop)
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 0, self.message())
        self.assertEqual(self.seen, [[]])
        self.assertEqual(held.call_args.args[1], False)

    def test_a_failed_marker_write_stops_the_bootstrap_before_any_start(self):
        self.ship(TEMPLATE)
        with mock.patch('updater.deploy_host_holds.HostHolds.set_private', side_effect=OSError('holds unwritable')):
            self.calls.clear()
            self.assertEqual(self.run_bootstrap(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual((result['status'], result['step']), ('failed', 'bootstrap'))
        self.assertNotIn(START, self.commands())
        self.assertFalse(self.election.exists())

    def test_an_undecodable_unit_stops_the_bootstrap_before_any_write_or_start(self):
        self.ship(b'\xff\xfe')
        self.calls.clear()
        self.assertEqual(self.run_bootstrap(), 1)
        result = json.loads(self.paths.result.read_bytes())
        self.assertEqual((result['status'], result['step']), ('failed', 'bootstrap'))
        self.assertNotIn(START, self.commands())
        self.assertEqual(self.markers(), [])
        self.assertFalse(self.election.exists())
        self.assertFalse((self.paths.state / 'state.json').exists())
        self.assertEqual(self.projection.read_bytes() if self.projection.exists() else None, self.before)


def load_tests(loader, standard, pattern):
    return unittest.TestSuite(BootstrapClaimTest(name) for name in sorted(vars(BootstrapClaimTest)) if name.startswith('test_'))


if __name__ == '__main__':
    unittest.main()

import json
import unittest

from . import deploy_ingress_edges as edges
from .deploy_host import Host
from .deploy_ingress_codec import build
from .deploy_io import CommandError, StopRequested, stop
from .deploy_store import Paths
from .deploy_user import UserCommand, check_cancel
from .ingress_host_fixture import HostFixture
from .ingress_projection_test import selection
from .ingress_vectors import fixture


UNITS = {'/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice': 'caddy',
         '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice': 'cloudflared'}


def typed(kind, data):
    return json.dumps(dict(type=kind, data=data)).encode()


class EdgeRunner:
    def __init__(self, running=('caddy', 'cloudflared'), stuck=()):
        self.running, self.stuck, self.failing, self.calls = set(running), set(stuck), [], []

    def __call__(self, args, **kwargs):
        if kwargs.get('cancel'):
            check_cancel(args, kwargs.get('timeout'))
        elif stop.requested():
            raise StopRequested('updater interrupted')
        argv = list(args.argv) if isinstance(args, UserCommand) else list(args)
        self.calls.append(argv)
        if argv[:4] == ['busctl', '--user', '--json=short', 'get-property'] and argv[5] in UNITS:
            name = UNITS[argv[5]]
            if self.failing and argv[7] == 'ActiveState':
                raise self.failing.pop(0)
            return {'LoadState': typed('s', 'loaded'), 'ActiveState': typed('s', 'active' if name in self.running else 'inactive'),
                    'MainPID': typed('u', 41 if name in self.running else 0), 'ControlPID': typed('u', 0)}[argv[7]]
        if argv[:3] == ['systemctl', '--user', 'stop']:
            for unit in argv[3:]:
                if unit[len('trachuan-'):-len('.service')] not in self.stuck:
                    self.running.discard(unit[len('trachuan-'):-len('.service')])
            return b''
        if argv[:3] == ['podman', 'container', 'exists']:
            raise CommandError('command failed', returncode=1)
        raise AssertionError('unexpected command %r' % (argv,))

    def stopped(self):
        return [argv[3] for argv in self.calls if argv[:3] == ['systemctl', '--user', 'stop']]


CADDY, CONNECTOR = 'trachuan-caddy.service', 'trachuan-cloudflared.service'
BOTH = [CADDY, CONNECTOR]


class EdgeFixture(HostFixture):
    def setUp(self):
        super().setUp()
        paths = Paths(self.root)
        paths.trusted_owner, paths.trusted_group = self.owner, self.group
        self.runner = EdgeRunner()
        self.host = Host(paths, runner=self.runner)
        self.projection_path = self.state_dir / 'ingress-capability.json'
        self.ledger_path = self.deploy_dir / 'deploy-hold-ownership.json'

    def projection(self, mode):
        floor = '0' if mode == 'legacy' else '15'
        self.projection_path.write_bytes(selection(mode=mode, floor=floor).raw if mode else b'{}\n')
        self.projection_path.chmod(0o644)

    def ledger(self, name='ledger-steady-open', raw=None):
        self.ledger_path.write_bytes(raw if raw is not None else build('Ledger', fixture(name)).raw)
        self.ledger_path.chmod(0o600)

    def hold(self, relative, data=b'held\n'):
        path = self.state_dir / relative
        path.write_bytes(data)
        path.chmod(0o644)

    def ensure(self, forced=()):
        return edges.ensure_edges_closed(self.host, forced)


class EnsureEdgesClosedTest(EdgeFixture):
    def test_an_open_host_stops_nothing_and_issues_no_command(self):
        for mode, ledger in (('legacy', None), ('legacy', 'ledger-steady-open'), ('enabled', 'ledger-steady-open')):
            with self.subTest(mode=mode, ledger=ledger):
                self.projection(mode)
                if ledger:
                    self.ledger(ledger)
                self.assertIsNone(self.ensure())
                self.assertEqual(self.runner.calls, [])

    def test_each_failed_condition_stops_both_edges_with_its_reason(self):
        cases = (('absent projection', lambda: None, 'projection'),
                 ('blocked projection', lambda: self.projection('blocked'), 'projection'),
                 ('unreadable projection', lambda: self.projection(None), 'unreadable'),
                 ('canonical deploy hold', lambda: (self.projection('legacy'), self.hold('deploy-hold')), 'hold'),
                 ('canonical restore hold', lambda: (self.projection('legacy'), self.hold('restore-hold')), 'hold'),
                 ('legacy restore marker', lambda: (self.projection('legacy'), self.hold('holds/restore-hold')), 'hold'),
                 ('legacy clearing restore marker', lambda: (self.projection('legacy'), self.ledger(),
                                                             self.hold('holds/restore-hold', b'clearing\n')), 'hold'),
                 ('enabled public marker', lambda: (self.projection('enabled'), self.ledger(), self.hold('holds/restore-hold')),
                  'hold'),
                 ('enabled without ledger', lambda: self.projection('enabled'), 'ledger'),
                 ('held ledger', lambda: (self.projection('legacy'), self.ledger('ledger-steady-held')), 'ledger'),
                 ('pending close', lambda: (self.projection('enabled'), self.ledger('ledger-wal-close-assertion')), 'ledger'),
                 ('blocked ledger', lambda: (self.projection('legacy'), self.ledger('ledger-steady-blocked')), 'ledger'),
                 ('corrupt ledger', lambda: (self.projection('legacy'), self.ledger(raw=b'{broken')), 'unreadable'),
                 ('unknown ledger presence', lambda: (self.projection('legacy'), self.deploy_dir.chmod(0o777)), 'unreadable'))
        for label, prepare, reason in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.assertEqual(self.ensure(), reason)
                self.assertEqual(self.runner.stopped(), BOTH)
                self.assertEqual(self.runner.running, set())

    def test_a_marker_outside_public_scope_stops_only_the_connector(self):
        for mode, name in (('legacy', 'holds/deploy-hold'), ('legacy', 'holds/operator-hold'),
                           ('enabled', 'holds/operator-hold'), ('enabled', 'holds/portal-secret-hold')):
            with self.subTest(mode=mode, name=name):
                self.setUp()
                self.projection(mode)
                self.ledger()
                self.hold(name)
                self.assertEqual(self.ensure(), 'hold')
                self.assertEqual(self.runner.stopped(), [CONNECTOR])
                self.assertEqual(self.runner.running, {'caddy'})

    def test_an_unreadable_holds_directory_stops_both_edges_when_enabled_and_the_connector_when_legacy(self):
        for mode, stopped in (('legacy', [CONNECTOR]), ('enabled', BOTH)):
            with self.subTest(mode=mode):
                self.setUp()
                self.projection(mode)
                self.ledger()
                (self.state_dir / 'holds').chmod(0o777)
                self.assertEqual(self.ensure(), 'unreadable')
                self.assertEqual(self.runner.stopped(), stopped)

    def test_a_legacy_restore_marker_counts_by_presence_like_the_gate(self):
        for label, prepare in (('garbage', lambda path: (path.write_bytes(b'garbage'), path.chmod(0o644))),
                               ('symlink', lambda path: path.symlink_to(self.root / 'missing')),
                               ('unsafe directory', lambda path: (path.write_bytes(b'held\n'), path.chmod(0o644),
                                                                  path.parent.chmod(0o777)))):
            with self.subTest(label):
                self.setUp()
                self.projection('legacy')
                prepare(self.state_dir / 'holds/restore-hold')
                self.assertEqual(self.ensure(), 'hold')
                self.assertEqual(edges.closure(self.host.paths)[1], edges.EDGES)
                self.assertEqual(self.runner.stopped(), BOTH)
        self.setUp()
        self.projection('legacy')
        (self.state_dir / 'holds').rmdir()
        self.assertEqual(edges.closure(self.host.paths), ('unreadable', ('cloudflared',)))

    def test_forced_edges_stop_while_the_invariant_holds(self):
        self.projection('legacy')
        self.assertEqual(self.ensure(('cloudflared',)), 'hold')
        self.assertEqual(self.runner.stopped(), [CONNECTOR])
        self.assertEqual(self.ensure(edges.EDGES), 'hold')
        self.assertEqual(self.runner.stopped(), [CONNECTOR, CADDY, CONNECTOR])

    def test_stopping_edges_that_were_not_running_reports_no_reason(self):
        self.runner.running.clear()
        self.assertIsNone(self.ensure())
        self.assertEqual(self.runner.stopped(), BOTH)

    def test_an_unreadable_state_before_the_stop_counts_as_running(self):
        self.runner.running.clear()
        self.runner.failing = [CommandError('command failed')]
        self.assertEqual(self.ensure(), 'projection')
        self.assertEqual(self.runner.stopped(), BOTH)

    def test_an_unproven_stop_raises_after_trying_both_edges(self):
        self.runner.stuck = {'caddy'}
        with self.assertRaisesRegex(edges.EdgeStopUnproven, 'edge stop unproven'):
            self.ensure()
        self.assertEqual(self.runner.stopped(), BOTH)
        self.assertEqual(self.runner.running, {'caddy'})

    def test_an_interruption_stays_visible_through_the_unproven_stop(self):
        self.runner.failing = [StopRequested('updater interrupted')]
        with self.assertRaises(edges.EdgeStopUnproven) as caught:
            self.ensure()
        self.assertIsInstance(caught.exception.__cause__, StopRequested)
        self.assertEqual(self.runner.stopped(), BOTH)

    def test_a_requested_stop_still_stops_every_required_edge_before_reading_state(self):
        self.addCleanup(stop.clear)
        stop.request()
        with self.assertRaises(edges.EdgeStopUnproven) as caught:
            self.ensure()
        self.assertIsInstance(caught.exception.__cause__, StopRequested)
        self.assertEqual(self.runner.calls, [['systemctl', '--user', 'stop', name] for name in BOTH])
        self.assertEqual(self.runner.running, set())

    def test_the_interrupted_install_path_stops_both_edges_before_reading_state(self):
        self.addCleanup(stop.clear)
        stop.request()
        with self.assertRaises(StopRequested):
            self.host.stop_edges_for_interrupted_install()
        self.assertEqual(self.runner.calls, [['systemctl', '--user', 'stop', name] for name in BOTH])
        self.assertEqual(self.runner.running, set())

    def test_it_never_writes_a_hold_or_the_ledger(self):
        self.projection('legacy')
        self.ledger('ledger-steady-held')
        before = sorted(path.name for path in self.state_dir.rglob('*')), self.ledger_path.read_bytes()
        self.ensure(edges.EDGES)
        self.assertEqual((sorted(path.name for path in self.state_dir.rglob('*')), self.ledger_path.read_bytes()), before)


if __name__ == '__main__':
    unittest.main()

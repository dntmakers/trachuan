import json
import unittest
from unittest import mock

from updater import deploy_host_admin
from updater import deploy_ingress_edges as edges
from updater.activation_test import Crash
from updater.closing_record_test import Ordered, stop_words
from updater.deploy_activate import Activator
from updater.deploy_ingress_closing import unit_stopped
from updater.deploy_io import CommandError, StopRequested, canonical, stop
from updater.deploy_secret_scope import close_ingress
from updater.test_user_support import fake_argv


UNITS = {'/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice': 'caddy',
         '/org/freedesktop/systemd1/unit/trachuan_2dcloudflared_2eservice': 'cloudflared'}
STOP = ('systemctl', '--user', 'stop')


class UnitModel(Ordered):
    leaves = 'failed'
    main_pid = control_pid = 0
    container_running = False

    def setUp(self):
        super().setUp()
        self.leaving, self.left, self.commands = set(), set(), []
        inner = self.edge.runner

        def reply(kind, data):
            return canonical({'type': kind, 'data': data})

        def runner(args, input=None, **kwargs):
            argv = fake_argv(args)
            self.commands.append(argv)
            if stop.requested() and not kwargs.get('cancel'):
                raise StopRequested('updater interrupted')
            if argv[:5] == ['busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1'] and argv[5] in UNITS:
                name, prop = UNITS[argv[5]], argv[7]
                if name in self.left:
                    return {'LoadState': reply('s', 'loaded'), 'ActiveState': reply('s', self.leaves),
                            'MainPID': reply('u', self.main_pid), 'ControlPID': reply('u', self.control_pid)}[prop]
                if name == 'cloudflared' and not self.edge.connector_rendered():
                    return {'LoadState': reply('s', 'not-found'), 'ActiveState': reply('s', 'inactive'),
                            'MainPID': reply('u', 0), 'ControlPID': reply('u', 0)}[prop]
            if argv[:3] == ['podman', 'container', 'exists'] and self.container_running and argv[-1][len('trachuan-'):] in self.left:
                return b''
            if argv[:3] == ['podman', 'container', 'inspect'] and self.container_running and argv[-1][len('trachuan-'):] in self.left:
                return b'true\n'
            if argv[:3] == ['systemctl', '--user', 'start']:
                self.left.clear()
            out = inner(args, input=input, **kwargs)
            if argv[:3] == list(STOP):
                self.left |= {name for name in self.leaving if 'trachuan-' + name + '.service' in argv}
            return out
        self.edge.runner = runner

    def render_connector(self):
        self.paths.quadlet.joinpath('trachuan-cloudflared.container').write_text('[Container]\n')

    def resets(self):
        return [argv for argv in self.commands if argv[:3] == ['systemctl', '--user', 'reset-failed']]


class PredicateTest(unittest.TestCase):
    def test_one_predicate_says_what_a_stopped_unit_is(self):
        self.assertTrue(unit_stopped('inactive', 0))
        self.assertTrue(unit_stopped('failed', 0, 0))
        self.assertFalse(unit_stopped('failed', 0, 7))
        self.assertFalse(unit_stopped('failed', 123, 0))
        self.assertFalse(unit_stopped('inactive', 123))
        for state in ('active', 'activating', 'deactivating', 'reloading'):
            self.assertFalse(unit_stopped(state, 0), state)


class FailedUnitStopTest(UnitModel, unittest.TestCase):
    def test_a_caddy_unit_left_failed_by_the_stop_counts_as_stopped_without_any_reset(self):
        self.leaving = {'caddy'}
        self.edge.hold()
        self.assertTrue(self.edge.proven)
        self.assertEqual(self.left, {'caddy'})
        self.assertEqual(self.resets(), [])

    def test_the_close_and_the_pending_check_accept_a_failed_unit(self):
        self.leaving = {'caddy'}
        close_ingress(self.edge)
        self.assertEqual(stop_words(self.edge), '; caddy stopped')

    def test_both_edges_left_failed_count_as_stopped(self):
        self.render_connector()
        self.leaving = {'caddy', 'cloudflared'}
        self.edge.hold()
        self.assertTrue(self.edge.proven)
        self.assertEqual(self.resets(), [])

    def test_the_interrupted_install_stop_accepts_a_failed_unit_too(self):
        self.leaving = {'caddy'}
        self.edge.stop_edges_for_interrupted_install()
        self.assertTrue(self.edge.proven)

    def test_a_unit_that_restarts_by_itself_is_not_stopped(self):
        self.leaving, self.leaves = {'caddy'}, 'activating'
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.hold()
        self.assertFalse(self.edge.proven)

    def test_a_failed_unit_that_still_has_a_main_or_control_process_is_not_stopped(self):
        for pids in ((123, 0), (0, 7)):
            with self.subTest(pids):
                self.setUp()
                self.leaving, self.main_pid, self.control_pid = {'caddy'}, pids[0], pids[1]
                with self.assertRaises(edges.EdgeStopUnproven):
                    self.edge.hold()

    def test_an_inactive_unit_that_has_a_control_process_is_not_stopped(self):
        self.leaving, self.leaves, self.control_pid = {'caddy'}, 'inactive', 7
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.hold()
        self.assertFalse(self.edge.proven)
        self.assertIn(['busctl', '--user', '--json=short', 'get-property', 'org.freedesktop.systemd1',
                       '/org/freedesktop/systemd1/unit/trachuan_2dcaddy_2eservice', 'org.freedesktop.systemd1.Service',
                       'ControlPID'], self.commands)

    def test_a_failed_unit_whose_container_still_runs_is_not_stopped(self):
        self.leaving, self.container_running = {'caddy'}, True
        with self.assertRaises(edges.EdgeStopUnproven):
            self.edge.hold()

    def test_a_unit_that_never_loaded_is_stopped(self):
        self.assertFalse(self.edge.connector_rendered())
        self.edge.hold()
        self.assertTrue(self.edge.proven)

    def test_a_proof_failure_of_the_interrupted_install_stop_is_unproven_and_a_failed_command_is_failed(self):
        self.leaving, self.leaves = {'caddy'}, 'activating'
        self.state.data['installed_bundle'] = None
        with self.assertRaises(edges.EdgeStopUnproven):
            deploy_host_admin.stop_edge_for_interrupted_install(self.edge, 'caddy')
        self.left.clear()
        with mock.patch.object(self.edge, 'user', side_effect=self.stop_fails_then_reads):
            with self.assertRaises(CommandError) as caught:
                deploy_host_admin.stop_edge_for_interrupted_install(self.edge, 'caddy')
        self.assertNotIsInstance(caught.exception, edges.EdgeStopUnproven)

    def stop_fails_then_reads(self, *args, **kwargs):
        if args[:3] == STOP:
            raise CommandError('cancel timeout')
        return canonical({'type': 's', 'data': 'loaded'})


class FailedUnitUnderStopRequestTest(UnitModel, unittest.TestCase):
    def test_a_stop_request_issues_one_stop_and_no_proof_and_says_unproven(self):
        self.addCleanup(stop.clear)
        self.leaving = {'caddy'}
        stop.request()
        self.assertEqual(stop_words(self.edge), '; ingress hold set; caddy stop unproven')
        self.assertEqual(len([argv for argv in self.commands if argv[:3] == list(STOP)]), 1)

    def test_a_stop_request_during_the_interrupted_install_stop_raises_the_interrupt(self):
        self.addCleanup(stop.clear)
        self.leaving = {'caddy'}
        stop.request()
        with self.assertRaises(StopRequested):
            deploy_host_admin.stop_edge_for_interrupted_install(self.edge, 'caddy')


class FailedCaddyInTheRunTest(UnitModel, unittest.TestCase):
    def failing_caddy(self):
        self.leaving = {'caddy'}
        self.reconcile.data['pending'] = {'google_client_secret': 3}
        self.fix_with_a_new_version()
        self.versions['google_client_secret'] = 3
        self.reconcile.storage.save()

    def test_a_pending_public_secret_completes_in_one_run_when_caddy_ends_failed_after_the_stop(self):
        self.failing_caddy()
        self.app.phases = ('secrets', 'images')
        self.assertEqual(self.app.run(), 0)
        self.assertEqual(json.loads((self.paths.state / 'secrets-state.json').read_bytes())['pending'], {})
        self.assertTrue(self.caddy_open())
        self.assertFalse(self.paths.hold.exists())
        self.assertEqual(self.resets(), [])

    def test_an_open_journal_recovers_when_caddy_ends_failed_after_the_stop(self):
        self.leaving = {'caddy'}
        newer = self.candidate(16, b'newer')
        self.state.accept('image', newer.hash, 16)
        self.store.retain(newer)
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.engine.activate(newer)
        self.app.phases = ('images',)
        self.app.run()
        self.assertEqual(self.result()['status'], 'rolled_back')
        self.assertTrue(self.caddy_open())

    def test_a_stopped_journal_keeps_the_edges_closed_when_caddy_ends_failed_after_the_stop(self):
        self.leaving = {'caddy'}
        journal = dict(target=self.new.hash, previous=self.state.data['active'], baseline=1, restart_postgres=False,
                       status='stopped', step='recovery', authorization=None)
        self.state.data['journal'] = journal
        self.state.save()
        self.assertTrue(Activator(self.state, self.store, self.edge).enforce_stopped())
        self.assertTrue(self.edge.proven)

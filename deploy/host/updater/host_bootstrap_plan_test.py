import os
import json
import copy
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from updater.deploy_contract import Selection
from updater.deploy_host import pins
from updater.deploy_state import State
from updater.deploy_store import Paths
from updater import deploy_bootstrap_recovery as recovery
from updater import contract_test as contract_fixtures
from updater.ingress_install_fixture import run_locked, stage_updater


ACTIVE = 'a' * 64
BUNDLE = 'b' * 64
OTHER = 'c' * 64
RECEIPT = {'serving_state_v1': {'reader_floor': 4, 'producer_floor': 5}}


class BootstrapPackagingTest(unittest.TestCase):
    def test_installer_publishes_bootstrap_module(self):
        with tempfile.TemporaryDirectory() as directory:
            source = stage_updater(directory)
            target = Path(os.path.realpath(directory)) / 'installed'
            run_locked(['bash', str(source / 'install-updater.sh'), str(source), str(target)],
                           check=True, capture_output=True)
            self.assertEqual((target / 'updater/deploy_bootstrap_recovery.py').read_bytes(),
                             (source / 'deploy_bootstrap_recovery.py').read_bytes())


class BootstrapReadTest(unittest.TestCase):
    def test_only_missing_final_component_is_absent(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(root)
            paths.state.mkdir(parents=True)
            path = paths.state / 'state.json'
            self.assertIsNone(recovery.load_previous(paths, os.geteuid()))
            state = State.bootstrap(path, ACTIVE, 10, 7, BUNDLE, release_floor=5)
            self.assertEqual(recovery.load_previous(paths, os.geteuid()).data, state.data)
            path.unlink()
            path.symlink_to(paths.state / 'missing-target')
            with self.assertRaises(ValueError):
                recovery.load_previous(paths, os.geteuid())
            path.unlink()
            path.write_bytes(b'{')
            path.chmod(0o600)
            with self.assertRaises(ValueError):
                recovery.load_previous(paths, os.geteuid())
            path.unlink()
            paths.state.rmdir()
            with self.assertRaises(ValueError):
                recovery.load_previous(paths, os.geteuid())

    def test_json_null_is_invalid_and_never_reopens(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(root)
            paths.state.mkdir(parents=True)
            path = paths.state / 'state.json'
            path.write_bytes(b'null')
            path.chmod(0o600)
            with mock.patch('updater.deploy_state.read_json_bytes', side_effect=AssertionError('reopened')):
                with self.assertRaises(ValueError):
                    recovery.load_previous(paths, os.geteuid())

    def test_duplicate_nonfinite_and_empty_state_are_not_absence(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(root)
            paths.state.mkdir(parents=True)
            path = paths.state / 'state.json'
            for raw in (b'', b'NaN', b'{"version":1,"version":1}', b'[]'):
                with self.subTest(raw=raw):
                    path.write_bytes(raw)
                    path.chmod(0o600)
                    with self.assertRaises(ValueError):
                        recovery.load_previous(paths, os.geteuid())
                    self.assertEqual(path.read_bytes(), raw)

    def test_state_descriptor_is_used_without_reopening(self):
        with tempfile.TemporaryDirectory() as root:
            paths = Paths(root)
            paths.state.mkdir(parents=True)
            path = paths.state / 'state.json'
            state = State.bootstrap(path, ACTIVE, 10, 7, BUNDLE, release_floor=5)
            with mock.patch('updater.deploy_state.read_json_bytes', side_effect=AssertionError('reopened')):
                self.assertEqual(recovery.load_previous(paths, os.geteuid()).data, state.data)


class LegacyBootstrapHistoryTest(unittest.TestCase):
    def fixture(self):
        case = contract_fixtures.ContractRunTest('test_receipt_written_before_journal_stays_held_through_legacy_bootstrap')
        case.setUp()
        self.addCleanup(case.doCleanups)
        case.host_files()
        return case

    def test_success_preserves_existing_accepted_and_consumed_history(self):
        case = self.fixture()
        state = State(case.state.path)
        state.data['failed'].append('e' * 64)
        state.data['consumed'].append('f' * 64)
        state.save()
        before = copy.deepcopy(state.data)
        self.assertEqual(case.app.bootstrap(case.old.hash), 0)
        self.assertEqual(State(case.state.path).data, before)

    def test_success_preserves_noncanonical_state_bytes_when_unchanged(self):
        case = self.fixture()
        value = State(case.state.path).data
        raw = json.dumps(value, indent=2).encode() + b'\n'
        case.state.path.write_bytes(raw)
        self.assertEqual(case.app.bootstrap(case.old.hash), 0)
        self.assertEqual(case.state.path.read_bytes(), raw)

    def test_successful_receipt_restore_preserves_history_and_state_bytes(self):
        case = self.fixture()
        self.assertEqual(case.app.run(), 0)
        state = State(case.state.path)
        active = state.data['active']
        self.assertEqual(active, case.enabling.hash)
        before = case.state.path.read_bytes()
        (case.paths.state / 'contracts.json').unlink()
        case.app.registry.find.return_value = case.enabling.directory
        case.paths.host.joinpath('images.env').write_bytes(pins(case.enabling.manifest))
        for name in ('server.env', 'web.env'):
            case.paths.host.joinpath(name).write_bytes(case.enabling.files[name])
        self.assertEqual(case.app.bootstrap(active, contracts=case.contracts_input(contract_fixtures.RECEIPT)), 0)
        self.assertEqual(case.state.path.read_bytes(), before)
        self.assertEqual(case.app.contracts.read(), contract_fixtures.RECEIPT)

    def test_receipt_remains_durable_if_later_proof_fails(self):
        case = self.fixture()
        self.assertEqual(case.app.run(), 0)
        before = case.state.path.read_bytes()
        (case.paths.state / 'contracts.json').unlink()
        case.app.registry.find.return_value = case.enabling.directory
        with mock.patch.object(case.app.host, 'confirm', side_effect=ValueError('synthetic proof failure')):
            self.assertEqual(case.app.bootstrap(case.enabling.hash,
                             contracts=case.contracts_input(contract_fixtures.RECEIPT)), 1)
        self.assertEqual(case.app.contracts.read(), contract_fixtures.RECEIPT)
        self.assertEqual(case.state.path.read_bytes(), before)

    def test_schema_drift_fails_without_rewriting_existing_bytes(self):
        case = self.fixture()
        before = case.state.path.read_bytes()
        case.schema = 8
        self.assertEqual(case.app.bootstrap(case.old.hash), 1)
        self.assertEqual(case.state.path.read_bytes(), before)

    def test_unsafe_state_is_not_treated_as_absent(self):
        for damaged in ('dangling', 'malformed'):
            with self.subTest(damaged=damaged):
                case = self.fixture()
                case.state.path.unlink()
                if damaged == 'dangling':
                    case.state.path.symlink_to(case.paths.state / 'absent')
                else:
                    case.state.path.write_bytes(b'{')
                    case.state.path.chmod(0o600)
                case.calls.clear()
                case.app.registry.find.reset_mock()
                self.assertEqual(case.app.bootstrap(case.old.hash), 1)
                case.app.registry.find.assert_not_called()
                self.assertFalse(any(args[:3] == ['systemctl', '--user', 'start'] for args, _ in case.calls))
                if damaged == 'dangling':
                    self.assertTrue(case.state.path.is_symlink())
                else:
                    self.assertEqual(case.state.path.read_bytes(), b'{')


class BootstrapPlanTest(unittest.TestCase):
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.path = Path(self.work.name) / 'state.json'
        self.state = State.bootstrap(self.path, ACTIVE, 10, 7, BUNDLE, release_floor=5)
        self.state.data['failed'] = [OTHER]
        self.state.data['consumed'] = ['d' * 64]
        self.state.save()
        self.candidate = SimpleNamespace(hash=ACTIVE,
            manifest={'sequence': 10, 'host_bundle': {'sha256': BUNDLE}})
        self.selection = Selection.of(RECEIPT)

    def test_existing_state_and_history_are_preserved_without_writes(self):
        before_bytes = self.path.read_bytes()
        before_data = copy.deepcopy(self.state.data)
        plan = recovery.plan_state(self.path, self.state, self.candidate, self.selection, 5, 7)
        self.assertEqual(self.path.read_bytes(), before_bytes)
        self.assertEqual(self.state.data, before_data)
        self.assertEqual(plan['history'], 'preserved')
        self.assertEqual(plan['state']['failed'], [OTHER])
        self.assertEqual(plan['state']['consumed'], ['d' * 64])
        self.assertEqual(plan['state']['accepted'], before_data['accepted'])
        self.assertEqual(plan['state']['contracts'], self.selection.receipt())

    def test_absent_state_produces_only_new_baseline_in_memory(self):
        self.path.unlink()
        plan = recovery.plan_state(self.path, None, self.candidate, self.selection, 5, 7)
        self.assertFalse(self.path.exists())
        self.assertEqual(plan['history'], 'new-baseline')
        self.assertEqual(plan['state']['active'], ACTIVE)
        self.assertEqual(plan['state']['failed'], [])
        self.assertEqual(plan['state']['contracts'], self.selection.receipt())

    def test_wrong_active_sequence_bundle_or_schema_refuses(self):
        for candidate, schema in ((SimpleNamespace(hash=OTHER, manifest=self.candidate.manifest), 7),
                                  (SimpleNamespace(hash=ACTIVE, manifest={'sequence': 11,
                                      'host_bundle': {'sha256': BUNDLE}}), 7),
                                  (SimpleNamespace(hash=ACTIVE, manifest={'sequence': 10,
                                      'host_bundle': {'sha256': OTHER}}), 7),
                                  (self.candidate, 8)):
            with self.subTest(candidate=candidate, schema=schema), self.assertRaises(ValueError):
                recovery.plan_state(self.path, self.state, candidate, self.selection, 5, schema)

    def test_open_journal_does_not_silently_change_receipt(self):
        previous = copy.deepcopy(self.state.data)
        previous['journal'] = {'target': OTHER, 'previous': ACTIVE, 'baseline': 7, 'restart_postgres': False,
                               'status': 'started', 'step': 'install', 'authorization': None}
        previous = State(self.path, previous)
        with self.assertRaises(ValueError):
            recovery.plan_state(self.path, previous, self.candidate, self.selection, 5, 7)

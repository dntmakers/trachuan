import json
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock

from updater.activation_test import RECEIPT, ActivationFixture, Crash
from updater import deploy_contract
from updater.deploy_contract import REGISTRY, Contracts, bootstrap_input, descriptor
from updater.deploy_host import pins
from updater.deploy_io import canonical
from updater.deploy_run import Updater
from updater.deploy_state import State
from updater.deploy_store import Candidate, Paths


ACTIVE = 'a' * 64
TARGET = 'b' * 64
STATE = 'serving_state_v1'
ROOT = 'sigstore_root_v1'
RECORD = 'activation_record_v2'
BASE = {'reader_floor': 101, 'producer_floor': 102}
START_CADDY = ['systemctl', '--user', 'start', 'trachuan-caddy.service']
GATED = {STATE: ('serving_bundles',), RECORD: ('activation_record_version',)}


def advert(baselines, enable, **extra):
    return canonical(dict(version=1, baselines=baselines, enable=enable, **extra))


def receipt(*names, base=BASE):
    return dict(version=1, baselines={name: dict(base) for name in names}, enable=sorted(names))


def state(active=110, floor=None, contracts=None, journal=None):
    data = dict(version=1, active=ACTIVE,
                accepted={'image': {str(active): {'hash': ACTIVE, 'status': 'active'}}, 'rollback': {}, 'corpus': {}},
                retained=[], failed=[], consumed=[], schemas={ACTIVE: 1}, installed_bundle=None, journal=journal)
    if floor is not None:
        data['release_floor'] = floor
    if contracts is not None:
        data['contracts'] = contracts
    return SimpleNamespace(data=data)


def journal(contracts=None):
    value = dict(target=TARGET, previous=ACTIVE, baseline=1, restart_postgres=False, status='started',
                 step='install', authorization=None)
    if contracts is not None:
        value['contracts'] = contracts
    return value


def nulled(loaded, journal=False):
    (loaded.data['journal'] if journal else loaded.data)['contracts'] = None
    return loaded


def candidate(sequence, raw=None, policy=None, **manifest):
    files = {'deploy-policy.json': canonical(policy or {})}
    if raw is not None:
        files['release-contracts.json'] = raw
    return Candidate(TARGET, dict(manifest, sequence=sequence), None, files)


class ContractTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.paths = Paths(temporary.name)
        self.paths.state.mkdir(parents=True)
        self.reset()
        self.contracts = Contracts(self.paths, frozenset(REGISTRY))
        self.file = self.paths.state / 'contracts.json'

    def reset(self):
        for directory in (self.paths.root / 'var', self.paths.root / 'var/lib'):
            directory.chmod(0o755)
        self.paths.state.chmod(0o700)

    def boot(self, target, previous, floor, proven):
        return self.contracts.bootstrap(target, self.contracts.history(previous, proven), floor)

    def write(self, value, mode=0o600):
        self.raw(canonical(value) + b'\n', mode)

    def raw(self, data, mode=0o600):
        self.file.write_bytes(data)
        self.file.chmod(mode)

    def test_enabling_target_cannot_select_below_its_baseline(self):
        enabling = advert({STATE: BASE}, [STATE])
        refusals = [
            (state(floor=101), candidate(120, enabling), 'stored release floor 101 is below contract baseline 102'),
            (state(), candidate(120, enabling), 'missing release floor'),
            (state(floor=102), candidate(101, enabling), 'image sequence 101 is below contract baseline 102'),
            (state(active=100, floor=102), candidate(120, enabling), 'image sequence 100 is below'),
        ]
        for loaded, target, message in refusals:
            with self.subTest(message=message, floor=loaded.data.get('release_floor')):
                with self.assertRaisesRegex(ValueError, message):
                    self.contracts.select(target, loaded)
        self.assertFalse(self.file.exists())
        selection = self.contracts.select(candidate(120, enabling), state(floor=102))
        self.assertTrue(selection.enabled(STATE))
        self.assertEqual(selection.receipt(), receipt(STATE))
        self.assertFalse(self.file.exists())

    def test_old_target_emits_exact_old_key_set(self):
        path = Path(self.paths.state) / 'state.json'
        legacy = State.bootstrap(path, ACTIVE, 110, 1, None)
        old = set(legacy.data)
        record = dict(legacy.data, serving_bundles={}, activation_record_version=1, contracts=receipt(STATE))
        for raw in (None, advert({STATE: BASE}, [])):
            with self.subTest(advertised=raw is not None):
                selection = self.contracts.select(candidate(120, raw), legacy)
                self.assertEqual(selection.names, ())
                self.assertIsNone(selection.receipt())
                emitted = selection.emit(record, GATED)
                self.assertEqual(set(emitted), old)
                State(path, emitted)
                with self.assertRaisesRegex(ValueError, 'not selected'):
                    selection.require(STATE)
                self.contracts.sync(selection)
                self.assertFalse(self.file.exists())
        enabled = self.contracts.select(candidate(120, advert({STATE: BASE}, [STATE])), state(floor=102))
        self.assertEqual(set(enabled.emit(record, GATED)), old | {'serving_bundles', 'contracts'})
        enabled.require(STATE)
        with self.assertRaisesRegex(ValueError, 'unknown contract'):
            enabled.emit(record, {'image_v3': ('x',)})

    def test_descriptor_is_strict_and_bounded(self):
        valid = advert({STATE: BASE}, [STATE])
        self.assertEqual(descriptor(valid), receipt(STATE))
        self.assertEqual(descriptor(advert({}, []))['enable'], [])
        malformed = [
            b'{"version":1,"baselines":{},"enable":[],"enable":[]}',
            b'{"version":1,"baselines":{"serving_state_v1":{"reader_floor":1,"reader_floor":1,"producer_floor":1}},'
            b'"enable":[]}',
            b'[]', b'not json', b'{"version":NaN,"baselines":{},"enable":[]}',
            advert({}, [], extra=1),
            canonical(dict(version=2, baselines={}, enable=[])),
            canonical(dict(version=True, baselines={}, enable=[])),
            canonical(dict(version=1.0, baselines={}, enable=[])),
            canonical(dict(version=1, enable=[])),
            canonical(dict(version=1, baselines=None, enable=[])),
            canonical(dict(version=1, baselines={}, enable=None)),
            advert({'image_v3': BASE}, []),
            advert({STATE: {'reader_floor': 101}}, []),
            advert({STATE: dict(BASE, extra=1)}, []),
            advert({STATE: None}, []),
            advert({ROOT: BASE, STATE: BASE}, [STATE, STATE]),
            advert({ROOT: BASE, STATE: BASE}, [ROOT, STATE]),
            advert({STATE: BASE}, [ROOT]),
            advert({STATE: BASE}, [1]),
            valid + b' ' * (16 * 1024),
        ]
        for value in (0, -1, True, None, 1.5, '101'):
            malformed.append(advert({STATE: dict(BASE, reader_floor=value)}, []))
        for raw in malformed:
            with self.subTest(raw=raw[:80]):
                with self.assertRaises(ValueError):
                    descriptor(raw)
                with self.assertRaises(ValueError):
                    self.contracts.select(candidate(120, raw), state(floor=102))

    def test_receipt_keeps_enabled_contracts_without_advertisement(self):
        stored = receipt(STATE)
        self.write(stored)
        committed = state(floor=102, contracts=stored, journal=journal(stored))
        for raw in (None, advert({}, []), advert({STATE: BASE}, [])):
            with self.subTest(advertised=raw):
                selection = self.contracts.select(candidate(120, raw), committed)
                self.assertEqual(selection.receipt(), stored)
        with self.assertRaisesRegex(ValueError, 'image sequence 101'):
            self.contracts.select(candidate(101), committed)
        for changed in ({'reader_floor': 101, 'producer_floor': 103}, {'reader_floor': 100, 'producer_floor': 102}):
            for enable in ([], [STATE]):
                with self.subTest(changed=changed, enable=enable):
                    with self.assertRaisesRegex(ValueError, 'baseline changed'):
                        self.contracts.select(candidate(120, advert({STATE: changed}, enable)), committed)
        self.assertEqual(self.contracts.for_run(committed).receipt(), stored)
        with self.assertRaisesRegex(ValueError, 'stored release floor 101'):
            self.contracts.for_run(state(floor=101, contracts=stored, journal=journal(stored)))
        with self.assertRaisesRegex(ValueError, 'missing release floor'):
            self.contracts.for_run(state(contracts=stored))

    def test_receipt_file_must_agree_with_state_and_journal(self):
        stored, larger = receipt(STATE), receipt(STATE, RECORD)
        disagreements = [
            (None, state(floor=102, contracts=stored)),
            (None, state(floor=102, journal=journal(stored))),
            (stored, state(floor=102)),
            (stored, state(floor=102, journal=journal())),
            (larger, state(floor=102, contracts=stored)),
            (larger, state(floor=102, contracts=stored, journal=journal(stored))),
            (stored, state(floor=102, contracts=stored, journal=journal())),
            (stored, state(floor=102, contracts=larger, journal=journal(stored))),
            (stored, state(floor=102, contracts=stored, journal=journal(receipt(STATE, base={
                'reader_floor': 101, 'producer_floor': 101})))),
            (stored, state(floor=102, contracts=dict(stored, enable=[]))),
            (stored, state(floor=102, contracts=dict(stored, extra=1))),
            (None, nulled(state(floor=102))),
            (None, nulled(state(floor=102, journal=journal()), journal=True)),
            (stored, nulled(state(floor=102, contracts=stored, journal=journal(stored)), journal=True)),
        ]
        for durable, loaded in disagreements:
            with self.subTest(durable=durable, data=loaded.data.get('contracts'), journal=loaded.data['journal']):
                self.file.unlink(missing_ok=True)
                if durable is not None:
                    self.write(durable)
                with self.assertRaises(ValueError):
                    self.contracts.for_run(loaded)
                with self.assertRaises(ValueError):
                    self.contracts.select(candidate(120), loaded)
        self.write(larger)
        opened = state(floor=102, contracts=stored, journal=journal(larger))
        self.assertEqual(self.contracts.for_run(opened).receipt(), larger)
        first = state(floor=102, journal=journal(larger))
        self.assertEqual(self.contracts.for_run(first).receipt(), larger)

    def test_executing_updater_refuses_unsupported_contracts(self):
        narrow = Contracts(self.paths, frozenset({STATE}))
        with self.assertRaisesRegex(ValueError, 'unsupported'):
            narrow.select(candidate(120, advert({RECORD: BASE}, [RECORD])), state(floor=102))
        self.write(receipt(RECORD))
        with self.assertRaisesRegex(ValueError, 'unsupported'):
            narrow.for_run(state(floor=102, contracts=receipt(RECORD)))
        with self.assertRaisesRegex(ValueError, 'unknown contract'):
            Contracts(self.paths, frozenset({'image_v3'}))

    def test_dependencies_are_prerequisites_not_enables(self):
        with self.assertRaisesRegex(ValueError, 'requires serving_state_v1'):
            self.contracts.select(candidate(120, advert({ROOT: BASE, STATE: BASE}, [ROOT])), state(floor=102))
        self.write(receipt(STATE))
        loaded = state(floor=102, contracts=receipt(STATE), journal=journal(receipt(STATE)))
        selection = self.contracts.select(candidate(120, advert({ROOT: BASE}, [ROOT])), loaded)
        self.assertEqual(selection.names, (STATE, ROOT))
        self.file.unlink()
        pair = sorted(REGISTRY)
        with self.assertRaisesRegex(ValueError, 'requires'):
            self.contracts.select(candidate(120, advert({'pair_v1': BASE}, ['pair_v1'])), state(floor=102))
        full = self.contracts.select(candidate(120, advert({n: BASE for n in pair}, pair)), state(floor=102))
        self.assertEqual(sorted(full.names), pair)

    def test_sync_writes_private_receipt_and_never_reduces(self):
        legacy = Contracts(self.paths, frozenset()).select(candidate(120), state())
        selection = self.contracts.select(candidate(120, advert({STATE: BASE}, [STATE])), state(floor=102))
        self.contracts.sync(selection)
        self.assertEqual(self.file.stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.file.read_bytes(), canonical(receipt(STATE)) + b'\n')
        self.assertEqual(self.contracts.read(), receipt(STATE))
        self.write(receipt(STATE, RECORD))
        with self.assertRaisesRegex(ValueError, 'cannot be reduced'):
            self.contracts.sync(selection)
        self.write(receipt(STATE, base={'reader_floor': 101, 'producer_floor': 101}))
        with self.assertRaisesRegex(ValueError, 'cannot be reduced'):
            self.contracts.sync(selection)
        with self.assertRaisesRegex(ValueError, 'cannot be reduced'):
            self.contracts.sync(legacy)

    def test_wrong_owner_refuses_receipt_tree_and_file(self):
        self.write(receipt(STATE))
        foreign = os.geteuid() + 1
        with self.assertRaisesRegex(ValueError, 'unsafe contract receipt directory'):
            Contracts(self.paths, frozenset(REGISTRY), owner=foreign).read()
        real = os.fstat
        def fstat(number):
            values = list(real(number))
            values[4] = foreign
            return os.stat_result(values)
        with mock.patch('updater.deploy_contract.os.fstat', side_effect=fstat):
            with self.assertRaisesRegex(ValueError, 'unsafe contract receipt file'):
                self.contracts.read()
        self.assertEqual(self.contracts.read(), receipt(STATE))

    def test_bootstrap_requires_known_history_and_a_covering_input(self):
        path = Path(self.paths.root) / 'input.json'
        def given(value):
            path.write_bytes(canonical(value))
            return bootstrap_input(path)
        empty = dict(version=1, baselines={}, enable=[])
        with self.assertRaisesRegex(ValueError, 'contract history unknown'):
            self.boot(candidate(120), None, 102, None)
        self.assertEqual(self.boot(candidate(120), None, 0, given(empty)).names, ())
        self.write(receipt(STATE))
        for value in (empty, receipt(RECORD), receipt(STATE, base={'reader_floor': 101, 'producer_floor': 101})):
            with self.subTest(input=value), self.assertRaisesRegex(ValueError, 'does not cover'):
                self.boot(candidate(120), None, 102, given(value))
        with self.assertRaisesRegex(ValueError, 'missing release floor'):
            self.boot(candidate(120), None, 0, given(receipt(STATE)))
        with self.assertRaisesRegex(ValueError, 'stored release floor 101'):
            self.boot(candidate(120), None, 101, given(receipt(STATE)))
        with self.assertRaisesRegex(ValueError, 'image sequence 101'):
            self.boot(candidate(101), None, 102, given(receipt(STATE)))
        selection = self.boot(candidate(120), None, 102, given(receipt(STATE, RECORD)))
        self.assertEqual(selection.names, (RECORD, STATE))
        self.write(receipt(STATE, RECORD))
        intact = state(floor=102, journal=journal(receipt(STATE, RECORD)))
        self.assertEqual(self.boot(candidate(120), intact, 102, None).names, (RECORD, STATE))
        enabling = candidate(120, advert({ROOT: BASE}, [ROOT]))
        self.assertEqual(self.boot(enabling, intact, 102, None).names, (RECORD, STATE, ROOT))
        conflicting = state(floor=102, contracts=receipt(STATE, base={'reader_floor': 101, 'producer_floor': 101}))
        for proven in (None, receipt(STATE, RECORD)):
            with self.subTest(proven=proven), self.assertRaises(deploy_contract.ContractError):
                self.boot(candidate(120), conflicting, 102, proven)
        with self.assertRaisesRegex(ValueError, 'unsupported'):
            narrow = Contracts(self.paths, frozenset({RECORD}))
            narrow.bootstrap(candidate(120), narrow.history(intact, None), 102)

    def test_bootstrap_requires_input_when_recorded_history_outlives_its_receipt_file(self):
        larger = receipt(STATE, RECORD)
        outlived = [(None, state(floor=102, contracts=receipt(STATE), journal=journal(receipt(STATE)))),
                    (None, state(floor=102, journal=journal(receipt(STATE)))),
                    (receipt(STATE), state(floor=102, contracts=larger, journal=journal(larger)))]
        for durable, intact in outlived:
            with self.subTest(durable=durable, data=intact.data.get('contracts')):
                self.file.unlink(missing_ok=True)
                if durable is not None:
                    self.write(durable)
                with self.assertRaisesRegex(deploy_contract.ContractError, 'requires --contracts'):
                    self.boot(candidate(120), intact, 102, None)
                self.assertEqual(self.boot(candidate(120), intact, 102, larger).names, (RECORD, STATE))
        self.file.unlink()
        self.assertEqual(self.boot(candidate(120), state(floor=102), 102, None).names, ())

    def test_bootstrap_validates_persisted_history_before_candidate_and_input(self):
        error, failure = deploy_contract.ContractError, deploy_contract.contract_failure
        self.write(receipt(STATE))
        committed = dict(contracts=receipt(STATE), journal=journal(receipt(STATE)))
        for contracts, intact, message in ((self.contracts, state(floor=101, **committed), 'stored release floor 101'),
                                           (self.contracts, state(**committed), 'missing release floor'),
                                           (Contracts(self.paths, frozenset({RECORD})), state(floor=102, **committed),
                                            'unsupported contract serving_state_v1')):
            with self.subTest(message=message), self.assertRaisesRegex(error, message):
                contracts.history(intact, None)
        with self.assertRaisesRegex(error, 'unsupported contract serving_state_v1'):
            Contracts(self.paths, frozenset({RECORD})).history(None, receipt(STATE))
        self.write(receipt(ROOT))
        with self.assertRaisesRegex(error, 'requires serving_state_v1'):
            self.contracts.history(state(floor=102, contracts=receipt(ROOT), journal=journal(receipt(ROOT))), None)
        with self.assertRaisesRegex(error, 'requires serving_state_v1'):
            self.contracts.history(None, receipt(STATE, ROOT))
        self.write(receipt(STATE))
        refusals = [(self.contracts.history(None, receipt(STATE)), candidate(120), 0),
                    (self.contracts.history(state(floor=102, **committed), None), candidate(101), 102),
                    (self.contracts.history(None, receipt(STATE, RECORD)), candidate(120), 102)]
        narrow = Contracts(self.paths, frozenset({STATE}))
        for history, target, floor in refusals:
            with self.subTest(target=target.manifest, floor=floor), self.assertRaises(ValueError) as caught:
                narrow.bootstrap(target, history, floor)
            self.assertFalse(failure(caught.exception))

    def test_persisted_receipt_failures_are_contract_errors_and_candidate_refusals_are_not(self):
        error = deploy_contract.ContractError
        self.write(receipt(STATE), 0o644)
        with self.assertRaises(error):
            self.contracts.read()
        self.write(receipt(STATE))
        for loaded in (state(floor=102), state(floor=101, contracts=receipt(STATE)),
                       state(floor=102, contracts=None), state(floor=102, contracts=receipt(STATE), journal=journal())):
            with self.subTest(data=loaded.data.get('contracts'), floor=loaded.data.get('release_floor')):
                with self.assertRaises(error):
                    self.contracts.for_run(loaded)
        conflicting = state(floor=102, contracts=receipt(STATE, base={'reader_floor': 101, 'producer_floor': 101}))
        with self.assertRaises(error):
            self.boot(candidate(120), conflicting, 102, None)
        self.file.unlink()
        for target in (candidate(120, advert({RECORD: BASE}, [RECORD])), candidate(101, advert({STATE: BASE}, [STATE])),
                       candidate(120, b'{'), candidate(120, policy={'sigstore_root': {'sha256': 'c' * 64}})):
            with self.subTest(files=target.files), self.assertRaises(ValueError) as caught:
                Contracts(self.paths, frozenset({STATE})).select(target, state(floor=102))
            self.assertFalse(deploy_contract.contract_failure(caught.exception))
        wrapped = ValueError('state missing or invalid')
        wrapped.__cause__ = error('journal contracts')
        self.assertTrue(deploy_contract.contract_failure(wrapped))

    def test_bootstrap_input_is_one_bounded_regular_file(self):
        path = Path(self.paths.root) / 'input.json'
        target = Path(self.paths.root) / 'target.json'
        target.write_bytes(canonical(receipt(STATE)))
        cases = [
            lambda: None,
            lambda: path.symlink_to(target),
            lambda: path.mkdir(),
            lambda: os.mkfifo(path),
            lambda: path.write_bytes(canonical(receipt(STATE)) + b' ' * (16 * 1024)),
            lambda: path.write_bytes(b'{"version":1,"baselines":{},"enable":[],"enable":[]}'),
            lambda: path.write_bytes(canonical(dict(version=1, baselines={STATE: BASE}, enable=[]))),
        ]
        for index, damage in enumerate(cases):
            with self.subTest(case=index):
                if path.is_dir() and not path.is_symlink():
                    path.rmdir()
                path.unlink(missing_ok=True)
                damage()
                with self.assertRaises(ValueError):
                    bootstrap_input(path)
        path.unlink()
        path.write_bytes(canonical(receipt(STATE)))
        self.assertEqual(bootstrap_input(path), receipt(STATE))

    def test_new_target_inputs_require_their_contracts(self):
        cases = [
            (dict(policy={'sigstore_root': {'sha256': 'c' * 64}}), ROOT),
            (dict(policy={'activation_record_version': 2}), RECORD),
            (dict(policy={'activation_record_version': 1}), RECORD),
            (dict(version=2), 'image_v2'),
            (dict(corpus_release={'release': '20990101'}), 'pair_v1'),
        ]
        for fields, name in cases:
            for raw in (None, advert({name: BASE}, [])):
                with self.subTest(name=name, advertised=raw is not None):
                    with self.assertRaisesRegex(ValueError, 'contract ' + name + ' is not selected'):
                        self.contracts.select(candidate(120, raw, **fields), state(floor=102))
                    with self.assertRaisesRegex(ValueError, 'contract ' + name + ' is not selected'):
                        self.boot(candidate(120, raw, **fields), None, 102,
                                                 dict(version=1, baselines={}, enable=[]))
        enabled = candidate(120, advert({RECORD: BASE}, [RECORD]), policy={'activation_record_version': 2})
        self.assertTrue(self.contracts.select(enabled, state(floor=102)).enabled(RECORD))
        with self.assertRaises(ValueError):
            self.contracts.select(Candidate(TARGET, {'sequence': 120}, None, {'deploy-policy.json': b'[]'}),
                                  state(floor=102))

    def test_unsafe_or_invalid_receipt_file_stops(self):
        other = self.paths.state / 'other.json'
        cases = [
            lambda: self.write(receipt(STATE), 0o644),
            lambda: self.write(dict(version=1, baselines={}, enable=[])),
            lambda: self.write(dict(version=1, baselines={STATE: BASE, ROOT: BASE}, enable=[STATE])),
            lambda: self.raw(canonical(receipt(STATE)) + b' ' * (16 * 1024)),
            lambda: self.raw(b'{"version":1,"baselines":{},"enable":[],"version":1}'),
            lambda: self.file.symlink_to(other),
            lambda: os.link(other, self.file),
            lambda: self.file.mkdir(),
            lambda: os.mkfifo(self.file, 0o600),
            lambda: (self.write(receipt(STATE)), self.paths.state.chmod(0o720)),
            lambda: (self.write(receipt(STATE)), (self.paths.root / 'var').chmod(0o757)),
        ]
        for index, damage in enumerate(cases):
            with self.subTest(case=index):
                self.reset()
                if self.file.is_dir() and not self.file.is_symlink():
                    self.file.rmdir()
                self.file.unlink(missing_ok=True)
                other.write_bytes(canonical(receipt(STATE)) + b'\n')
                other.chmod(0o600)
                damage()
                with self.assertRaises(ValueError):
                    self.contracts.read()
                with self.assertRaises(ValueError):
                    self.contracts.for_run(state(floor=102, contracts=receipt(STATE)))
        self.reset()


class ContractRunTest(ActivationFixture, unittest.TestCase):
    def setUp(self):
        super().setUp()
        for path in (self.paths.lock, self.paths.backup_lock, self.paths.mode):
            path.parent.mkdir(parents=True, exist_ok=True)
        self.paths.backup_lock.touch()
        self.paths.mode.write_text('activate\n')
        self.paths.policy.write_bytes(canonical(self.rules))
        for target in ('updater.deploy_run.Secrets.run', 'updater.deploy_run.Verifier.images'):
            patch = mock.patch(target, return_value=True)
            patch.start()
            self.addCleanup(patch.stop)
        self.app = Updater(self.paths, self.runner)
        self.app.phases = ('secrets', 'images')
        self.app.registry = mock.Mock()
        self.app.registry.latest_rollback.return_value = None
        self.app.contracts = Contracts(self.paths, frozenset(REGISTRY))
        self.state.data['release_floor'] = 14
        self.state.save()
        self.enabling = self.advertised(16, b'enabling', {'release-contracts.json': canonical(RECEIPT)})
        self.app.registry.fetch.return_value = self.enabling.directory

    def stored(self):
        return State(self.state.path).data

    def message(self):
        return json.loads(self.paths.result.read_bytes())['message']

    def host_files(self, candidate=None):
        candidate = candidate or self.old
        self.app.registry.find.return_value = candidate.directory
        self.paths.host.joinpath('images.env').write_bytes(pins(candidate.manifest))
        for name in ('server.env', 'web.env'):
            self.paths.host.joinpath(name).write_bytes(candidate.files[name])

    def test_committed_receipt_survives_targets_without_advertisement(self):
        self.assertEqual(self.app.run(), 0)
        data = self.stored()
        self.assertEqual((data['active'], data['contracts'], data['journal']['contracts']),
                         (self.enabling.hash, RECEIPT, RECEIPT))
        self.assertEqual(self.app.contracts.read(), RECEIPT)
        later = self.candidate(17, b'later')
        self.app.registry.fetch.return_value = later.directory
        self.assertEqual(self.app.run(), 0)
        data = self.stored()
        self.assertEqual((data['active'], data['contracts'], data['journal']['contracts']), (later.hash, RECEIPT, RECEIPT))

    def test_missing_floor_refuses_enabling_target_before_contract_output(self):
        del self.state.data['release_floor']
        self.state.save()
        self.calls.clear()
        self.assertEqual(self.app.run(), 1)
        self.assertIn('missing release floor', self.message())
        self.assertIsNone(self.stored()['journal'])
        self.assertFalse((self.paths.state / 'contracts.json').exists())
        self.assertFalse(any('install.sh' in ' '.join(args) for args, _ in self.calls))

    def test_open_enabling_journal_recovers_baseline_and_keeps_receipt(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.app.run()
        data = self.stored()
        self.assertEqual((data['journal']['status'], data['journal']['contracts'], 'contracts' in data),
                         ('started', RECEIPT, False))
        self.assertEqual(self.app.contracts.read(), RECEIPT)
        self.assertEqual(self.app.run(), 1)
        data = self.stored()
        self.assertEqual((data['active'], data['journal']['status'], data['contracts']),
                         (self.old.hash, 'rolled_back', RECEIPT))

    def assert_held_refusal(self, before):
        self.assertEqual(self.message(), 'bootstrap container not running')
        self.assertTrue(self.paths.hold.exists())
        self.assertTrue((self.paths.holds_state / 'holds' / 'deploy-hold').exists())
        self.assertEqual(self.state.path.read_bytes() if self.state.path.exists() else None, before)
        self.assertEqual(self.app.contracts.read(), RECEIPT)
        self.assertNotIn(START_CADDY, [args for args, _ in self.calls])

    def test_receipt_written_before_journal_stays_held_through_legacy_bootstrap(self):
        sync = self.app.contracts.sync
        def interrupted(selection):
            sync(selection)
            raise Crash()
        with mock.patch.object(self.app.contracts, 'sync', side_effect=interrupted), self.assertRaises(Crash):
            self.app.run()
        before = self.state.path.read_bytes()
        self.assertIsNone(json.loads(before)['journal'])
        self.app.registry.reset_mock()
        self.assertEqual(self.app.run(), 1)
        self.assertIn('contract receipt disagrees', self.message())
        self.assertTrue(self.paths.hold.exists())
        self.app.registry.fetch.assert_not_called()
        self.assertEqual(self.state.path.read_bytes(), before)
        self.host_files()
        self.calls.clear()
        self.assertEqual(self.app.bootstrap(self.old.hash), 1)
        self.assert_held_refusal(before)
        self.assertEqual(self.app.run(), 1)
        self.assertIn('contract receipt disagrees', self.message())
        self.assertTrue(self.paths.hold.exists())
        self.assertEqual(self.state.path.read_bytes(), before)

    def test_bootstrap_keeps_hold_and_never_starts_caddy_without_verified_evidence(self):
        for failure in ('receipt', 'floor', 'identity', 'stopped'):
            with self.subTest(failure=failure):
                self.setUp()
                self.host_files()
                self.app.host.hold()
                self.app.host.systemctl('stop', 'caddy')
                before = self.state.path.read_bytes()
                if failure == 'identity':
                    self.paths.host.joinpath('images.env').write_bytes(b'SERVER_IMAGE=wrong\n')
                contracts = self.contracts_input({'invalid': True}) if failure == 'receipt' else None
                self.calls.clear()
                self.assertEqual(self.app.bootstrap(self.old.hash, release_floor=15 if failure == 'floor' else 14,
                                                    contracts=contracts), 1)
                expected = {'receipt': 'contract', 'floor': 'floor',
                            'identity': 'bootstrap images', 'stopped': 'bootstrap container not running'}
                self.assertIn(expected[failure], self.message())
                self.assertTrue(self.paths.hold.exists())
                self.assertTrue((self.paths.holds_state / 'holds' / 'deploy-hold').exists())
                self.assertEqual(self.state.path.read_bytes(), before)
                self.assertFalse(any(args[:3] == ['systemctl', '--user', 'start'] and
                                     'trachuan-caddy.service' in args for args, _ in self.calls))

    def test_bootstrap_with_committed_receipt_but_lost_receipt_file_requires_input_and_holds(self):
        self.assertEqual(self.app.run(), 0)
        (self.paths.state / 'contracts.json').unlink()
        before = self.state.path.read_bytes()
        self.host_files(self.enabling)
        self.calls.clear()
        self.assertEqual(self.app.bootstrap(self.enabling.hash), 1)
        self.assertIn('requires --contracts', self.message())
        self.assertTrue(self.paths.hold.exists())
        self.assertIn(['systemctl', '--user', 'stop', 'trachuan-caddy.service'], [args for args, _ in self.calls])
        self.assertEqual(self.state.path.read_bytes(), before)
        self.assertFalse((self.paths.state / 'contracts.json').exists())
        self.calls.clear()
        self.assertEqual(self.app.bootstrap(self.enabling.hash, contracts=self.contracts_input(RECEIPT)), 1)
        self.assert_held_refusal(before)

    def test_bootstrap_holds_when_persisted_history_exceeds_stored_floor_or_support(self):
        def lower_floor():
            state = State(self.state.path)
            state.data['release_floor'] = 13
            state.save()
        for name, damage, message in (('floor', lower_floor, 'stored release floor 13'),
                                      ('support', lambda: setattr(self.app, 'contracts', Contracts(self.paths, frozenset())),
                                       'unsupported contract serving_state_v1')):
            with self.subTest(case=name):
                self.setUp()
                self.assertEqual(self.app.run(), 0)
                damage()
                self.host_files()
                before = self.state.path.read_bytes()
                self.calls.clear()
                self.assertEqual(self.app.bootstrap(self.old.hash, release_floor=14), 1)
                self.assertIn(message, self.message())
                self.assertTrue(self.paths.hold.exists())
                self.assertIn(['systemctl', '--user', 'stop', 'trachuan-caddy.service'], [args for args, _ in self.calls])
                self.assertEqual(self.state.path.read_bytes(), before)
                self.app.registry.find.assert_not_called()

    def test_lost_state_after_receipt_and_journal_requires_covering_input(self):
        self.crash_step = 'migrate'
        with self.assertRaises(Crash):
            self.app.run()
        self.state.path.unlink()
        self.assertEqual(self.app.run(), 1)
        self.host_files()
        cases = ((None, 14, 'contract history unknown'),
                 (dict(version=1, baselines={}, enable=[]), 14, 'does not cover'),
                 (RECEIPT, None, 'missing release floor'))
        for value, floor, message in cases:
            with self.subTest(message=message):
                self.calls.clear()
                path = self.contracts_input(value) if value is not None else None
                self.assertEqual(self.app.bootstrap(self.old.hash, release_floor=floor, contracts=path), 1)
                self.assertIn(message, self.message())
                self.assertFalse(self.state.path.exists())
                self.assertEqual(self.app.contracts.read(), RECEIPT)
                self.assertFalse(any('systemctl' in args for args, _ in self.calls))
        self.app.rules = dict(self.rules, release_floor=14)
        self.assertEqual(self.app.bootstrap(self.old.hash, contracts=self.contracts_input(RECEIPT)), 1)
        self.assertIn('missing release floor', self.message())
        self.assertFalse(self.state.path.exists())
        self.calls.clear()
        self.assertEqual(self.app.bootstrap(self.old.hash, release_floor=14, contracts=self.contracts_input(RECEIPT)), 1)
        self.assert_held_refusal(None)

    def test_lost_state_without_a_hold_rebuilds_from_covering_input_and_floor(self):
        self.assertEqual(self.app.run(), 0)
        self.assertFalse(self.paths.hold.exists())
        self.state.path.unlink()
        self.app.registry.find.return_value = self.enabling.directory
        self.paths.host.joinpath('images.env').write_bytes(pins(self.enabling.manifest))
        for name in ('server.env', 'web.env'):
            self.paths.host.joinpath(name).write_bytes(self.enabling.files[name])
        for floor, contracts, message in ((14, None, 'contract history unknown'), (None, RECEIPT, 'missing release floor')):
            with self.subTest(message=message):
                path = self.contracts_input(contracts) if contracts is not None else None
                self.assertEqual(self.app.bootstrap(self.enabling.hash, release_floor=floor, contracts=path), 1)
                self.assertIn(message, self.message())
                self.assertFalse(self.state.path.exists() or self.paths.hold.exists())
        self.assertEqual(self.app.bootstrap(self.enabling.hash, release_floor=14, contracts=self.contracts_input(RECEIPT)), 0)
        data = self.stored()
        self.assertEqual((data['active'], data['contracts'], data['journal'], data['release_floor']),
                         (self.enabling.hash, RECEIPT, None, 14))
        self.assertFalse(self.paths.hold.exists())


if __name__ == '__main__':
    unittest.main()

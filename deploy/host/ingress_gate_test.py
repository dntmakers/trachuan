from contextlib import contextmanager
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).with_name('ingress-hold.py')
BOOT = '0123456789abcdef0123456789abcdef'
INVOCATION = 'fedcba9876543210fedcba9876543210'
GATE_PID, CONTROLLER_PID = 4242, 4343
H = 'a' * 64


def load():
    spec = importlib.util.spec_from_file_location('ingress_gate_under_test', SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def encode(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode() + b'\n'


def proc_stat(pid, ticks):
    return f'{pid} (py) thon) S 1 {pid} {pid} 0 -1 4194560 1 0 0 0 0 0 0 0 20 0 1 0 {ticks} 1 1\n'.encode()


class GateHost:
    def __init__(self, test):
        temp = tempfile.TemporaryDirectory()
        test.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.root.chmod(0o755)
        self.module = load()
        self.group = self.root.stat().st_gid
        self.runtime = self.root / 'run/trachuan-ingress'
        self.state = self.root / 'srv/trachuan/state'
        self.holds = self.state / 'holds'
        self.libexec = self.root / 'usr/local/libexec/trachuan'
        for path in (self.runtime, self.holds, self.libexec, self.root / 'proc/sys/kernel/random'):
            path.mkdir(parents=True)
        for path in (self.runtime, self.holds, self.libexec, self.state):
            path.chmod(0o755)
        self.helper = self.libexec / 'ingress-hold.py'
        self.helper.write_bytes(SCRIPT.read_bytes())
        self.helper.chmod(0o755)
        (self.root / 'proc/sys/kernel/random/boot_id').write_text(
            f'{BOOT[:8]}-{BOOT[8:12]}-{BOOT[12:16]}-{BOOT[16:20]}-{BOOT[20:]}\n')
        self.process(GATE_PID, '700')
        self.process(CONTROLLER_PID, '600')
        self.clock = [1000]
        self.sleeps = []
        self.environ = {'INVOCATION_ID': INVOCATION}

    def process(self, pid, ticks):
        (self.root / f'proc/{pid}').mkdir(exist_ok=True)
        (self.root / f'proc/{pid}/stat').write_bytes(proc_stat(pid, ticks))

    def write(self, path, data, mode=0o644):
        path.write_bytes(data)
        path.chmod(mode)
        return data

    def capability(self, mode='legacy', helper=None):
        helper = hashlib.sha256(self.helper.read_bytes()).hexdigest() if helper is None else helper
        value = dict(version=1, contract='ingress_recovery_v1', mode=mode, selection=H, manifest=H,
                     helper=helper, updater=H, floor='0' if mode == 'legacy' else '7')
        return self.write(self.state / 'ingress-capability.json', encode(value))

    def election(self, mode='legacy', boot=BOOT, projection=None):
        if projection is None:
            projection = hashlib.sha256((self.state / 'ingress-capability.json').read_bytes()).hexdigest()
        return self.write(self.runtime / 'election.json',
                          encode(dict(version=1, boot=boot, projection=projection, mode=mode)))

    def permit(self, scope='public', **changes):
        binding = dict(kind='bound', boot=BOOT, attempt=1, authority={'kind': 'automatic'}, job=7,
                       invocation=INVOCATION, gate={'pid': GATE_PID, 'start_ticks': '700'},
                       controller={'pid': CONTROLLER_PID, 'start_ticks': '600'}, issued_ms='900',
                       expires_ms='5900', scope=scope)
        binding.update(changes)
        return self.write(self.runtime / 'caddy-permit.json',
                          encode(dict(version=1, generation=H, transaction=H, binding=binding)))

    def ready(self, mode='legacy'):
        self.capability(mode)
        self.election(mode)

    def now(self):
        return self.clock[0]

    def sleep(self, seconds):
        self.sleeps.append(seconds)
        self.clock[0] += round(seconds * 1000)

    def gate(self, **overrides):
        options = dict(root=self.root, owner=os.getuid(), group=self.group, environ=self.environ, pid=GATE_PID,
                       now=self.now, sleep=self.sleep)
        options.update(overrides)
        return self.module.Gate(**options)

    def caddy(self, **overrides):
        return self.module.main(['caddy'], gate=lambda: self.gate(**overrides))

    @contextmanager
    def foreign(self, path, field='st_uid'):
        target = os.lstat(path)
        real_fstat, real_lstat = os.fstat, os.lstat
        def change(info):
            if (info.st_dev, info.st_ino) != (target.st_dev, target.st_ino):
                return info
            values = list(info[:10])
            values[4 if field == 'st_uid' else 5] = getattr(info, field) + 1
            return os.stat_result(values)
        with mock.patch.multiple(os, fstat=lambda fd: change(real_fstat(fd)),
                                 lstat=lambda path, **kw: change(real_lstat(path, **kw))), \
                mock.patch.object(Path, 'lstat', lambda node: change(real_lstat(node))):
            yield


class GateOrderTest(unittest.TestCase):
    def setUp(self):
        self.host = GateHost(self)

    def test_legacy_election_without_holds_allows_start(self):
        self.host.ready()
        self.assertEqual(self.host.caddy(), 0)

    def test_missing_runtime_directory_denies_before_anything_else(self):
        self.host.write(self.host.state / 'ingress-capability.json', b'{')
        for path in self.host.runtime.iterdir():
            path.unlink()
        self.host.runtime.rmdir()
        self.assertEqual(self.host.caddy(), 75)

    def test_unsafe_runtime_directory_is_invalid(self):
        self.host.ready()
        self.host.runtime.chmod(0o775)
        self.assertEqual(self.host.caddy(), 255)
        self.host.runtime.chmod(0o755)
        with self.host.foreign(self.host.runtime):
            self.assertEqual(self.host.caddy(), 255)
        with self.host.foreign(self.host.runtime, 'st_gid'):
            self.assertEqual(self.host.caddy(), 255)
        moved = self.host.root / 'run/real'
        self.host.runtime.rename(moved)
        self.host.runtime.symlink_to(moved)
        self.assertEqual(self.host.caddy(), 255)

    def test_missing_election_denies_and_masks_bad_projection(self):
        self.host.write(self.host.state / 'ingress-capability.json', b'{')
        self.assertEqual(self.host.caddy(), 75)
        (self.host.state / 'ingress-capability.json').unlink()
        self.assertEqual(self.host.caddy(), 75)

    def test_unsafe_or_malformed_election_is_invalid(self):
        self.host.ready()
        election = self.host.runtime / 'election.json'
        good = election.read_bytes()
        for data in (b'{', b'{}', good.rstrip(b'\n') + b' ' * 4096):
            with self.subTest(data=data[:20]):
                self.host.write(election, data)
                self.assertEqual(self.host.caddy(), 255)
        self.host.write(election, good, 0o664)
        self.assertEqual(self.host.caddy(), 255)
        self.host.write(election, good)
        with self.host.foreign(election):
            self.assertEqual(self.host.caddy(), 255)
        election.rename(self.host.root / 'election.json')
        election.symlink_to(self.host.root / 'election.json')
        self.assertEqual(self.host.caddy(), 255)
        election.unlink()
        election.mkdir()
        self.assertEqual(self.host.caddy(), 255)

    def test_projection_must_exist_and_be_safe_once_elected(self):
        self.host.ready()
        projection = self.host.state / 'ingress-capability.json'
        good = projection.read_bytes()
        projection.unlink()
        self.assertEqual(self.host.caddy(), 255)
        for data in (b'{', b'[]', good.rstrip(b'\n') + b' ' * 4096):
            with self.subTest(data=data[:20]):
                self.host.write(projection, data)
                self.assertEqual(self.host.caddy(), 255)
        self.host.write(projection, good, 0o600)
        self.assertEqual(self.host.caddy(), 255)
        self.host.write(projection, good)
        with self.host.foreign(projection):
            self.assertEqual(self.host.caddy(), 255)
        projection.rename(self.host.root / 'capability.json')
        projection.symlink_to(self.host.root / 'capability.json')
        self.assertEqual(self.host.caddy(), 255)

    def test_projection_hash_boot_and_mode_mismatches_deny(self):
        self.host.capability()
        self.host.election(projection='b' * 64)
        self.assertEqual(self.host.caddy(), 75)
        self.host.election(boot='1' * 32)
        self.assertEqual(self.host.caddy(), 75)
        self.host.capability('blocked')
        self.host.election('legacy')
        self.assertEqual(self.host.caddy(), 75)
        self.host.election('enabled')
        self.assertEqual(self.host.caddy(), 75)
        self.host.capability('legacy')
        self.host.election('enabled')
        self.host.permit()
        self.assertEqual(self.host.caddy(), 75)

    def test_unreadable_boot_identity_is_invalid(self):
        self.host.ready()
        (self.host.root / 'proc/sys/kernel/random/boot_id').write_text('not-a-boot\n')
        self.assertEqual(self.host.caddy(), 255)

    def test_helper_digest_must_match_projection(self):
        self.host.capability(helper='b' * 64)
        self.host.election()
        self.assertEqual(self.host.caddy(), 75)
        self.host.ready()
        self.host.helper.write_bytes(self.host.helper.read_bytes() + b'\n')
        self.assertEqual(self.host.caddy(), 75)

    def test_helper_path_must_be_trusted(self):
        self.host.ready()
        self.host.helper.chmod(0o775)
        self.assertEqual(self.host.caddy(), 255)
        self.host.helper.chmod(0o755)
        for field in ('st_uid', 'st_gid'):
            with self.host.foreign(self.host.helper, field):
                self.assertEqual(self.host.caddy(), 255)
            with self.host.foreign(self.host.libexec, field):
                self.assertEqual(self.host.caddy(), 255)
        for field in ('st_uid', 'st_gid'):
            with self.host.foreign(self.host.root / 'usr/local', field):
                self.assertEqual(self.host.caddy(), 255)
        self.host.libexec.chmod(0o750)
        self.assertEqual(self.host.caddy(), 255)
        self.host.libexec.chmod(0o755)
        (self.host.root / 'usr/local').chmod(0o775)
        self.assertEqual(self.host.caddy(), 255)
        (self.host.root / 'usr/local').chmod(0o755)
        self.assertEqual(self.host.caddy(), 0)
        moved = self.host.root / 'usr/local/real'
        self.host.libexec.rename(moved)
        self.host.libexec.symlink_to(moved)
        self.assertEqual(self.host.caddy(), 255)

    def test_helper_symlink_is_invalid(self):
        self.host.ready()
        moved = self.host.libexec / 'real.py'
        self.host.helper.rename(moved)
        self.host.helper.symlink_to(moved)
        self.assertEqual(self.host.caddy(), 255)

    def test_earlier_results_mask_later_failures(self):
        self.host.ready('enabled')
        self.host.permit('all-clear')
        self.host.write(self.host.holds / 'unknown', b'held\n')
        self.assertEqual(self.host.caddy(), 255)
        self.host.election('enabled', boot='1' * 32)
        self.assertEqual(self.host.caddy(), 75)
        self.host.write(self.host.runtime / 'election.json', b'{')
        self.host.capability(helper='b' * 64)
        self.assertEqual(self.host.caddy(), 255)
        self.host.ready('legacy')
        self.host.capability(helper='b' * 64)
        self.host.election()
        self.host.helper.chmod(0o775)
        self.assertEqual(self.host.caddy(), 255)
        self.host.helper.chmod(0o755)
        self.host.write(self.host.state / 'deploy-hold', b'held\n')
        self.assertEqual(self.host.caddy(), 75)


class GateScopeTest(unittest.TestCase):
    MARKERS = ('deploy-hold', 'restore-hold', 'operator-hold', 'portal-secret-hold', 'connector-secret-hold')
    CANONICAL = ('deploy-hold', 'restore-hold', 'admin-hold')

    def setUp(self):
        self.host = GateHost(self)

    def outcome(self, path, data=b'held\n'):
        self.host.write(path, data)
        try:
            return self.host.caddy()
        finally:
            path.unlink()

    def test_legacy_denies_only_canonical_deploy_and_restore_and_the_restore_marker(self):
        self.host.ready()
        expected = {'deploy-hold': 75, 'restore-hold': 75, 'admin-hold': 0}
        for name in self.CANONICAL:
            with self.subTest(name=name):
                self.assertEqual(self.outcome(self.host.state / name, b'deployment held\n'), expected[name])
        for name in (*self.MARKERS, 'unknown'):
            with self.subTest(name=name):
                self.assertEqual(self.outcome(self.host.holds / name, b'garbage'), 75 if name == 'restore-hold' else 0)

    def test_legacy_restore_marker_denies_without_a_canonical_hold(self):
        self.host.ready()
        marker = self.host.holds / 'restore-hold'
        for data in (b'held\n', b'clearing\n', b''):
            with self.subTest(data=data):
                self.assertEqual(self.outcome(marker, data), 75)
        marker.symlink_to(self.host.root / 'missing')
        self.assertEqual(self.host.caddy(), 75)
        self.host.holds.chmod(0o777)
        self.assertEqual(self.host.caddy(), 75)
        marker.unlink()
        self.assertEqual(self.host.caddy(), 0)
        self.host.holds.chmod(0o755)
        self.assertFalse((self.host.state / 'restore-hold').exists())

    def test_legacy_treats_any_canonical_entry_as_held_and_ignores_marker_directory(self):
        self.host.ready()
        hold = self.host.state / 'restore-hold'
        hold.symlink_to(self.host.root / 'missing')
        self.assertEqual(self.host.caddy(), 75)
        hold.unlink()
        self.host.holds.chmod(0o777)
        self.assertEqual(self.host.caddy(), 0)
        self.host.holds.chmod(0o755)
        self.host.holds.rmdir()
        self.assertEqual(self.host.caddy(), 0)

    def test_enabled_public_scope(self):
        self.host.ready('enabled')
        self.host.permit('public')
        self.assertEqual(self.host.caddy(), 0)
        expected = {'deploy-hold': 75, 'restore-hold': 75, 'admin-hold': 0}
        for name in self.CANONICAL:
            with self.subTest(canonical=name):
                self.assertEqual(self.outcome(self.host.state / name), expected[name])
        expected = {'deploy-hold': 75, 'restore-hold': 75}
        for name in self.MARKERS:
            with self.subTest(marker=name):
                self.assertEqual(self.outcome(self.host.holds / name), expected.get(name, 0))
                self.assertEqual(self.outcome(self.host.holds / name, b'clearing\n'), expected.get(name, 0))
        self.assertEqual(self.outcome(self.host.holds / 'deploy-hold', b'broken\n'), 255)
        self.host.holds.chmod(0o777)
        self.assertEqual(self.host.caddy(), 255)

    def test_enabled_all_clear_scope(self):
        self.host.ready('enabled')
        self.host.permit('all-clear')
        self.assertEqual(self.host.caddy(), 0)
        for name in self.CANONICAL:
            with self.subTest(canonical=name):
                self.assertEqual(self.outcome(self.host.state / name), 75)
        for name in self.MARKERS:
            with self.subTest(marker=name):
                self.assertEqual(self.outcome(self.host.holds / name), 75)
        self.assertEqual(self.outcome(self.host.holds / 'unknown'), 255)
        self.assertEqual(self.outcome(self.host.holds / 'operator-hold', b'broken\n'), 255)
        with self.host.foreign(self.host.holds):
            self.assertEqual(self.host.caddy(), 255)

    def test_connector_check_denies_any_marker(self):
        holds = self.host.module.Holds(self.host.state, owner=os.getuid(), group=self.host.group)
        self.assertEqual(holds.check(), 0)
        for name in self.MARKERS:
            with self.subTest(name=name):
                self.host.write(self.host.holds / name, b'held\n')
                self.assertEqual(holds.check(), 75)
                (self.host.holds / name).unlink()
        self.host.write(self.host.holds / 'unknown', b'held\n')
        self.assertEqual(holds.check(), 255)


if __name__ == '__main__':
    unittest.main()

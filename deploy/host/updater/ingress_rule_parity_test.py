import hashlib
import os
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_elect
from . import deploy_ingress_files
from . import deploy_ingress_holds
from . import deploy_ingress_lock
from . import deploy_ingress_projection
from . import deploy_ingress_tree
from .ingress_gate_driver import gate_verdict
from .ingress_host_fixture import HostFixture


def selection_raw(size=None):
    raw = codec.build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode='legacy', selection='e' * 64,
                                                  manifest='a' * 64, helper='c' * 64, updater='d' * 64, floor='0')).raw
    return raw if size is None else raw[:-1] + b' ' * (size - len(raw)) + b'\n'


class RuleParityTest(HostFixture):
    def gate(self, kind, owner=None, **extra):
        return gate_verdict(dict(root=str(self.root), owner=self.owner if owner is None else owner, group=self.group, kind=kind,
                                 **extra))

    def root_verdict(self, function):
        try:
            return function()
        except Exception:
            return 'invalid'

    def write(self, path, data, mode=0o644):
        path.write_bytes(data)
        path.chmod(mode)

    def test_hold_names_and_canonical_table(self):
        constants = self.gate('constants')
        self.assertEqual(constants['canonical'], deploy_ingress_holds.CANONICAL)
        self.assertEqual(constants['markers'], sorted(deploy_ingress_holds.NAMES))
        self.assertTrue(set(constants['public']) <= set(deploy_ingress_holds.CANONICAL.values()))

    def test_marker_verdicts(self):
        holds = self.state_dir / 'holds'
        cases = [('empty', lambda: None)]
        for name in deploy_ingress_holds.NAMES:
            cases += [(name + ' held', lambda name=name: self.write(holds / name, b'held\n')),
                      (name + ' clearing', lambda name=name: self.write(holds / name, b'clearing\n'))]
        cases += [('garbage bytes', lambda: self.write(holds / 'deploy-hold', b'held')),
                  ('long bytes', lambda: self.write(holds / 'deploy-hold', b'clearing\nx')),
                  ('marker mode', lambda: self.write(holds / 'deploy-hold', b'held\n', 0o600)),
                  ('writable marker', lambda: self.write(holds / 'deploy-hold', b'held\n', 0o666)),
                  ('unknown name', lambda: self.write(holds / 'deploy', b'held\n')),
                  ('symlink', lambda: (holds / 'deploy-hold').symlink_to(self.root / 'missing')),
                  ('directory entry', lambda: (holds / 'deploy-hold').mkdir()),
                  ('directory mode', lambda: holds.chmod(0o775)),
                  ('private directory', lambda: holds.chmod(0o700)),
                  ('missing directory', lambda: holds.rmdir())]
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                holds = self.state_dir / 'holds'
                prepare()
                with deploy_ingress_holds.Holds(self.root_fd, self.owner, self.group) as root_holds:
                    self.assertEqual(self.gate('holds'), root_holds.check())
        self.assertEqual(self.gate('holds', owner=self.owner + 1), 255)

    def test_boot_identity_format(self):
        path = self.root / 'proc/sys/kernel/random/boot_id'
        path.parent.mkdir(parents=True)
        for text in ('01234567-89ab-cdef-0123-456789abcdef\n', '01234567-89ab-cdef-0123-456789abcdef',
                     '  01234567-89ab-cdef-0123-456789abcdef  \n', '01234567-89AB-CDEF-0123-456789ABCDEF\n',
                     '0123456789abcdef0123456789abcdef\n', '', 'x' * 200):
            with self.subTest(text=text[:40]):
                path.write_text(text)
                self.assertEqual(self.gate('boot'), self.root_verdict(lambda: deploy_ingress_elect.boot_id(self.root)))

    def test_helper_path_rules(self):
        helper = self.libexec / 'ingress-hold.py'
        cases = (('valid', lambda: None), ('mode', lambda: helper.chmod(0o644)), ('writable', lambda: helper.chmod(0o775)),
                 ('symlink', lambda: (helper.rename(self.libexec / 'real'), helper.symlink_to(self.libexec / 'real'))),
                 ('libexec mode', lambda: self.libexec.chmod(0o775)), ('ancestor', lambda: (self.root / 'usr').chmod(0o777)),
                 ('oversize', lambda: self.write(helper, b'#' * (1024 * 1024 + 1), 0o755)),
                 ('at bound', lambda: self.write(helper, b'#' * (1024 * 1024), 0o755)), ('missing', lambda: helper.unlink()))

        def root_side():
            return hashlib.sha256(deploy_ingress_tree.helper(self.root_fd, self.owner, self.group)).hexdigest()
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                helper = self.libexec / 'ingress-hold.py'
                prepare()
                self.assertEqual(self.gate('helper'), self.root_verdict(root_side))

    def other_group(self):
        return next((gid for gid in os.getgroups() if gid != self.group), None)

    def installed_layout(self):
        self.root.chmod(0o555)
        self.addCleanup(self.root.chmod, 0o700)
        for path in ('srv', 'srv/trachuan', 'srv/trachuan/state', 'srv/trachuan/state/holds'):
            (self.root / path).chmod(0o755)

    def test_state_and_helper_ancestor_rule(self):
        other = self.other_group()
        cases = [('valid', lambda: None)]
        for path in ('', 'srv', 'srv/trachuan', 'srv/trachuan/state', 'srv/trachuan/state/holds', 'usr', 'usr/local',
                     'usr/local/libexec', 'usr/local/libexec/trachuan'):
            cases.append((path + ' group write', lambda path=path: (self.root / path).chmod((self.root / path).stat().st_mode | 0o020)))
            cases.append((path + ' other write', lambda path=path: (self.root / path).chmod((self.root / path).stat().st_mode | 0o002)))
            if other is not None:
                cases.append((path + ' foreign group', lambda path=path: os.chown(self.root / path, -1, other)))
        cases.append(('symlinked state', lambda: (self.state_dir.rename(self.root / 'real-state'),
                                                  self.state_dir.symlink_to(self.root / 'real-state'))))
        cases.append(('symlinked holds', lambda: ((self.state_dir / 'holds').rename(self.root / 'real-holds'),
                                                  (self.state_dir / 'holds').symlink_to(self.root / 'real-holds'))))
        cases.append(('install.sh layout', self.installed_layout))

        def root_state():
            fd = deploy_ingress_files.open_directory(self.root_fd, ('srv', 'trachuan', 'state'), self.owner, group=self.group)
            os.close(fd)
            return 'valid'

        def root_holds():
            with deploy_ingress_holds.Holds(self.root_fd, self.owner, self.group) as holds:
                return holds.check()

        def root_helper():
            return hashlib.sha256(deploy_ingress_tree.helper(self.root_fd, self.owner, self.group)).hexdigest()
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                prepare()
                self.assertEqual(self.gate('state'), self.root_verdict(root_state))
                holds = self.root_verdict(root_holds)
                self.assertEqual(self.gate('holds'), 255 if holds == 'invalid' else holds)
                self.assertEqual(self.gate('helper'), self.root_verdict(root_helper))
                if label in ('valid', 'install.sh layout'):
                    self.assertEqual((self.gate('state'), self.gate('holds')), ('valid', 0))
        if other is None:
            self.skipTest('the test user belongs to one group only; foreign-group rows not exercised')

    def test_runtime_directory_mode(self):
        runtime = self.root / 'run/trachuan-ingress'
        cases = (('absent', lambda: None), ('valid', lambda: runtime.mkdir(mode=0o755)),
                 ('writable', lambda: (runtime.mkdir(), runtime.chmod(0o775))),
                 ('group searchable', lambda: (runtime.mkdir(), runtime.chmod(0o750))),
                 ('unfinished', lambda: (runtime.mkdir(), runtime.chmod(0o700))),
                 ('private not empty', lambda: (runtime.mkdir(), (runtime / 'election.json').write_bytes(b'{}'),
                                                runtime.chmod(0o700))),
                 ('symlink', lambda: runtime.symlink_to(self.root / 'run')))
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                runtime = self.root / 'run/trachuan-ingress'
                prepare()
                store = deploy_ingress_projection.Projections(self.root_fd, self.owner, self.group)
                try:
                    probe = 255 if self.root_verdict(store.require_safe_runtime) == 'invalid' else 75
                    gate = self.gate('runtime')
                    with deploy_ingress_lock.acquire(self.root_fd, self.owner, timeout=0) as lock:
                        repaired = 255 if self.root_verdict(lambda: store.withdraw(lock)) == 'invalid' else 75
                finally:
                    store.close()
                self.assertEqual((probe, gate), (75, 255) if label == 'unfinished' else (gate, gate))
                self.assertEqual(self.gate('runtime'), repaired)

    def test_runtime_ancestor_rule(self):
        other = self.other_group()
        cases = [('valid', lambda: None), ('symlinked run', lambda: ((self.root / 'run').rename(self.root / 'real-run'),
                                                                     (self.root / 'run').symlink_to(self.root / 'real-run')))]
        for path in ('', 'run'):
            cases.append((path + ' group write', lambda path=path: (self.root / path).chmod((self.root / path).stat().st_mode | 0o020)))
            cases.append((path + ' other write', lambda path=path: (self.root / path).chmod((self.root / path).stat().st_mode | 0o002)))
            if other is not None:
                cases.append((path + ' foreign group', lambda path=path: os.chown(self.root / path, -1, other)))
        for label, prepare in cases:
            with self.subTest(label):
                self.setUp()
                runtime = self.root / 'run/trachuan-ingress'
                runtime.mkdir(mode=0o755)
                runtime.chmod(0o755)
                prepare()
                store = deploy_ingress_projection.Projections(self.root_fd, self.owner, self.group)
                try:
                    probe = 255 if self.root_verdict(store.require_safe_runtime) == 'invalid' else 75
                finally:
                    store.close()
                self.assertEqual(self.gate('runtime'), probe)
                if 'foreign' not in label:
                    self.assertEqual(probe, 75 if label == 'valid' else 255)
        if other is None:
            self.skipTest('the test user belongs to one group only; foreign-group rows not exercised')

    def record_cases(self, locate, raw):
        self.setUp()
        path = locate()
        return (('absent', lambda: None), ('valid', lambda: self.write(path, raw)), ('mode', lambda: self.write(path, raw, 0o600)),
                ('writable', lambda: self.write(path, raw, 0o664)), ('at bound', lambda: self.write(path, selection_raw(4096))),
                ('over bound', lambda: self.write(path, selection_raw(4097))), ('directory', lambda: path.mkdir()),
                ('symlink', lambda: (self.write(path.with_name('real'), raw), path.symlink_to(path.with_name('real')))))

    def test_projection_file_rules(self):
        path = self.state_dir / 'ingress-capability.json'

        def root_side():
            store = deploy_ingress_projection.Projections(self.root_fd, self.owner, self.group)
            try:
                record = store.read()
                return None if record is None else record.source_sha256
            finally:
                store.close()
        labels = [label for label, _ in self.record_cases(lambda: self.state_dir / 'ingress-capability.json', b'')]
        for label in labels:
            with self.subTest(label):
                prepare = dict(self.record_cases(lambda: self.state_dir / 'ingress-capability.json', selection_raw()))[label]
                path = self.state_dir / 'ingress-capability.json'
                prepare()
                gate = self.gate('record', record='CapabilitySelection', name=path.name, directory='srv/trachuan/state')
                self.assertEqual(gate, self.root_verdict(root_side))

    def test_election_file_rules(self):
        runtime = self.root / 'run/trachuan-ingress'
        raw = codec.build('BootElection', dict(version=1, boot='0' * 32, projection='a' * 64, mode='legacy')).raw
        locate = lambda: self.root / 'run/trachuan-ingress/election.json'
        for label in [label for label, _ in self.record_cases(locate, raw) if label not in ('at bound', 'over bound')]:
            with self.subTest(label):
                cases = dict(self.record_cases(locate, raw))
                runtime = self.root / 'run/trachuan-ingress'
                runtime.mkdir(mode=0o755)
                runtime.chmod(0o755)
                cases[label]()
                store = deploy_ingress_projection.Projections(self.root_fd, self.owner, self.group)
                fd = os.open(runtime, os.O_RDONLY | os.O_DIRECTORY)
                try:
                    root_valid = store._elected(fd) is not None
                finally:
                    os.close(fd)
                    store.close()
                gate = self.gate('record', record='BootElection', name='election.json', directory='run/trachuan-ingress')
                self.assertEqual(gate not in (None, 'invalid'), root_valid)


if __name__ == '__main__':
    unittest.main()

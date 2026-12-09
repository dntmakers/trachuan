import configparser
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

from .ingress_install_fixture import run_locked, stage_updater


HOST = Path(__file__).parents[1]


class ToolInstallTest(unittest.TestCase):
    def test_installs_hold_helper_from_trusted_bundle_sibling(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            target = work / 'libexec'
            run_locked(['bash', str(helper), str(source), str(target)], check=True)
            installed = target / 'ingress-hold.py'
            self.assertEqual(installed.read_bytes(), (HOST / 'ingress-hold.py').read_bytes())
            self.assertEqual(installed.stat().st_mode & 0o777, 0o755)
            (source.parent / 'ingress-hold.py').unlink()
            self.assertNotEqual(run_locked(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)

    def test_updater_install_elects_as_the_installer(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            log = work / 'log'
            run_locked(['bash', str(HOST / 'updater/install-updater.sh'), str(source), str(work / 'libexec')],
                           env=dict(os.environ, INGRESS_LOG=str(log)), check=True, capture_output=True)
            deploys = [line for line in log.read_text().splitlines() if line.startswith('deploy ')]
            self.assertEqual(deploys, ['deploy ingress-support --policy %s' % (source.parent / 'deploy-policy.json'),
                                       'deploy elect-ingress --installer'])
            script = (HOST / 'updater/install-updater.sh').read_text()
            self.assertEqual(script.count('elect-ingress'), 1)

    def test_installed_helper_runs_isolated_outside_bundle_directory(self):
        installer = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            root = Path(os.path.realpath(directory))
            source = stage_updater(root)
            target = root / 'libexec'
            run_locked(['bash', str(installer), str(source), str(target)], check=True)
            state = root / 'srv/trachuan/state'
            (state / 'holds').mkdir(parents=True, mode=0o755)
            for path in (root / 'srv', root / 'srv/trachuan', state, state / 'holds'):
                path.chmod(0o755)
            program = ('import importlib.util, os, pathlib, sys\n'
                       'spec = importlib.util.spec_from_file_location("installed_hold", sys.argv[1])\n'
                       'module = importlib.util.module_from_spec(spec)\n'
                       'spec.loader.exec_module(module)\n'
                       'holds = module.Holds(pathlib.Path(sys.argv[2]), pathlib.Path(sys.argv[3]), os.getuid(), pathlib.Path(sys.argv[2]).stat().st_gid)\n'
                       'assert holds.check() == 0\n'
                       'marker = pathlib.Path(sys.argv[2]) / "holds/deploy-hold"\n'
                       'marker.write_bytes(b"held\\n")\n'
                       'marker.chmod(0o644)\n'
                       'assert holds.check() == 75\n'
                       'assert not hasattr(holds, "set_hold")\n')
            result = subprocess.run([sys.executable, '-I', '-c', program, str(target / 'ingress-hold.py'),
                                     str(state), str(root / 'holds.lock')], cwd=root, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr.decode())

    def test_provisioning_siblings_are_complete_and_do_not_fall_back(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            target = work / 'libexec'
            inputs = ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf')
            (source.parent / inputs[0]).write_text('script')
            self.assertNotEqual(run_locked(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)
            for name in inputs:
                (source.parent / name).write_text(name)
            run_locked(['bash', str(helper), str(source), str(target)], check=True)
            for name in inputs:
                self.assertEqual((target / name).read_text(), name)
                self.assertEqual((target / name).stat().st_mode & 0o777, 0o755 if name.endswith('.sh') else 0o644)
                (source.parent / name).unlink()
            self.assertNotEqual(run_locked(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)

    def test_interrupted_updater_install_keeps_complete_previous_modules(self):
        helper = HOST / 'updater/install-updater.sh'
        self.assertTrue(helper.is_file())
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            target = work / 'libexec'
            run_locked(['bash', str(helper), str(source), str(target)], check=True)
            previous = (target / 'updater').resolve()
            self.assertTrue((target / 'updater').is_symlink())
            self.assertEqual((previous / 'fixtures/proof-manifest.json').read_bytes(),
                             (source / 'fixtures/proof-manifest.json').read_bytes())
            before = (previous / 'deploy_run.py').read_bytes()
            (source / 'deploy_run.py').write_bytes(before + b'\n')
            commands = work / 'commands'
            commands.mkdir()
            install = commands / 'install'
            install.write_text('#!/bin/bash\nfor arg in "$@"; do [[ $arg != *deploy_run.py ]] || exit 9; done\nexec ' + shutil.which('install') + ' "$@"\n')
            install.chmod(0o755)
            result = run_locked(['bash', str(helper), str(source), str(target)],
                env=dict(os.environ, PATH=str(commands) + os.pathsep + os.environ['PATH']), capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / 'updater').resolve(), previous)
            self.assertEqual((previous / 'deploy_run.py').read_bytes(), before)
            self.assertEqual(list((target / 'updaters').glob('.staging.*')), [])

    def test_proof_fixture_changes_version_and_existing_fixture_is_checked(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            target = work / 'libexec'
            run_locked(['bash', str(helper), str(source), str(target)], check=True)
            previous = (target / 'updater').resolve()
            fixture = source / 'fixtures/proof-manifest.json'
            fixture.write_bytes(fixture.read_bytes() + b' ')
            run_locked(['bash', str(helper), str(source), str(target)], check=True)
            current = (target / 'updater').resolve()
            self.assertNotEqual(current, previous)
            (current / 'fixtures/proof-manifest.json').write_bytes(b'tampered')
            result = run_locked(['bash', str(helper), str(source), str(target)], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / 'updater').resolve(), current)

    def test_existing_version_with_extra_python_module_is_rejected(self):
        installer = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            source = stage_updater(work)
            target = work / 'libexec'
            run_locked(['bash', str(installer), str(source), str(target)], check=True)
            previous = (target / 'updater').resolve()
            run_locked(['bash', str(installer), str(source), str(target)], check=True)
            self.assertEqual((target / 'updater').resolve(), previous)
            (previous / 'deploy_unexpected.py').write_text('')
            result = run_locked(['bash', str(installer), str(source), str(target)], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / 'updater').resolve(), previous)

    def install_twice(self, work):
        installer = HOST / 'updater/install-updater.sh'
        source = stage_updater(work)
        target = work / 'libexec'
        run_locked(['bash', str(installer), str(source), str(target)], check=True)
        previous = (target / 'updater').resolve()
        return installer, source, target, previous

    def assert_reinstall_rejected(self, installer, source, target, previous):
        result = run_locked(['bash', str(installer), str(source), str(target)], capture_output=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual((target / 'updater').resolve(), previous)
        self.assertEqual(list((target / 'updaters').glob('.staging.*')), [])

    def test_identical_reinstall_succeeds_and_keeps_pointer(self):
        with tempfile.TemporaryDirectory() as directory:
            installer, source, target, previous = self.install_twice(Path(os.path.realpath(directory)))
            run_locked(['bash', str(installer), str(source), str(target)], check=True)
            self.assertEqual((target / 'updater').resolve(), previous)

    def test_existing_version_with_missing_module_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.install_twice(Path(os.path.realpath(directory)))
            (args[3] / 'deploy_run.py').unlink()
            self.assert_reinstall_rejected(*args)

    def test_existing_version_with_missing_fixture_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.install_twice(Path(os.path.realpath(directory)))
            (args[3] / 'fixtures/proof-manifest.json').unlink()
            self.assert_reinstall_rejected(*args)

    def test_existing_version_with_symlinked_module_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            args = self.install_twice(work)
            module = args[3] / 'deploy_run.py'
            copy = work / 'copy.py'
            copy.write_bytes(module.read_bytes())
            module.unlink()
            module.symlink_to(copy)
            self.assert_reinstall_rejected(*args)

    def test_existing_version_with_symlinked_fixture_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            args = self.install_twice(work)
            fixture = args[3] / 'fixtures/proof-manifest.json'
            copy = work / 'copy.json'
            copy.write_bytes(fixture.read_bytes())
            fixture.unlink()
            fixture.symlink_to(copy)
            self.assert_reinstall_rejected(*args)

    def test_existing_version_with_extra_fixture_file_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.install_twice(Path(os.path.realpath(directory)))
            (args[3] / 'fixtures/extra.json').write_text('{}')
            self.assert_reinstall_rejected(*args)

    def test_existing_version_with_extra_top_level_entry_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.install_twice(Path(os.path.realpath(directory)))
            (args[3].parent / 'extra.py').write_text('')
            self.assert_reinstall_rejected(*args)

    def test_checksum_failure_never_installs_a_tool(self):
        self.assertTrue((HOST / 'updater/install-tools.sh').is_file())
        with tempfile.TemporaryDirectory() as directory:
            work = Path(os.path.realpath(directory))
            commands = work / 'commands'
            commands.mkdir()
            for name, source in {
                'uname': '#!/bin/bash\nif [[ $1 == -s ]]; then echo Linux; else echo aarch64; fi\n',
                'curl': '#!/bin/bash\nwhile [[ $1 != -o ]]; do shift; done\nprintf untrusted >"$2"\n',
                'sha256sum': '#!/bin/bash\ncat >/dev/null\nexit 1\n',
            }.items():
                script = commands / name
                script.write_text(source)
                script.chmod(0o755)
            target = work / 'target'
            result = subprocess.run(['bash', str(HOST / 'updater/install-tools.sh'), str(target)],
                env=dict(os.environ, PATH=str(commands) + os.pathsep + os.environ['PATH']),
                capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((target / 'cosign').exists())
            self.assertFalse((target / 'oras').exists())

    def test_root_unit_and_timer_allow_owner_controlled_mode(self):
        service = configparser.ConfigParser(interpolation=None)
        service.read(HOST / 'systemd/trachuan-deploy.service')
        timer = configparser.ConfigParser(interpolation=None)
        timer.read(HOST / 'systemd/trachuan-deploy.timer')
        self.assertEqual(service['Service']['Type'], 'oneshot')
        self.assertEqual(service['Service']['User'], 'root')
        self.assertEqual(service['Unit']['ConditionPathExists'], '/etc/trachuan/deploy-mode')
        self.assertEqual(service['Service']['ExecStart'], '/usr/local/libexec/trachuan/trachuan-deploy run')
        self.assertEqual(timer['Timer']['OnBootSec'], '2min')
        self.assertEqual(timer['Timer']['OnUnitActiveSec'], '5min')


if __name__ == '__main__':
    unittest.main()

import configparser
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


HOST = Path(__file__).parents[1]


class ToolInstallTest(unittest.TestCase):
    def test_installs_hold_helper_from_trusted_bundle_sibling(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            source = work / 'source/updater'
            shutil.copytree(HOST / 'updater', source)
            shutil.copyfile(HOST / 'ingress-hold.py', source.parent / 'ingress-hold.py')
            target = work / 'libexec'
            subprocess.run(['bash', str(helper), str(source), str(target)], check=True)
            installed = target / 'ingress-hold.py'
            self.assertEqual(installed.read_bytes(), (HOST / 'ingress-hold.py').read_bytes())
            self.assertEqual(installed.stat().st_mode & 0o777, 0o755)
            (source.parent / 'ingress-hold.py').unlink()
            self.assertNotEqual(subprocess.run(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)

    def test_provisioning_siblings_are_complete_and_do_not_fall_back(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            source = work / 'source/updater'
            shutil.copytree(HOST / 'updater', source)
            shutil.copyfile(HOST / 'ingress-hold.py', source.parent / 'ingress-hold.py')
            target = work / 'libexec'
            inputs = ('provision-admin-portal.sh', 'provision-admin-portal.sql', 'admin-portal-pg_hba.conf')
            (source.parent / inputs[0]).write_text('script')
            self.assertNotEqual(subprocess.run(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)
            for name in inputs:
                (source.parent / name).write_text(name)
            subprocess.run(['bash', str(helper), str(source), str(target)], check=True)
            for name in inputs:
                self.assertEqual((target / name).read_text(), name)
                self.assertEqual((target / name).stat().st_mode & 0o777, 0o755 if name.endswith('.sh') else 0o644)
                (source.parent / name).unlink()
            self.assertNotEqual(subprocess.run(['bash', str(helper), str(source), str(target)], capture_output=True).returncode, 0)

    def test_interrupted_updater_install_keeps_complete_previous_modules(self):
        helper = HOST / 'updater/install-updater.sh'
        self.assertTrue(helper.is_file())
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            source = work / 'source/updater'
            shutil.copytree(HOST / 'updater', source)
            shutil.copyfile(HOST / 'ingress-hold.py', source.parent / 'ingress-hold.py')
            target = work / 'libexec'
            subprocess.run(['bash', str(helper), str(source), str(target)], check=True)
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
            result = subprocess.run(['bash', str(helper), str(source), str(target)],
                env=dict(os.environ, PATH=str(commands) + os.pathsep + os.environ['PATH']), capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / 'updater').resolve(), previous)
            self.assertEqual((previous / 'deploy_run.py').read_bytes(), before)
            self.assertEqual(list((target / 'updaters').glob('.staging.*')), [])

    def test_proof_fixture_changes_version_and_existing_fixture_is_checked(self):
        helper = HOST / 'updater/install-updater.sh'
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            source = work / 'source/updater'
            shutil.copytree(HOST / 'updater', source)
            shutil.copyfile(HOST / 'ingress-hold.py', source.parent / 'ingress-hold.py')
            target = work / 'libexec'
            subprocess.run(['bash', str(helper), str(source), str(target)], check=True)
            previous = (target / 'updater').resolve()
            fixture = source / 'fixtures/proof-manifest.json'
            fixture.write_bytes(fixture.read_bytes() + b' ')
            subprocess.run(['bash', str(helper), str(source), str(target)], check=True)
            current = (target / 'updater').resolve()
            self.assertNotEqual(current, previous)
            (current / 'fixtures/proof-manifest.json').write_bytes(b'tampered')
            result = subprocess.run(['bash', str(helper), str(source), str(target)], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / 'updater').resolve(), current)

    def test_checksum_failure_never_installs_a_tool(self):
        self.assertTrue((HOST / 'updater/install-tools.sh').is_file())
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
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

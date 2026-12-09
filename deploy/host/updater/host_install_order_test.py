import os
import shutil
import tempfile
import unittest
from pathlib import Path

from .ingress_install_fixture import run_locked, stage_updater


class HostInstallOrderTest(unittest.TestCase):
    def test_helper_required_before_switch_and_kept_on_rollback(self):
        host = Path(__file__).parents[1]
        with tempfile.TemporaryDirectory() as root:
            root = Path(os.path.realpath(root))
            source = stage_updater(root)
            helper = source.parent / 'ingress-hold.py'
            target = root / 'target'
            command = ['bash', str(source / 'install-updater.sh'), str(source), str(target)]
            run_locked(command, check=True, capture_output=True)
            first = (target / 'updater').resolve()
            self.assertTrue((first / 'deploy_process.py').is_file())
            self.assertTrue((first / 'deploy_host_caddy.py').is_file())
            self.assertTrue((first / 'deploy_host_caddy_volumes.py').is_file())
            self.assertEqual((target / 'ingress-hold.py').read_bytes(), helper.read_bytes())
            publish = source / 'publish.py'
            publisher = publish.read_bytes()
            publish.write_bytes(b'raise SystemExit(9)\n')
            self.assertNotEqual(run_locked(command, capture_output=True).returncode, 0)
            self.assertEqual((target / 'updater').resolve(), first)
            publish.write_bytes(publisher)
            module = source / 'deploy_host_admin.py'
            original = module.read_bytes()
            module.write_bytes(original + b'\n')
            helper.unlink()
            self.assertNotEqual(run_locked(command, capture_output=True).returncode, 0)
            self.assertEqual((target / 'updater').resolve(), first)
            shutil.copyfile(host / 'ingress-hold.py', helper)
            run_locked(command, check=True, capture_output=True)
            self.assertNotEqual((target / 'updater').resolve(), first)
            module.write_bytes(original)
            run_locked(command, check=True, capture_output=True)
            self.assertEqual((target / 'updater').resolve(), first)
            self.assertEqual((target / 'ingress-hold.py').read_bytes(), helper.read_bytes())

    def test_pinned_tools_install_before_the_updater(self):
        script = (Path(__file__).parents[1] / 'install.sh').read_text()
        directory = 'for dir in /etc/trachuan /srv/trachuan/bundles /usr/local/libexec/trachuan/bin; do\n'
        curl = "command -v curl >/dev/null || fail 'curl is required to install pinned tools'\n"
        tools = 'bash "$bundle/updater/install-tools.sh" /usr/local/libexec/trachuan/bin\n'
        updater = 'bash "$bundle/updater/install-updater.sh" "$bundle/updater" /usr/local/libexec/trachuan\n'
        for line in (directory, curl, tools, updater):
            self.assertEqual(script.count(line), 1, line)
        positions = [script.index(line) for line in (directory, curl, tools, updater)]
        self.assertEqual(positions, sorted(positions))

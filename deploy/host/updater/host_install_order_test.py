import os
import re
import shutil
import subprocess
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

    def publication(self, marker):
        script = (Path(__file__).parents[1] / 'install.sh').read_text()
        found = [match.start() for match in re.finditer(re.escape(marker), script)]
        self.assertEqual(len(found), 1, marker)
        return found[0]

    EARLY = 'python3 -I "$bundle/updater/publish.py" policy-early "$bundle/deploy-policy.json" /etc/trachuan/deploy-policy.json\n'
    LATE = 'python3 -I "$bundle/updater/publish.py" policy "$bundle/deploy-policy.json" /etc/trachuan/deploy-policy.json\n'
    UPDATER = 'bash "$bundle/updater/install-updater.sh"'

    def test_the_policy_is_published_early_if_accepted_then_after_the_updater(self):
        script = (Path(__file__).parents[1] / 'install.sh').read_text()
        check = 'python3 -I "$bundle/updater/publish.py" support-check\n'
        positions = [self.publication(marker) for marker in (check, self.EARLY, self.UPDATER, self.LATE)]
        self.assertEqual(positions, sorted(positions))
        self.assertEqual(script.count(' ' + self.EARLY), 1)
        self.assertEqual(script.count(' ' + self.LATE), 1)
        between = script[positions[1]:positions[2]]
        self.assertEqual(between.count('} {deploy_lock_fd}<&-\n'), 1)

    def test_a_failing_early_step_stops_the_install_before_anything_else_runs(self):
        line = self.EARLY.strip()
        for status, expected in ((1, 1), (0, 0)):
            with self.subTest(status=status), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / 'updater').mkdir()
                (root / 'updater/publish.py').write_text('import sys\nsys.exit(%d)\n' % status)
                sentinel = root / 'sentinel'
                result = subprocess.run(['bash', '-c', 'set -euo pipefail\nbundle=%s\n%s\ntouch %s\n' % (root, line, sentinel)],
                                        capture_output=True)
                self.assertEqual(result.returncode, expected)
                self.assertEqual(sentinel.exists(), status == 0)

    def test_inputs_the_previous_updater_cannot_read_follow_the_updater(self):
        updater = self.publication(self.UPDATER)
        for marker in (self.LATE, 'publish.py" file "$bundle/systemd/$unit"'):
            with self.subTest(marker=marker):
                self.assertLess(updater, self.publication(marker))

    def test_host_scripts_and_their_units_precede_the_updater_in_script_order(self):
        updater = self.publication(self.UPDATER)
        scripts = ('install -o root -g root -m 0644 "$bundle/metrics/publish-metrics.py"',
                   'install -o root -g root -m 0644 "$bundle/watch/watch.py"',
                   'install -o root -g root -m 0644 "$bundle/watch/$module"')
        units = self.publication('install -o root -g root -m 0644 "$bundle/systemd/$unit"')
        for marker in scripts:
            with self.subTest(marker=marker):
                self.assertLess(self.publication(marker), units)
        self.assertLess(units, updater)

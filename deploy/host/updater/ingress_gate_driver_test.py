import json
import signal
import subprocess
import sys
import unittest

from .ingress_gate_driver import BOUND_EXIT, GATE, driver, environment, run_gate
from .ingress_host_fixture import HostFixture


ORPHANING = '''
import json, os, subprocess, sys
request = json.loads(sys.argv[3])
request['parent'] = os.getpid()
subprocess.Popen([sys.executable, '-I', '-B', '-c', sys.argv[1], sys.argv[2], json.dumps(request)])
'''


class GateDriverBoundTest(HostFixture):
    def setUp(self):
        super().setUp()
        runtime = self.root / 'run/trachuan-ingress'
        runtime.mkdir(mode=0o755)
        runtime.chmod(0o755)
        self.request = dict(root=str(self.root), owner=self.owner, group=self.group, kind='permit')

    def test_a_frozen_permit_wait_exits_at_the_wait_bound(self):
        result = run_gate(self.request)
        self.assertEqual((result.returncode, json.loads(result.stdout)), (BOUND_EXIT, {'bound': 'waits'}))

    def test_the_wall_clock_bound_ends_a_wait_that_never_reaches_its_count(self):
        result = run_gate(self.request, driver(seconds=1, waits=10 ** 12))
        self.assertEqual((result.returncode, result.stdout), (-signal.SIGALRM, ''))

    def test_a_driver_whose_parent_dies_exits_on_its_own(self):
        process = subprocess.Popen([sys.executable, '-I', '-B', '-c', ORPHANING, driver(seconds=20, waits=10 ** 12), str(GATE),
                                    json.dumps(self.request)], stdout=subprocess.PIPE, text=True, env=environment())
        output, _ = process.communicate(timeout=60)
        self.assertEqual(process.returncode, 0)
        self.assertEqual(json.loads(output), {'bound': 'parent'})


if __name__ == '__main__':
    unittest.main()

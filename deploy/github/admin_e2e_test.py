import json
import os
import signal
from pathlib import Path
import subprocess
import tempfile
import unittest
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'scripts/e2e-admin.sh'


def run_harness(command, directory, env=None):
    process = subprocess.Popen(['bash', '-c', command, 'test', str(SCRIPT), str(directory)],
                               text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                               env={**os.environ, 'NO_PROXY': '*', **(env or {})}, start_new_session=True)
    try:
        stdout, stderr = process.communicate(timeout=12)
        return subprocess.CompletedProcess(process.args, process.returncode, stdout, stderr)
    finally:
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        process.communicate()


class AdminE2ETest(unittest.TestCase):
    def test_fixture_urls_reach_browser_and_fixture_stops(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / ('long-path-' * 12)
            root.mkdir()
            fixture = root / 'adminportalfixture'
            fixture.write_text('''#!/usr/bin/env python3
import http.server, json, os, signal, socket, sys, threading
state = sys.argv[sys.argv.index('-state-dir') + 1]
os.mkdir(os.path.join(state, 'admin-1234567890'))
sock = socket.socket(socket.AF_UNIX)
sock.bind(os.path.join(state, 'admin-1234567890', 'admin.sock'))
class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.end_headers()
    def log_message(self, *args): pass
servers = [http.server.HTTPServer(("127.0.0.1", 0), Handler) for _ in range(2)]
for server in servers: threading.Thread(target=server.serve_forever, daemon=True).start()
print(json.dumps(dict(url="http://127.0.0.1:%d" % servers[0].server_port, control="http://127.0.0.1:%d" % servers[1].server_port)), flush=True)
signal.signal(signal.SIGTERM, lambda *_: exit(0))
signal.pause()
''')
            fixture.chmod(0o755)
            command = '''set -euo pipefail
source "$1"
tmp_dir="$2"
CORPUS_TEST_ADMIN_URL=postgres://test@127.0.0.1/postgres
trap 'admin_stop || true' EXIT
admin_start
python3 -c 'import json,os; print(json.dumps([os.environ["E2E_ADMIN_URL"],os.environ["E2E_ADMIN_CONTROL_URL"]]))'
admin_stop
'''
            result = run_harness(command, root)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stderr, '')
            urls = json.loads(result.stdout)
            self.assertEqual(len(set(urls)), 2)
            for url in urls:
                self.assertTrue(url.startswith('http://127.0.0.1:'))
                with self.assertRaises(urllib.error.URLError):
                    urllib.request.urlopen(url, timeout=2)

    def test_unresponsive_fixture_times_out_and_is_stopped(self):
        self.check_stalled_fixture('hang', 'did not start')

    def test_fixture_ignoring_term_is_killed_and_cleanup_continues(self):
        self.check_stalled_fixture('ignore', 'cleanup failed')

    def test_stopped_fixture_is_killed_and_cleanup_continues(self):
        self.check_stalled_fixture('stopped', 'cleanup failed')

    def test_rechecks_listener_ownership_after_response(self):
        self.check_stalled_fixture('ownership', 'not owned')

    def check_stalled_fixture(self, mode, expected):
        with tempfile.TemporaryDirectory() as directory:
            fixture = Path(directory) / 'adminportalfixture'
            fixture.write_text('''#!/usr/bin/env python3
import http.server, json, os, signal, threading
mode = os.environ['FIXTURE_MODE']
with open('fixture-pid', 'w', encoding='utf-8') as file:
    file.write(str(os.getpid()))
class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if mode == 'hang':
            threading.Event().wait()
        if mode == 'ownership':
            servers[1].shutdown()
            servers[1].server_close()
        self.send_response(200); self.end_headers()
    def log_message(self, *args): pass
servers = [http.server.HTTPServer(('127.0.0.1', 0), Handler) for _ in range(2)]
for server in servers: threading.Thread(target=server.serve_forever, daemon=True).start()
if mode == 'ignore': signal.signal(signal.SIGTERM, signal.SIG_IGN)
print(json.dumps(dict(url='http://127.0.0.1:%d' % servers[0].server_port, control='http://127.0.0.1:%d' % servers[1].server_port)), flush=True)
signal.pause()
''')
            fixture.chmod(0o755)
            command = '''set -euo pipefail
source "$1"
tmp_dir="$2"
trap 'child=${child:-${admin_pid:-}}; admin_stop || true; if [[ -n "$child" ]] && kill -0 "$child" 2>/dev/null; then touch "$tmp_dir/still-running"; fi; touch "$tmp_dir/cleanup-ran"' EXIT
admin_start
child=$admin_pid
if [[ "$FIXTURE_MODE" == stopped ]]; then
  kill -STOP "$admin_pid"
  until [[ "$(ps -o stat= -p "$admin_pid")" == *T* ]]; do sleep 0.05; done
fi
admin_stop
'''
            result = run_harness(command, directory, {'FIXTURE_MODE': mode,
                                 'E2E_ADMIN_READY_TIMEOUT': '2', 'E2E_ADMIN_STOP_TIMEOUT': '2'})
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(expected, result.stderr)
            self.assertTrue((Path(directory) / 'cleanup-ran').exists())
            self.assertFalse((Path(directory) / 'still-running').exists())
            pid = int((Path(directory) / 'fixture-pid').read_text())
            with self.assertRaises(ProcessLookupError):
                os.kill(pid, 0)

    def test_rejects_non_loopback_readiness_and_stops_fixture(self):
        with tempfile.TemporaryDirectory() as directory:
            fixture = Path(directory) / 'adminportalfixture'
            fixture.write_text('''#!/usr/bin/env python3
import signal
signal.signal(signal.SIGTERM, lambda *_: exit(0))
print('{"url":"http://example.com:80","control":"http://127.0.0.1:1234"}', flush=True)
signal.pause()
''')
            fixture.chmod(0o755)
            command = '''set -euo pipefail
source "$1"
tmp_dir="$2"
CORPUS_TEST_ADMIN_URL=postgres://test@127.0.0.1/postgres
trap admin_stop EXIT
admin_start
'''
            result = run_harness(command, directory)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('invalid admin readiness', result.stderr)


if __name__ == '__main__':
    unittest.main()

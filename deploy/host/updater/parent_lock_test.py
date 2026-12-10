import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from . import parent_lock
from .install_refusal_test import HOLDER
from .released_updater_test import PTRACER, require_borrowing


HELPER = Path(__file__).with_name('parent_lock.py')
CHECK = '''import fcntl
import os
import sys

fd = int(os.environ['TRACHUAN_DEPLOY_LOCK_FD'])
same = os.fstat(fd).st_ino == os.stat(sys.argv[1]).st_ino
fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
fresh = os.open(sys.argv[1], os.O_RDONLY)
try:
    fcntl.flock(fresh, fcntl.LOCK_EX | fcntl.LOCK_NB)
    print('free')
except BlockingIOError:
    print('inherited' if same and fd > 2 else 'wrong')
'''
PARENT = '''import fcntl
import os
import subprocess
import sys
''' + PTRACER + '''
fd = os.open(sys.argv[1], os.O_RDWR)
if sys.argv[3] == 'holds':
    fcntl.flock(fd, fcntl.LOCK_EX)
command = [sys.executable, '-I', sys.argv[2], 'borrow', sys.argv[1], str(os.getpid()), str(fd),
           sys.executable, '-I', '-c', sys.argv[4], sys.argv[1]]
sys.exit(subprocess.run(command).returncode)
'''
RELOCATED = '''import json
import os
import sys

out = sys.argv[3]
for fd in (0, 1, 2):
    os.close(fd)
sys.path.insert(0, sys.argv[1])
from updater import parent_lock

fd = parent_lock.duplicate(os.getppid(), int(sys.argv[2]))
closed = []
for low in (0, 1, 2):
    try:
        os.fstat(low)
    except OSError:
        closed.append(low)
with open(out, 'w') as handle:
    json.dump(dict(fd=fd, closed=closed, inode=os.fstat(fd).st_ino, inheritable=os.get_inheritable(fd)), handle)
'''
LOW = '''import fcntl
import os
import subprocess
import sys
''' + PTRACER + '''
fd = os.open(sys.argv[2], os.O_RDWR)
fcntl.flock(fd, fcntl.LOCK_EX)
sys.exit(subprocess.run([sys.executable, '-I', '-c', sys.argv[1], sys.argv[3], str(fd), sys.argv[4]]).returncode)
'''


class ParentLockTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(os.path.realpath(temporary.name))
        self.lock = self.directory / 'deploy.lock'
        self.lock.touch()
        self.lock.chmod(0o600)

    def helper(self, *args):
        return subprocess.run([sys.executable, '-I', str(HELPER), *args], capture_output=True, text=True, timeout=60)

    def parent(self, mode):
        return subprocess.run([sys.executable, '-I', '-c', PARENT, str(self.lock), str(HELPER), mode, CHECK],
                              capture_output=True, text=True, timeout=60)

    def test_only_a_root_style_private_regular_lock_is_used(self):
        parent_lock.identity(self.lock)
        link = self.directory / 'link'
        link.symlink_to(self.lock)
        with self.assertRaisesRegex(ValueError, 'unsafe deploy lock'):
            parent_lock.identity(link)
        self.lock.chmod(0o644)
        with self.assertRaisesRegex(ValueError, 'unsafe deploy lock'):
            parent_lock.identity(self.lock)

    def test_find_reports_nothing_when_the_process_holds_no_lock(self):
        result = self.helper('find', str(self.lock), str(os.getpid()))
        self.assertEqual((result.returncode, result.stdout), (1, ''))

    @unittest.skipUnless(sys.platform.startswith('linux'), 'reads /proc')
    def test_find_names_only_a_descriptor_with_the_exclusive_lock(self):
        with self.lock.open() as opened:
            self.assertIsNone(parent_lock.holding(str(self.lock), os.getpid()))
            fcntl.flock(opened, fcntl.LOCK_SH)
            self.assertIsNone(parent_lock.holding(str(self.lock), os.getpid()))
            fcntl.flock(opened, fcntl.LOCK_EX)
            self.assertEqual(parent_lock.holding(str(self.lock), os.getpid()), opened.fileno())
            result = self.helper('find', str(self.lock), str(os.getpid()))
            self.assertEqual((result.returncode, result.stdout), (0, '%d\n' % opened.fileno()))

    def test_borrow_refuses_a_process_that_is_not_the_parent(self):
        with subprocess.Popen([sys.executable, '-I', '-c', HOLDER, str(self.lock)], stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE) as other:
            self.assertEqual(other.stdout.readline(), b'held\n')
            result = self.helper('borrow', str(self.lock), str(other.pid), '3', 'true')
        self.assertEqual((result.returncode, result.stderr),
                         (1, 'install: cannot use the parent deploy lock: deploy lock owner is not the parent\n'))

    @unittest.skipUnless(hasattr(os, 'pidfd_open'), 'needs pidfd_open')
    def test_the_copy_is_refused_when_the_pinned_process_is_not_the_parent(self):
        with subprocess.Popen([sys.executable, '-I', '-c', HOLDER, str(self.lock)], stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE) as other:
            self.assertEqual(other.stdout.readline(), b'held\n')
            with self.assertRaisesRegex(ValueError, '^deploy lock owner is not the parent$'):
                parent_lock.duplicate(other.pid, 3)

    def test_malformed_calls_print_usage(self):
        for args in ((), ('find', str(self.lock)), ('borrow', str(self.lock), '1', '5')):
            with self.subTest(args=args):
                self.assertEqual(self.helper(*args).returncode, 2)

    def test_the_command_inherits_the_description_the_parent_holds(self):
        require_borrowing(self)
        result = self.parent('holds')
        self.assertEqual((result.returncode, result.stdout, result.stderr), (0, 'inherited\n', ''))

    def test_a_copy_that_lands_on_a_standard_stream_number_moves_above_it(self):
        require_borrowing(self)
        out = self.directory / 'out.json'
        result = subprocess.run([sys.executable, '-I', '-c', LOW, RELOCATED, str(self.lock), str(HELPER.parents[1]), str(out)],
                                capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, 0, result.stderr)
        value = json.loads(out.read_text())
        self.assertEqual(value, dict(fd=3, closed=[0, 1, 2], inode=self.lock.stat().st_ino, inheritable=False))

    def test_a_parent_description_without_the_lock_is_refused_while_another_process_holds_it(self):
        require_borrowing(self)
        with subprocess.Popen([sys.executable, '-I', '-c', HOLDER, str(self.lock)], stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE) as holder:
            self.assertEqual(holder.stdout.readline(), b'held\n')
            result = self.parent('opens')
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (1, '', 'install: cannot use the parent deploy lock: deploy lock busy\n'))


if __name__ == '__main__':
    unittest.main()

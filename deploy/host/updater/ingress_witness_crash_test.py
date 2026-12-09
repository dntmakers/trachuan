import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import unittest

from .ingress_store_vectors import claim_record, root_owned
from .ingress_witness_test import CLAIM, gate, layout, opened


REPOSITORY = Path(__file__).resolve().parents[3]
CHILD = r'''
import os, signal, sys
from deploy.host.updater.ingress_store_vectors import claim_record, root_owned
from deploy.host.updater.ingress_witness_test import opened
root, action, function, index, when = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5]
for patcher in root_owned(os.getuid()):
    patcher.start()
fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
stores, claims, lock, journal, w = opened(fd, 0)
if action == 'claim':
    run = lambda: w.claim(claim_record, lock)
else:
    run = getattr(w, action)
    run = (lambda run=run: run(None, None, lock, receipt_enables=False))
counts = {}
def wrap(name, real):
    def call(*args, **kwargs):
        counts[name] = counts.get(name, 0) + 1
        hit = name == function and counts[name] == index
        if hit and when == 'before':
            os.kill(os.getpid(), signal.SIGKILL)
        if name == 'write':
            args = (args[0], args[1][:3])
        result = real(*args, **kwargs)
        if hit and when == 'after':
            os.kill(os.getpid(), signal.SIGKILL)
        return result
    return call
for name in ('fchmod', 'write', 'fsync', 'link', 'rename', 'unlink'):
    setattr(os, name, wrap(name, getattr(os, name)))
run()
sys.exit(3)
'''


class Opened:
    def __init__(self, test, base):
        self.base = base
        self.state = base / 'srv/trachuan/state'
        self.marker, self.canonical = self.state / 'holds/deploy-hold', self.state / 'deploy-hold'
        self.pins = self.state / '.deploy-hold-ownership'
        self.claim = base / 'var/lib/trachuan-deploy' / CLAIM
        self.fd = os.open(base, os.O_RDONLY | os.O_DIRECTORY)
        self.stores, self.claims, self.lock, self.journal, self.w = opened(self.fd, 0)

    def close(self):
        self.lock.release()
        self.claims.close()
        self.stores.close()
        os.close(self.journal.directory_fd)
        os.close(self.fd)

    def pin_names(self):
        return sorted(name for name in os.listdir(self.pins) if len(name) == 64)

    def linked(self):
        return tuple(path.exists() or path.is_symlink() for path in (self.marker, self.canonical))


class WitnessCrashTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        for patcher in root_owned(os.getuid()):
            patcher.start()
            self.addCleanup(patcher.stop)

    def base(self, label):
        base = self.root / label
        base.mkdir()
        layout(base)
        return base

    def crash(self, base, action, function, index, when, code=-signal.SIGKILL):
        env = dict(os.environ, PYTHONDONTWRITEBYTECODE='1')
        result = subprocess.run([sys.executable, '-c', CHILD, str(base), action, function, str(index), when],
                                cwd=REPOSITORY, env=env, capture_output=True, timeout=60)
        self.assertEqual(result.returncode, code, result.stderr)

    def opened(self, base):
        opened = Opened(self, base)
        self.addCleanup(opened.close)
        return opened

    def claimed_base(self, label, holds=True):
        base = self.base(label)
        opened = Opened(self, base)
        try:
            self.assertIsNotNone(opened.w.claim(claim_record, opened.lock))
            if not holds:
                opened.canonical.unlink()
                opened.marker.unlink()
        finally:
            opened.close()
        return base

    def test_step_one_cuts_resume_per_table(self):
        cuts = (('fchmod', 1, 'before', 'before-1c'), ('fsync', 1, 'after', 'before-1c'), ('fsync', 3, 'after', 'before-1c'),
                ('link', 1, 'before', 'before-1c'), ('link', 1, 'after', 'after-1c'), ('fsync', 5, 'after', 'after-1c'),
                ('link', 2, 'after', 'during-1d'), ('fsync', 6, 'after', 'during-1d'), ('link', 3, 'after', 'after-1d'),
                ('fsync', 7, 'after', 'after-1d'))
        for function, index, when, expected in cuts:
            with self.subTest(cut=(function, index, when)):
                base = self.base(f'{function}-{index}-{when}')
                self.crash(base, 'claim', function, index, when)
                self.assertNotEqual(gate(base)(), 255)
                o = self.opened(base)
                record = o.claims.load()
                linked = {'before-1c': (False, False), 'after-1c': (False, False), 'during-1d': (False, True),
                          'after-1d': (True, True)}[expected]
                self.assertEqual(o.linked(), linked)
                if expected == 'before-1c':
                    self.assertIsNone(record)
                    names = o.pin_names()
                    self.assertEqual(o.w.collect(o.lock), names)
                else:
                    outcome = o.w.resume(None, None, o.lock, receipt_enables=False)
                    self.assertEqual(outcome, 'void' if expected == 'after-1c' else 'cleared')
                self.assertEqual((o.claim.exists(), o.pin_names(), o.linked()), (False, [], (False, False)))
                marker, canonical = o.w.claim(claim_record, o.lock)
                self.assertTrue(o.w.valid(marker, canonical))
                self.assertEqual(sorted(os.listdir(o.claim.parent)), [CLAIM, 'ingress-objects'])

    def test_step_one_with_existing_hold_writes_nothing(self):
        base = self.base('existing')
        marker = base / 'srv/trachuan/state/holds/deploy-hold'
        marker.write_bytes(b'held\n')
        marker.chmod(0o644)
        self.crash(base, 'claim', 'link', 1, 'before', code=3)
        o = self.opened(base)
        self.assertEqual((o.pin_names(), o.claim.exists(), marker.stat().st_nlink), ([], False, 1))

    def removal_cuts(self, action, cuts, finish, tag=''):
        for function, index, when in cuts:
            with self.subTest(action=action, cut=(function, index, when), tag=tag):
                base = self.claimed_base(f'{action}{tag}-{function}-{index}-{when}', holds=action != 'void')
                self.crash(base, action, function, index, when)
                self.assertNotEqual(gate(base)(), 255)
                self.assertEqual([name for name in os.listdir(base / 'srv/trachuan/state/holds') if name != 'deploy-hold'], [])
                o = self.opened(base)
                if o.claim.exists():
                    self.assertEqual(len(o.pin_names()), 2)
                    finish(o)
                elif action == 'rollback':
                    self.assertEqual(o.linked(), (False, False))
                o.w.collect(o.lock)
                self.assertEqual((o.claim.exists(), o.pin_names(), o.linked()), (False, [], (False, False)))
                self.assertEqual([name for name in os.listdir(o.pins) if name.startswith(('.marker.', '.canonical.'))], [])
                self.assertEqual(gate(base)(), 0)

    def test_void_cuts_keep_claim_before_pins(self):
        cuts = (('unlink', 1, 'before'), ('unlink', 1, 'after'), ('fsync', 1, 'after'), ('unlink', 2, 'after'),
                ('unlink', 3, 'after'), ('fsync', 2, 'after'))
        self.removal_cuts('void', cuts, lambda o: o.w.void(None, None, o.lock, receipt_enables=False))

    def test_rollback_cuts_remove_links_before_claim_before_pins(self):
        cuts = (('rename', 1, 'before'), ('rename', 1, 'after'), ('unlink', 1, 'after'), ('fsync', 1, 'after'), ('fsync', 2, 'after'),
                ('rename', 2, 'after'), ('unlink', 2, 'after'), ('fsync', 3, 'after'), ('fsync', 4, 'after'), ('unlink', 3, 'after'),
                ('fsync', 5, 'after'), ('unlink', 4, 'after'), ('unlink', 5, 'after'), ('fsync', 6, 'after'))
        self.removal_cuts('rollback', cuts, lambda o: o.w.rollback(None, None, o.lock, receipt_enables=False), 'rollback')
        self.removal_cuts('rollback', cuts, lambda o: o.w.resume(None, None, o.lock, receipt_enables=False), 'resume')


if __name__ == '__main__':
    unittest.main()

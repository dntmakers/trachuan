import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock

from updater import publish
from updater.deploy_ingress_tree import FIXED


class PublishTest(unittest.TestCase):
    def test_invalid_or_interrupted_policy_publication_preserves_previous_file(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'deploy-policy.json'
            target.write_bytes(b'previous policy')
            source = target.with_name('source.json')
            source.write_bytes(b'{}')
            with self.assertRaises(ValueError):
                publish.file(source, target, policy_file=True)
            self.assertEqual(target.read_bytes(), b'previous policy')
            source.write_bytes((Path(__file__).parents[1] / 'deploy-policy.json').read_bytes())
            with mock.patch('updater.deploy_io.os.replace', side_effect=InterruptedError('synthetic')):
                with self.assertRaises(InterruptedError):
                    publish.file(source, target, policy_file=True)
            self.assertEqual(target.read_bytes(), b'previous policy')
            self.assertEqual(sorted(p.name for p in Path(directory).iterdir()), ['deploy-policy.json', 'source.json'])

    def test_policy_is_fsynced_before_and_after_atomic_rename(self):
        events = []
        fsync, replace = os.fsync, os.replace
        def sync(fd):
            events.append('directory' if stat.S_ISDIR(os.fstat(fd).st_mode) else 'file')
            fsync(fd)
        def rename(source, target):
            events.append('rename')
            replace(source, target)
        with tempfile.TemporaryDirectory() as directory:
            source = Path(__file__).parents[1] / 'deploy-policy.json'
            target = Path(directory) / 'deploy-policy.json'
            with mock.patch('updater.deploy_io.os.fsync', side_effect=sync), \
                 mock.patch('updater.deploy_io.os.replace', side_effect=rename):
                publish.file(source, target, policy_file=True)
            self.assertEqual(events, ['file', 'rename', 'directory'])
            self.assertEqual(target.read_bytes(), source.read_bytes())
            self.assertEqual(target.stat().st_mode & 0o777, 0o644)


class CandidateTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work = Path(temporary.name)
        self.source = self.work / 'bundle/updater'
        (self.source / 'fixtures').mkdir(parents=True)
        for name in (*FIXED, 'deploy_run.py', 'fixtures/proof-manifest.json', '../ingress-hold.py'):
            (self.source / name).write_bytes(name.encode())

    def refused(self, label):
        with self.subTest(label=label), self.assertRaisesRegex(ValueError, 'not a regular file'):
            publish.candidate(self.source)

    def test_the_shipped_support_set_holds_no_test_module(self):
        support = publish.candidate(Path(publish.__file__).resolve().parent)
        self.assertEqual([name for name in support.files if name.endswith('_test.py')], [])
        self.assertIn('deploy_run.py', support.files)

    def test_reads_the_bundle_files(self):
        support = publish.candidate(self.source)
        self.assertEqual(support.files['deploy_run.py'], b'deploy_run.py')
        self.assertEqual(support.files['fixtures/proof-manifest.json'], b'fixtures/proof-manifest.json')

    def test_refuses_a_symlink_or_a_non_regular_file(self):
        outside = self.work / 'outside'
        outside.mkdir()
        for name in ('main.py', 'deploy_run.py', 'fixtures/proof-manifest.json', '../ingress-hold.py'):
            path = self.source / name
            original = path.read_bytes()
            (outside / 'copy').write_bytes(original)
            path.unlink()
            path.symlink_to(outside / 'copy')
            self.refused('symlink ' + name)
            path.unlink()
            path.mkdir()
            self.refused('directory ' + name)
            path.rmdir()
            os.mkfifo(path)
            self.refused('fifo ' + name)
            path.unlink()
            path.write_bytes(original)
        fixtures = self.source / 'fixtures'
        fixtures.rename(outside / 'fixtures')
        fixtures.symlink_to(outside / 'fixtures')
        self.refused('symlinked fixtures directory')


if __name__ == '__main__':
    unittest.main()

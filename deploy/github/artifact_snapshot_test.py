import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from artifact_snapshot import SnapshotDirectory


class SnapshotTest(unittest.TestCase):
    def test_preflight_and_snapshot_use_the_same_directory(self):
        from object_store import require_free_space
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for label, dump in (('corpus', 'corpus.dump'), ('frameworks', 'frameworks.dump')):
                with self.subTest(label=label):
                    directory = root / label
                    directory.mkdir(mode=0o700)
                    (directory / 'report.json').write_bytes(b'report')
                    limits = {'report.json': 32, dump: 64}
                    original = tempfile.TemporaryFile
                    with patch('object_store.shutil.disk_usage', return_value=SimpleNamespace(free=4 * 1024**3)) as usage, \
                            patch('artifact_snapshot.tempfile.TemporaryFile', wraps=original) as spool:
                        require_free_space({'report.json': (6, 'etag')}, directory, label, limits, digest_only=(dump,))
                        with SnapshotDirectory(directory, limits, digest_only=(dump,)) as snapshot:
                            item = snapshot / 'report.json'
                            self.assertEqual(item.read_bytes(), b'report')
                            self.assertEqual(os.fstat(item.storage.fileno()).st_mode & 0o777, 0o600)
                            self.assertEqual(os.fstat(item.storage.fileno()).st_dev, directory.stat().st_dev)
                            self.assertEqual(sorted(path.name for path in directory.iterdir()), ['report.json'])
                        self.assertEqual(usage.call_args.args[0], directory)
                        self.assertEqual(spool.call_args.kwargs.get('dir'), directory)
                        self.assertIsNone(item.storage)
                    self.assertEqual(sorted(path.name for path in directory.iterdir()), ['report.json'])

    def test_external_report_uses_snapshot_directory_for_spooling(self):
        from contextlib import ExitStack
        from corpus_manifest import LAW_LIMITS, captured_report
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            source = root / 'external-report.json'
            source.write_bytes(b'report')
            directory = root / 'objects'
            directory.mkdir(mode=0o700)
            original = tempfile.TemporaryFile
            with patch('artifact_snapshot.tempfile.TemporaryFile', wraps=original) as spool, ExitStack() as stack:
                snapshot = stack.enter_context(SnapshotDirectory(directory, LAW_LIMITS, digest_only=('corpus.dump',)))
                report = captured_report(stack, snapshot, directory, source)
                self.assertEqual(report.read_bytes(), b'report')
                self.assertEqual(spool.call_args.kwargs.get('dir'), directory)
            self.assertIsNone(report.storage)
            self.assertEqual(list(directory.iterdir()), [])

    def test_snapshot_spool_is_closed_when_capture_fails(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / 'report.json').write_bytes(b'report')
            original = tempfile.TemporaryFile
            created = []
            def create_spool(*args, **kwargs):
                stream = original(*args, **kwargs)
                created.append(stream)
                return stream
            with patch('artifact_snapshot.tempfile.TemporaryFile', side_effect=create_spool), \
                    patch('artifact_snapshot.os.read', side_effect=OSError('read failed')):
                with SnapshotDirectory(root, {'report.json': 32}) as snapshot:
                    item = snapshot / 'report.json'
                    with self.assertRaisesRegex(OSError, 'read failed'):
                        item.read_bytes()
                    self.assertIsNone(item.storage)
            self.assertEqual(len(created), 1)
            self.assertTrue(created[0].closed)
            self.assertEqual(sorted(path.name for path in root.iterdir()), ['report.json'])

    def test_snapshot_spool_is_closed_when_the_context_fails(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / 'report.json').write_bytes(b'report')
            with self.assertRaisesRegex(RuntimeError, 'stop'):
                with SnapshotDirectory(root, {'report.json': 32}) as snapshot:
                    item = snapshot / 'report.json'
                    self.assertEqual(item.read_bytes(), b'report')
                    raise RuntimeError('stop')
            self.assertIsNone(item.storage)
            self.assertEqual(sorted(path.name for path in root.iterdir()), ['report.json'])

    def test_source_is_opened_once_and_replacement_does_not_change_captured_bytes(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            path = root / 'report.json'
            path.write_bytes(b'original')
            opens = []
            real_open = os.open
            def tracked(name, flags, *args, **kwargs):
                if os.fspath(name) == os.fspath(path):
                    opens.append(os.fspath(name))
                return real_open(name, flags, *args, **kwargs)
            with patch('artifact_snapshot.os.open', side_effect=tracked), SnapshotDirectory(root, {'report.json': 32}) as directory:
                item = directory / 'report.json'
                self.assertEqual(item.read_bytes(), b'original')
                replacement = root / 'replacement'
                replacement.write_bytes(b'changed')
                replacement.replace(path)
                self.assertEqual(item.read_bytes(), b'original')
            self.assertEqual(opens, [str(path)])

    def test_symlink_and_oversized_source_are_refused(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / 'target').write_bytes(b'12345')
            (root / 'link').symlink_to(root / 'target')
            with SnapshotDirectory(root, {'link': 8, 'target': 4}) as directory:
                for name in ('link', 'target'):
                    with self.subTest(name=name), self.assertRaises(ValueError):
                        (directory / name).read_bytes()

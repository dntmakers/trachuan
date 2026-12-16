import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from artifact_snapshot import SnapshotDirectory


class SnapshotTest(unittest.TestCase):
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

import contextlib
import io
from pathlib import Path
import shutil
import sys
import tempfile
import unittest

from embedding_module import encode_module, parse_module
from embedding_registry import GENERATED, RECIPES, checkout_registry, main, read_directory

HOST = Path(__file__).resolve().parents[1] / 'host'
if str(HOST) not in sys.path:
    sys.path.insert(0, str(HOST))

from updater.embedding_registry_test_support import CASES, ROOT, RegistryAssertions, case_files  # noqa: E402


def write_directory(directory, case):
    for name, data in case_files(case).items():
        (directory / name).write_bytes(data)
    for entry in case.get('entries', ()):
        path = directory / entry['file']
        path.unlink(missing_ok=True)
        if entry['type'] == 'symlink':
            path.symlink_to(entry['target'])
        elif entry['type'] == 'directory':
            path.mkdir()
        else:
            raise AssertionError('unknown entry type ' + entry['type'])


def run(*args):
    errors = io.StringIO()
    with contextlib.redirect_stderr(errors):
        try:
            return main(args), errors.getvalue()
        except SystemExit as stopped:
            return stopped.code, errors.getvalue()


class EmbeddingRegistryTest(RegistryAssertions, unittest.TestCase):
    def test_shared_documents(self):
        self.assertTrue(CASES['documents'])
        for case in CASES['documents']:
            with self.subTest(case=case['name']), tempfile.TemporaryDirectory() as directory:
                write_directory(Path(directory), case)
                self.require_document(case, read_directory, Path(directory))

    def test_shared_questions(self):
        self.require_questions(lambda files: parse_module(encode_module(files)))

    def test_the_checkout_lists_both_pairs_without_admission(self):
        self.require_bridge(checkout_registry(ROOT))

    def test_an_unreadable_directory_is_refused(self):
        with tempfile.TemporaryDirectory() as directory, self.assertRaises(FileNotFoundError):
            read_directory(Path(directory) / 'absent')

    def test_host_copies_are_identical(self):
        github = Path(__file__).resolve().parent
        for name in ('embedding_module.py', 'embedding_pairs.py'):
            with self.subTest(name=name):
                self.assertEqual((github / name).read_bytes(), (HOST / 'updater' / ('deploy_' + name)).read_bytes())


class GeneratedModuleTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        shutil.copytree(ROOT / RECIPES, self.root / RECIPES)
        self.module = self.root / GENERATED
        self.module.parent.mkdir(parents=True)
        shutil.copyfile(ROOT / GENERATED, self.module)

    def check(self):
        return run('--check', '--root', str(self.root))

    def test_the_committed_module_matches_the_recipes(self):
        status, errors = run('--check')
        self.assertFalse(status, errors)

    def test_one_changed_module_byte_is_drift(self):
        original = self.module.read_bytes()
        self.assertEqual(self.check(), (0, ''))
        for position in (0, 8, len(original) // 2, len(original) - 1):
            changed = bytearray(original)
            changed[position] ^= 1
            self.module.write_bytes(bytes(changed))
            with self.subTest(position=position):
                self.assertEqual(self.check()[0], 1)
        self.module.write_bytes(original[:-1])
        self.assertEqual(self.check()[0], 1)
        self.module.unlink()
        self.assertEqual(self.check()[0], 1)

    def test_one_changed_recipe_byte_is_drift(self):
        for path in sorted((self.root / RECIPES).iterdir()):
            original = path.read_bytes()
            path.write_bytes(original + b'\n')
            with self.subTest(name=path.name):
                self.assertEqual(self.check()[0], 1)
            path.write_bytes(original)
        self.assertEqual(self.check(), (0, ''))

    def test_generation_restores_the_committed_bytes(self):
        self.module.write_bytes(b'')
        self.assertEqual(run('--root', str(self.root)), (0, ''))
        self.assertEqual(self.module.read_bytes(), (ROOT / GENERATED).read_bytes())

    def test_an_invalid_registry_is_never_generated(self):
        (self.root / RECIPES / 'notes.txt').write_bytes(b'')
        before = self.module.read_bytes()
        for args in (('--root', str(self.root)), ('--check', '--root', str(self.root))):
            with self.subTest(args=args[0]):
                status, errors = run(*args)
                self.assertEqual(status, 1)
                self.assertIn('file_name', errors)
        self.assertEqual(self.module.read_bytes(), before)


if __name__ == '__main__':
    unittest.main()

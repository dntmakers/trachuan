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

    def test_a_link_or_a_directory_is_drift(self):
        original = self.module.read_bytes()
        target = self.root / 'equal.py'
        target.write_bytes(original)
        self.module.unlink()
        self.module.symlink_to(target)
        self.assertEqual(self.module.read_bytes(), original)
        self.assertEqual(self.check()[0], 1)
        self.module.unlink()
        self.module.mkdir()
        self.assertEqual(self.check()[0], 1)

    def test_generation_replaces_a_link_and_keeps_its_target(self):
        for exists in (True, False):
            with self.subTest(exists=exists):
                target = self.root / 'target.py'
                target.unlink(missing_ok=True)
                if exists:
                    target.write_bytes(b'kept')
                self.module.unlink()
                self.module.symlink_to(target)
                self.assertEqual(run('--root', str(self.root)), (0, ''))
                self.assertEqual(target.read_bytes() if target.exists() else None, b'kept' if exists else None)
                self.assertFalse(self.module.is_symlink())
                self.assertEqual(self.module.stat().st_mode & 0o777, 0o644)
                self.assertEqual(self.check(), (0, ''))

    def test_generation_refuses_a_directory(self):
        self.module.unlink()
        self.module.mkdir()
        status, errors = run('--root', str(self.root))
        self.assertEqual(status, 1)
        self.assertIn(GENERATED, errors)
        self.assertEqual(list(self.module.parent.iterdir()), [self.module])
        self.assertEqual(list(self.module.iterdir()), [])

    def require_refused(self, reason):
        before = self.module.read_bytes()
        for args in (('--root', str(self.root)), ('--check', '--root', str(self.root))):
            with self.subTest(args=args[0]):
                status, errors = run(*args)
                self.assertEqual(status, 1)
                self.assertRegex(errors, reason)
        self.assertEqual(self.module.read_bytes(), before)

    def test_an_unexpected_file_is_never_generated(self):
        (self.root / RECIPES / 'notes.txt').write_bytes(b'')
        self.require_refused('^file_name: ')

    def test_an_unknown_selection_is_never_generated(self):
        path = self.root / RECIPES / 'compatibility.json'
        text = path.read_text()
        old = '"service_pair": "python-3-14-10_go-1-27-3"'
        self.assertEqual(text.count(old), 1)
        path.write_text(text.replace(old, '"service_pair": "other"'))
        self.require_refused('^unknown_pair: ')

    def test_an_oversized_registry_is_never_generated(self):
        for path in (self.root / RECIPES).iterdir():
            path.write_bytes(path.read_bytes().ljust(1024 * 1024))
        self.require_refused('^embedding registry module has [0-9]+ bytes, over the limit of 4194304$')


if __name__ == '__main__':
    unittest.main()

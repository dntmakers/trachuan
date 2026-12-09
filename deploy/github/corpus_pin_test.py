import hashlib
import importlib
from pathlib import Path
import stat
import tempfile
import unittest
from unittest.mock import patch

from manifest import canonical

REL = '20990102_1'
SIGNED = dict(country='vn', rel=REL, sequence=3)


class CorpusPinTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('corpus_pin')
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name) / 'release'

    def signed(self, repository, country, rel, directory, signed=SIGNED, bundle=b'{"bundle":true}'):
        pair = Path(directory) / hashlib.sha256(canonical(signed)).hexdigest()
        pair.mkdir(parents=True)
        (pair / 'manifest.json').write_bytes(canonical(signed))
        (pair / 'manifest.sigstore.json').write_bytes(bundle)
        return signed

    def test_a_release_pin_needs_no_registry_lookup_and_saves_nothing(self):
        with patch('corpus_pin.existing_release') as existing:
            self.module.require_pinned_or_signed('vn', REL, 'b' * 64, 'dannyota/trachuan', self.directory)
        existing.assert_not_called()
        self.assertFalse(self.directory.exists())

    def test_empty_pin_needs_a_signed_release(self):
        with patch('corpus_pin.existing_release', return_value=None) as existing, \
                self.assertRaisesRegex(ValueError, 'empty release SHA-256 signs only an already signed vn-20990102_1'):
            self.module.require_pinned_or_signed('vn', REL, '', 'dntmakers/trachuan', self.directory)
        self.assertEqual(existing.call_args.args[:3], ('dntmakers/trachuan', 'vn', REL))
        self.assertFalse(self.directory.exists())

    def test_empty_pin_saves_the_verified_pair_in_a_private_directory(self):
        with patch('corpus_pin.existing_release', side_effect=self.signed):
            self.module.require_pinned_or_signed('vn', REL, '', 'dannyota/trachuan', self.directory)
        source = self.directory / 'resign-source'
        self.assertEqual(sorted(path.name for path in source.iterdir()), ['manifest.json', 'manifest.sigstore.json'])
        self.assertEqual((source / 'manifest.json').read_bytes(), canonical(SIGNED))
        self.assertEqual((source / 'manifest.sigstore.json').read_bytes(), b'{"bundle":true}')
        for path in (self.directory, source):
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o700)

    def test_existing_run_directory_refuses(self):
        self.directory.mkdir()
        with patch('corpus_pin.existing_release', side_effect=self.signed), self.assertRaises(FileExistsError):
            self.module.require_pinned_or_signed('vn', REL, '', 'dannyota/trachuan', self.directory)
        self.assertEqual(list(self.directory.iterdir()), [])

    def test_malformed_input_never_reaches_the_registry(self):
        for args in (('vn', REL, 'B' * 64), ('vn', REL, 'b' * 63), ('vn', REL, None), ('vn', REL, 'b' * 64 + '\n'),
                     ('VN', REL, ''), ('vn', '20990102', ''), ('../', REL, '')):
            with self.subTest(args=args), patch('corpus_pin.existing_release') as existing, self.assertRaises(ValueError):
                self.module.require_pinned_or_signed(*args, 'dannyota/trachuan', self.directory)
            existing.assert_not_called()
        self.assertFalse(self.directory.exists())


if __name__ == '__main__':
    unittest.main()

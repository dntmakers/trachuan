import importlib
from pathlib import Path
import tempfile
import unittest

from frameworks_test_support import REL, SENTINEL, bind, digest, fake_dump, report_hash, state, use_fake_pg_restore, write_objects


class FrameworksVerifiedTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_verified')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        use_fake_pg_restore(self, self.path / 'bin')

    def objects(self, value):
        directory = self.path / 'objects'
        write_objects(directory, value)
        return directory

    def test_verify_outputs_the_dump_digest_and_schema_version(self):
        for version in (1, 2):
            with self.subTest(version=version):
                value = state(schema_version=version)
                output = self.module.verify(REL, report_hash(value), self.objects(value))
                self.assertEqual(output, f"dump_sha256={digest(value['dump'])}\nschema_version={version}\n")

    def test_verify_refuses_consistent_metadata_over_a_dump_of_another_schema(self):
        for metadata, dumped in ((2, 1), (1, 2)):
            with self.subTest(metadata=metadata, dumped=dumped):
                value = state(schema_version=metadata)
                value['dump'] = fake_dump(dumped)
                bind(value)
                with self.assertRaisesRegex(ValueError, '^frameworks dump schema differs from release schema version$') as caught:
                    self.module.verify(REL, report_hash(value), self.objects(value))
                self.assertNotIn(SENTINEL, str(caught.exception))

    def test_verify_and_compare_require_the_dispatched_report(self):
        value = state()
        for function in (lambda r: self.module.verify(REL, r, self.objects(value)),
                         lambda r: self.module.compare(REL, r, self.objects(value), self.verified(value))):
            with self.assertRaisesRegex(ValueError, 'report differs from the dispatched SHA-256'):
                function('0' * 64)

    def verified(self, value, **changes):
        return dict(dict(VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION=str(value['row']['schema_version'])),
                    **changes)

    def test_compare_accepts_only_the_verified_dump_and_schema(self):
        value = state(schema_version=2)
        directory = self.objects(value)
        self.module.compare(REL, report_hash(value), directory, self.verified(value))
        for changes in (dict(VERIFIED_DUMP_SHA256='0' * 64), dict(VERIFIED_SCHEMA_VERSION='1'), dict(VERIFIED_DUMP_SHA256=''),
                        dict(VERIFIED_SCHEMA_VERSION='2.0'), dict(VERIFIED_SCHEMA_VERSION='02'), dict(VERIFIED_DUMP_SHA256='A' * 64)):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.module.compare(REL, report_hash(value), directory, self.verified(value, **changes))
        with self.assertRaises(ValueError):
            self.module.compare(REL, report_hash(value), directory, {})


if __name__ == '__main__':
    unittest.main()

import json
from pathlib import Path
import tempfile
import unittest

from corpus_verified import verify


def release_row():
    return dict(country='vn', rel='20990101_1', schema_version=1, dense_recipe={}, chunk_recipe={},
                lexical_recipe={}, retrieval_recipe={})


class CorpusVerifiedTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = Path(temp.name)

    def check(self, row, report):
        (self.path / 'release.json').write_text(json.dumps(row))
        (self.path / 'report.json').write_text(json.dumps(report))
        return verify(self.path)

    def test_documents_that_are_not_json_objects_are_refused(self):
        for value in (None, [], [1], 7, 'text', True):
            with self.subTest(row=value), self.assertRaisesRegex(ValueError, 'release row must be a JSON object'):
                self.check(value, dict(dump_sha256='a' * 64))
            with self.subTest(report=value), self.assertRaisesRegex(ValueError, 'report must be a JSON object'):
                self.check(release_row(), value)

    def test_missing_fields_are_refused(self):
        with self.assertRaisesRegex(ValueError, 'release row is missing'):
            self.check({}, dict(dump_sha256='a' * 64))
        for field in release_row():
            row = release_row()
            del row[field]
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, 'release row is missing ' + field):
                self.check(row, dict(dump_sha256='a' * 64))
        with self.assertRaisesRegex(ValueError, 'report is missing dump_sha256'):
            self.check(release_row(), {})


if __name__ == '__main__':
    unittest.main()

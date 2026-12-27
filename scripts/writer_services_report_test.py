import json
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from writer_services_test_support import REPO, SIDES, checkout_registry, envelope, writer_services  # noqa: E402


class Changes(unittest.TestCase):
    def setUp(self):
        self.writer = checkout_registry(REPO).writer

    def check(self, side, body):
        return writer_services.difference(json.dumps(body).encode(), getattr(self.writer, side))

    def test_the_writer_report_is_accepted(self):
        for side in SIDES:
            self.assertIsNone(self.check(side, envelope(getattr(self.writer, side))))

    def test_every_report_field_changed_alone_is_refused(self):
        for side in SIDES:
            report = getattr(self.writer, side)
            for field, value in report._asdict().items():
                changed = not value if isinstance(value, bool) else value + 1 if isinstance(value, int) else value + "0"
                with self.subTest(side=side, field=field):
                    body = envelope(report._replace(**{field: changed}))
                    self.assertEqual(self.check(side, body), "differs from the writer pair in " + field)

    def test_the_hash_is_recomputed(self):
        for side in SIDES:
            body = envelope(getattr(self.writer, side))
            body["recipe_hash"] = "0" * 64
            self.assertEqual(self.check(side, body), "has a recipe_hash that its report does not produce")

    def test_the_envelope_and_report_shape_are_closed(self):
        report = self.writer.query
        good = envelope(report)
        missing = {name: value for name, value in good["recipe"].items() if name != "token_cap"}
        shapes = [[], {**good, "extra": 1}, {**good, "protocol_version": 2}, {**good, "protocol_version": True}]
        for recipe in ({**good["recipe"], "extra": 1}, missing, {**good["recipe"], "dimensions": "1024"}, None):
            shapes.append({**good, "recipe": recipe})
        for body in shapes:
            with self.subTest(body=body):
                self.assertEqual(writer_services.difference(json.dumps(body).encode(), report),
                                 "is not a recipe report")
        field = '"protocol_version": 1'
        duplicate = json.dumps(good).replace(field, field + ", " + field).encode()
        oversized = json.dumps(good).encode() + b" " * writer_services.BODY_LIMIT
        for raw in (duplicate, b"not json", oversized):
            self.assertEqual(writer_services.difference(raw, report), "is not a recipe report")


if __name__ == "__main__":
    unittest.main()

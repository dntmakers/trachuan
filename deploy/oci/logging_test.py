import pathlib
import re
import unittest


class HostJobsParserTest(unittest.TestCase):
    def test_parser_stamps_lines_that_carry_no_time_field(self):
        source = (pathlib.Path(__file__).parent / "logging.tf").read_text()
        parser = re.search(r"parser\s*\{([^}]*)\}", source)
        self.assertIsNotNone(parser)
        self.assertRegex(parser.group(1), r'(?m)^\s*parser_type\s*=\s*"JSON"\s*$')
        self.assertRegex(parser.group(1), r"(?m)^\s*is_estimate_current_event\s*=\s*true\s*$")


if __name__ == "__main__":
    unittest.main()

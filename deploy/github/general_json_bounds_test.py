import unittest

from corpus_manifest_schema import decode


class GeneralJsonBoundsTest(unittest.TestCase):
    def test_general_integer_and_depth_limits(self):
        self.assertIsInstance(decode('9' * 4300), int)
        with self.assertRaises(ValueError):
            decode('9' * 4301)
        decode('[' * 900 + '0' + ']' * 900, max_depth=900)
        with self.assertRaises(ValueError):
            decode('[' * 901 + '0' + ']' * 901, max_depth=900)

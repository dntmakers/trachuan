import unittest

from updater.deploy_corpus_verify import decode_strict


class GeneralJsonBoundsTest(unittest.TestCase):
    def test_general_integer_and_depth_limits(self):
        self.assertIsInstance(decode_strict('9' * 4300, 'general'), int)
        with self.assertRaises(ValueError):
            decode_strict('9' * 4301, 'general')
        decode_strict('[' * 900 + '0' + ']' * 900, 'general', max_depth=900)
        with self.assertRaises(ValueError):
            decode_strict('[' * 901 + '0' + ']' * 901, 'general', max_depth=900)

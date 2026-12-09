import errno
import unittest

from .deploy_ingress_failures import FenceIncomplete, describe, fold_note


class FoldNoteTest(unittest.TestCase):
    def test_notes_keep_the_error_text_and_args(self):
        error = OSError(errno.EIO, 'disk failed')
        fold_note(error, 'pin cleanup failed: first')
        fold_note(error, 'pin cleanup failed: second')
        self.assertEqual((error.args, str(error)), ((errno.EIO, 'disk failed'), '[Errno 5] disk failed'))
        self.assertEqual(error.__notes__, ['pin cleanup failed: first', 'pin cleanup failed: second'])
        self.assertEqual(describe(error), '[Errno 5] disk failed; pin cleanup failed: first; pin cleanup failed: second')

    def test_describe_without_notes_is_the_error_text(self):
        self.assertEqual(describe(ValueError('ledger changed')), 'ledger changed')
        self.assertEqual(describe(ValueError()), '')
        error = ValueError()
        fold_note(error, 'deferred action failed')
        self.assertEqual(describe(error), 'deferred action failed')

    def test_a_foreign_notes_value_is_left_alone(self):
        error = ValueError('boom')
        error.__notes__ = ('kept',)
        fold_note(error, 'dropped')
        self.assertEqual((error.__notes__, describe(error)), (('kept',), 'boom'))

    def test_fence_failures_show_their_notes(self):
        error = OSError(errno.EIO, 'marker link failed')
        fold_note(error, "canonical hold failed: OSError('canonical')")
        fence = FenceIncomplete('emergency fence incomplete: closure', [error, ValueError('permit')])
        self.assertEqual(str(fence), "emergency fence incomplete: closure: OSError(5, 'marker link failed'); "
                                     "canonical hold failed: OSError('canonical'); ValueError('permit')")


if __name__ == '__main__':
    unittest.main()

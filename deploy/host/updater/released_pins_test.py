from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from .released_pins import HOST, passes_lock_fd, pinned, PINNED, release_floor, SEQUENCES


def tree(directory, *tags):
    for tag in tags:
        (Path(directory) / tag).mkdir()
    return directory


class ReleasedPinsTest(unittest.TestCase):
    def test_every_pin_has_a_sequence_at_or_above_the_committed_release_floor(self):
        floor = release_floor()
        found = pinned()
        self.assertEqual([path.name for path in found], sorted(SEQUENCES, key=SEQUENCES.get))
        self.assertTrue(all(SEQUENCES[path.name] >= floor for path in found))
        self.assertTrue(all((path / 'install.sh').is_file() and (path / 'updater/deploy_run.py').is_file() for path in found))

    def test_a_pin_below_the_floor_must_be_deleted(self):
        sequences = {'v0.1.66': 81, 'v0.1.69': 86}
        with tempfile.TemporaryDirectory() as directory:
            tree(directory, 'v0.1.66', 'v0.1.69')
            with self.assertRaisesRegex(ValueError, 'release floor 86 passed pinned v0.1.66; delete those pins'):
                pinned(directory, sequences=sequences, floor=86)
            self.assertEqual([path.name for path in pinned(directory, sequences=sequences, floor=81)], ['v0.1.66', 'v0.1.69'])

    def test_pins_and_sequences_must_match(self):
        with tempfile.TemporaryDirectory() as directory:
            tree(directory, 'v0.1.66', 'v0.1.69')
            with self.assertRaisesRegex(ValueError, 'do not match the recorded sequences'):
                pinned(directory, floor=86)
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(ValueError, 'do not match the recorded sequences'):
                pinned(directory, floor=86)
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(ValueError, 'no pinned release'):
                pinned(directory, sequences={}, floor=86)

    def test_pins_sort_by_sequence(self):
        with tempfile.TemporaryDirectory() as directory:
            tree(directory, 'v0.1.9', 'v0.1.10')
            found = pinned(directory, sequences={'v0.1.9': 9, 'v0.1.10': 10}, floor=1)
            self.assertEqual([path.name for path in found], ['v0.1.9', 'v0.1.10'])

    def test_only_updaters_after_sequence_81_pass_the_lock_descriptor(self):
        self.assertEqual({tag: passes_lock_fd(PINNED / tag) for tag in SEQUENCES},
                         {tag: sequence > 81 for tag, sequence in SEQUENCES.items()})
        self.assertEqual([passes_lock_fd(tag, {'v1': 81, 'v2': 82}) for tag in ('v1', 'v2')], [False, True])

    def test_the_listing_names_one_relevant_release_per_line(self):
        listed = subprocess.run([sys.executable, '-I', str(HOST / 'updater/released_pins.py')], capture_output=True, text=True,
                                check=True).stdout
        self.assertEqual(listed.splitlines(), [path.name for path in pinned()])


if __name__ == '__main__':
    unittest.main()

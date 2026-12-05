import pathlib
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]


class NativeCacheWorkflowTest(unittest.TestCase):
    def test_both_consumers_restore_platform_and_lock_keyed_archives(self):
        ci = (ROOT / '.github/workflows/ci.yml').read_text().split('  queryembed:\n', 1)[1].split('\n  opentofu:', 1)[0]
        images = (ROOT / '.github/workflows/images.yml').read_text().split('\n  release:', 1)[0]
        for workflow in (ci, images):
            with self.subTest(workflow=workflow[:30]):
                self.assertIn('path: work/native/cache', workflow)
                self.assertIn("native-${{ runner.os }}-${{ runner.arch }}-${{ hashFiles('apps/queryembed/native.lock') }}", workflow)
                self.assertIn('bash scripts/queryembed-native.sh linux-arm64', workflow)
        self.assertIn('--build-context native-cache=work/native/cache', images)


if __name__ == '__main__':
    unittest.main()

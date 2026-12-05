import pathlib
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]


class NativeCacheImageTest(unittest.TestCase):
    def test_build_uses_supplied_archives_and_keeps_them_out_of_runtime(self):
        containerfile = (ROOT / 'deploy/images/queryembed.Containerfile').read_text()
        build, runtime = containerfile.split(' AS runtime', 1)
        self.assertIn('COPY --from=native-cache / /src/work/native/cache/', build)
        self.assertLess(build.index('COPY --from=native-cache'), build.index('bash scripts/queryembed-native.sh linux-arm64'))
        self.assertNotIn('/src/work/native/cache', runtime)


if __name__ == '__main__':
    unittest.main()

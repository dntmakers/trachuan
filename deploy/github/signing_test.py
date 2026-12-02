from repositories_test_support import enable_dual_policy as setUpModule

import importlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


class SigningTest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(Path(__file__).with_name('signing.py').exists(), 'signing helper missing')
        self.s = importlib.import_module('signing')

    def test_signs_then_verifies_exact_release_identity_and_commit(self):
        with patch('signing.subprocess.run') as run:
            self.s.sign('manifest.json', 'manifest.sigstore.json', 'dannyota/trachuan', 'images.yml', 'refs/tags/v1.2.3', 'a' * 40)
        self.assertEqual(run.call_args_list[0].args[0],
                         ['cosign', 'sign-blob', '--yes', '--bundle', 'manifest.sigstore.json', 'manifest.json'])
        command = run.call_args_list[1].args[0]
        self.assertEqual(command[command.index('--certificate-identity') + 1],
                         'https://github.com/dannyota/trachuan/.github/workflows/images.yml@refs/tags/v1.2.3')
        self.assertEqual(command[command.index('--certificate-github-workflow-sha') + 1], 'a' * 40)
        self.assertEqual(command[command.index('--certificate-oidc-issuer') + 1],
                         'https://token.actions.githubusercontent.com')

    def test_rollback_uses_main_identity(self):
        with patch('signing.subprocess.run') as run:
            self.s.sign('manifest.json', 'manifest.sigstore.json', 'dannyota/trachuan', 'rollback.yml', 'refs/heads/main', 'b' * 40)
        self.assertIn('https://github.com/dannyota/trachuan/.github/workflows/rollback.yml@refs/heads/main',
                      run.call_args.args[0])

    def test_corpus_uses_main_identity_and_binds_workflow_source(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory) / 'manifest.sigstore.json'
            bundle.write_bytes((Path(__file__).resolve().parents[1] / 'testdata/release-manifests/law/sigstore/valid.json').read_bytes())
            with patch('signing.subprocess.run') as run:
                self.s.sign('manifest.json', bundle, 'dannyota/trachuan', 'corpus-release.yml', 'refs/heads/main', 'b' * 40)
        command = run.call_args.args[0]
        self.assertIn('https://github.com/dannyota/trachuan/.github/workflows/corpus-release.yml@refs/heads/main', command)
        self.assertEqual(command[command.index('--certificate-github-workflow-ref') + 1], 'refs/heads/main')
        self.assertEqual(command[command.index('--certificate-github-workflow-sha') + 1], 'b' * 40)
        with patch('signing.subprocess.run') as run:
            with self.assertRaises(ValueError):
                self.s.verify('manifest.json', 'sig.json', 'dannyota/trachuan', 'corpus-release.yml', 'refs/heads/other', 'b' * 40)
            run.assert_not_called()

    def test_law_rejects_legacy_and_ambiguous_bundles_before_cosign(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory) / 'bundle.json'
            values = (('empty-object', b'{}'),
                      ('legacy', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.2+json"}'),
                      ('duplicate', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"bad"}'),
                      ('nonfinite', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","nested":{"x":NaN}}'),
                      ('utf16', '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}'.encode('utf-16')),
                      ('oversized', b' ' * (2 * 1024 * 1024 + 1)))
            for name, data in values:
                bundle.write_bytes(data)
                with self.subTest(name=name), patch('signing.subprocess.run') as run, self.assertRaises(ValueError):
                    self.s.verify('manifest.json', bundle, 'dannyota/trachuan', 'corpus-release.yml', 'refs/heads/main', 'b' * 40)
                run.assert_not_called()

    def test_bundle_shape_matches_published_layout(self):
        path = Path(__file__).resolve().parents[1] / 'testdata/release-manifests/law/sigstore'
        self.assertTrue(self.s.bundle_shape(json.loads((path / 'valid.json').read_bytes())))
        self.assertTrue(self.s.bundle_shape(json.loads((path / 'proof-only.json').read_bytes())))
        self.assertFalse(self.s.bundle_shape(json.loads((path / 'spoofed-legacy.json').read_bytes())))

    def test_frameworks_uses_its_own_main_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory) / 'manifest.sigstore.json'
            bundle.write_bytes((Path(__file__).resolve().parents[1] / 'testdata/release-manifests/frameworks/sigstore/valid.json').read_bytes())
            with patch('signing.subprocess.run') as run:
                self.s.sign('manifest.json', bundle, 'dannyota/trachuan', 'frameworks-release.yml', 'refs/heads/main', 'b' * 40)
        command = run.call_args.args[0]
        self.assertIn('https://github.com/dannyota/trachuan/.github/workflows/frameworks-release.yml@refs/heads/main', command)
        self.assertEqual(command[command.index('--certificate-github-workflow-sha') + 1], 'b' * 40)
        with patch('signing.subprocess.run') as run:
            with self.assertRaises(ValueError):
                self.s.verify('manifest.json', 'sig.json', 'dannyota/trachuan', 'frameworks-release.yml', 'refs/tags/v1.2.3', 'b' * 40)
            run.assert_not_called()

    def test_frameworks_rejects_legacy_and_ambiguous_bundles_before_cosign(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory) / 'bundle.json'
            spoofed = (Path(__file__).resolve().parents[1] / 'testdata/release-manifests/law/sigstore/spoofed-legacy.json').read_bytes()
            values = (('empty-object', b'{}', '^unsupported bundle format$'),
                      ('legacy', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.2+json"}', '^unsupported bundle format$'),
                      ('spoofed-legacy', spoofed, '^unsupported bundle format$'),
                      ('duplicate', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"bad"}', '^invalid bundle JSON$'),
                      ('nonfinite', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","nested":{"x":NaN}}', '^invalid bundle JSON$'),
                      ('utf16', '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}'.encode('utf-16'), '^invalid bundle JSON$'),
                      ('oversized', b' ' * (2 * 1024 * 1024 + 1), '^invalid bundle size$'))
            for name, data, pattern in values:
                bundle.write_bytes(data)
                with self.subTest(name=name), patch('signing.subprocess.run') as run, self.assertRaisesRegex(ValueError, pattern):
                    self.s.verify('manifest.json', bundle, 'dannyota/trachuan', 'frameworks-release.yml', 'refs/heads/main', 'b' * 40)
                run.assert_not_called()

    def test_sign_can_keep_the_signature_out_of_the_log(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory) / 'manifest.sigstore.json'
            bundle.write_bytes((Path(__file__).resolve().parents[1] / 'testdata/release-manifests/frameworks/sigstore/valid.json').read_bytes())
            with patch('signing.subprocess.run') as run:
                self.s.sign('manifest.json', bundle, 'dannyota/trachuan', 'frameworks-release.yml', 'refs/heads/main', 'b' * 40,
                            stdout=self.s.subprocess.DEVNULL)
        self.assertEqual(run.call_args_list[0].kwargs['stdout'], self.s.subprocess.DEVNULL)

    def test_discovered_release_binds_ref_and_commit_with_anchored_identity(self):
        with patch('signing.subprocess.run') as run:
            self.s.verify('manifest.json', 'sig.json', 'dannyota/trachuan', 'images.yml', 'refs/tags/v1.2.3', 'c' * 40, release=True)
        command = run.call_args.args[0]
        self.assertIn('--certificate-identity-regexp', command)
        self.assertTrue(command[command.index('--certificate-identity-regexp') + 1].startswith('^'))
        self.assertTrue(command[command.index('--certificate-identity-regexp') + 1].endswith('$'))
        self.assertEqual(command[command.index('--certificate-github-workflow-ref') + 1], 'refs/tags/v1.2.3')
        self.assertEqual(command[command.index('--certificate-github-workflow-sha') + 1], 'c' * 40)


if __name__ == '__main__':
    unittest.main()

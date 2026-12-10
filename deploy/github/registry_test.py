from repositories_test_support import enable_dual_policy as setUpModule

import hashlib
import importlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import manifest


class RegistryTest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(Path(__file__).with_name('registry.py').exists(), 'registry helper missing')
        self.registry = importlib.import_module('registry')
        self.document = manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                         {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                         'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle')
        self.hash = hashlib.sha256(self.document).hexdigest()
        self.signature = b'synthetic signature bundle'
        self.layers = [dict(digest='sha256:' + self.hash, size=len(self.document),
                            annotations={'org.opencontainers.image.title': 'manifest.json'}),
                       dict(digest='sha256:' + hashlib.sha256(self.signature).hexdigest(), size=len(self.signature),
                            annotations={'org.opencontainers.image.title': 'manifest.sigstore.json'}),
                       dict(digest='sha256:' + 'e' * 64, size=6,
                            annotations={'org.opencontainers.image.title': 'host-bundle.tar.gz'})]
        self.artifact = dict(artifactType='application/vnd.trachuan.release.v1', layers=self.layers)
        self.commands = []
        process = patch('registry.subprocess.Popen', side_effect=self.pipe)
        process.start()
        self.addCleanup(process.stop)

    def pipe(self, args, stdout):
        self.assertEqual(stdout, subprocess.PIPE)
        process = MagicMock()
        process.__enter__.return_value = process
        process.stdout = io.BytesIO(self.command(args))
        process.wait.return_value = 0
        process.poll.return_value = 0
        return process

    def test_oversized_blob_stops_after_advertised_size_and_kills_fetch(self):
        body = io.BytesIO(b'x' * 100000)
        process = MagicMock()
        process.__enter__.return_value = process
        process.stdout = body
        process.poll.return_value = None
        layer = dict(digest='sha256:' + 'a' * 64, size=4)
        with patch('registry.command', side_effect=lambda args: body.read()), \
                patch('registry.subprocess.Popen', return_value=process):
            with self.assertRaises(ValueError):
                self.registry.fetch_blob('example.invalid/release', layer, 1024)
        self.assertLessEqual(body.tell(), 5)
        process.kill.assert_called_once()
        process.wait.assert_called_once()

    def command(self, args):
        self.commands.append(args)
        if args[:3] == ['oras', 'repo', 'tags']:
            return b'{"tags":["v1.2.3","production"]}'
        if args[:2] == ['oras', 'resolve']:
            return ('sha256:' + 'd' * 64).encode()
        if args[:3] == ['oras', 'manifest', 'fetch']:
            self.assertTrue(args[-1].endswith('@sha256:' + 'd' * 64))
            return json.dumps(self.artifact).encode()
        if args[:3] == ['oras', 'blob', 'fetch']:
            self.assertEqual(args[3:5], ['--output', '-'])
            if args[-1].endswith(hashlib.sha256(b'bundle').hexdigest()):
                return b'bundle'
            return self.document if args[-1].endswith(self.hash) else self.signature
        self.fail('unexpected command: ' + str(args))

    def test_discovers_by_manifest_hash_and_verifies_before_returning(self):
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command), \
                patch('registry.verify') as verify:
            result = self.registry.find('ghcr.io/dannyota/trachuan-release', {self.hash}, Path(work))
            self.assertEqual(result[self.hash]['commit'], 'a' * 40)
            self.assertEqual((Path(work) / self.hash / 'manifest.json').read_bytes(), self.document)
            args = verify.call_args
            self.assertEqual(args.args[2:], ('dannyota/trachuan', 'images.yml', 'refs/tags/v1.2.3', 'a' * 40))
            self.assertEqual(args.kwargs, {'release': True})
        self.assertEqual(sum(args[:3] == ['oras', 'blob', 'fetch'] for args in self.commands), 2)

    def test_find_fetches_a_requested_bundle_only_when_the_signed_manifest_names_it(self):
        self.layers[2]['digest'] = 'sha256:' + hashlib.sha256(b'bundle').hexdigest()
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command), patch('registry.verify'):
            self.registry.find('ghcr.io/dannyota/trachuan-release', {self.hash}, Path(work), bundles={self.hash})
            self.assertEqual((Path(work) / self.hash / 'host-bundle.tar.gz').read_bytes(), b'bundle')
        self.assertEqual(sum(args[:3] == ['oras', 'blob', 'fetch'] for args in self.commands), 3)
        for change in (dict(digest='sha256:' + 'e' * 64), dict(size=7)):
            self.commands.clear()
            layer = dict(self.layers[2], **change)
            self.artifact['layers'] = [*self.layers[:2], layer]
            with self.subTest(change=change), tempfile.TemporaryDirectory() as work, \
                    patch('registry.command', self.command), patch('registry.verify'):
                with self.assertRaisesRegex(ValueError, '^host bundle layer differs from the signed manifest$'):
                    self.registry.find('ghcr.io/dannyota/trachuan-release', {self.hash}, Path(work), bundles={self.hash})
                self.assertFalse((Path(work) / self.hash / 'host-bundle.tar.gz').exists())
            self.assertEqual(sum(args[:3] == ['oras', 'blob', 'fetch'] for args in self.commands), 2)

    def test_missing_manifest_fails_closed(self):
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command):
            with self.assertRaisesRegex(ValueError, 'not found'):
                self.registry.find('ghcr.io/dannyota/trachuan-release', {'f' * 64}, Path(work))

    def test_production_resolves_immutable_artifact_and_verifies_manifest(self):
        self.assertTrue(hasattr(self.registry, 'production'), 'production lookup missing')
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command), \
                patch('registry.verify') as verify:
            result = self.registry.production('ghcr.io/dannyota/trachuan-release', Path(work))
            self.assertEqual(result['sequence'], 4)
            verify.assert_called_once()
        self.assertIn(['oras', 'resolve', 'ghcr.io/dannyota/trachuan-release:production'], self.commands)

    def test_absent_production_does_not_resolve_or_verify(self):
        self.assertTrue(hasattr(self.registry, 'production'), 'production lookup missing')
        with tempfile.TemporaryDirectory() as work, \
                patch('registry.command', return_value=b'{"tags":["v1.2.3"]}') as command, \
                patch('registry.verify') as verify:
            self.assertIsNone(self.registry.production('ghcr.io/dannyota/trachuan-release', Path(work)))
            self.assertEqual(command.call_count, 1)
            verify.assert_not_called()

    def test_production_lookup_fails_closed_on_registry_or_signature_error(self):
        self.assertTrue(hasattr(self.registry, 'production'), 'production lookup missing')
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command), \
                patch('registry.verify', side_effect=ValueError('signature')):
            with self.assertRaises(ValueError):
                self.registry.production('ghcr.io/dannyota/trachuan-release', Path(work))
        with tempfile.TemporaryDirectory() as work, \
                patch('registry.command', side_effect=subprocess.CalledProcessError(1, ['oras'])):
            with self.assertRaises(subprocess.CalledProcessError):
                self.registry.production('ghcr.io/dannyota/trachuan-release', Path(work))

    def test_wrong_blob_hash_or_signature_cannot_authorize_rollback(self):
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command), \
                patch('registry.verify', side_effect=subprocess.CalledProcessError(1, ['cosign'])):
            with self.assertRaises(subprocess.CalledProcessError):
                self.registry.find('ghcr.io/dannyota/trachuan-release', {self.hash}, Path(work))
        self.layers[0]['size'] += 1
        with tempfile.TemporaryDirectory() as work, patch('registry.command', self.command):
            with self.assertRaises(ValueError):
                self.registry.find('ghcr.io/dannyota/trachuan-release', {self.hash}, Path(work))


if __name__ == '__main__':
    unittest.main()

import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from updater import deploy_registry as r
from updater.deploy_io import canonical
from updater.deploy_verify import policy


class PinnedRegistryTest(unittest.TestCase):
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.directory = Path(self.work.name)
        self.policy = policy(Path(__file__).parents[1] / 'deploy-policy.json')
        self.calls = []
        self.blobs = {'manifest.json': b'{}', 'manifest.sigstore.json': b'signature'}
        self.artifact = {'artifactType': 'application/vnd.trachuan.corpus-release.v1', 'layers': [
            {'annotations': {'org.opencontainers.image.title': name},
             'digest': 'sha256:' + hashlib.sha256(data).hexdigest(), 'size': len(data)}
            for name, data in self.blobs.items()]}
        self.manifest = canonical(self.artifact)
        self.digest = 'sha256:' + hashlib.sha256(self.manifest).hexdigest()

    def command(self, args, **kwargs):
        self.calls.append(args)
        if 'manifest' in args:
            self.assertEqual(args[-1], self.policy['corpus_repository'] + '@' + self.digest)
            return self.manifest
        if 'blob' in args:
            digest = args[-1].split('@sha256:')[1]
            data = next(data for data in self.blobs.values() if hashlib.sha256(data).hexdigest() == digest)
            self.assertEqual(kwargs['stdout_limit'], len(data))
            return data
        raise AssertionError(args)

    def test_fetch_digest_uses_installed_repository_and_never_resolves_mutable_tags(self):
        registry = r.Registry(self.policy, self.command)
        path = registry.fetch_digest('law', self.digest, self.directory)
        self.assertEqual((path / 'manifest.json').read_bytes(), b'{}')
        self.assertEqual((path / 'manifest.sigstore.json').read_bytes(), b'signature')
        self.assertFalse(any('resolve' in args or 'tags' in args for args in self.calls))
        self.assertTrue(all(self.policy['corpus_repository'] + '@' in args[-1]
                            for args in self.calls if 'manifest' in args or 'blob' in args))

    def test_fetch_digest_rejects_manifest_digest_mismatch_before_layer_fetch(self):
        def changed_manifest(args, **kwargs):
            self.calls.append(args)
            if 'manifest' in args:
                return canonical(self.artifact | {'subject': {'digest': 'sha256:' + 'a' * 64}})
            raise AssertionError(args)
        with self.assertRaisesRegex(ValueError, 'manifest digest mismatch'):
            r.Registry(self.policy, changed_manifest).fetch_digest(
                'law', self.digest, self.directory)
        self.assertFalse(any('blob' in args for args in self.calls))

    def test_fetch_digest_rejects_missing_or_extra_layers_before_fetching_blobs(self):
        for mutation in ('missing', 'extra'):
            artifact = json.loads(canonical(self.artifact))
            if mutation == 'missing':
                artifact['layers'].pop()
            else:
                artifact['layers'].append(artifact['layers'][0])
            raw = canonical(artifact)

            def malformed(args, **kwargs):
                self.calls.append(args)
                return raw

            with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                r.Registry(self.policy, malformed).fetch_digest(
                    'law', 'sha256:' + hashlib.sha256(raw).hexdigest(), self.directory)
            self.assertFalse(any('blob' in args for args in self.calls))
            self.calls.clear()

    def test_fetch_digest_selects_frameworks_repository_from_installed_policy(self):
        rules = self.policy | {'frameworks': self.policy['frameworks'] | {
            'repository': 'ghcr.io/installed/frameworks'}}
        registry = r.Registry(rules, self.command_for_repository(rules['frameworks']['repository']))
        registry.fetch_digest('frameworks', self.digest, self.directory)
        self.assertTrue(all('ghcr.io/installed/frameworks@' in args[-1]
                            for args in self.runner_calls if 'manifest' in args or 'blob' in args))

    def command_for_repository(self, repository):
        calls = []
        self.runner_calls = calls
        def runner(args, **kwargs):
            calls.append(args)
            if 'manifest' in args:
                self.assertEqual(args[-1], repository + '@' + self.digest)
                return self.manifest
            if 'blob' in args:
                digest = args[-1].split('@sha256:')[1]
                data = next(data for data in self.blobs.values() if hashlib.sha256(data).hexdigest() == digest)
                return data
            raise AssertionError(args)
        return runner


if __name__ == '__main__':
    unittest.main()

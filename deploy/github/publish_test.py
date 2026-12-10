from repositories_test_support import enable_dual_policy as setUpModule

import importlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest.mock import patch

import manifest
from repositories_test import one_repository, policy_bundle


class PublishTest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(Path(__file__).with_name('publish.py').exists(), 'publisher missing')
        self.publisher = importlib.import_module('publish')

    def test_release_publishes_three_layers_then_tags_production(self):
        data = manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle')
        with tempfile.TemporaryDirectory() as work, patch('publish.sign') as sign, \
                patch('publish.production', return_value=None), \
                patch('publish.subprocess.run') as run:
            path = Path(work)
            (path / 'manifest.json').write_bytes(data)
            self.publisher.release(path, 'refs/tags/v1.2.3', 'a' * 40, 'dannyota/trachuan')
            self.assertEqual(sign.call_count, 1)
            push = run.call_args_list[0].args[0]
            self.assertEqual(push[:3], ['oras', 'push', 'ghcr.io/dannyota/trachuan-release:v1.2.3'])
            self.assertIn('application/vnd.trachuan.release.v1', push)
            self.assertIn('host-bundle.tar.gz:application/gzip', push)
            self.assertEqual(run.call_args_list[1].args[0],
                             ['oras', 'tag', 'ghcr.io/dannyota/trachuan-release:v1.2.3', 'production'])

    def test_failed_verification_prevents_publication(self):
        data = manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle')
        with tempfile.TemporaryDirectory() as work, patch('publish.sign', side_effect=ValueError('signature')), \
                patch('publish.subprocess.run') as run:
            path = Path(work)
            (path / 'manifest.json').write_bytes(data)
            with self.assertRaises(ValueError):
                self.publisher.release(path, 'refs/tags/v1.2.3', 'a' * 40, 'dannyota/trachuan')
            run.assert_not_called()

    def test_reversed_completion_keeps_newer_production_sequence(self):
        data = manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle')
        pointer = {'sequence': 3}

        def run(args, **kwargs):
            if args[:2] == ['oras', 'tag']:
                pointer['sequence'] = int(args[2].rsplit('.', 1)[1])

        with tempfile.TemporaryDirectory() as work, patch('publish.sign'), \
                patch('publish.production', side_effect=lambda channel, directory: pointer.copy()), \
                patch('publish.subprocess.run', side_effect=run), redirect_stdout(io.StringIO()) as output:
            path = Path(work)
            sequences = []
            for sequence in (5, 4, 5):
                obj = json.loads(data) | {'sequence': sequence, 'release': f'v1.2.{sequence}',
                                          'ref': f'refs/tags/v1.2.{sequence}'}
                (path / 'manifest.json').write_bytes(manifest.canonical(obj))
                self.publisher.release(path, obj['ref'], 'a' * 40, 'dannyota/trachuan')
                sequences.append(pointer['sequence'])
            self.assertEqual(sequences, [5, 5, 5])
            self.assertEqual(len(output.getvalue().splitlines()), 2)

    def test_unverified_production_never_moves_pointer(self):
        data = manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle')
        with tempfile.TemporaryDirectory() as work, patch('publish.sign'), \
                patch('publish.production', side_effect=ValueError('signature')), \
                patch('publish.subprocess.run') as run:
            path = Path(work)
            (path / 'manifest.json').write_bytes(data)
            with self.assertRaises(ValueError):
                self.publisher.release(path, 'refs/tags/v1.2.3', 'a' * 40, 'dannyota/trachuan')
            self.assertFalse(any(call.args[0][:2] == ['oras', 'tag'] for call in run.call_args_list))

    def releases(self, floor_bundle):
        current = json.loads(manifest.release('dannyota/trachuan', 'a' * 40, 'refs/tags/v1.2.3', 4,
                                             {n: 'sha256:' + 'b' * 64 for n in ('server', 'web', 'queryembed', 'postgres')},
                                             'docker.io/library/caddy@sha256:' + 'c' * 64, b'bundle'))
        found = {'a' * 64: current, 'b' * 64: current | {'sequence': 3}}

        def find(channel, hashes, directory, bundles=frozenset()):
            self.assertEqual((channel, hashes, bundles), ('ghcr.io/dannyota/trachuan-release', set(found), {'a' * 64}))
            if floor_bundle is not None:
                (directory / ('a' * 64)).mkdir(parents=True)
                (directory / ('a' * 64) / 'host-bundle.tar.gz').write_bytes(floor_bundle)
            return found
        return patch('publish.find', side_effect=find)

    def test_rollback_publishes_only_verified_authorization(self):
        with tempfile.TemporaryDirectory() as work, one_repository(work, 'dannyota/trachuan'), \
                self.releases(policy_bundle(3)), patch('publish.sign') as sign, patch('publish.subprocess.run') as run:
            path = Path(work)
            self.publisher.rollback(path, 'a' * 64, 'b' * 64, 9, 'refs/heads/main', 'c' * 40, 'dannyota/trachuan')
            self.assertEqual((path / 'manifest.json').read_bytes(),
                             ('{"current":"' + 'a' * 64 + '","kind":"trachuan.rollback",'
                              '"sequence":9,"target":"' + 'b' * 64 + '","version":1}').encode())
            self.assertEqual(sign.call_args.args[2:], ('dannyota/trachuan', 'rollback.yml', 'refs/heads/main', 'c' * 40))
            command = run.call_args.args[0]
            self.assertEqual(command[:3], ['oras', 'push', 'ghcr.io/dannyota/trachuan-rollback:9'])
            self.assertIn('application/vnd.trachuan.rollback.v1', command)
            self.assertFalse(any(arg.startswith('host-bundle') for arg in command))

    def test_rollback_below_the_current_release_floor_or_with_an_unreadable_policy_publishes_nothing(self):
        cases = [(policy_bundle(4), '^rollback target sequence 3 is below release floor 4 of the current release$'),
                 (None, '^current release policy unreadable$'), (b'not a bundle', '^current release policy unreadable$')]
        for bundle, message in cases:
            with self.subTest(message=message), tempfile.TemporaryDirectory() as work, \
                    one_repository(work, 'dannyota/trachuan'), self.releases(bundle), \
                    patch('publish.sign') as sign, patch('publish.subprocess.run') as run:
                path = Path(work)
                with self.assertRaisesRegex(ValueError, message):
                    self.publisher.rollback(path, 'a' * 64, 'b' * 64, 9, 'refs/heads/main', 'c' * 40, 'dannyota/trachuan')
                self.assertFalse((path / 'manifest.json').exists())
                sign.assert_not_called()
                run.assert_not_called()

    def test_rollback_rejects_wrong_ref_or_hash_before_registry_access(self):
        with patch('publish.find') as find:
            for current, ref in [('a' * 64, 'refs/tags/v1.2.3'), ('x' * 64, 'refs/heads/main')]:
                with self.subTest(current=current, ref=ref), self.assertRaises(ValueError):
                    self.publisher.rollback(Path('/unused'), current, 'b' * 64, 9, ref, 'c' * 40, 'dannyota/trachuan')
            find.assert_not_called()


if __name__ == '__main__':
    unittest.main()

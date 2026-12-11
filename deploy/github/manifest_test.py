from repositories_test_support import enable_dual_policy as setUpModule

import copy
import hashlib
import importlib
import io
import json
import os
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch


class ManifestTest(unittest.TestCase):
    def setUp(self):
        self.assertTrue(Path(__file__).with_name('manifest.py').exists(), 'manifest builder missing')
        self.m = importlib.import_module('manifest')
        self.args = dict(repository='dannyota/trachuan', commit='a' * 40, ref='refs/tags/v1.2.3', sequence=12,
                         images={name: 'sha256:' + 'b' * 64
                                 for name in ('server', 'web', 'queryembed', 'postgres')},
                         caddy='docker.io/library/caddy@sha256:' + 'c' * 64,
                         bundle=b'host bundle')

    def test_release_canonical_bytes_and_exact_fields(self):
        result = self.m.release(**self.args)
        expected = ('{"commit":"' + 'a' * 40 + '","corpus_release":null,"host_bundle":'
                    '{"sha256":"' + hashlib.sha256(b'host bundle').hexdigest() + '","size":11},'
                    '"images":{"postgres":"ghcr.io/dannyota/trachuan-postgres@sha256:' + 'b' * 64 + '",'
                    '"queryembed":"ghcr.io/dannyota/trachuan-queryembed@sha256:' + 'b' * 64 + '",'
                    '"server":"ghcr.io/dannyota/trachuan-server@sha256:' + 'b' * 64 + '",'
                    '"web":"ghcr.io/dannyota/trachuan-web@sha256:' + 'b' * 64 + '"},'
                    '"kind":"trachuan.image-release","ref":"refs/tags/v1.2.3",'
                    '"release":"v1.2.3","repository":"dannyota/trachuan","rollback_target":null,'
                    '"sequence":12,"target":"production","upstream":{"caddy":'
                    '"docker.io/library/caddy@sha256:' + 'c' * 64 + '"},"version":1}').encode()
        self.assertEqual(result, expected)
        self.assertEqual(self.m.canonical({'text': 'Việt'}), b'{"text":"Vi\xe1\xbb\x87t"}')

    def test_rejects_bad_image_or_missing_image(self):
        for value in ('latest', 'sha256:abc', 'sha256:' + 'B' * 64,
                      'evil.example/server@sha256:' + 'b' * 64):
            with self.subTest(value=value), self.assertRaises(ValueError):
                self.m.release(**(self.args | {'images': self.args['images'] | {'server': value}}))
        for images in ({}, self.args['images'] | {'extra': 'sha256:' + 'b' * 64}):
            with self.assertRaises(ValueError):
                self.m.release(**(self.args | {'images': images}))

    def test_rejects_invalid_release_fields(self):
        for key, value in [('ref', 'refs/heads/main'), ('ref', 'refs/tags/v1.2.3-rc1'),
                           ('ref', 'refs/tags/v1.2.3\n'), ('commit', 'a' * 39),
                           ('sequence', 0), ('sequence', True),
                           ('caddy', 'docker.io/library/caddy:latest'),
                           ('caddy', 'evil.example/caddy@sha256:' + 'c' * 64)]:
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                self.m.release(**(self.args | {key: value}))

    def test_caddy_env_requires_one_digest_reference(self):
        self.assertEqual(self.m.caddy_from_env('SERVER_IMAGE=unused\nCADDY_IMAGE=' + self.args['caddy']),
                         self.args['caddy'])
        for text in ('', 'CADDY_IMAGE=caddy:latest',
                     ('CADDY_IMAGE=' + self.args['caddy'] + '\n') * 2):
            with self.assertRaises(ValueError):
                self.m.caddy_from_env(text)

    def test_upstream_policy_and_connector(self):
        caddy = self.args['caddy']
        connector = 'docker.io/cloudflare/cloudflared@sha256:' + 'd' * 64
        legacy = {'caddy': 'docker.io/library/caddy'}
        expanded = legacy | {'cloudflared': 'docker.io/cloudflare/cloudflared'}
        self.assertEqual(self.m.upstream_from_env('CADDY_IMAGE=' + caddy, legacy), {'caddy': caddy})
        text = 'CADDY_IMAGE=' + caddy + '\nCLOUDFLARED_IMAGE=' + connector
        self.assertEqual(self.m.upstream_from_env(text, expanded), {'caddy': caddy, 'cloudflared': connector})
        for policy, value in [(legacy, text), (expanded, text + '\nCLOUDFLARED_IMAGE=' + connector),
                              (expanded, text.replace('docker.io/cloudflare/', 'evil/')),
                              ({'caddy': 'evil'}, 'CADDY_IMAGE=' + caddy),
                              (expanded | {'other': 'evil'}, text)]:
            with self.subTest(policy=policy, value=value), self.assertRaises(ValueError):
                self.m.upstream_from_env(value, policy)
        doc = json.loads(self.m.release(**self.args))
        doc['upstream']['cloudflared'] = connector
        self.assertEqual(self.m.read_release(self.m.canonical(doc))['upstream'], doc['upstream'])
        for upstream in ({'cloudflared': connector}, doc['upstream'] | {'other': connector},
                         doc['upstream'] | {'cloudflared': connector + ':tag'}):
            with self.subTest(upstream=upstream), self.assertRaises(ValueError):
                self.m.validate_release(doc | {'upstream': upstream})

    def test_bundle_and_upstream_agree(self):
        connector = 'deploy/host/quadlet/trachuan-cloudflared.container'
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'bundle.tar.gz'
            for count, upstream, valid in [(0, {'caddy': 'x'}, True),
                                           (1, {'caddy': 'x', 'cloudflared': 'y'}, True),
                                           (0, {'caddy': 'x', 'cloudflared': 'y'}, False),
                                           (1, {'caddy': 'x'}, False),
                                           (2, {'caddy': 'x', 'cloudflared': 'y'}, False)]:
                with tarfile.open(path, 'w:gz') as archive:
                    for _ in range(count):
                        archive.addfile(tarfile.TarInfo(connector))
                with self.subTest(count=count, upstream=upstream):
                    if valid:
                        self.m.check_bundle_upstream(path, upstream)
                    else:
                        with self.assertRaises(ValueError):
                            self.m.check_bundle_upstream(path, upstream)

    def test_bundle_rejects_unsafe_paths_and_links(self):
        connector = 'deploy/host/quadlet/trachuan-cloudflared.container'
        variants = ['deploy/host/quadlet/./trachuan-cloudflared.container',
                    'deploy/host/quadlet//trachuan-cloudflared.container',
                    'deploy/host/quadlet/../trachuan-cloudflared.container',
                    '/' + connector, 'deploy/host/quadlet\\trachuan-cloudflared.container']
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'bundle.tar.gz'
            for name in variants:
                with self.subTest(name=name):
                    with tarfile.open(path, 'w:gz') as archive:
                        archive.addfile(tarfile.TarInfo(name))
                    with self.assertRaises(ValueError):
                        self.m.check_bundle_upstream(path, {'caddy': 'x'})
            for kind in (tarfile.SYMTYPE, tarfile.LNKTYPE):
                with self.subTest(kind=kind):
                    with tarfile.open(path, 'w:gz') as archive:
                        entry = tarfile.TarInfo('deploy/host/other')
                        entry.type = kind
                        entry.linkname = connector
                        archive.addfile(entry)
                    with self.assertRaises(ValueError):
                        self.m.check_bundle_upstream(path, {'caddy': 'x'})
            with tarfile.open(path, 'w:gz') as archive:
                archive.addfile(tarfile.TarInfo('deploy/host/other'))
                archive.addfile(tarfile.TarInfo('deploy/host/other'))
            with self.assertRaises(ValueError):
                self.m.check_bundle_upstream(path, {'caddy': 'x'})

    def test_main_reads_policy_and_signs_connector(self):
        connector = 'docker.io/cloudflare/cloudflared@sha256:' + 'd' * 64
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            bundle, images, policy, output = (root / name for name in ('bundle', 'images', 'policy', 'output'))
            with tarfile.open(bundle, 'w:gz') as archive:
                archive.addfile(tarfile.TarInfo('deploy/host/quadlet/trachuan-cloudflared.container'))
            images.write_text('CADDY_IMAGE=' + self.args['caddy'] + '\nCLOUDFLARED_IMAGE=' + connector)
            policy.write_text(json.dumps({'upstream': {'caddy': 'docker.io/library/caddy',
                                                       'cloudflared': 'docker.io/cloudflare/cloudflared'}}))
            env = {'GITHUB_REPOSITORY': self.args['repository'], 'GITHUB_SHA': self.args['commit'],
                   'GITHUB_REF': self.args['ref'], 'GITHUB_RUN_NUMBER': str(self.args['sequence'])}
            env.update({name.upper(): value for name, value in self.args['images'].items()})
            argv = ['manifest.py', '--bundle', str(bundle), '--images-env', str(images),
                    '--policy', str(policy), '--output', str(output)]
            with patch.dict(os.environ, env), patch.object(sys, 'argv', argv):
                self.m.main()
            self.assertEqual(self.m.read_release(output.read_bytes())['upstream'],
                             {'caddy': self.args['caddy'], 'cloudflared': connector})

    def test_validation_rejects_wrong_contract_or_noncanonical_bytes(self):
        data = self.m.release(**self.args)
        self.assertEqual(self.m.read_release(data)['sequence'], 12)
        for key, value in [('kind', 'other'), ('version', True), ('repository', 'other/repo'),
                           ('target', 'other'), ('rollback_target', 'b' * 64),
                           ('images', {'server': 'unlisted'}), ('extra', 1)]:
            doc = json.loads(data)
            doc[key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.m.read_release(self.m.canonical(doc))
        with self.assertRaises(ValueError):
            self.m.read_release(data + b'\n')

    def test_read_release_rejects_long_integer_without_runtime_limit(self):
        if hasattr(sys, 'set_int_max_str_digits'):
            previous = sys.get_int_max_str_digits()
            sys.set_int_max_str_digits(0)
            self.addCleanup(sys.set_int_max_str_digits, previous)
        data = self.m.release(**self.args).replace(b'"sequence":12', b'"sequence":' + b'9' * 4301)
        with self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
            self.m.read_release(data)

    def test_shared_image_manifest_cases(self):
        path = Path(__file__).parents[1] / 'testdata/image-manifests/cases.json'
        for case in json.loads(path.read_text()):
            with self.subTest(case=case['name']):
                if case['valid']:
                    self.m.read_release(case['data'].encode())
                else:
                    with self.assertRaises(ValueError):
                        self.m.read_release(case['data'].encode())

    def test_rollback_canonical_document_and_constraints(self):
        current = json.loads(self.m.release(**self.args))
        target = copy.deepcopy(current)
        target['sequence'] = 11
        result = self.m.rollback('a' * 64, 'b' * 64, 7, current, target, 0)
        self.assertEqual(result, ('{"current":"' + 'a' * 64 + '","kind":"trachuan.rollback",'
                                 '"sequence":7,"target":"' + 'b' * 64 + '","version":1}').encode())
        for bad in ('B' * 64, 'a' * 63, 'x;echo unsafe'):
            with self.assertRaises(ValueError):
                self.m.rollback(bad, 'b' * 64, 7, current, target, 0)
        for sequence in (12, 13):
            with self.assertRaisesRegex(ValueError, '^rollback target must have a lower sequence$'):
                self.m.rollback('a' * 64, 'b' * 64, 7, current, target | {'sequence': sequence}, 0)
        with self.assertRaises(ValueError):
            self.m.rollback('a' * 64, 'b' * 64, 7, current, target | {'rollback_target': 'c' * 64}, 0)

    def test_rollback_target_must_be_at_or_above_the_current_release_floor(self):
        current = json.loads(self.m.release(**self.args))
        target = current | {'sequence': 10}
        with self.assertRaisesRegex(ValueError, '^rollback target sequence 10 is below release floor 11 of the current release$'):
            self.m.rollback('a' * 64, 'b' * 64, 7, current, target, 11)
        self.assertIn(b'"target":"' + b'b' * 64, self.m.rollback('a' * 64, 'b' * 64, 7, current, target, 10))
        for floor in (None, True, -1, '10', 1.5):
            with self.subTest(floor=floor), self.assertRaisesRegex(ValueError, '^invalid release floor$'):
                self.m.rollback('a' * 64, 'b' * 64, 7, current, target, floor)

    def bundle(self, directory, members):
        path = Path(directory) / 'host-bundle.tar.gz'
        with tarfile.open(path, 'w:gz', compresslevel=1) as archive:
            for name, data in members:
                entry = tarfile.TarInfo(name)
                if data is None:
                    entry.type = tarfile.DIRTYPE
                    archive.addfile(entry)
                    continue
                entry.size = len(data)
                archive.addfile(entry, io.BytesIO(data))
        return path

    def test_bundle_release_floor_reads_the_policy_inside_the_bundle(self):
        name = 'deploy/host/deploy-policy.json'
        with tempfile.TemporaryDirectory() as directory:
            for policy, floor in (({'version': 1, 'release_floor': 86}, 86), ({'version': 1}, 0)):
                with self.subTest(policy=policy):
                    path = self.bundle(directory, [('deploy/host/install.sh', b'#!/bin/bash\n'),
                                                   (name, json.dumps(policy).encode())])
                    self.assertEqual(self.m.bundle_release_floor(path), floor)
            unreadable = [[('deploy/host/install.sh', b'')], [(name, b'{')], [(name, b'[]')],
                          [(name, b'{"release_floor":0}')], [(name, b'{"release_floor":true}')],
                          [(name, b'{"release_floor":"86"}')], [(name, None)],
                          [(name, b'{"release_floor":86}'), (name, b'{"release_floor":1}')]]
            for members in unreadable:
                with self.subTest(members=members), \
                        self.assertRaisesRegex(ValueError, '^current release policy unreadable$'):
                    self.m.bundle_release_floor(self.bundle(directory, members))
            broken = Path(directory) / 'broken.tar.gz'
            broken.write_bytes(b'not a gzip stream')
            for path in (broken, Path(directory) / 'missing.tar.gz'):
                with self.subTest(path=path.name), self.assertRaisesRegex(ValueError, '^current release policy unreadable$'):
                    self.m.bundle_release_floor(path)

    def test_bundle_release_floor_caps_members_and_expanded_size_like_the_host(self):
        policy = ('deploy/host/deploy-policy.json', b'{"release_floor":86}')
        filler = [('deploy/host/f%d' % number, b'') for number in range(8191)]
        size = 64 * 1024 * 1024 - len(policy[1])
        with tempfile.TemporaryDirectory() as directory:
            for members, readable in (([policy, *filler], True), ([policy, *filler, ('deploy/host/extra', b'')], False),
                                      ([policy, ('deploy/host/large', bytes(size))], True),
                                      ([policy, ('deploy/host/large', bytes(size + 1))], False)):
                with self.subTest(members=len(members), size=sum(len(data) for _, data in members)):
                    path = self.bundle(directory, members)
                    if readable:
                        self.assertEqual(self.m.bundle_release_floor(path), 86)
                        continue
                    with self.assertRaisesRegex(ValueError, '^current release policy unreadable$'):
                        self.m.bundle_release_floor(path)


if __name__ == '__main__':
    unittest.main()

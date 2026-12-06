import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import query_model_upload as upload


ROOT = Path(__file__).resolve().parents[2]
FIXTURE = ROOT / 'apps/queryembed/internal/bundle/testdata/query-equivalence.json'


class QueryModelUploadTest(unittest.TestCase):
    def test_query_selection_and_recipe_match_shared_fixture(self):
        fixture = json.loads(FIXTURE.read_bytes())
        selected = upload.select_bundle(fixture['full'])
        self.assertEqual(selected, fixture['query'])
        self.assertEqual(upload.validate_recipe(selected, {'recipe': fixture['recipe'], 'sha256': fixture['sha256']}), fixture['sha256'])


class FakeStore:
    def __init__(self):
        self.objects = {}
        self.puts = []
        self.race = None
        self.parts = []
        self.aborts = 0

    def __call__(self, args):
        op = args[0]
        def arg(name):
            return args[args.index(name) + 1]
        if op == 'list-objects-v2':
            return {'Contents': [{'Key': key} for key in self.objects if key.startswith(arg('--prefix'))], 'IsTruncated': False}
        key = arg('--key')
        if op == 'create-multipart-upload':
            self.parts = []
            return {'UploadId': 'upload'}
        if op == 'upload-part':
            self.parts.append(Path(arg('--body')).read_bytes())
            return {'ETag': 'part'}
        if op == 'abort-multipart-upload':
            self.aborts += 1
            return {}
        if op in ('put-object', 'complete-multipart-upload'):
            body = Path(arg('--body')).read_bytes() if op == 'put-object' else b''.join(self.parts)
            if self.race is not None and (self.race[1] == 'file' or key.endswith('/bundle.json')):
                self.objects[key] = body if self.race[0] == 'same' else b'x' * len(body)
                self.race = None
            if key in self.objects and '--if-none-match' in args:
                raise upload.AWSError(op, 'PreconditionFailed')
            self.objects[key] = body
            self.puts.append(key)
            return {'ETag': '"etag"'}
        data = self.objects[key]
        if op == 'head-object':
            return {'ContentLength': len(data), 'ETag': '"etag"'}
        if op == 'get-object':
            Path(args[-1]).write_bytes(data)
            return {'ETag': '"etag"', 'ContentRange': f'bytes 0-{len(data) - 1}/{len(data)}'}
        raise AssertionError(op)


class UploadBehaviorTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.directory = Path(self.temp.name)
        fixture = json.loads(FIXTURE.read_bytes())
        self.bundle = fixture['full']
        for entry in self.bundle['files']:
            data = ('synthetic-' + entry['path']).encode()
            entry['size'] = len(data)
            entry['sha256'] = hashlib.sha256(data).hexdigest()
            path = self.directory / entry['path']
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        (self.directory / 'bundle.json').write_text(json.dumps(self.bundle))
        selected = upload.select_bundle(self.bundle)
        recipe = copy.deepcopy(fixture['recipe'])
        recipe['tokenizer_sha256'] = upload.digest(upload.encoded([f for f in selected['files'] if upload.tokenizer(f['path'])], sort_keys=True))
        recipe['weights_sha256'] = upload.digest(upload.encoded([f for f in selected['files'] if f['path'] == upload.WEIGHTS], sort_keys=True))
        self.description = {'recipe': recipe, 'sha256': upload.digest(upload.encoded(recipe, go=True))}
        self.store = FakeStore()

    def run_upload(self):
        return upload.upload(self.directory, self.description, self.store)

    def test_object_appearing_after_listing_is_never_overwritten(self):
        for target in ('file', 'metadata'):
            for race in ('same', 'different'):
                with self.subTest(race=race, target=target):
                    self.store = FakeStore()
                    self.store.race = (race, target)
                    if race == 'different':
                        with self.assertRaises(ValueError):
                            self.run_upload()
                        self.assertFalse(any(key.endswith('/bundle.json') for key in self.store.puts))
                    else:
                        self.run_upload()
                        self.assertTrue(any(key.endswith('/bundle.json') for key in self.store.objects))

    def test_multipart_object_appearing_after_listing_is_never_overwritten(self):
        original = upload.upload_file
        def multipart(*args, **kwargs):
            return original(*args, part_size=3, **kwargs)
        for race in ('same', 'different'):
            with self.subTest(race=race), patch.object(upload, 'upload_file', side_effect=multipart):
                self.store = FakeStore()
                self.store.race = (race, 'file')
                if race == 'same':
                    self.run_upload()
                else:
                    with self.assertRaises(ValueError):
                        self.run_upload()
                self.assertGreaterEqual(self.store.aborts, 1)

    def test_existing_objects_reused_and_partial_prefix_completed(self):
        descriptor = self.run_upload()
        objects = dict(self.store.objects)
        self.assertTrue(self.store.puts[-1].endswith('/bundle.json'))
        self.store.puts.clear()
        self.assertEqual(self.run_upload(), descriptor)
        self.assertEqual(self.store.puts, [])
        missing = next(key for key in objects if key.endswith('/tokenizer.json'))
        del self.store.objects[missing]
        del self.store.objects[next(key for key in objects if key.endswith('/bundle.json'))]
        self.assertEqual(self.run_upload(), descriptor)
        self.assertEqual(self.store.objects, objects)

    def test_different_existing_object_and_prefix_collision_refuse(self):
        self.run_upload()
        key = next(key for key in self.store.objects if key.endswith('/tokenizer.json'))
        self.store.objects[key] = b'x' * len(self.store.objects[key])
        self.store.puts.clear()
        with self.assertRaises(ValueError):
            self.run_upload()
        self.assertEqual(self.store.puts, [])
        self.store.objects[key] = (self.directory / 'tokenizer.json').read_bytes()
        self.store.objects[key + '/unexpected'] = b'x'
        with self.assertRaises(ValueError):
            self.run_upload()
        self.assertEqual(self.store.puts, [])

    def test_wrong_recipe_and_changed_local_file_refuse_before_upload(self):
        original = copy.deepcopy(self.description)
        self.description['recipe']['weights_sha256'] = '0' * 64
        self.description['sha256'] = upload.digest(upload.encoded(self.description['recipe'], go=True))
        with self.assertRaises(ValueError):
            self.run_upload()
        self.assertEqual(self.store.puts, [])
        self.description = original
        (self.directory / 'tokenizer.json').write_bytes(b'changed')
        with self.assertRaises(ValueError):
            self.run_upload()
        self.assertEqual(self.store.puts, [])

    def test_path_collision_and_invalid_description_are_rejected(self):
        bad = copy.deepcopy(self.bundle)
        bad['files'].append({'path': 'tokenizer.json/extra', 'size': 1, 'sha256': 'a' * 64})
        with self.assertRaises(ValueError):
            upload.select_bundle(bad)
        bad = copy.deepcopy(self.description)
        bad['extra'] = True
        with self.assertRaises(ValueError):
            upload.validate_recipe(upload.select_bundle(self.bundle), bad)

    def test_replaced_or_short_existing_download_is_rejected(self):
        self.run_upload()
        original = self.store.__call__
        def changed(args):
            result = original(args)
            if args[0] == 'get-object':
                result['ETag'] = '"replaced"'
            return result
        with self.assertRaises(ValueError):
            upload.upload(self.directory, self.description, changed)

    def test_local_change_during_upload_is_detected(self):
        original = upload.upload_file
        def changed(path, key, client, **kwargs):
            path.write_bytes(b'x' * path.stat().st_size)
            return original(path, key, client, **kwargs)
        with patch.object(upload, 'upload_file', side_effect=changed):
            with self.assertRaises(ValueError):
                self.run_upload()
        self.assertFalse(any(key.endswith('/bundle.json') for key in self.store.objects))


if __name__ == '__main__':
    unittest.main()

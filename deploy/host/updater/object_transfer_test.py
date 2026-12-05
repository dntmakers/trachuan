import contextlib
from collections.abc import Mapping
import hashlib
import importlib.util
import io
import json
import sys
import tempfile
import unittest
from unittest import mock
from pathlib import Path
from types import SimpleNamespace

from updater import deploy_corpus_download as download


class CaseInsensitiveHeaders(Mapping):
    def __init__(self, values):
        self.values = {key.lower(): value for key, value in values.items()}

    def __getitem__(self, key):
        return self.values[key.lower()]

    def __iter__(self):
        return iter(self.values)

    def __len__(self):
        return len(self.values)


class FakeResponse:
    def __init__(self, body, headers):
        self.data = SimpleNamespace(raw=io.BytesIO(body))
        self.headers = headers


class FakeObjectStorageClient:
    def __init__(self, head, get, emit_output=False):
        self.head = head
        self.get = get
        self.emit_output = emit_output
        self.calls = []

    def head_object(self, namespace, bucket, name, **kwargs):
        self.calls.append(('head', namespace, bucket, name, kwargs))
        if self.emit_output:
            print('fake SDK stdout')
            print('fake SDK stderr', file=sys.stderr)
        return SimpleNamespace(headers=self.head)

    def get_object(self, namespace, bucket, name, **kwargs):
        self.calls.append(('get', namespace, bucket, name, kwargs))
        return self.get


class FakeSDK:
    def __init__(self, client):
        self.client = client
        self.retry = SimpleNamespace(NoneRetryStrategy=lambda: object())
        self.auth = SimpleNamespace(signers=SimpleNamespace(InstancePrincipalsSecurityTokenSigner=lambda **kwargs: object()))
        self.object_storage = SimpleNamespace(ObjectStorageClient=lambda **kwargs: client)


def response(data=b'synthetic dump', etag='"revision-1"', content_range='bytes 0-13/14'):
    return FakeResponse(data, CaseInsensitiveHeaders(
        {'ETag': etag, 'Content-Range': content_range, 'Content-Length': '14'}))


class ObjectTransferTest(unittest.TestCase):
    def test_download_script_loads_transfer_sibling_without_package_context(self):
        spec = importlib.util.spec_from_file_location('download_script', download.__file__)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        self.assertTrue(callable(module.fetch))

    def setUp(self):
        self.data = b'synthetic dump'
        self.metadata = {'object': 'vn/20990102_1/corpus.dump', 'size': len(self.data),
                         'sha256': hashlib.sha256(self.data).hexdigest()}

    def fetch(self, client, directory):
        target = Path(directory) / 'corpus.dump'
        sdk = FakeSDK(client)
        download.fetch(sdk, 'synthetic-region', 'synthetic-namespace', 'synthetic-bucket',
                       self.metadata, target)
        return target, client.calls

    def test_download_uses_conditional_full_object_identity(self):
        client = FakeObjectStorageClient(
            CaseInsensitiveHeaders({'Content-Length': '14', 'ETag': '"revision-1"'}), response())
        with tempfile.TemporaryDirectory() as directory:
            target, calls = self.fetch(client, directory)
            self.assertEqual(target.read_bytes(), self.data)
        self.assertEqual([call[0] for call in calls], ['head', 'get'])
        self.assertEqual(calls[1][4].get('if_match'), '"revision-1"')
        self.assertEqual(calls[1][4].get('range'), 'bytes=0-13')

    def test_replaced_response_identity_or_range_is_not_published(self):
        for altered in (response(etag='"revision-2"'),
                        response(content_range='bytes 1-14/15')):
            with self.subTest(headers=altered.headers), tempfile.TemporaryDirectory() as directory:
                client = FakeObjectStorageClient(
                    CaseInsensitiveHeaders({'Content-Length': '14', 'ETag': '"revision-1"'}), altered)
                target = Path(directory) / 'corpus.dump'
                with self.assertRaises(ValueError):
                    download.fetch(FakeSDK(client), 'synthetic-region', 'synthetic-namespace',
                                  'synthetic-bucket', self.metadata, target)
                self.assertFalse(target.exists())
                self.assertFalse(target.with_suffix('.partial').exists())

    def test_short_and_oversized_response_is_not_published(self):
        for body in (self.data[:-1], self.data + b'x'):
            with self.subTest(length=len(body)), tempfile.TemporaryDirectory() as directory:
                client = FakeObjectStorageClient(
                    CaseInsensitiveHeaders({'Content-Length': '14', 'ETag': '"revision-1"'}), response(body))
                target = Path(directory) / 'corpus.dump'
                with self.assertRaises(ValueError):
                    download.fetch(FakeSDK(client), 'synthetic-region', 'synthetic-namespace',
                                  'synthetic-bucket', self.metadata, target)
                self.assertFalse(target.exists())
                self.assertFalse(target.with_suffix('.partial').exists())

    def test_sdk_output_does_not_escape_download(self):
        client = FakeObjectStorageClient(
            CaseInsensitiveHeaders({'Content-Length': '14', 'ETag': '"revision-1"'}), response(), emit_output=True)
        sdk = FakeSDK(client)
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'corpus.dump'
            with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(io.StringIO()) as err:
                with mock.patch.object(download.sys, 'argv', ['download', 'region', 'namespace', 'bucket', str(target)]), \
                     mock.patch.object(download.sys, 'stdin', io.StringIO(json.dumps(self.metadata))), \
                     mock.patch.dict('sys.modules', {'oci': sdk}):
                    self.assertEqual(download.main(), 0)
            self.assertEqual(target.read_bytes(), self.data)
        self.assertEqual(out.getvalue(), '')
        self.assertEqual(err.getvalue(), '')


if __name__ == '__main__':
    unittest.main()

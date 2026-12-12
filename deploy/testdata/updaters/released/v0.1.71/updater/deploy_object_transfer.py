import contextlib
from collections.abc import Mapping
import hashlib
import os
from pathlib import Path


CHUNK_SIZE = 1024 * 1024


def headers(response):
    values = getattr(response, 'headers', None)
    if not isinstance(values, Mapping):
        raise ValueError('object response headers missing')
    normalized = {}
    for key, value in values.items():
        if not isinstance(key, str):
            continue
        name = key.lower()
        if name in normalized:
            raise ValueError('duplicate object response header')
        normalized[name] = value
    return normalized


def stream(source, target, metadata):
    target = Path(target)
    pending = target.with_suffix('.partial')
    size_expected = metadata.get('size')
    digest_expected = metadata.get('sha256')
    if type(size_expected) is not int or size_expected < 1:
        raise ValueError('invalid object size')
    if not isinstance(digest_expected, str) or len(digest_expected) != 64:
        raise ValueError('invalid object hash')
    digest, size = hashlib.sha256(), 0
    try:
        with pending.open('xb') as output:
            os.chmod(pending, 0o600)
            while chunk := source.read(min(CHUNK_SIZE, size_expected + 1 - size)):
                size += len(chunk)
                if size > size_expected:
                    raise ValueError('object size overflow')
                digest.update(chunk)
                output.write(chunk)
            if size != size_expected or digest.hexdigest() != digest_expected:
                raise ValueError('object size or hash mismatch')
            output.flush()
            os.fsync(output.fileno())
        os.replace(pending, target)
    finally:
        pending.unlink(missing_ok=True)


def fetch(client, namespace, bucket, name, metadata, target, retry_strategy):
    size_expected = metadata.get('size')
    if type(size_expected) is not int or size_expected < 1:
        raise ValueError('invalid object size')
    head = client.head_object(namespace, bucket, name, retry_strategy=retry_strategy)
    head_headers = headers(head)
    etag = head_headers.get('etag')
    if (not isinstance(etag, str) or not etag or
            head_headers.get('content-length') != str(size_expected)):
        raise ValueError('object HEAD identity or size differs')
    end = size_expected - 1
    response = client.get_object(namespace, bucket, name, if_match=etag,
                                 range=f'bytes=0-{end}', retry_strategy=retry_strategy)
    response_headers = headers(response)
    if (response_headers.get('etag') != etag or
            response_headers.get('content-range') != f'bytes 0-{end}/{size_expected}' or
            response_headers.get('content-length') != str(size_expected)):
        raise ValueError('object GET identity or size differs')
    with contextlib.closing(response.data.raw) as source:
        stream(source, target, metadata)

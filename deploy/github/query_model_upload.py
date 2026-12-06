import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
import tempfile
import unicodedata

from corpus_upload import AWSError, aws_call, require_cli, upload_file, verify_receipts
from object_store import s3_endpoint
from signing import strict_json
from upload_lock import upload_lock


WEIGHTS = 'onnx/model_int8.onnx'
RECIPE_FIELDS = ('model', 'revision', 'resolved_revision', 'tokenizer_revision', 'tokenizer_sha256',
                 'weights_sha256', 'dimensions', 'pooling', 'normalization', 'input', 'runtime',
                 'backend', 'precision', 'token_cap', 'special_tokens', 'truncation', 'language',
                 'tokenizer_library', 'runtime_library')
LIMIT = 1024 * 1024


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encoded(value, sort_keys=False, go=False):
    text = json.dumps(value, ensure_ascii=False, separators=(',', ':'), sort_keys=sort_keys)
    if go:
        text = text.replace('\u2028', '\\u2028').replace('\u2029', '\\u2029')
    return text.encode('utf-8')


def valid_path(name):
    return (isinstance(name, str) and bool(name) and '\\' not in name and
            all(part not in ('', '.', '..') for part in name.split('/')) and
            not any(unicodedata.category(char) == 'Cc' for char in name))


def tokenizer(name):
    return 'token' in name or name.endswith('sentencepiece.bpe.model')


def select_bundle(bundle):
    if not isinstance(bundle, dict) or set(bundle) != {'model', 'revision', 'resolved_revision', 'files'}:
        raise ValueError('invalid bundle fields')
    resolved = bundle['resolved_revision']
    if (bundle['model'] != 'AITeamVN/Vietnamese_Embedding_v2' or bundle['revision'] != '18b44161e041' or
            not isinstance(resolved, str) or not re.fullmatch(r'18b44161e041[0-9a-f]{28}', resolved)):
        raise ValueError('invalid model identity')
    if not isinstance(bundle['files'], list):
        raise ValueError('invalid files')
    selected, seen = [], set()
    for entry in bundle['files']:
        if not isinstance(entry, dict) or set(entry) != {'path', 'size', 'sha256'}:
            raise ValueError('invalid file entry')
        name, size, sha = entry['path'], entry['size'], entry['sha256']
        if not valid_path(name) or name in seen:
            raise ValueError('invalid or duplicate path')
        seen.add(name)
        if type(size) is not int or size <= 0 or not isinstance(sha, str) or not re.fullmatch(r'[0-9a-f]{64}', sha):
            raise ValueError('invalid file size or hash')
        if name == WEIGHTS or tokenizer(name):
            selected.append(entry)
    names = {entry['path'] for entry in selected}
    if WEIGHTS not in names or 'tokenizer.json' not in names or len(selected) > 64:
        raise ValueError('missing or excessive selected files')
    if any(size['size'] > 1024**3 for size in selected) or sum(x['size'] for x in selected) > 2 * 1024**3:
        raise ValueError('selected files exceed size limit')
    if any('/'.join(name.split('/')[:i]) in names for name in names for i in range(1, len(name.split('/')))):
        raise ValueError('file path prefix collision')
    if 'bundle.json' in names or any(name.startswith('bundle.json/') for name in names):
        raise ValueError('metadata path collision')
    return {**{key: bundle[key] for key in ('model', 'revision', 'resolved_revision')}, 'files': selected}


def validate_recipe(bundle, description):
    if not isinstance(description, dict) or set(description) != {'recipe', 'sha256'}:
        raise ValueError('invalid recipe description')
    recipe, sha = description['recipe'], description['sha256']
    if not isinstance(recipe, dict) or set(recipe) != set(RECIPE_FIELDS) or not isinstance(sha, str) or not re.fullmatch(r'[0-9a-f]{64}', sha):
        raise ValueError('invalid recipe or hash')
    expected_types = {key: str for key in RECIPE_FIELDS}
    expected_types.update(dimensions=int, token_cap=int, special_tokens=bool, truncation=bool)
    if any(type(recipe[key]) is not expected_types[key] for key in RECIPE_FIELDS):
        raise ValueError('invalid recipe field type')
    ordered = {key: recipe[key] for key in RECIPE_FIELDS}
    if digest(encoded(ordered, go=True)) != sha:
        raise ValueError('recipe hash mismatch')
    files = bundle['files']
    checks = {'model': bundle['model'], 'revision': bundle['revision'], 'resolved_revision': bundle['resolved_revision'],
              'tokenizer_revision': bundle['resolved_revision'],
              'tokenizer_sha256': digest(encoded([f for f in files if tokenizer(f['path'])], sort_keys=True)),
              'weights_sha256': digest(encoded([f for f in files if f['path'] == WEIGHTS], sort_keys=True))}
    if any(recipe[key] != value for key, value in checks.items()):
        raise ValueError('recipe differs from selected bundle')
    return sha


def read_json(path):
    with path.open('rb') as source:
        data = source.read(LIMIT + 1)
    if not data or len(data) > LIMIT:
        raise ValueError('JSON input exceeds limit or is empty')
    return strict_json(data, max_depth=32)


def hash_file(path):
    with path.open('rb') as source:
        return hashlib.file_digest(source, 'sha256').hexdigest()


def local_path(directory, name):
    path = directory
    for part in name.split('/'):
        path = path / part
        if stat.S_ISLNK(path.lstat().st_mode):
            raise ValueError('symlink in selected path')
    if not path.is_file():
        raise ValueError('selected path is not a regular file')
    return path


def check_local(directory, entries):
    for entry in entries:
        path = local_path(directory, entry['path'])
        if path.stat().st_size != entry['size'] or hash_file(path) != entry['sha256']:
            raise ValueError('selected local file differs from metadata')


def existing_keys(client, bucket, prefix):
    keys, token, tokens = set(), None, set()
    while True:
        args = ['list-objects-v2', '--bucket', bucket, '--prefix', prefix]
        if token is not None:
            args += ['--continuation-token', token]
        result = client(args)
        for item in result.get('Contents', []):
            key = item.get('Key')
            if not isinstance(key, str) or not key.startswith(prefix) or key in keys:
                raise ValueError('invalid object listing')
            keys.add(key)
            if len(keys) > 65:
                raise ValueError('too many objects in model prefix')
        truncated = result.get('IsTruncated', False)
        if type(truncated) is not bool:
            raise ValueError('invalid object listing')
        if not truncated:
            return keys
        next_token = result.get('NextContinuationToken')
        if not isinstance(next_token, str) or not next_token or next_token in tokens:
            raise ValueError('invalid object continuation')
        tokens.add(next_token)
        if len(tokens) > 65:
            raise ValueError('too many object pages')
        token = next_token


def verify_object(client, bucket, key, size, sha, directory):
    common = ['--bucket', bucket, '--key', key]
    head = client(['head-object', *common])
    etag = head.get('ETag')
    if type(head.get('ContentLength')) is not int or head['ContentLength'] != size or not isinstance(etag, str) or not etag:
        raise ValueError('existing object size or ETag differs')
    path = Path(directory) / 'object'
    response = client(['get-object', *common, '--range', f'bytes=0-{size - 1}', '--if-match', etag, str(path)])
    if (response.get('ETag') != etag or response.get('ContentRange') != f'bytes 0-{size - 1}/{size}' or
            path.stat().st_size != size or hash_file(path) != sha):
        raise ValueError('existing object differs')


def upload(directory, description, client, bucket='trachuan-releases'):
    bundle = select_bundle(read_json(directory / 'bundle.json'))
    query_hash = validate_recipe(bundle, description)
    data = encoded(bundle)
    if len(data) > LIMIT:
        raise ValueError('metadata exceeds limit')
    bundle_hash = digest(data)
    prefix = f'models/{bundle_hash}/'
    entries = bundle['files']
    check_local(directory, entries)
    expected = {prefix + entry['path']: (entry['size'], entry['sha256']) for entry in entries}
    expected[prefix + 'bundle.json'] = (len(data), bundle_hash)
    keys = existing_keys(client, bucket, prefix)
    if keys - expected.keys():
        raise ValueError('unexpected object in model prefix')
    receipts = {}
    with tempfile.TemporaryDirectory() as temporary:
        for key in sorted(keys):
            size, sha = expected[key]
            verify_object(client, bucket, key, size, sha, temporary)
        for entry in entries:
            key = prefix + entry['path']
            if key not in keys:
                receipts[key] = upload_file(local_path(directory, entry['path']), key, client, bucket=bucket,
                                            expected=(entry['sha256'], entry['size']))
        verify_receipts(receipts, client, bucket=bucket)
        key = prefix + 'bundle.json'
        if key not in keys:
            path = Path(temporary) / 'bundle.json'
            path.write_bytes(data)
            receipt = upload_file(path, key, client, bucket=bucket, expected=(bundle_hash, len(data)))
            verify_receipts({key: receipt}, client, bucket=bucket)
    return {'bundle_sha256': bundle_hash, 'bundle_size': len(data), 'query_hash': query_hash}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('directory', type=Path)
    parser.add_argument('--recipe', required=True, type=Path)
    parser.add_argument('--out', required=True, type=Path)
    args = parser.parse_args()
    command = ['aws', '--profile', 'trachuan-release-upload', '--endpoint-url', s3_endpoint(), '--no-cli-pager', 's3api']
    with upload_lock():
        require_cli()
        descriptor = upload(args.directory, read_json(args.recipe), lambda arguments: aws_call(command, arguments))
        args.out.write_bytes(encoded(descriptor) + b'\n')


if __name__ == '__main__':
    try:
        main()
    except (AWSError, ValueError, OSError) as error:
        print(error, file=sys.stderr)
        raise SystemExit(1) from None

import argparse
from contextlib import ExitStack, contextmanager
import contextvars
import hashlib
import json
import json_parse
import os
import re
import secrets
from pathlib import Path
import subprocess
import sys
import tempfile
import time

from corpus_dispatch import dispatch_command
from corpus_manifest import identity, release_files, validated_inputs
from corpus_previous import verified_previous
from corpus_production import require_settled
from manifest import positive
from repositories import require_listed, write_repository
from upload_lock import lock_fds, upload_lock
from upload_source import PART_SIZE, HeldDirectory, changed, checked_parts, held_file


ATTEMPT = contextvars.ContextVar('aws_attempt', default=1)
TRANSIENT = frozenset({'429', '500', '502', '503', '504', 'InternalError', 'InternalFailure', 'InternalServerError',
                       'ServiceUnavailable', 'SlowDown', 'Throttling', 'ThrottlingException',
                       'TooManyRequestsException', 'RequestTimeout', 'RequestTimeoutException'})
PERMANENT = frozenset({'401', '403', 'AccessDenied', 'InvalidAccessKeyId', 'SignatureDoesNotMatch',
                       'BadDigest', 'EntityTooLarge', 'InvalidPart', 'NoSuchUpload', 'PreconditionFailed',
                       'NoCredentials', 'Configuration', 'NoRegion', 'ParamValidation'})
NETWORK_PREFIXES = ('Could not connect to the endpoint URL:', 'Connection was closed before we received a valid response',
                    'Read timeout on endpoint URL:', 'Connect timeout on endpoint URL:')


class AWSError(ValueError):
    def __init__(self, operation, code, retryable=False):
        self.code = code
        self.retryable = retryable
        super().__init__(f'aws {operation} failed: {code}: request failed')


def aws_run(command, operation):
    env = dict(os.environ, AWS_CLI_ERROR_FORMAT='json')
    if operation in {'upload-part', 'abort-multipart-upload'}:
        env.update(AWS_MAX_ATTEMPTS='1', AWS_RETRY_MODE='standard')
    try:
        result = subprocess.run(command, check=True, capture_output=True, text=True, timeout=3600, env=env,
                                pass_fds=lock_fds())
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired, OSError) as error:
        code = 'UnknownError'
        if isinstance(error, subprocess.TimeoutExpired):
            code = 'NetworkTimeout'
        elif isinstance(error, OSError):
            code = 'CommandStartError'
        else:
            stderr = error.stderr or ''
            try:
                parsed = json_parse.loads(stderr)
                candidate = parsed.get('Code') if isinstance(parsed, dict) else None
                if isinstance(candidate, str) and candidate in TRANSIENT | PERMANENT:
                    code = candidate
            except (ValueError, TypeError):
                if any(stderr.strip().startswith(prefix) for prefix in NETWORK_PREFIXES):
                    code = 'NetworkError'
        failure = AWSError(operation, code, code in TRANSIENT or code in {'NetworkError', 'NetworkTimeout'})
        print(f'aws {operation} attempt {ATTEMPT.get()}: {code}: request failed', file=sys.stderr, flush=True)
        raise failure from None
    return result.stdout


def elapsed_clock():
    if sys.platform == 'darwin':
        return time.clock_gettime(time.CLOCK_MONOTONIC_RAW)
    if hasattr(time, 'CLOCK_BOOTTIME'):
        return time.clock_gettime(time.CLOCK_BOOTTIME)
    raise ValueError('sleep-aware clock unavailable')


def aws_call(command, args):
    return json_parse.loads(aws_run([*command, '--output', 'json', *args], args[0]))


def require_cli():
    version = aws_run(['aws', '--version'], 'version').strip()
    match = re.match(r'^aws-cli/2\.(\d+)\.(\d+)(?:\s|$)', version)
    if match is None or tuple(map(int, match.groups())) < (34, 0):
        raise ValueError('AWS CLI v2.34.0 or later is required')
    print(version, flush=True)


def require_empty_prefix(command, bucket, prefix):
    count = aws_call(command, ['list-objects-v2', '--bucket', bucket, '--prefix', prefix,
                               '--max-keys', '1', '--query', 'KeyCount'])
    if type(count) is not int or count != 0:
        raise ValueError('Release prefix already holds objects; choose a new rel')


def etag(result):
    value = result.get('ETag')
    if not isinstance(value, str) or not value:
        raise ValueError('upload did not return an ETag')
    return value


def reuse_existing(client, common, expected):
    if expected is None:
        raise ValueError('cannot reuse an object without an expected hash')
    sha, size = expected
    head = client(['head-object', *common])
    tag = etag(head)
    if type(head.get('ContentLength')) is not int or head['ContentLength'] != size:
        raise ValueError('existing object size differs')
    with tempfile.TemporaryDirectory() as temporary:
        path = Path(temporary) / 'object'
        result = client(['get-object', *common, '--range', f'bytes=0-{size - 1}',
                         '--if-match', tag, str(path)])
        if (result.get('ETag') != tag or result.get('ContentRange') != f'bytes 0-{size - 1}/{size}' or
                path.stat().st_size != size):
            raise ValueError('existing object identity or size differs')
        with path.open('rb') as source:
            actual = hashlib.file_digest(source, 'sha256').hexdigest()
        if actual != sha:
            raise ValueError('existing object hash differs')
    return dict(ContentLength=size, ETag=tag)


def upload_file(path, key, client, part_size=PART_SIZE, bucket='trachuan-releases', expected=None):
    with held_file(path, part_size) as source:
        size = source.stat().st_size
        positive(size, 'upload size')
        if expected is not None and size != expected[1]:
            raise changed(key)
        digest, parts = source.preflight
        if expected is not None and digest != expected[0]:
            raise changed(key)
        with source.open('rb', buffering=0) as stream, tempfile.TemporaryDirectory() as temporary:
            chunks = checked_parts(stream, key, digest, parts)
            body = Path(temporary) / 'part'
            common = ['--bucket', bucket, '--key', key]
            if size > part_size:
                return upload_parts(client, common, expected, size, chunks, body)
            chunk, = chunks
            body.write_bytes(chunk)
            try:
                return dict(ContentLength=size, ETag=etag(client(['put-object', *common, '--body', str(body),
                                                                  '--content-length', str(size), '--if-none-match', '*'])))
            except AWSError as error:
                if error.code != 'PreconditionFailed':
                    raise
                return reuse_existing(client, common, expected)


def upload_parts(client, common, expected, size, chunks, body):
    deadline = elapsed_clock() + 12 * 60 * 60
    upload_id = client(['create-multipart-upload', *common]).get('UploadId')
    if not isinstance(upload_id, str) or not upload_id:
        raise ValueError('multipart upload did not return an upload id')
    multipart = [*common, '--upload-id', upload_id]
    parts, transferred = [], 0
    abort_attempted = False
    try:
        for chunk in chunks:
            body.write_bytes(chunk)
            number = len(parts) + 1
            for attempt in range(4):
                token = ATTEMPT.set(attempt + 1)
                try:
                    if elapsed_clock() >= deadline:
                        raise ValueError('multipart upload deadline exceeded')
                    result = client(['upload-part', *multipart, '--part-number', str(number),
                                     '--body', str(body), '--content-length', str(len(chunk))])
                    break
                except AWSError as error:
                    if attempt == 3 or not error.retryable:
                        raise
                    time.sleep(2 ** attempt)
                finally:
                    ATTEMPT.reset(token)
            parts.append(dict(PartNumber=number, ETag=etag(result)))
            transferred += len(chunk)
        if transferred != size:
            raise ValueError('local upload size changed')
        if elapsed_clock() >= deadline:
            raise ValueError('multipart upload deadline exceeded')
        try:
            result = client(['complete-multipart-upload', *multipart,
                             '--multipart-upload', json.dumps(dict(Parts=parts)), '--if-none-match', '*'])
            receipt = dict(ContentLength=size, ETag=etag(result))
        except AWSError as error:
            if error.code != 'PreconditionFailed':
                raise
            abort_attempted = True
            try:
                client(['abort-multipart-upload', *multipart])
            except Exception:
                pass
            receipt = reuse_existing(client, common, expected)
        if elapsed_clock() >= deadline:
            raise ValueError('multipart upload deadline exceeded')
        return receipt
    except BaseException:
        if not abort_attempted:
            try:
                client(['abort-multipart-upload', *multipart])
            except Exception:
                pass
        raise


def verify_receipts(receipts, client, bucket='trachuan-releases'):
    for key, receipt in receipts.items():
        current = client(['head-object', '--bucket', bucket, '--key', key])
        if type(current.get('ContentLength')) is not int or current['ContentLength'] != receipt['ContentLength'] or current.get('ETag') != receipt['ETag']:
            raise ValueError('uploaded object size or ETag changed: ' + key.rsplit('/', 1)[1])


@contextmanager
def release_sources(country, rel, directory, report):
    with ExitStack() as stack:
        held = HeldDirectory(directory, stack)
        selected = stack.enter_context(held_file(report))
        inputs = validated_inputs(country, rel, held, selected)
        files = release_files(inputs.row, include_build='build.json' in inputs.expected,
                              include_knowledge_report='knowledge-report.json' in inputs.expected)
        sources = {name: selected if name == 'report.json' else held / name for name in files}
        yield inputs, sources


def save_report(directory, data):
    staged = directory / ('.report.json.' + secrets.token_hex(16))
    fd = os.open(staged, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        staged.replace(directory / 'report.json')
    except BaseException:
        staged.unlink(missing_ok=True)
        raise


def upload(country, rel, directory, report, repository):
    require_listed(repository)
    from local_verifier import local_verifier
    verifier = local_verifier(os.environ.get('CORPUS_BIN', ''), 'law')
    identity(country, rel)
    command = ['aws', '--profile', 'trachuan-release-upload', '--endpoint-url',
               os.environ['OCI_S3_ENDPOINT'], '--no-cli-pager', 's3api']

    def client(args):
        return aws_call(command, args)

    with release_sources(country, rel, directory, report) as (inputs, sources):
        require_cli()
        require_empty_prefix(command, 'trachuan-releases', f'{country}/{rel}/')
        row, candidate, sidecars = inputs.row, inputs.report, inputs.sidecars
        if sidecars is not None:
            print('Open findings allowed: review {review}, info {info}'.format(**sidecars['open']))
            print('Findings against {rel}: new {new}, gone {gone}'.format(rel=sidecars['predecessor']['rel'], **sidecars['changed']))
        with tempfile.TemporaryDirectory() as temporary:
            require_settled(candidate, Path(temporary), repository, verifier=verifier)
            verified_previous(candidate, Path(temporary), client, repository, release_row=row, sidecars=sidecars, verifier=verifier)

        receipts = {}
        with tempfile.TemporaryDirectory() as temporary:
            for name, source in sources.items():
                if name in inputs.data:
                    source = Path(temporary) / name
                    source.write_bytes(inputs.data[name])
                key = f'{country}/{rel}/{name}'
                receipts[key] = upload_file(source, key, client, expected=inputs.expected[name])
    verify_receipts(receipts, client)
    save_report(directory, inputs.data['report.json'])
    subprocess.run(dispatch_command(repository, country, rel, inputs.expected['report.json'][0],
                                    inputs.expected['release.json'][0]), check=True, pass_fds=lock_fds())


def print_dispatch(country, rel, directory, report, repository):
    identity(country, rel)
    with release_sources(country, rel, directory, report) as (inputs, sources):
        print(f'Require report previous rel and SHA-256 to equal the verified {country}-production manifest')
        print('Require release of https://trachuan.vn/api/v1/public/status to equal that rel')
        print('Verify previous signed manifest and report SHA-256; recompute comparisons before upload')
        prefix = f's3://trachuan-releases/{country}/{rel}/'
        print(f'Check empty prefix {prefix} with profile trachuan-release-upload')
        for name in sources:
            print(f'Upload and verify size and ETag: {prefix}{name}')
        print(' '.join(dispatch_command(repository, country, rel, inputs.expected['report.json'][0],
                                        inputs.expected['release.json'][0])))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--dry-run', action='store_true')
    parser.add_argument('country')
    parser.add_argument('rel')
    parser.add_argument('directory', type=Path)
    parser.add_argument('report', type=Path)
    parser.add_argument('--repository')
    args = parser.parse_args()
    repository = write_repository(args.repository)
    if args.dry_run:
        print_dispatch(args.country, args.rel, args.directory, args.report, repository)
    else:
        with upload_lock():
            upload(args.country, args.rel, args.directory, args.report, repository)


if __name__ == '__main__':
    try:
        main()
    except OSError:
        print('cannot access release file', file=sys.stderr)
        raise SystemExit(1) from None
    except (AWSError, ValueError) as error:
        print(error, file=sys.stderr)
        raise SystemExit(1) from None

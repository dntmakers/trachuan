import contextlib
import importlib.util
import io
import json
import logging
from pathlib import Path
import re
import sys


def bounded_json(data, **options):
    def integer(value):
        if len(value.lstrip('-')) > 4300:
            raise ValueError('JSON integer too long')
        return int(value)
    return json.loads(data, parse_int=integer, **options)


transfer_spec = importlib.util.spec_from_file_location(
    'deploy_object_transfer', Path(__file__).with_name('deploy_object_transfer.py'))
deploy_object_transfer = importlib.util.module_from_spec(transfer_spec)
transfer_spec.loader.exec_module(deploy_object_transfer)


stream = deploy_object_transfer.stream


def fetch(sdk, region, namespace, bucket, metadata, target):
    signer = sdk.auth.signers.InstancePrincipalsSecurityTokenSigner(
        retry_strategy=sdk.retry.NoneRetryStrategy(),
        federation_client_retry_strategy=sdk.retry.NoneRetryStrategy())
    client = sdk.object_storage.ObjectStorageClient(
        config={'region': region}, signer=signer, timeout=(10, 60),
        retry_strategy=sdk.retry.NoneRetryStrategy())
    deploy_object_transfer.fetch(client, namespace, bucket, metadata['object'], metadata, target,
                                 sdk.retry.NoneRetryStrategy())


def main():
    logging.disable(logging.CRITICAL)
    try:
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            import oci
            region, namespace, bucket, target = sys.argv[1:]
            metadata = bounded_json(sys.stdin.read())
            fetch(oci, region, namespace, bucket, metadata, target)
    except Exception as error:
        code = getattr(error, 'code', 'DownloadError')
        if not isinstance(code, str) or not re.fullmatch('[A-Za-z][A-Za-z0-9_]{0,79}', code):
            code = 'DownloadError'
        sys.stderr.write('OCI_ERROR:' + code + '\n')
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())

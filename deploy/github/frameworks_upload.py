import argparse
import os
import subprocess
import tempfile

from corpus_upload import AWSError, aws_call, require_cli, require_empty_prefix, upload_file, verify_receipts
from frameworks_cli import guarded
from frameworks_manifest import document
from frameworks_paths import private_directory, release_directory, source_file
from frameworks_previous import require_active
from frameworks_release import BUCKET, object_key, release_id, require_signable_retrieval
from frameworks_verified import row_sha256, verified_release
from object_store import s3_endpoint
from repositories import require_listed, write_repository
from upload_lock import lock_fds, upload_lock

SOURCES = {'frameworks.dump': 'build/frameworks.dump', 'build.json': 'build/build.json',
           'evaluate.json': 'evaluate/manifest.json', 'report.json': 'evaluate/report.json',
           'identity.jsonl': 'evaluate/identity.jsonl', 'changes.jsonl': 'evaluate/changes.jsonl',
           'release.json': 'release/release.json'}
PROFILE = 'trachuan-release-upload'
CONFIG = (f'[profile {PROFILE}]\nregion = ap-singapore-1\ns3 =\n'
          '    addressing_style = path\n    signature_version = s3v4\n')


def dispatch_command(rel, report_sha256, repository):
    return ['gh', 'workflow', 'run', 'frameworks-release.yml', '--repo', require_listed(repository), '--ref', 'main',
            '-f', f'rel={rel}', '-f', f'report_sha256={report_sha256}']


def print_plan(rel, report_sha256, repository):
    prefix = f's3://{BUCKET}/frameworks/{rel}/'
    print('Verify frameworks-production signed manifest and previous report SHA-256 before upload')
    print(f'Check empty prefix {prefix} with profile {PROFILE}')
    for name in SOURCES:
        print(f'Upload and verify size and ETag: {prefix}{name}')
    print(' '.join(dispatch_command(rel, report_sha256, repository)))


def confine(directory):
    os.environ['TMPDIR'] = str(directory)
    tempfile.tempdir = str(directory)
    config = directory / 'aws-config'
    config.write_text(CONFIG)
    os.environ['AWS_CONFIG_FILE'] = str(config)
    os.environ['AWS_REQUEST_CHECKSUM_CALCULATION'] = 'when_required'


def s3_command(endpoint):
    return ['aws', '--profile', PROFILE, '--endpoint-url', endpoint, '--no-cli-pager', 's3api']


def upload(rel, base, paths, facts, endpoint, repository):
    require_listed(repository)
    require_signable_retrieval(facts.retrieval_recipe)
    if facts.dump_recipes_plain is not True:
        raise ValueError('frameworks dump recipe numbers are not plain')
    if facts.dump_projection_sha256 != row_sha256(facts.row):
        raise ValueError('frameworks release row differs from verified dump')
    from local_verifier import local_verifier
    verifier = local_verifier(os.environ.get('CORPUS_BIN', ''), 'frameworks')
    os.umask(0o077)
    with private_directory(base) as directory:
        confine(directory)
        require_cli()
        command = s3_command(endpoint)

        def client(args):
            return aws_call(command, args)

        require_empty_prefix(command, BUCKET, f'frameworks/{rel}/')
        require_active(facts.report, facts.downstream_previous, directory / 'previous', client, repository,
                       verifier=verifier)
        receipts = {object_key(rel, name): upload_file(path, object_key(rel, name), client, bucket=BUCKET,
                                                       expected=facts.files[name])
                    for name, path in paths.items()}
        verify_receipts(receipts, client, bucket=BUCKET)
        subprocess.run(dispatch_command(rel, facts.report_sha256, repository), check=True, pass_fds=lock_fds())


def run(rel, dry_run, repository):
    require_listed(repository)
    release_id(rel)
    endpoint = s3_endpoint()
    base = release_directory(rel)
    paths = {name: source_file(base, relative) for name, relative in SOURCES.items()}
    with verified_release(rel, paths) as (facts, held):
        require_signable_retrieval(facts.retrieval_recipe)
        if facts.dump_recipes_plain is not True:
            raise ValueError('frameworks dump recipe numbers are not plain')
        if facts.dump_projection_sha256 != row_sha256(facts.row):
            raise ValueError('frameworks release row differs from verified dump')
        document(repository, '0' * 40, 1, rel, facts)
        if dry_run:
            print_plan(rel, facts.report_sha256, repository)
        else:
            upload(rel, base, held, facts, endpoint, repository)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--dry-run', action='store_true')
    parser.add_argument('--repository')
    parser.add_argument('rel')
    args = parser.parse_args()
    def upload_guarded():
        try:
            if args.dry_run:
                run(args.rel, True, write_repository(args.repository))
            else:
                with upload_lock():
                    run(args.rel, False, write_repository(args.repository))
        except AWSError as error:
            raise ValueError(str(error)) from None

    guarded(upload_guarded)


if __name__ == '__main__':
    main()

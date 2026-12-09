import argparse
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile

from corpus_dispatch import dispatch_command
from corpus_gap_policy import refuse_unsupported_gap_policy
from corpus_manifest import decode, identity, require_first_signing
from corpus_registry import existing_release, production
from corpus_rules import first_signing_allowed, require_status_country
from corpus_sealed import FINDINGS_LIMIT
from corpus_warning import validate_authorized
from repositories import workflow

STATUS_URL = 'https://trachuan.vn/api/v1/public/status'
STATUS_LIMIT = 1024**2


def require_compared_with(report, current):
    if current is None:
        raise ValueError('no verified production manifest')
    previous = report['previous_diff']['previous']
    if previous['rel'] != current['rel'] or previous['report_sha256'] != current['report']['sha256']:
        raise ValueError('report was not compared with the production release')


def status_response():
    args = ['curl', '-q', '--silent', '--show-error', '--noproxy', '*', '--proto', '=https',
            '--max-redirs', '0', '--max-time', '30', '--max-filesize', str(STATUS_LIMIT),
            '--header', 'Cache-Control: no-cache', '--output', '-',
            '--write-out', '%{http_code}', STATUS_URL]
    limit = STATUS_LIMIT + len('200')
    data = bytearray()
    with subprocess.Popen(args, stdout=subprocess.PIPE, env={'PATH': os.environ['PATH']}) as process:
        try:
            while chunk := process.stdout.read(min(65536, limit + 1 - len(data))):
                data.extend(chunk)
                if len(data) > limit:
                    raise ValueError('public status exceeds its size limit')
            if process.wait() != 0:
                raise subprocess.CalledProcessError(process.returncode, args)
        finally:
            if process.poll() is None:
                process.kill()
                process.wait()
    return bytes(data[-3:]), bytes(data[:-3])


def served_release():
    code, body = status_response()
    if code != b'200':
        raise ValueError('public status did not answer 200')
    status = decode(body)
    if not isinstance(status, dict) or not isinstance(status.get('release'), str) or not status['release']:
        raise ValueError('invalid public status')
    return status['release']


def require_settled(report, directory, repository, verifier=None):
    country = report['previous_diff']['previous']['country']
    require_status_country(country)
    current = production(repository, country, directory / 'production', verifier=verifier)
    require_compared_with(report, current)
    if served_release() != current['rel']:
        raise ValueError('served release differs from the production manifest')
    return current


def signable_release(manifest, report, run, directory, repository, findings_bytes=None):
    refuse_unsupported_gap_policy(run)
    evidence = manifest.get('evidence')
    if (evidence is not None or 'findings_sha256' in run) and findings_bytes is None:
        raise ValueError('findings.json required for signing')
    digest = None
    if findings_bytes is not None:
        if len(findings_bytes) > FINDINGS_LIMIT:
            raise ValueError('findings.json exceeds its size limit')
        refuse_unsupported_gap_policy(run, decode(findings_bytes))
        digest = hashlib.sha256(findings_bytes).hexdigest()
    country, rel = manifest['country'], manifest['rel']
    current = production(repository, country, directory)
    if current is None:
        raise ValueError('no verified production manifest')
    require_first_signing(existing_release(repository, country, rel, directory), country, rel)
    if not first_signing_allowed(country, rel, run):
        raise ValueError('a release without a decision below the cutoff needs a signed manifest')
    validate_authorized(report, country, commit=manifest['commit'])
    if digest is not None:
        if evidence is not None and evidence.get('findings_sha256') != digest:
            raise ValueError('findings.json differs from signed evidence')
        if 'findings_sha256' in run and run['findings_sha256'] != digest:
            raise ValueError('findings.json differs from release run')
    require_compared_with(report, current)
    return current


def signed_release(repository, country, rel, temporary, verifier=None):
    signed = existing_release(repository, country, rel, temporary, verifier=verifier)
    if signed is None:
        raise ValueError(f'no signed manifest for {country}-{rel}')
    return signed


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('command', choices=['resign-check'])
    parser.add_argument('country')
    parser.add_argument('rel')
    parser.add_argument('--repository')
    args = parser.parse_args()
    identity(args.country, args.rel)
    repository = workflow(args.repository)
    from local_verifier import local_verifier
    verifier = local_verifier(os.environ.get('CORPUS_BIN', ''), 'law')
    with tempfile.TemporaryDirectory() as temporary:
        signed = signed_release(repository, args.country, args.rel, Path(temporary), verifier=verifier)
    print(' '.join(dispatch_command(repository, args.country, args.rel, signed['report']['sha256'], '')))


if __name__ == '__main__':
    main()

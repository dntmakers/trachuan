import hashlib

from frameworks_registry import production, release
from frameworks_release import BUCKET, LIMITS, object_key
from manifest import canonical
from object_store import fetch_checked


def manifest_sha256(obj):
    return hashlib.sha256(canonical(obj)).hexdigest()


def require_active(report, downstream_previous, directory, client, repository, verifier=None):
    named = report['previous']
    current = production(repository, directory / 'manifest', verifier=verifier)
    if current is None:
        if named is not None or downstream_previous is not None:
            raise ValueError('report names a previous release but none is published')
        return
    if named is None or downstream_previous is None:
        raise ValueError('report must name the active frameworks release')
    if named['rel'] != current['rel'] or named['report_sha256'] != current['report']['sha256']:
        raise ValueError('report previous differs from the active frameworks release')
    if downstream_previous['rel'] != current['rel']:
        raise ValueError('downstream previous release differs from the active frameworks release')
    if downstream_previous['identity_sha256'] != current['downstream']['identity_sha256']:
        raise ValueError('downstream previous identity hash differs from the active frameworks release')
    if downstream_previous['manifest_sha256'] != manifest_sha256(current):
        raise ValueError('downstream previous manifest hash differs from the active frameworks release')
    directory.mkdir(parents=True, exist_ok=True)
    data = fetch_checked(client, BUCKET, object_key(current['rel'], 'report.json'),
                         directory / 'previous-report.json', LIMITS['report.json'], 'previous report')
    if hashlib.sha256(data).hexdigest() != named['report_sha256']:
        raise ValueError('previous report SHA-256 differs from report')


def require_signed(report, downstream_previous, directory, repository, check_manifest_sha256=True, verifier=None):
    named = report['previous']
    if named is None:
        if downstream_previous is not None:
            raise ValueError('unexpected downstream previous reference')
        return
    if downstream_previous is None:
        raise ValueError('missing downstream previous reference')
    signed = release(repository, named['rel'], directory, verifier=verifier)
    if signed['report']['sha256'] != named['report_sha256']:
        raise ValueError('previous report SHA-256 differs from its signed manifest')
    if downstream_previous['rel'] != signed['rel']:
        raise ValueError('downstream previous release differs from its signed manifest')
    if downstream_previous['identity_sha256'] != signed['downstream']['identity_sha256']:
        raise ValueError('downstream previous identity hash differs from its signed manifest')
    if check_manifest_sha256 and downstream_previous['manifest_sha256'] != manifest_sha256(signed):
        raise ValueError('downstream previous manifest hash differs from its signed manifest')

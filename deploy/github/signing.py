import json
from pathlib import Path
import re
import subprocess

from manifest import require_match
from repositories import require_listed


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('duplicate JSON field')
        result[key] = value
    return result


def strict_json(data, max_depth=None):
    def invalid_constant(value):
        raise ValueError('invalid JSON constant')
    def bounded_int(value):
        if len(value.lstrip('-')) > 4300:
            raise ValueError('JSON integer too long')
        return int(value)
    try:
        obj = json.loads(data, object_pairs_hook=unique_object, parse_constant=invalid_constant,
                         parse_int=bounded_int if max_depth is not None else int)
    except (ValueError, RecursionError) as error:
        raise ValueError('invalid JSON') from error
    if max_depth is not None:
        pending = [(obj, 0)]
        while pending:
            value, depth = pending.pop()
            if depth > max_depth:
                raise ValueError('JSON nesting limit')
            if isinstance(value, dict):
                pending.extend((item, depth + 1) for item in value.values())
            elif isinstance(value, list):
                pending.extend((item, depth + 1) for item in value)
    return obj


def current_bundle(path):
    with Path(path).open('rb') as source:
        data = source.read(2 * 1024 * 1024 + 1)
    if not data or len(data) > 2 * 1024 * 1024:
        raise ValueError('invalid bundle size')
    try:
        obj = strict_json(data.decode('utf-8'), max_depth=900)
    except (ValueError, RecursionError) as error:
        raise ValueError('invalid bundle JSON') from error
    if not bundle_shape(obj):
        raise ValueError('unsupported bundle format')


def bundle_shape(obj):
    if not isinstance(obj, dict) or set(obj) != {'mediaType', 'messageSignature', 'verificationMaterial'}:
        return False
    if obj['mediaType'] != 'application/vnd.dev.sigstore.bundle.v0.3+json':
        return False
    material, signature = obj['verificationMaterial'], obj['messageSignature']
    if (not isinstance(material, dict) or not {'certificate', 'tlogEntries'} <= set(material)
            or set(material) - {'certificate', 'timestampVerificationData', 'tlogEntries'}):
        return False
    entries = material['tlogEntries']
    if (not isinstance(material['certificate'], dict) or not isinstance(entries, list)
            or any(not isinstance(entry, dict) for entry in entries)
            or ('timestampVerificationData' in material and not isinstance(material['timestampVerificationData'], dict))):
        return False
    return isinstance(signature, dict)


def verify(path, bundle, repository, workflow, ref, commit, release=False):
    require_listed(repository)
    require_match(r'[0-9a-f]{40}', commit, 'commit')
    if release:
        require_match(r'refs/tags/v[0-9]+\.[0-9]+\.[0-9]+', ref, 'release ref')
        identity = ['--certificate-identity-regexp', '^' + re.escape('https://github.com/' + repository)
                    + r'/\.github/workflows/images\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$']
    else:
        if workflow not in ('images.yml', 'rollback.yml', 'corpus-release.yml', 'frameworks-release.yml'):
            raise ValueError('invalid workflow')
        pattern = r'refs/tags/v[0-9]+\.[0-9]+\.[0-9]+' if workflow == 'images.yml' else r'refs/heads/main'
        require_match(pattern, ref, 'workflow ref')
        identity = ['--certificate-identity',
                    f'https://github.com/{repository}/.github/workflows/{workflow}@{ref}']
    if not release and workflow in ('corpus-release.yml', 'frameworks-release.yml'):
        current_bundle(bundle)
    subprocess.run(['cosign', 'verify-blob', '--bundle', str(bundle), *identity,
                    '--certificate-oidc-issuer', 'https://token.actions.githubusercontent.com',
                    '--certificate-github-workflow-repository', repository,
                    '--certificate-github-workflow-ref', ref,
                    '--certificate-github-workflow-sha', commit, str(path)], check=True)


def sign(path, bundle, repository, workflow, ref, commit, stdout=None):
    require_listed(repository)
    subprocess.run(['cosign', 'sign-blob', '--yes', '--bundle', str(bundle), str(path)], check=True, stdout=stdout)
    verify(path, bundle, repository, workflow, ref, commit)

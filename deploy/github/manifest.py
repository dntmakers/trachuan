import argparse
from datetime import date
import hashlib
import json
import json_parse
import os
from pathlib import Path, PurePosixPath
import re
import tarfile

from repositories import package, require_listed, workflow


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


def require_match(pattern, value, field):
    if not isinstance(value, str) or re.fullmatch(pattern, value) is None:
        raise ValueError(f'invalid {field}')


def positive(value, field):
    if type(value) is not int or value <= 0:
        raise ValueError(f'invalid {field}')


def caddy_from_env(text):
    values = [line.removeprefix('CADDY_IMAGE=') for line in text.splitlines()
              if line.startswith('CADDY_IMAGE=')]
    if len(values) != 1:
        raise ValueError('expected one CADDY_IMAGE')
    require_match(r'docker\.io/library/caddy@sha256:[0-9a-f]{64}', values[0], 'caddy')
    return values[0]


UPSTREAM = {'caddy': 'docker.io/library/caddy', 'cloudflared': 'docker.io/cloudflare/cloudflared'}
POLICY_MEMBER, JSON_LIMIT = 'deploy/host/deploy-policy.json', 1024 * 1024
BUNDLE_MEMBERS, BUNDLE_EXPANDED = 8192, 64 * 1024 * 1024


def validate_upstream(upstream, policy):
    if (not isinstance(policy, dict) or set(policy) not in ({'caddy'}, set(UPSTREAM))
            or any(policy[name] != UPSTREAM[name] for name in policy)):
        raise ValueError('invalid upstream policy')
    if (not isinstance(upstream, dict) or set(upstream) not in ({'caddy'}, set(UPSTREAM))
            or not set(upstream) <= set(policy)):
        raise ValueError('invalid upstream')
    for name, value in upstream.items():
        require_match(re.escape(policy[name]) + r'@sha256:[0-9a-f]{64}', value, name)
    return upstream


def upstream_from_env(text, policy):
    upstream = {}
    for name in UPSTREAM:
        prefix = name.upper() + '_IMAGE='
        values = [line.removeprefix(prefix) for line in text.splitlines() if line.startswith(prefix)]
        if len(values) > 1:
            raise ValueError(f'duplicate {name} image')
        if values:
            upstream[name] = values[0]
    return validate_upstream(upstream, policy)


def check_bundle_upstream(path, upstream):
    seen = set()
    connector = False
    with tarfile.open(path, 'r:gz') as archive:
        for member in archive:
            raw = member.name
            parts = PurePosixPath(raw).parts
            normalized = '/'.join(parts)
            if (raw.startswith('/') or '\\' in raw or any(part in ('', '.', '..') for part in raw.split('/'))
                    or normalized in seen):
                raise ValueError('unsafe bundle path')
            seen.add(normalized)
            if not (member.isdir() or member.isfile()):
                raise ValueError('unsafe bundle member')
            if parts in (('deploy',), ('deploy', 'host')) and member.isdir():
                continue
            if parts[:2] != ('deploy', 'host') or len(parts) < 3:
                raise ValueError('unsafe bundle root')
            if normalized == 'deploy/host/quadlet/trachuan-cloudflared.container':
                if not member.isfile():
                    raise ValueError('invalid connector unit')
                connector = True
    if connector != ('cloudflared' in upstream):
        raise ValueError('connector unit and upstream disagree')


def validate_v2(obj):
    model = obj['query_model']
    if not isinstance(model, dict) or set(model) != {'bundle_sha256', 'bundle_size', 'query_hash'}:
        raise ValueError('invalid query model')
    for field in ('bundle_sha256', 'query_hash'):
        require_match(r'[0-9a-f]{64}', model[field], field)
    positive(model['bundle_size'], 'bundle size')
    pair = obj['corpus_release']
    if pair is None:
        return
    if not isinstance(pair, dict) or set(pair) not in ({'law'}, {'law', 'frameworks'}):
        raise ValueError('invalid corpus pair')
    for kind, entry in pair.items():
        keys = {'rel', 'manifest_sha256', 'artifact_digest'} | ({'country'} if kind == 'law' else set())
        if not isinstance(entry, dict) or set(entry) != keys:
            raise ValueError('invalid corpus descriptor')
        if kind == 'law' and entry['country'] != 'vn':
            raise ValueError('invalid country')
        rel = entry['rel']
        if kind == 'frameworks':
            from frameworks_release import release_id
            release_id(rel)
        else:
            require_match(r'[0-9]{8}(?:_[1-9][0-9]*)?', rel, 'release name')
            date(int(rel[:4]), int(rel[4:6]), int(rel[6:8]))
        require_match(r'[0-9a-f]{64}', entry['manifest_sha256'], 'manifest hash')
        require_match(r'sha256:[0-9a-f]{64}', entry['artifact_digest'], 'artifact digest')


def validate_release(obj):
    keys = {'kind', 'version', 'repository', 'commit', 'ref', 'release', 'sequence',
            'target', 'images', 'upstream', 'host_bundle', 'corpus_release', 'rollback_target'}
    if not isinstance(obj, dict) or type(obj.get('version')) is not int or obj['version'] not in (1, 2):
        raise ValueError('invalid release version')
    if set(obj) != keys | ({'query_model'} if obj['version'] == 2 else set()):
        raise ValueError('invalid release fields')
    if obj['version'] == 2:
        validate_v2(obj)
    elif obj['corpus_release'] is not None:
        raise ValueError('invalid corpus release')
    repository = require_listed(obj['repository'])
    for key, value in {'kind': 'trachuan.image-release', 'target': 'production',
                       'rollback_target': None}.items():
        if type(obj[key]) is not type(value) or obj[key] != value:
            raise ValueError(f'invalid {key}')
    require_match(r'[0-9a-f]{40}', obj['commit'], 'commit')
    require_match(r'refs/tags/v[0-9]+\.[0-9]+\.[0-9]+', obj['ref'], 'ref')
    if obj['release'] != obj['ref'].removeprefix('refs/tags/'):
        raise ValueError('release does not match ref')
    positive(obj['sequence'], 'sequence')
    names = {'server', 'web', 'queryembed', 'postgres'}
    if not isinstance(obj['images'], dict) or set(obj['images']) != names:
        raise ValueError('expected four images')
    for name in names:
        require_match(re.escape(package(repository, name)) + r'@sha256:[0-9a-f]{64}', obj['images'][name], name)
    validate_upstream(obj['upstream'], UPSTREAM)
    bundle = obj['host_bundle']
    if not isinstance(bundle, dict) or set(bundle) != {'sha256', 'size'}:
        raise ValueError('invalid host_bundle')
    require_match(r'[0-9a-f]{64}', bundle['sha256'], 'host bundle hash')
    positive(bundle['size'], 'host bundle size')
    return obj


def release(repository, commit, ref, sequence, images, caddy, bundle, upstream=None):
    if set(images) != {'server', 'web', 'queryembed', 'postgres'}:
        raise ValueError('expected four images')
    for name, digest in images.items():
        require_match(r'sha256:[0-9a-f]{64}', digest, name)
    obj = dict(kind='trachuan.image-release', version=1, repository=repository,
               commit=commit, ref=ref, release=ref.removeprefix('refs/tags/'), sequence=sequence,
               target='production', images={name: package(repository, name) + '@' + digest
                                            for name, digest in images.items()},
               upstream={'caddy': caddy} if upstream is None else upstream,
               host_bundle={'sha256': hashlib.sha256(bundle).hexdigest(), 'size': len(bundle)},
               corpus_release=None, rollback_target=None)
    return canonical(validate_release(obj))


def read_release(data):
    obj = validate_release(json_parse.loads(data))
    if canonical(obj) != data:
        raise ValueError('manifest is not canonical JSON')
    return obj


def bundle_release_floor(path):
    try:
        with tarfile.open(path, 'r:gz') as archive:
            members, total = [], 0
            for count, member in enumerate(archive, 1):
                total += member.size if member.isfile() else 0
                if count > BUNDLE_MEMBERS or total > BUNDLE_EXPANDED:
                    raise ValueError('bundle limit')
                if member.name == POLICY_MEMBER:
                    members.append(member)
            if len(members) != 1 or not members[0].isfile() or members[0].size > JSON_LIMIT:
                raise ValueError('policy member')
            policy = json_parse.loads(archive.extractfile(members[0]).read())
        if not isinstance(policy, dict):
            raise ValueError('policy shape')
        if 'release_floor' not in policy:
            return 0
        positive(policy['release_floor'], 'release floor')
        return policy['release_floor']
    except (OSError, EOFError, tarfile.TarError, ValueError) as error:
        raise ValueError('current release policy unreadable') from error


def rollback(current_hash, target_hash, sequence, current, target, floor):
    for value in (current_hash, target_hash):
        require_match(r'[0-9a-f]{64}', value, 'manifest hash')
    positive(sequence, 'sequence')
    if type(floor) is not int or floor < 0:
        raise ValueError('invalid release floor')
    validate_release(current)
    validate_release(target)
    if target['sequence'] >= current['sequence']:
        raise ValueError('rollback target must have a lower sequence')
    if target['sequence'] < floor:
        raise ValueError(f"rollback target sequence {target['sequence']} is below release floor {floor} of the current release")
    return canonical(dict(kind='trachuan.rollback', version=1, current=current_hash,
                          target=target_hash, sequence=sequence))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--bundle', required=True, type=Path)
    parser.add_argument('--images-env', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--policy', required=True, type=Path)
    args = parser.parse_args()
    upstream = upstream_from_env(args.images_env.read_text(), json_parse.loads(args.policy.read_bytes())['upstream'])
    check_bundle_upstream(args.bundle, upstream)
    args.output.write_bytes(release(
        repository=workflow(), commit=os.environ['GITHUB_SHA'], ref=os.environ['GITHUB_REF'],
        sequence=int(os.environ['GITHUB_RUN_NUMBER']),
        images={name: os.environ[name.upper()] for name in ('server', 'web', 'queryembed', 'postgres')},
        caddy=upstream['caddy'], bundle=args.bundle.read_bytes(), upstream=upstream))


if __name__ == '__main__':
    main()

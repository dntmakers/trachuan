from manifest import require_match
from signing import strict_json

CORPUS_ARTIFACT_TYPE = 'application/vnd.trachuan.corpus-release.v1'
MANIFEST_MEDIA_TYPE = 'application/json'
BUNDLE_MEDIA_TYPE = 'application/vnd.dev.sigstore.bundle.v0.3+json'


def verify_published_artifact(raw_manifest, repository, manifest_sha256, manifest_size, bundle_sha256, bundle_size):
    try:
        artifact = strict_json(raw_manifest.decode('utf-8'), max_depth=64)
    except (ValueError, RecursionError) as exc:
        raise ValueError('invalid published OCI manifest JSON') from exc
    if not isinstance(artifact, dict) or artifact.get('artifactType') != CORPUS_ARTIFACT_TYPE:
        raise ValueError('invalid published corpus artifact type')
    annotations = artifact.get('annotations')
    if (not isinstance(annotations, dict)
            or annotations.get('org.opencontainers.image.source') != 'https://github.com/' + repository):
        raise ValueError('published corpus artifact source annotation differs')
    layers = artifact.get('layers')
    if not isinstance(layers, list) or len(layers) != 2:
        raise ValueError('published corpus artifact must contain exactly two layers')
    expected = {
        'manifest.json': (MANIFEST_MEDIA_TYPE, 'sha256:' + manifest_sha256, manifest_size),
        'manifest.sigstore.json': (BUNDLE_MEDIA_TYPE, 'sha256:' + bundle_sha256, bundle_size),
    }
    seen = set()
    for layer in layers:
        if not isinstance(layer, dict):
            raise ValueError('invalid published OCI layer')
        layer_ann = layer.get('annotations')
        title = layer_ann.get('org.opencontainers.image.title') if isinstance(layer_ann, dict) else None
        if title not in expected or title in seen:
            raise ValueError('unexpected published OCI layer title')
        seen.add(title)
        media_type, digest, size = expected[title]
        if layer.get('mediaType') != media_type or layer.get('digest') != digest or layer.get('size') != size:
            raise ValueError(f'published OCI layer digest or metadata mismatch for {title}')
    if seen != set(expected):
        raise ValueError('published corpus artifact layers incomplete')


def pushed_digest(output):
    try:
        pushed = strict_json(output.decode('utf-8'), max_depth=8)
    except (ValueError, RecursionError) as exc:
        raise ValueError('invalid oras push output') from exc
    if not isinstance(pushed, dict):
        raise ValueError('invalid oras push output')
    digest = pushed.get('digest')
    require_match(r'sha256:[0-9a-f]{64}', digest, 'pushed artifact digest')
    return digest

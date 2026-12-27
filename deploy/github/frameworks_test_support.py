import copy
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
from unittest.mock import patch

REL = '20990102'
PREVIOUS = '20990101'
SENTINEL = 'LICENSED-SENTINEL-TEXT'
VECTORS = Path(__file__).with_name('testdata') / 'frameworks-recipe-vectors.json'
COMBINATIONS = Path(__file__).resolve().parents[2] / 'internal/frameworks/steprecipe/testdata/release-combinations.json'
COMMIT = 'a' * 40
OBJECTS = {'frameworks.dump': 'build/frameworks.dump', 'build.json': 'build/build.json',
           'evaluate.json': 'evaluate/manifest.json', 'report.json': 'evaluate/report.json',
           'identity.jsonl': 'evaluate/identity.jsonl', 'changes.jsonl': 'evaluate/changes.jsonl',
           'release.json': 'release/release.json'}
STEPS = ('snapshot', 'parse', 'relate', 'chunk', 'embed')

FAKE = r'''#!/usr/bin/env python3
import base64
import hashlib
import json
import os
from pathlib import Path
import resource
import shutil
import signal
import sys
import time

args = sys.argv[1:]
name = Path(sys.argv[0]).name
remote = Path(os.environ.get('FAKE_REMOTE', '/nonexistent'))
registry = Path(os.environ.get('FAKE_REGISTRY', '/nonexistent'))
temporary = os.environ.get('TMPDIR', '')
mode = oct(os.stat(temporary).st_mode & 0o777) if temporary and os.path.isdir(temporary) else None
config = os.environ.get('AWS_CONFIG_FILE', '')


def option(key):
    return args[args.index(key) + 1]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def etag(data):
    return '"' + sha(data) + '"'


def table(variable):
    return json.loads(os.getenv(variable, '{}'))


def artifact(directory):
    kind = os.getenv('FAKE_ARTIFACT_TYPE', 'application/vnd.trachuan.corpus-release.v1')
    layers = [dict(mediaType=media, digest='sha256:' + sha((directory / title).read_bytes()),
                   size=(directory / title).stat().st_size,
                   annotations={'org.opencontainers.image.title': title})
              for title, media in (('manifest.json', 'application/json'),
                                   ('manifest.sigstore.json', 'application/vnd.dev.sigstore.bundle.v0.3+json'))]
    repository = json.loads((directory / 'manifest.json').read_bytes())['repository']
    return json.dumps(dict(artifactType=kind, layers=layers,
                           annotations={'org.opencontainers.image.source': 'https://github.com/' + repository}), sort_keys=True).encode()


def tags():
    return [path for path in registry.iterdir() if path.is_dir()] if registry.exists() else []


with open(os.environ['FAKE_LOG'], 'a') as stream:
    stream.write(json.dumps(dict(name=name, args=args, tmpdir=temporary, tmp_mode=mode, cwd=os.getcwd(),
                                 core=list(resource.getrlimit(resource.RLIMIT_CORE)),
                                 checksum=os.getenv('AWS_REQUEST_CHECKSUM_CALCULATION'), config_path=config,
                                 config=Path(config).read_text() if config and Path(config).exists() else '')) + '\n')
if os.getenv('FAKE_TERMINATE_ON') in args:
    os.kill(os.getppid(), signal.SIGTERM)
    time.sleep(5)
    sys.exit(1)
if os.getenv('FAKE_FAIL_ON') in args:
    sys.exit(1)
if name == 'aws':
    if '--version' in args:
        print('aws-cli/' + os.getenv('FAKE_AWS_VERSION', '2.40.0') + ' Python/synthetic')
        sys.exit(0)
    key = option('--key') if '--key' in args else ''
    filename = key.rsplit('/', 1)[-1]
    path = remote / option('--bucket') / key if key else None
    if 'list-objects-v2' in args:
        changed = os.getenv('FAKE_CHANGE_FILE')
        if changed:
            data = Path(changed).read_bytes()
            Path(changed).write_bytes(data + b' ' if os.getenv('FAKE_CHANGE_GROW') else data[:-1] + bytes([data[-1] ^ 1]))
        root = remote / option('--bucket') / option('--prefix')
        print(sum(item.is_file() for item in root.rglob('*')) if root.exists() else 0)
    elif 'head-object' in args:
        if not path.exists():
            sys.exit(254)
        data = path.read_bytes()
        size = table('FAKE_HEAD_SIZES').get(filename, len(data)) + (os.getenv('FAKE_BAD_SIZE') == filename)
        print(json.dumps(dict(ContentLength=size, ETag=table('FAKE_HEAD_ETAGS').get(filename, etag(data)))))
    elif 'put-object' in args:
        path.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(option('--body'), path)
        print(json.dumps(dict(ETag=etag(path.read_bytes()))))
        replaced = os.getenv('FAKE_REPLACE_AFTER_UPLOAD')
        if replaced and filename == 'release.json':
            target = path.parent / replaced
            target.write_bytes(b'x' * target.stat().st_size)
    elif 'create-multipart-upload' in args:
        print(json.dumps(dict(UploadId='synthetic-upload')))
    elif 'upload-part' in args:
        part = remote / '.parts' / key / option('--part-number')
        part.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(option('--body'), part)
        if option('--part-number') == '1' and os.getenv('FAKE_CHANGE_NEXT_PART'):
            with Path(os.environ['FAKE_CHANGE_NEXT_PART']).open('r+b') as dump:
                dump.seek(part.stat().st_size)
                dump.write(b'!')
        print(json.dumps(dict(ETag=etag(part.read_bytes()))))
    elif 'complete-multipart-upload' in args:
        numbers = [item['PartNumber'] for item in json.loads(option('--multipart-upload'))['Parts']]
        data = b''.join((remote / '.parts' / key / str(number)).read_bytes() for number in numbers)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        print(json.dumps(dict(ETag=etag(data))))
    elif 'abort-multipart-upload' in args:
        print('{}')
    elif 'get-object' in args:
        data = path.read_bytes()
        if os.getenv('FAKE_GROW_AFTER_HEAD') == filename:
            data += b'growth'
        total = len(data)
        first, last = option('--range').removeprefix('bytes=').split('-')
        Path(args[-1]).write_bytes(data[int(first):int(last) + 1])
        result = dict(ETag=etag(data), ContentRange=f'bytes {first}-{last}/{total}')
        result.update(table('FAKE_GET_METADATA').get(filename, {}))
        print(json.dumps(result))
    else:
        sys.exit('unsupported synthetic aws call')
elif name == 'oras':
    if args[0] in ('login', 'logout'):
        sys.stdin.read() if args[0] == 'login' else None
    elif args[0] == 'resolve':
        if os.getenv('FAKE_RESOLVE_ERROR'):
            sys.stderr.write(os.environ['FAKE_RESOLVE_ERROR'] + '\n')
            sys.exit(1)
        directory = registry / args[1].rsplit(':', 1)[1]
        if not directory.is_dir():
            sys.stderr.write(f'Error response from registry: failed to resolve digest: {args[1]}: not found\n')
            sys.exit(1)
        print('sha256:' + sha(artifact(directory)))
    elif args[:2] == ['manifest', 'fetch']:
        wanted = args[2].rsplit('sha256:', 1)[1]
        sys.stdout.buffer.write(next(data for data in map(artifact, tags()) if sha(data) == wanted))
    elif args[:2] == ['blob', 'fetch']:
        wanted = args[-1].rsplit('sha256:', 1)[1]
        files = [path for directory in tags() for path in directory.iterdir()]
        sys.stdout.buffer.write(next(path.read_bytes() for path in files if sha(path.read_bytes()) == wanted))
    elif args[0] == 'push':
        directory = registry / args[1].rsplit(':', 1)[1]
        directory.mkdir(parents=True, exist_ok=True)
        for layer in args[2:]:
            title = layer.split(':', 1)[0]
            if title.startswith('manifest'):
                shutil.copyfile(title, directory / title)
        if '--format' in args and option('--format') == 'json':
            print(json.dumps({'digest': 'sha256:' + sha(artifact(directory))}))
    elif args[0] == 'tag':
        if '@sha256:' in args[1]:
            wanted = args[1].split('@sha256:', 1)[1]
            source = next(directory for directory in tags() if sha(artifact(directory)) == wanted)
        else:
            source = registry / args[1].rsplit(':', 1)[1]
        target = registry / args[2]
        shutil.rmtree(target, ignore_errors=True)
        shutil.copytree(source, target)
    else:
        sys.exit('unsupported synthetic oras call')
elif name == 'cosign':
    if os.getenv('FAKE_BAD_SIGNATURE') and args[0] == 'verify-blob':
        sys.exit(1)
    if args[0] == 'sign-blob':
        signed = Path(args[-1]).read_bytes()
        bundle = {'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
                  'verificationMaterial': {'certificate': {}, 'tlogEntries': [{}]},
                  'messageSignature': {'messageDigest': {'algorithm': 'SHA2_256',
                                       'digest': base64.b64encode(hashlib.sha256(signed).digest()).decode()}}}
        Path(option('--bundle')).write_text(json.dumps(bundle))
        print('SIGNATURE-ON-STDOUT')
elif name == 'gh':
    if os.getenv('FAKE_FAIL_DISPATCH'):
        sys.exit(1)
'''


def fake_sealed(root, registry, data, target_channel, tag, repository, ref, commit, *, workflow):
    from corpus_sealed import PublishedArtifact
    from publish import push
    from signing import sign
    with tempfile.TemporaryDirectory(dir=root) as temporary:
        stage = Path(temporary)
        path = stage / 'manifest.json'
        path.write_bytes(data)
        sign(path, stage / 'manifest.sigstore.json', repository, workflow, ref, commit, stdout=subprocess.DEVNULL)
        push(stage, target_channel, tag, 'application/vnd.trachuan.corpus-release.v1', repository)
    directory = Path(registry) / tag
    layers = []
    for title, media in (('manifest.json', 'application/json'),
                         ('manifest.sigstore.json', 'application/vnd.dev.sigstore.bundle.v0.3+json')):
        content = (directory / title).read_bytes()
        layers.append(dict(mediaType=media, digest='sha256:' + hashlib.sha256(content).hexdigest(), size=len(content),
                           annotations={'org.opencontainers.image.title': title}))
    artifact = json.dumps(dict(artifactType='application/vnd.trachuan.corpus-release.v1', layers=layers,
                               annotations={'org.opencontainers.image.source': 'https://github.com/' + repository}), sort_keys=True).encode()
    return PublishedArtifact('sha256:' + hashlib.sha256(artifact).hexdigest(), hashlib.sha256(data).hexdigest(),
                             hashlib.sha256((directory / 'manifest.sigstore.json').read_bytes()).hexdigest())


def write_pg_restore(path, version='18.1 (synthetic)', fail=False, linger=False, pid=''):
    lines = ['#!/bin/sh',
             'if [ "$1" = --version ]; then',
             '  printf \'%s\\n\' ' + shlex.quote('pg_restore (PostgreSQL) ' + version),
             '  exit 0',
             'fi']
    if pid:
        lines.append('printf %s "$$" > ' + shlex.quote(str(pid)))
    if fail:
        lines.append('exit 1')
    lines += ['case " $* " in *" --schema-only "*) printing=1 ;; *) printing=0 ;; esac',
              '{',
              '  IFS= read -r line && [ "$line" = FAKE-PG-ARCHIVE ] || exit 1',
              '  while IFS= read -r line; do',
              '    case $line in',
              '      "-- FAKE DATA --") [ $printing = 1 ] && break; printing=1; continue ;;',
              '      "-- FAKE END --") break ;;',
              '    esac',
              '    [ $printing = 1 ] && printf \'%s\\n\' "$line"',
              '  done',
              '}']
    if linger:
        lines.append('exec sleep 60')
    path.write_text('\n'.join(lines) + '\n')
    path.chmod(0o755)
    return path


def install_fakes(directory):
    directory.mkdir(parents=True, exist_ok=True)
    for name in ('aws', 'gh', 'oras', 'cosign'):
        path = directory / name
        path.write_text(FAKE)
        path.chmod(0o755)
    write_pg_restore(directory / 'pg_restore')


def use_fake_pg_restore(test, directory):
    install_fakes(directory)
    patcher = patch.dict(os.environ, CORPUS_PG_RESTORE=str(directory / 'pg_restore'))
    patcher.start()
    test.addCleanup(patcher.stop)


def control_text_sql(blocks):
    return ('CREATE TABLE public.control_text (\n    control_id bigint NOT NULL,\n    title_original text NOT NULL,\n'
            '    body text NOT NULL,\n    notes text[] NOT NULL,\n    tables text[] NOT NULL' + blocks + '\n);\n\n')


def schema_sql(version, evidence=None, sources=None, release=None, blocks=None):
    sources = sources or ("'structured'::text, 'pdf_text'::text, 'ocr'::text"
                          + (", 'ocr_agent_corrected'::text" if version != 1 else ''))
    if evidence is None:
        evidence = (",\n    text_source text,\n    CONSTRAINT mapping_evidence_text_source_check CHECK ((text_source = ANY "
                    "(ARRAY['ocr'::text, 'ocr_agent_corrected'::text])))") if version != 1 else ''
    release = release or f'CHECK ((schema_version = {version}))'
    if blocks is None:
        blocks = (",\n    body_blocks jsonb,\n    CONSTRAINT control_text_body_blocks_check CHECK "
                  "((jsonb_typeof(body_blocks) = 'array'::text))") if version == 3 else ''
    return ('SET standard_conforming_strings = on;\n\n' + control_text_sql(blocks) +
            'CREATE TABLE public.mapping_evidence (\n    mapping_id bigint NOT NULL,\n    evidence text NOT NULL,\n'
            '    licensed_version_ids bigint[] NOT NULL' + evidence + '\n);\n\n'
            'CREATE TABLE public.release (\n    singleton boolean NOT NULL,\n    kind text COLLATE pg_catalog."C" NOT NULL,\n'
            '    schema_version integer NOT NULL,\n    CONSTRAINT release_kind_check CHECK ((kind = \'frameworks\'::text)),\n'
            '    CONSTRAINT release_schema_version_check ' + release + ',\n'
            '    CONSTRAINT release_singleton_check CHECK (singleton)\n);\n\n'
            'CREATE TABLE public.source_file (\n    id bigint NOT NULL,\n    text_source text NOT NULL,\n'
            '    text_complete boolean NOT NULL,\n    CONSTRAINT source_file_id_check CHECK ((id > 0)),\n'
            '    CONSTRAINT source_file_text_source_check CHECK ((text_source = ANY (ARRAY[' + sources + '])))\n);\n')


def release_sql(version, rows=None, rel=REL, versions=3, controls=1612, steps=None):
    recipes, steps = release_recipes(), steps or valid_steps(version)
    if rows is None:
        rows = [f't\tframeworks\t{version}\t' + json.dumps(recipes['retrieval'])]
    expanded = []
    for row in rows:
        columns = row.split('\t')
        if len(columns) == 4:
            columns = (columns[:2] + [rel, columns[2], str(versions), str(controls)]
                       + [json.dumps(steps[name]) for name in ('snapshot', 'parse', 'relate', 'embed')]
                       + [json.dumps(recipes[name]) for name in ('dense', 'chunk', 'lexical')] + columns[3:])
        expanded.append('\t'.join(columns))
    return ('COPY public.release (singleton, kind, rel, schema_version, version_count, control_count, snapshot_recipe, parse_recipe, relate_recipe, embed_recipe, '
            'dense_recipe, chunk_recipe, lexical_recipe, retrieval_recipe) FROM stdin;\n'
            + '\n'.join(expanded) + '\n\\.\n\n')


def fake_dump(version, schema=None, data=None, rel=REL):
    return (b'FAKE-PG-ARCHIVE\n' + (schema if schema is not None else schema_sql(version)).encode() + b'\n-- FAKE DATA --\n'
            + (data if data is not None else release_sql(version, rel=rel)).encode() + b'\n-- FAKE END --\n' + SENTINEL.encode())


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encoded(obj):
    return json.dumps(obj, sort_keys=True, ensure_ascii=False).encode()


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


def jsonl(records):
    from corpus_projection import canonical_payload
    return b''.join(canonical_payload(json.dumps(item, ensure_ascii=False).encode('utf-8')).encode('utf-8') + b'\n'
                    for item in records)


def identity_bytes(rel=REL):
    return jsonl([
        dict(kind='header', version=1, rel=rel, law_basis=dict(vn='20990101')),
        dict(kind='control', id=dict(code='fw-alpha', version='1.0', citation='A-1'), control_kind='control',
             parent=None, ordinal=1, status='active', title=dict(value='Alpha 1', terms='pending'),
             supersedes=None, amends=None,
             text=dict(title_original='Original A-1', body='Body ' + SENTINEL, notes=[], tables=[])),
        dict(kind='control', id=dict(code='fw-beta', version='1.0', citation='B-1'), control_kind='requirement',
             parent=None, ordinal=1, status='active', title=dict(value='', terms='pending'),
             supersedes=None, amends=None),
        dict(kind='edge', edge_kind='control_law', from_=dict(code='fw-beta', version='1.0', citation='B-1'),
             to=dict(country='vn', key='vn:synthetic-doc', anchor='dieu-1'), relation='related',
             source='reviewed-knowledge', resolved=True, evidence='Verified law quote.'),
        dict(kind='version', id=dict(code='fw-alpha', version='1.0'), name='Alpha', publisher='Synthetic',
             language='en', released='2099-01-01', ordinal=1, access='free', licence_kind='cc-by-4.0',
             licence_url=None, supersedes=None, amends=None),
        dict(kind='version', id=dict(code='fw-beta', version='1.0'), name='Beta', publisher='Synthetic',
             language='en', released=None, ordinal=2, access='licensed', licence_kind='proprietary',
             licence_url=None, supersedes=None, amends=None),
    ]).replace(b'"from_":', b'"from":')


def changes_bytes(rel=REL, previous=None, records=()):
    header = dict(kind='header', version=1, rel=rel, previous=previous, baseline=previous is None)
    return jsonl([header, *records])


def step(name, **parameters):
    return dict(name=name, version=2 if name == 'build' else 1, parameters=parameters)


def vector_values():
    return {item['name']: item['value'] for item in json.loads(VECTORS.read_text())['vectors']}


def step_recipe(name, version):
    cases = json.loads(VECTORS.read_text())['step_cases']
    return json.loads(next(case['recipe'] for case in cases if case['name'] == f'{name}/{version}/valid'))


def valid_steps(schema_version=2):
    snapshot, parse = (4, 8) if schema_version == 3 else (2, 5)
    versions = {'snapshot': snapshot, 'parse': parse, 'relate': 4, 'chunk': 1, 'embed': 1}
    return {name: step_recipe(name, version) for name, version in versions.items()}


def combination_cases():
    return json.loads(COMBINATIONS.read_text())


def combination_steps(case):
    snapshot, parse = min(max(case['snapshot'], 2), 4), min(max(case['parse'], 5), 8)
    steps = dict(valid_steps(), snapshot=step_recipe('snapshot', snapshot), parse=step_recipe('parse', parse))
    steps['snapshot']['version'], steps['parse']['version'] = case['snapshot'], case['parse']
    steps['parse']['parameters']['schema'] = case['record']
    return steps


def release_recipes():
    values = vector_values()
    parameters = values['step_build']['parameters']
    retrieval = parameters['retrieval_recipe']
    retrieval['status'] = 'measured'
    retrieval['abstention'].update(status='measured', threshold=0.5, calibration_sha256='c' * 64)
    return dict(dense=parameters['dense_recipe'], chunk=values['step_chunk'], lexical=parameters['lexical_recipe'],
                retrieval=retrieval)


def state(rel=REL, schema_version=2):
    from frameworks_release import SCHEMA_SHA256
    recipes, steps = release_recipes(), valid_steps(schema_version)
    row = dict(kind='frameworks', rel=rel, schema_version=schema_version, dense_recipe=recipes['dense'], chunk_recipe=recipes['chunk'],
               lexical_recipe=recipes['lexical'], retrieval_recipe=recipes['retrieval'],
               snapshot_recipe=steps['snapshot'], parse_recipe=steps['parse'], relate_recipe=steps['relate'],
               embed_recipe=steps['embed'],
               framework_count=2, version_count=3, control_count=1612, versions_sealed=True,
               built_at='2099-01-02T00:00:00+00:00', extensions=dict(vector='0.8.1', ltree='1.3'))
    identity = identity_bytes(rel)
    changes = changes_bytes(rel)
    abstention = recipes['retrieval']['abstention']
    result = dict(row=row, dump=fake_dump(schema_version, rel=rel), identity=identity, changes=changes,
                  build=dict(dump=dict(sha256='', size=0), calibration_sha256=abstention['calibration_sha256'],
                             downstream=dict(version=1, identity_sha256=digest(identity),
                                             changes_sha256=digest(changes), previous=None),
                             recipe=step('build', schema_sha256=SCHEMA_SHA256.get(schema_version),
                                         retrieval_recipe=vector_values()['step_build']['parameters']['retrieval_recipe'],
                                         **{key: copy.deepcopy(row[key]) for key in
                                            ('schema_version', 'dense_recipe', 'lexical_recipe')}),
                             retrieval_recipe=copy.deepcopy(row['retrieval_recipe']), case_counts=[], notes=SENTINEL),
                  evaluate=dict(recipe=step('evaluate', limit=8), inputs={}, outputs={}),
                  report=dict(version=1, rel=rel, quality_pass=True, previous=None, calibration_sha256=abstention['calibration_sha256'],
                              threshold=abstention['threshold'], case_counts=[], cases=[dict(question=SENTINEL)]))
    return bind(result)


def state_four():
    value = state()
    vectors = json.loads(VECTORS.read_text())['retrieval_four']
    measured = json.loads(vectors['measured_json']['valid'])
    value['build']['recipe']['version'] = 4
    value['build']['recipe']['parameters']['retrieval_recipe'] = json.loads(vectors['draft_json'])
    value['build']['retrieval_recipe'] = copy.deepcopy(measured)
    value['row']['retrieval_recipe'] = copy.deepcopy(measured)
    value['build']['calibration_sha256'] = measured['abstention']['calibration_sha256']
    value['report']['calibration_sha256'] = measured['abstention']['calibration_sha256']
    value['report']['threshold'] = measured['abstention']['threshold']
    row = 't\tframeworks\t2\t' + json.dumps(measured)
    value['dump'] = fake_dump(2, data=release_sql(2, [row]))
    return bind(value)


def bind(value):
    from frameworks_recipes import recipe_sha256
    value['build']['dump'] = dict(sha256=digest(value['dump']), size=len(value['dump']))
    downstream = value['build'].get('downstream')
    if isinstance(downstream, dict):
        downstream['identity_sha256'] = digest(value['identity'])
        downstream['changes_sha256'] = digest(value['changes'])
    report = value['report']
    report['dump_sha256'] = digest(value['dump'])
    report['build_manifest_sha256'] = digest(encoded(value['build']))
    hashes = {name: recipe_sha256(json.loads(json.dumps(value['row'][name + '_recipe']), parse_int=float))
              for name in STEPS}
    hashes['build'] = recipe_sha256(json.loads(json.dumps(value['build']['recipe']), parse_int=float))
    hashes['evaluate'] = recipe_sha256(json.loads(json.dumps(value['evaluate']['recipe']), parse_int=float))
    report['recipe_hashes'] = hashes
    return value


def link_previous(value, earlier, earlier_manifest=None, records=()):
    earlier_manifest = earlier_manifest or manifest_object(earlier)
    prev_rel = earlier['row']['rel']
    prev_identity = digest(earlier['identity'])
    prev_manifest = digest(canonical(earlier_manifest))
    value['report']['previous'] = dict(rel=prev_rel, report_sha256=report_hash(earlier))
    value['build']['downstream']['previous'] = dict(rel=prev_rel, manifest_sha256=prev_manifest,
                                                    identity_sha256=prev_identity)
    value['changes'] = changes_bytes(value['row']['rel'],
                                     previous=dict(rel=prev_rel, identity_sha256=prev_identity),
                                     records=records)
    return bind(value)


def rebind_build(value):
    value['report']['build_manifest_sha256'] = digest(encoded(value['build']))
    return value


def report_hash(value):
    return digest(encoded(value['report']))


def object_bytes(value):
    return {'frameworks.dump': value['dump'], 'build.json': encoded(value['build']),
            'evaluate.json': encoded(value['evaluate']), 'report.json': encoded(value['report']),
            'identity.jsonl': value['identity'], 'changes.jsonl': value['changes'],
            'release.json': encoded(value['row'])}


def write_run(base, value):
    for name, data in object_bytes(value).items():
        path = base / OBJECTS[name]
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)


def write_objects(directory, value):
    directory.mkdir(parents=True, exist_ok=True)
    paths = {}
    for name, data in object_bytes(value).items():
        paths[name] = directory / name
        paths[name].write_bytes(data)
    return paths


def manifest_object(value, sequence=3, commit=COMMIT, rel=None):
    row, report = value['row'], value['report']
    rel = rel or row['rel']
    previous = report['previous']['rel'] if report['previous'] else None
    data = object_bytes(value)
    return dict(kind='trachuan.corpus-release', version=1, corpus_kind='frameworks', repository='dannyota/trachuan',
                commit=commit, rel=rel, database='frameworks_' + rel, sequence=sequence, previous=previous,
                dump=dict(object=f'frameworks/{rel}/frameworks.dump', sha256=digest(value['dump']), size=len(value['dump'])),
                report=dict(sha256=digest(data['report.json']), quality_pass=True),
                build_artifact_sha256=digest(data['build.json']), schema_version=row['schema_version'],
                extensions=copy.deepcopy(row['extensions']),
                recipes=dict(dense=copy.deepcopy(row['dense_recipe']), chunk=copy.deepcopy(row['chunk_recipe']),
                             lexical=copy.deepcopy(row['lexical_recipe']), retrieval=copy.deepcopy(row['retrieval_recipe'])),
                counts=dict(versions=row['version_count'], controls=row['control_count']),
                downstream=dict(version=1, identity_sha256=value['build']['downstream']['identity_sha256'],
                                changes_sha256=value['build']['downstream']['changes_sha256']))


def publish_tag(registry, tag, manifest):
    directory = Path(registry) / tag
    directory.mkdir(parents=True, exist_ok=True)
    (directory / 'manifest.json').write_bytes(canonical(manifest))
    (directory / 'manifest.sigstore.json').write_bytes(
        b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json",'
        b'"verificationMaterial":{"certificate":{},"tlogEntries":[{}]},"messageSignature":{}}')


def calls(log):
    path = Path(log)
    return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

from contextlib import nullcontext
from decimal import InvalidOperation
import os
import re
import selectors
from pathlib import Path
import shutil
import subprocess
import time

from recipe_numbers import integer, parse_float
from recipe_spelling import recipe_json
from frameworks_recipe_shapes import check_recipe_shapes
from frameworks_recipes import parse
from frameworks_release import check_retrieval, same_json
from frameworks_release_projection import projection_sha256, release_projection, row_projection
from frameworks_steps import check_steps
from manifest import canonical

LIMIT = 16 * 1024**2
TIMEOUT = 600
COLUMNS = {'control_text': 'body_blocks', 'mapping_evidence': 'text_source', 'release': None, 'source_file': 'text_source'}
CONSTRAINTS = ('control_text_body_blocks_check', 'mapping_evidence_text_source_check', 'release_schema_version_check',
               'source_file_text_source_check')
VERSION = re.compile(r'pg_restore \(PostgreSQL\) ([0-9]+)(?:\.[0-9]+)*(?: [^\n]*)?\n?')
TEXT_SOURCES = ("CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, "
                "'ocr_agent_corrected'::text])))")
EVIDENCE_SOURCES = "CHECK ((text_source = ANY (ARRAY['ocr'::text, 'ocr_agent_corrected'::text])))"
BLOCKS = ['control_text column body_blocks jsonb false',
          "control_text constraint control_text_body_blocks_check CHECK ((jsonb_typeof(body_blocks) = 'array'::text)) true"]


def expected_facts(version):
    return [*(BLOCKS if version == 3 else ()),
            'mapping_evidence column text_source text false',
            'mapping_evidence constraint mapping_evidence_text_source_check ' + EVIDENCE_SOURCES + ' true',
            f'release constraint release_schema_version_check CHECK ((schema_version = {version})) true',
            'source_file column text_source text true',
            'source_file constraint source_file_text_source_check ' + TEXT_SOURCES + ' true']


FACTS = {version: expected_facts(version) for version in (2, 3)}


def environment():
    return {'PATH': os.environ.get('PATH', os.defpath), 'LC_ALL': 'C', 'TZ': 'UTC'}


def collect(process, clock=time.monotonic, selector=selectors.DefaultSelector):
    deadline = clock() + TIMEOUT
    chunks, size = [], 0
    with selector() as ready:
        ready.register(process.stdout, selectors.EVENT_READ)
        while True:
            remaining = deadline - clock()
            if remaining <= 0:
                raise ValueError('pg_restore timed out reading the frameworks dump')
            if not ready.select(remaining):
                continue
            chunk = os.read(process.stdout.fileno(), 65536)
            if not chunk:
                break
            size += len(chunk)
            if size > LIMIT:
                raise ValueError('frameworks dump listing exceeds size limit')
            chunks.append(chunk)
    remaining = deadline - clock()
    if remaining <= 0:
        raise ValueError('pg_restore timed out reading the frameworks dump')
    try:
        return process.wait(timeout=remaining), b''.join(chunks)
    except subprocess.TimeoutExpired:
        raise ValueError('pg_restore timed out reading the frameworks dump') from None


def run(args, dump=None):
    if isinstance(dump, (str, os.PathLike)):
        dump = Path(dump)
        if not dump.is_file():
            raise ValueError('invalid frameworks dump')
    try:
        with dump.open('rb') if dump is not None else nullcontext(subprocess.DEVNULL) as source:
            process = subprocess.Popen(args, stdin=source, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                       env=environment())
    except OSError:
        raise ValueError('pg_restore 18 or newer is required') from None
    try:
        code, data = collect(process)
    except BaseException:
        process.kill()
        process.wait()
        raise
    finally:
        process.stdout.close()
    if code != 0:
        raise ValueError('pg_restore could not read the frameworks dump')
    try:
        return data.decode()
    except UnicodeDecodeError:
        raise ValueError('invalid frameworks dump listing') from None


def program():
    path = os.environ.get('CORPUS_PG_RESTORE') or shutil.which('pg_restore')
    if not path:
        raise ValueError('pg_restore 18 or newer is required')
    found = VERSION.fullmatch(run([path, '--version']))
    if not found or int(found[1]) < 18:
        raise ValueError('pg_restore 18 or newer is required')
    return path


def schema_facts(script):
    found = []
    for table, column in COLUMNS.items():
        blocks = re.findall(r'^CREATE TABLE public\.' + table + r' \(\n(.*?)\n\);$', script, re.M | re.S)
        if len(blocks) != 1:
            raise ValueError('frameworks dump schema differs from release schema version')
        for line in blocks[0].split('\n'):
            item = line.strip().removesuffix(',')
            if column and item.startswith(column + ' '):
                kind = item.removeprefix(column + ' ')
                required = kind.endswith(' NOT NULL')
                found.append(f"{table} column {column} {kind.removesuffix(' NOT NULL')} {str(required).lower()}")
            constraint = re.fullmatch(r'CONSTRAINT ([a-z_]+) (.*)', item)
            if constraint and constraint[1] in CONSTRAINTS:
                found.append(f'{table} constraint {constraint[1]} {constraint[2]} true')
    for name in CONSTRAINTS:
        if len(re.findall(r'\b' + name + r'\b', script)) != sum(fact.split(' ')[2] == name for fact in found):
            found.append(name + ' outside table definition')
    return sorted(found)


def copy_text(raw):
    if raw == r'\N':
        raise ValueError('null frameworks dump value')
    escapes = {'\\': '\\', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v'}
    result = []
    index = 0
    while index < len(raw):
        if raw[index] != '\\':
            result.append(raw[index])
            index += 1
            continue
        index += 1
        if index >= len(raw) or raw[index] not in escapes:
            raise ValueError('invalid frameworks dump escape')
        result.append(escapes[raw[index]])
        index += 1
    return ''.join(result)


def check_row(script, version, retrieval, expected_row=None):
    copies = re.findall(r'^COPY public\.release \(([a-z_, ]+)\) FROM stdin;\n(.*?)\n\\\.$', script, re.M | re.S)
    if len(copies) != 1:
        raise ValueError('frameworks dump release row differs from release schema version')
    columns, rows = copies[0][0].split(', '), copies[0][1].split('\n')
    if columns.count('retrieval_recipe') != 1:
        raise ValueError('frameworks dump retrieval recipe differs from release row')
    values = rows[0].split('\t')
    required = ('singleton', 'kind', 'rel', 'schema_version', 'version_count', 'control_count')
    if len(rows) != 1 or any(columns.count(field) != 1 for field in required) or len(values) != len(columns):
        raise ValueError('frameworks dump release row differs from release schema version')
    if values[columns.index('singleton')] != 't':
        raise ValueError('frameworks dump release row differs from release schema version')
    value = values[columns.index('schema_version')]
    if value != str(version):
        raise ValueError('frameworks dump release row differs from release schema version')
    try:
        kind = copy_text(values[columns.index('kind')])
        rel = copy_text(values[columns.index('rel')])
        raw_counts = [values[columns.index(name)] for name in ('version_count', 'control_count')]
        if any(re.fullmatch(r'[0-9]{1,19}', count) is None for count in raw_counts):
            raise ValueError('invalid count')
        counts = [int(count) for count in raw_counts]
        if any(not integer(count) or count < 0 for count in counts):
            raise ValueError('invalid count')
    except ValueError:
        raise ValueError('frameworks dump release row differs from release schema version') from None
    steps, plain = {}, True
    for name in ('snapshot', 'parse', 'relate', 'chunk', 'embed'):
        column = name + '_recipe'
        if columns.count(column) != 1:
            raise ValueError('frameworks dump step recipe fields missing')
        raw = values[columns.index(column)]
        try:
            decoded = copy_text(raw)
            plain = recipe_json(decoded, name) and plain
            steps[name] = parse(decoded.encode(), parse_float=parse_float)
        except (ValueError, InvalidOperation):
            raise ValueError('invalid frameworks dump step recipe') from None
    try:
        check_steps(steps, version)
    except ValueError:
        raise ValueError('invalid frameworks dump step recipe') from None
    if expected_row is not None:
        expected_steps = {name: expected_row[name + '_recipe'] for name in ('snapshot', 'parse', 'relate', 'chunk', 'embed')}
        expected = parse(canonical(expected_steps), parse_float=parse_float)
        if not same_json(steps, expected):
            raise ValueError('frameworks dump step recipe differs from release row')
    message = 'frameworks dump retrieval recipe differs from release row'
    recipes, exact_recipes, raw_recipes = {}, {}, {}
    for name in ('dense', 'chunk', 'lexical', 'retrieval'):
        column = name + '_recipe'
        if columns.count(column) != 1:
            raise ValueError(message if name == 'retrieval' else 'frameworks dump recipe fields missing')
        raw = values[columns.index(column)]
        try:
            decoded = copy_text(raw)
            plain = recipe_json(decoded, name) and plain
            raw_recipes[name] = decoded
            exact_recipes[name] = parse(decoded.encode(), parse_float=parse_float)
        except (ValueError, InvalidOperation):
            raise ValueError(message if name == 'retrieval' else 'invalid frameworks dump recipe') from None
    try:
        check_recipe_shapes(exact_recipes)
        check_retrieval(exact_recipes['retrieval'], retrieval['version'], True)
    except ValueError:
        raise ValueError(message) from None
    if not same_json(exact_recipes['retrieval'], retrieval):
        raise ValueError(message)
    if expected_row is not None:
        actual = release_projection(kind, rel, version, counts[0], counts[1], exact_recipes)
        expected = parse(canonical(row_projection(expected_row)), parse_float=parse_float)
        if not same_json(actual, expected):
            raise ValueError('frameworks dump release row differs from export')
    if not plain:
        return None, False
    recipes = {name: parse(raw.encode()) for name, raw in raw_recipes.items()}
    projection = release_projection(kind, rel, version, counts[0], counts[1], recipes)
    return projection_sha256(projection), True


def check_dump(path, version, retrieval, expected_row=None):
    if type(version) is not int or version not in FACTS:
        raise ValueError('unsupported frameworks schema version')
    restore = program()
    if schema_facts(run([restore, '--schema-only', '--file=-'], path)) != FACTS[version]:
        raise ValueError('frameworks dump schema differs from release schema version')
    return check_row(run([restore, '--data-only', '--table=release', '--file=-'], path), version, retrieval, expected_row)

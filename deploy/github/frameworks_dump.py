import os
import re
import selectors
from pathlib import Path
import shutil
import subprocess
import time

LIMIT = 16 * 1024**2
TIMEOUT = 600
TABLES = ('mapping_evidence', 'release', 'source_file')
CONSTRAINTS = ('mapping_evidence_text_source_check', 'release_schema_version_check', 'source_file_text_source_check')
VERSION = re.compile(r'pg_restore \(PostgreSQL\) ([0-9]+)(?:\.[0-9]+)*(?: [^\n]*)?\n?')
TEXT_SOURCES_1 = "CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text])))"
TEXT_SOURCES_2 = ("CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, "
                  "'ocr_agent_corrected'::text])))")
EVIDENCE_SOURCES = "CHECK ((text_source = ANY (ARRAY['ocr'::text, 'ocr_agent_corrected'::text])))"
FACTS = {
    1: ['release constraint release_schema_version_check CHECK ((schema_version = 1)) true',
        'source_file column text_source text true',
        'source_file constraint source_file_text_source_check ' + TEXT_SOURCES_1 + ' true'],
    2: ['mapping_evidence column text_source text false',
        'mapping_evidence constraint mapping_evidence_text_source_check ' + EVIDENCE_SOURCES + ' true',
        'release constraint release_schema_version_check CHECK ((schema_version = 2)) true',
        'source_file column text_source text true',
        'source_file constraint source_file_text_source_check ' + TEXT_SOURCES_2 + ' true'],
}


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
    if dump is not None:
        try:
            path = Path(dump).resolve(strict=True)
        except OSError:
            raise ValueError('invalid frameworks dump') from None
        if not path.is_file():
            raise ValueError('invalid frameworks dump')
        args = [*args, str(path)]
    try:
        process = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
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
    for table in TABLES:
        blocks = re.findall(r'^CREATE TABLE public\.' + table + r' \(\n(.*?)\n\);$', script, re.M | re.S)
        if len(blocks) != 1:
            raise ValueError('frameworks dump schema differs from release schema version')
        for line in blocks[0].split('\n'):
            item = line.strip().removesuffix(',')
            if item.startswith('text_source '):
                kind = item.removeprefix('text_source ')
                required = kind.endswith(' NOT NULL')
                found.append(f"{table} column text_source {kind.removesuffix(' NOT NULL')} {str(required).lower()}")
            constraint = re.fullmatch(r'CONSTRAINT ([a-z_]+) (.*)', item)
            if constraint and constraint[1] in CONSTRAINTS:
                found.append(f'{table} constraint {constraint[1]} {constraint[2]} true')
    for name in CONSTRAINTS:
        if len(re.findall(r'\b' + name + r'\b', script)) != sum(fact.split(' ')[2] == name for fact in found):
            found.append(name + ' outside table definition')
    return sorted(found)


def row_version(script):
    copies = re.findall(r'^COPY public\.release \(([a-z_, ]+)\) FROM stdin;\n(.*?)\n\\\.$', script, re.M | re.S)
    if len(copies) != 1:
        raise ValueError('frameworks dump release row differs from release schema version')
    columns, rows = copies[0][0].split(', '), copies[0][1].split('\n')
    values = rows[0].split('\t')
    if len(rows) != 1 or columns.count('schema_version') != 1 or len(values) != len(columns):
        raise ValueError('frameworks dump release row differs from release schema version')
    value = values[columns.index('schema_version')]
    if not re.fullmatch(r'[1-9][0-9]{0,8}', value):
        raise ValueError('frameworks dump release row differs from release schema version')
    return int(value)


def check_dump(path, version):
    if version not in FACTS:
        raise ValueError('unsupported frameworks schema version')
    restore = program()
    if schema_facts(run([restore, '--schema-only', '--file=-'], path)) != FACTS[version]:
        raise ValueError('frameworks dump schema differs from release schema version')
    if row_version(run([restore, '--data-only', '--table=release', '--file=-'], path)) != version:
        raise ValueError('frameworks dump release row differs from release schema version')

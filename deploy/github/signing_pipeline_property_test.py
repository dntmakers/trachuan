from repositories_test_support import enable_dual_policy as setUpModule

from contextlib import redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import corpus_manifest
from corpus_dump import check_row
from corpus_manifest import read_manifest
from corpus_test_support import save_fixture, write_fixture
from frameworks_dump import check_row as check_frameworks_row
from frameworks_publish import prepare as prepare_frameworks
from frameworks_test_support import (COMMIT, REL, bind, fake_dump, release_sql, report_hash, state,
                                     use_fake_pg_restore, write_objects)
from frameworks_verified import verify as verify_frameworks
from manifest import canonical
from recipe_numbers import signing_number
from recipe_spelling import recipe_json


VECTORS = Path(__file__).parent / 'testdata/law-signing-spelling-vectors.json'
NAMES = ('dense', 'chunk', 'lexical', 'retrieval')


def raw_recipe(value):
    return json.dumps(value, ensure_ascii=False, separators=(',', ':'))


def law_fixture(path, kind, token):
    row, report = write_fixture(path)
    number = json.loads(token)
    if kind == 'integer':
        row['dense_recipe']['dimensions'] = number
        for name in ('query', 'document'):
            row['dense_recipe'][name]['dimensions'] = number
            raw = raw_recipe(row['dense_recipe'][name])
            row['recipe_hash_inputs'][name] = raw
            digest = hashlib.sha256(raw.encode()).hexdigest()
            row['dense_recipe'][name + '_hash'] = report['recipes'][name] = digest
    elif kind == 'float':
        row['retrieval_recipe']['abstention']['threshold'] = number
        report['retrieval_recipe']['abstention']['threshold'] = number
        raw = raw_recipe(row['retrieval_recipe'])
        row['recipe_hash_inputs']['retrieval'] = raw
        report['recipes']['retrieval'] = hashlib.sha256(raw.encode()).hexdigest()
    else:
        row['chunk_recipe']['probe'] = number
        raw = raw_recipe(row['chunk_recipe'])
        row['recipe_hash_inputs']['chunk'] = raw
        report['recipes']['chunk'] = hashlib.sha256(raw.encode()).hexdigest()
    save_fixture(path, row, report)
    return row, report


def dump_script(row):
    columns = ['singleton', 'country', 'rel', 'schema_version'] + [name + '_recipe' for name in NAMES]
    values = ['t', row['country'], row['rel'], str(row['schema_version'])]
    values += [raw_recipe(row[name + '_recipe']) for name in NAMES]
    return 'COPY public.release (' + ', '.join(columns) + ') FROM stdin;\n' + '\t'.join(values) + '\n\\.\n'


class SigningPipelinePropertyTest(unittest.TestCase):
    def test_law_supported_values_survive_dump_export_report_and_manifest(self):
        cases = json.loads(VECTORS.read_bytes())
        pipeline, writer = set(), set()
        for case in cases:
            name, token, kind = case['name'], case['token'], case['kind']
            with self.subTest(name=name), tempfile.TemporaryDirectory() as temporary:
                path = Path(temporary)
                if case['signable']:
                    row, report = law_fixture(path, kind, token)
                    projection = dict(country=row['country'], rel=row['rel'], schema_version=row['schema_version'],
                                      recipes={name: row[name + '_recipe'] for name in NAMES})
                    digest, valid = check_row(dump_script(row), projection)
                    self.assertTrue(valid)
                    self.assertIsNotNone(digest)
                    env = dict(GITHUB_REF='refs/heads/main', GITHUB_SHA='a' * 40, GITHUB_RUN_NUMBER='1',
                               VERIFIED_DUMP_SHA256=report['dump_sha256'], VERIFIED_ROW_SHA256=digest,
                               VERIFIED_RECIPES_PLAIN='1',
                               REPORT_SHA256=hashlib.sha256((path / 'report.json').read_bytes()).hexdigest(),
                               RELEASE_SHA256=hashlib.sha256((path / 'release.json').read_bytes()).hexdigest())
                    argv = ['corpus_manifest.py', 'create', 'vn', row['rel'], str(path), str(path / 'report.json')]
                    with patch.dict(os.environ, env), patch.object(sys, 'argv', argv), \
                            patch('corpus_manifest.workflow', return_value='dannyota/trachuan'), \
                            patch('corpus_manifest.validate_authorized'), \
                            patch('corpus_registry.existing_release', return_value=None), \
                            patch('corpus_previous.check_remote', return_value=None), redirect_stdout(io.StringIO()):
                        corpus_manifest.main()
                    data = (path / 'manifest.json').read_bytes()
                    manifest = read_manifest(data)
                    expected = canonical(projection['recipes'])
                    self.assertEqual(canonical(manifest['recipes']), expected)
                    marker = {'integer': b'"dimensions":', 'float': b'"threshold":', 'opaque': b'"probe":'}[kind]
                    self.assertIn(marker + token.encode(), expected)
                    pipeline.add(name)
                else:
                    if kind == 'float':
                        raw = '{"abstention":{"threshold":' + token + '}}'
                        recipe_kind = 'retrieval'
                    else:
                        raw = '{"probe":' + token + '}'
                        recipe_kind = 'chunk'
                    try:
                        allowed = recipe_json(raw, recipe_kind)
                    except (ValueError, TypeError):
                        allowed = False
                    if not allowed:
                        row, _ = write_fixture(path)
                        if kind == 'float':
                            original = '"threshold":' + raw_recipe(row['retrieval_recipe']['abstention']['threshold'])
                            altered = '"threshold":' + token
                        elif kind == 'integer':
                            original, altered = '"dimensions":128', '"dimensions":' + token
                        else:
                            original, altered = '{"version":1}', raw
                        script = dump_script(row)
                        self.assertIn(original, script)
                        try:
                            digest, valid = check_row(script.replace(original, altered, 1), None)
                        except (ValueError, TypeError):
                            digest, valid = None, False
                        self.assertFalse(valid)
                        self.assertIsNone(digest)
                        self.assertFalse((path / 'manifest.json').exists())
                        pipeline.add(name)
                    else:
                        writer.add(name)
        self.assertEqual(pipeline | writer, {case['name'] for case in cases})
        self.assertFalse(pipeline & writer)

    def test_frameworks_supported_values_survive_the_signing_pipeline(self):
        cases = json.loads(VECTORS.read_bytes())
        pipeline, writer = set(), set()
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            use_fake_pg_restore(self, root / 'bin')
            for index, case in enumerate(cases):
                token, kind = case['token'], case['kind']
                try:
                    value = json.loads(token)
                except ValueError:
                    writer.add(case['name'])
                    continue
                eligible = (kind == 'float' and -1 <= value <= 2 or kind == 'integer' and value == 1)
                if not eligible:
                    writer.add(case['name'])
                    continue
                with self.subTest(name=case['name']):
                    item = state()
                    if kind == 'float':
                        item['row']['retrieval_recipe']['abstention']['threshold'] = value
                        item['build']['retrieval_recipe']['abstention']['threshold'] = value
                        item['report']['threshold'] = value
                    retrieval = item['row']['retrieval_recipe']
                    retrieval_raw = json.dumps(retrieval)
                    script = release_sql(2, ['t\tframeworks\t2\t' + retrieval_raw])
                    if kind == 'float':
                        original = '"threshold": ' + json.dumps(value)
                        self.assertIn(original, retrieval_raw)
                        changed = retrieval_raw.replace(original, '"threshold": ' + token, 1)
                        self.assertEqual(script.count(retrieval_raw), 1)
                        script = script.replace(retrieval_raw, changed, 1)
                    else:
                        chunk_raw = json.dumps(item['row']['chunk_recipe'])
                        self.assertEqual(script.count(chunk_raw), 1)
                        self.assertIn('"version": 1', chunk_raw)
                        script = script.replace(chunk_raw, chunk_raw.replace('"version": 1', '"version": ' + token, 1), 1)
                    item['dump'] = fake_dump(2, data=script)
                    bind(item)
                    directory = root / str(index)
                    paths = write_objects(directory / 'objects', item)
                    if case['signable']:
                        receipt = dict(line.split('=', 1) for line in verify_frameworks(REL, report_hash(item), directory / 'objects').splitlines())
                        env = dict(VERIFIED_DUMP_SHA256=receipt['dump_sha256'], VERIFIED_SCHEMA_VERSION=receipt['schema_version'],
                                   VERIFIED_ROW_SHA256=receipt['row_sha256'], VERIFIED_RECIPES_PLAIN=receipt['recipes_plain'])
                        with patch.dict('os.environ', env), patch('frameworks_publish.tagged_release', return_value=None), \
                                patch('frameworks_publish.require_signed'):
                            sign = prepare_frameworks(REL, report_hash(item), directory, 'refs/heads/main', COMMIT, 1,
                                                      'dannyota/trachuan')
                        data = (sign / 'manifest.json').read_bytes()
                        obj = json.loads(data)
                        selected = obj['recipes']['retrieval' if kind == 'float' else 'chunk']
                        marker = b'"threshold":' if kind == 'float' else b'"version":'
                        self.assertIn(marker + token.encode(), canonical(selected))
                    else:
                        try:
                            digest, allowed = check_frameworks_row(script, 2, retrieval)
                        except ValueError:
                            digest, allowed = None, False
                        self.assertFalse(allowed)
                        self.assertIsNone(digest)
                        self.assertFalse((directory / 'sign' / 'manifest.json').exists())
                    pipeline.add(case['name'])
        self.assertEqual(pipeline | writer, {case['name'] for case in cases})
        self.assertFalse(pipeline & writer)

    def test_canonical_writer_covers_every_vector(self):
        cases = json.loads(VECTORS.read_bytes())
        seen = set()
        for case in cases:
            token, kind = case['token'], case['kind']
            with self.subTest(name=case['name']):
                gate = signing_number(token, kind)
                try:
                    number = json.loads(token)
                    matches = canonical({'value': number}) == ('{"value":' + token + '}').encode()
                except (ValueError, OverflowError):
                    matches = False
                if case['signable']:
                    self.assertTrue(gate and matches)
                else:
                    self.assertFalse(gate and matches)
                seen.add(case['name'])
        self.assertEqual(seen, {case['name'] for case in cases})

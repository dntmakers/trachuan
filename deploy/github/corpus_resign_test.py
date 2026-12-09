from repositories_test_support import enable_dual_policy as setUpModule

import hashlib
import io
import json
import os
from contextlib import redirect_stdout
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import corpus_production
import corpus_resign
from corpus_manifest import manifest_fields as checked_manifest_fields
from manifest import canonical
from corpus_test_support import add_heading_build, create_without_warning_check as create, digest, write_fixture

PREVIOUS, REL = '20990101_1', '20990102_1'
EXEMPT = {'commit', 'sequence', 'heading_review'}
FULL_MANIFEST_FIELDS = {'kind', 'version', 'repository', 'commit', 'country', 'rel', 'database', 'sequence',
                        'previous', 'dump', 'report', 'build_artifact_sha256', 'schema_version', 'extensions',
                        'recipes', 'heading_evidence', 'heading_review', 'evidence'}
COMMIT = 'e' * 40
CHANNEL = 'ghcr.io/dannyota/trachuan-corpus-release'


def manifest_fields(*args):
    with patch('corpus_manifest.validate_authorized'):
        return checked_manifest_fields(*args)


def reviews(path, **review):
    entry = dict(release=REL, projection=1, scan_sha256='c' * 64, exclusions_sha256='d' * 64,
                 reviewer='coordinator', date='2099-01-02') | review
    path.write_text(json.dumps([entry]))
    return path


def full_manifest(path):
    path.mkdir(parents=True, exist_ok=True)
    row, report = write_fixture(path)
    add_heading_build(path, row, report)
    data = create('dannyota/trachuan', 'a' * 40, 7, 'vn', REL, path, path / 'report.json',
                  heading_reviews_path=reviews(path / 'reviews.yaml'))
    return row, json.loads(data)


def save_source(directory, signed, bundle=b'{"bundle":true}'):
    source = directory / 'resign-source'
    source.mkdir(parents=True, mode=0o700)
    (source / 'manifest.json').write_bytes(canonical(signed))
    (source / 'manifest.sigstore.json').write_bytes(bundle)
    return source


class SignedFieldsTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        self.row, self.full = full_manifest(self.path)

    def resigned(self, signed=None, review_path=None):
        return json.loads(corpus_resign.resigned(signed or self.full, COMMIT, 12,
                                                 review_path or reviews(self.path / 'new-reviews.yaml', reviewer='owner')))

    def test_exempt_set_is_exactly_the_three_fields(self):
        self.assertEqual(corpus_resign.MAY_CHANGE, EXEMPT)

    def test_full_manifest_holds_every_field(self):
        self.assertEqual(set(self.full), FULL_MANIFEST_FIELDS)

    def test_every_field_outside_the_exempt_set_is_copied_with_its_presence(self):
        new = self.resigned()
        self.assertEqual(set(new), set(self.full))
        for field in set(self.full) - EXEMPT:
            with self.subTest(field=field):
                self.assertEqual(canonical(new[field]), canonical(self.full[field]))
        self.assertEqual((new['commit'], new['sequence'], new['heading_review']['reviewer']), (COMMIT, 12, 'owner'))
        without = {key: value for key, value in self.full.items() if key != 'evidence'}
        self.assertNotIn('evidence', self.resigned(without))

    def test_heading_review_comes_only_from_the_repository_file(self):
        empty = self.path / 'empty.yaml'
        empty.write_text('')
        self.assertNotIn('heading_review', self.resigned(review_path=empty))
        other = reviews(self.path / 'other.yaml', release='20990103_1')
        self.assertNotIn('heading_review', self.resigned(review_path=other))
        unsigned = {key: value for key, value in self.full.items() if key != 'heading_review'}
        self.assertEqual(self.resigned(unsigned)['heading_review']['reviewer'], 'owner')

    def test_output_is_canonical_and_validated(self):
        data = corpus_resign.resigned(self.full, COMMIT, 12, reviews(self.path / 'r.yaml'))
        self.assertEqual(canonical(json.loads(data)), data)
        with patch('corpus_resign.validate_manifest', side_effect=ValueError('invalid manifest')), \
                self.assertRaisesRegex(ValueError, 'invalid manifest'):
            corpus_resign.resigned(self.full, COMMIT, 12, reviews(self.path / 'r.yaml'))
        for commit, sequence in (('E' * 40, 12), ('e' * 39, 12), (COMMIT, 0), (COMMIT, -1), (COMMIT, '12'), (COMMIT, True)):
            with self.subTest(commit=commit, sequence=sequence), self.assertRaises(ValueError):
                corpus_resign.resigned(self.full, commit, sequence, reviews(self.path / 'r.yaml'))

    def test_report_and_storage_inputs_are_never_read(self):
        for name in ('report.json', 'release.json', 'corpus.dump', 'MANIFEST.sha256', 'build.json', 'findings.json'):
            (self.path / name).unlink(missing_ok=True)
        with patch('corpus_manifest.validated_inputs', side_effect=AssertionError('rebuilt')):
            self.assertEqual(self.resigned()['report'], self.full['report'])

    def test_manifest_fields_match_the_golden_contract(self):
        files = {name: digest((self.path / name).read_bytes()) for name in ('corpus.dump', 'MANIFEST.sha256', 'report.json')}
        expected = dict(kind='trachuan.corpus-release', version=1, repository='dannyota/trachuan', commit='f' * 40,
                        country='vn', rel='20990102_1', database='corpus_vn_20990102_1', sequence=9,
                        previous='20990101_1',
                        dump=dict(object='vn/20990102_1/corpus.dump', sha256=files['corpus.dump'], size=22),
                        report=dict(sha256=files['report.json'], quality_pass=True),
                        build_artifact_sha256=files['MANIFEST.sha256'], schema_version=8,
                        extensions=dict(vector='0.8.1', ltree='1.3'),
                        recipes=dict(dense=self.row['dense_recipe'], chunk=self.row['chunk_recipe'],
                                     lexical=self.row['lexical_recipe'], retrieval=self.row['retrieval_recipe']),
                        heading_evidence=dict(projection=1, scan_sha256='a' * 64, exclusions_sha256='b' * 64),
                        evidence=dict(findings_sha256=digest((self.path / 'findings.json').read_bytes()),
                                      identity_sha256=digest((self.path / 'identity.jsonl').read_bytes()),
                                      changes_sha256=digest((self.path / 'changes.jsonl').read_bytes())))
        actual = manifest_fields('dannyota/trachuan', 'f' * 40, 9, 'vn', REL, self.path, self.path / 'report.json')
        self.assertEqual(canonical(actual), canonical(expected))
        self.assertEqual(canonical(actual), (Path(__file__).parent / 'testdata/schema-eight-manifest.json').read_bytes())
        self.assertEqual(actual, expected, 'a derived manifest field changed: change the manifest readers and '
                                           'the corpus signing design with it')


class VerifiedSourceTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        _, self.signed = full_manifest(self.path / 'build')
        self.run_dir = self.path / 'run'
        self.source = save_source(self.run_dir, self.signed)

    def verified(self, country='vn', rel=REL, report=None, verify_error=None):
        seen = []

        def verify(path, bundle, repository, workflow, ref, commit):
            seen.append((Path(path).read_bytes(), Path(bundle).read_bytes(), repository, workflow, ref, commit))
            if verify_error is not None:
                raise verify_error

        with patch('corpus_resign.verify', side_effect=verify), \
                patch('corpus_registry.repository_tags', side_effect=AssertionError('tag resolved again')):
            result = corpus_resign.verified_source(self.run_dir, country, rel, report or self.signed['report']['sha256'])
        return result, seen

    def test_saved_bytes_are_verified_with_the_signing_identity(self):
        result, seen = self.verified()
        self.assertEqual(result, self.signed)
        self.assertEqual(seen, [(canonical(self.signed), b'{"bundle":true}', 'dannyota/trachuan', 'corpus-release.yml',
                                 'refs/heads/main', 'a' * 40)])

    def test_unverifiable_signature_refuses(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.verified(verify_error=subprocess.CalledProcessError(1, ['cosign']))

    def test_request_pins_must_match_the_verified_manifest(self):
        for kwargs in (dict(rel='20990102_2'), dict(country='us'), dict(report='0' * 64), dict(report='E' * 64),
                       dict(report=self.signed['report']['sha256'] + '\n'), dict(rel='../x')):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                self.verified(**kwargs)

    def test_missing_symlinked_or_oversized_source_refuses(self):
        manifest = self.source / 'manifest.json'
        real = self.path / 'real.json'
        real.write_bytes(manifest.read_bytes())
        manifest.unlink()
        with self.assertRaises((OSError, ValueError)):
            self.verified()
        manifest.symlink_to(real)
        with self.assertRaises((OSError, ValueError)):
            self.verified()
        manifest.unlink()
        manifest.write_bytes(b' ' * (1024 * 1024 + 1))
        with self.assertRaises(ValueError):
            self.verified()
        manifest.write_bytes(real.read_bytes())
        (self.source / 'manifest.sigstore.json').write_bytes(b' ' * (2 * 1024 * 1024 + 1))
        with self.assertRaises(ValueError):
            self.verified()

    def test_unsupported_or_noncanonical_manifest_refuses_before_verification(self):
        variants = [canonical(self.signed | change) for change in
                    (dict(schema_version=3), dict(schema_version=99), dict(recovery={}), dict(sequence=0))]
        for data in variants + [json.dumps(self.signed, indent=1).encode()]:
            (self.source / 'manifest.json').write_bytes(data)
            with self.subTest(data=data[:40]), patch('corpus_resign.verify') as verify, self.assertRaises(ValueError):
                corpus_resign.verified_source(self.run_dir, 'vn', REL, self.signed['report']['sha256'])
            verify.assert_not_called()


class PublishResignTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        _, self.signed = full_manifest(self.path / 'build')
        self.signed['sequence'] = 7
        self.run_dir = self.path / 'run'
        self.run_dir.mkdir()
        self.current = self.signed | {'rel': '20990103_1', 'database': 'corpus_vn_20990103_1', 'sequence': 9,
                                      'previous': REL}
        self.reviews = reviews(self.path / 'reviews.yaml', reviewer='owner')

    def fake_published(self, data, *args):
        from corpus_sealed import PublishedArtifact
        digest = hashlib.sha256(data).hexdigest()
        return PublishedArtifact(artifact_digest='sha256:' + digest, manifest_sha256=digest, bundle_sha256='f' * 64)

    def publish(self, signed=None, current=None, sequence=12, published_error=None):
        with patch('corpus_sealed.publish_sealed', side_effect=published_error or self.fake_published) as sealed, \
                patch('corpus_sealed.require_tag_digest') as tag_check, \
                patch('corpus_sealed.advance_production_tag') as advance, \
                patch('corpus_resign.production', return_value=self.current if current is None else current) as production, \
                redirect_stdout(io.StringIO()):
            corpus_resign.publish_resign(signed or self.signed, COMMIT, sequence, self.run_dir, 'refs/heads/main',
                                         'dannyota/trachuan', heading_reviews_path=self.reviews)
        digest = 'sha256:' + hashlib.sha256(sealed.call_args.args[0]).hexdigest()
        tag_check.assert_called_once_with(CHANNEL, 'vn-' + REL, digest)
        return sealed, advance, production

    def assert_refused(self, signed=None, production=None, ref='refs/heads/main', repository='dannyota/trachuan'):
        with patch('corpus_sealed.publish_sealed') as sealed, patch('corpus_sealed.advance_production_tag') as advance, \
                patch('corpus_sealed.require_tag_digest') as tag_check, \
                patch('corpus_resign.production', **(production or dict(return_value=self.current))), \
                self.assertRaises((ValueError, subprocess.CalledProcessError)):
            corpus_resign.publish_resign(signed or self.signed, COMMIT, 12, self.run_dir, ref, repository,
                                         heading_reviews_path=self.reviews)
        sealed.assert_not_called()
        tag_check.assert_not_called()
        advance.assert_not_called()

    def test_rollback_publishes_the_copy_through_the_sealed_handoff_and_moves_production_by_digest(self):
        sealed, advance, production = self.publish()
        self.assertEqual(production.call_args.args[:2], ('dannyota/trachuan', 'vn'))
        data = sealed.call_args.args[0]
        self.assertEqual(sealed.call_args.args[1:], (CHANNEL, 'vn-' + REL, 'dannyota/trachuan', 'refs/heads/main', COMMIT))
        new = json.loads(data)
        self.assertEqual(canonical(new), data)
        self.assertEqual({key: value for key, value in new.items() if key not in EXEMPT},
                         {key: value for key, value in self.signed.items() if key not in EXEMPT})
        self.assertEqual((new['commit'], new['sequence'], new['heading_review']['reviewer']), (COMMIT, 12, 'owner'))
        advance.assert_called_once_with(CHANNEL, 'sha256:' + hashlib.sha256(data).hexdigest(), 'vn')

    def test_sequence_not_above_production_publishes_without_moving_production(self):
        for sequence in (9, 8):
            with self.subTest(sequence=sequence):
                sealed, advance, _ = self.publish(sequence=sequence)
                sealed.assert_called_once()
                advance.assert_not_called()

    def test_failed_handoff_or_read_back_never_moves_production(self):
        for error in (ValueError('published OCI manifest digest mismatch'),
                      ValueError('published OCI layer digest or metadata mismatch for manifest.json'),
                      ValueError('Linux sealed descriptors are required for corpus signing'),
                      subprocess.CalledProcessError(1, ['cosign'])):
            with self.subTest(error=error), patch('corpus_sealed.publish_sealed', side_effect=error), \
                    patch('corpus_sealed.require_tag_digest') as tag_check, \
                    patch('corpus_sealed.advance_production_tag') as advance, \
                    patch('corpus_resign.production', return_value=self.current), self.assertRaises(type(error)):
                corpus_resign.publish_resign(self.signed, COMMIT, 12, self.run_dir, 'refs/heads/main',
                                             'dannyota/trachuan', heading_reviews_path=self.reviews)
            tag_check.assert_not_called()
            advance.assert_not_called()

    def test_release_ahead_of_production_must_follow_it(self):
        ahead = self.signed | {'sequence': 10}
        self.assert_refused(signed=ahead)
        follows = self.current | {'rel': PREVIOUS, 'database': 'corpus_vn_' + PREVIOUS, 'sequence': 9}
        _, advance, _ = self.publish(signed=ahead, current=follows)
        advance.assert_called_once()

    def test_retry_of_the_production_release_moves_production_to_the_new_signature(self):
        _, advance, _ = self.publish(current=self.signed)
        advance.assert_called_once()

    def test_missing_or_unverified_production_never_signs(self):
        self.assert_refused(production=dict(return_value=None))
        self.assert_refused(production=dict(side_effect=subprocess.CalledProcessError(1, ['cosign'])))

    def test_other_repository_or_ref_never_signs(self):
        self.assert_refused(repository='dntmakers/trachuan')
        self.assert_refused(repository='attacker/trachuan')
        self.assert_refused(ref='refs/heads/other')

    def test_main_reads_the_workflow_identity_and_the_saved_source(self):
        save_source(self.run_dir, self.signed)
        env = dict(GITHUB_REF='refs/heads/main', GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='12',
                   GITHUB_REPOSITORY='dannyota/trachuan')
        argv = ['corpus_resign.py', 'vn', REL, self.signed['report']['sha256'], str(self.run_dir)]
        with patch.dict(os.environ, env), patch('sys.argv', argv), patch('corpus_resign.verify') as verify, \
                patch('corpus_resign.publish_resign') as publish:
            corpus_resign.main()
        self.assertEqual(verify.call_args.args[2:], ('dannyota/trachuan', 'corpus-release.yml', 'refs/heads/main', 'a' * 40))
        self.assertEqual(publish.call_args.args, (self.signed, COMMIT, 12, self.run_dir, 'refs/heads/main',
                                                  'dannyota/trachuan'))
        with patch.dict(os.environ, env | dict(GITHUB_REF='refs/heads/other')), patch('sys.argv', argv), \
                patch('corpus_resign.verify') as verify, patch('corpus_resign.publish_resign') as publish, \
                self.assertRaisesRegex(ValueError, 'main'):
            corpus_resign.main()
        verify.assert_not_called()
        publish.assert_not_called()


class ResignCheckTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        _, self.signed = full_manifest(self.path)

    def run_check(self, *extra):
        output = io.StringIO()
        argv = ['corpus_production.py', 'resign-check', 'vn', REL, *extra, '--repository', 'dannyota/trachuan']
        with patch('sys.argv', argv), redirect_stdout(output), patch.dict(os.environ), \
                patch('local_verifier.local_verifier', return_value=lambda *args: None), \
                patch('corpus_manifest.validated_inputs', side_effect=AssertionError('rebuilt')), \
                patch('corpus_manifest.manifest_fields', side_effect=AssertionError('rebuilt')), \
                patch('corpus_manifest.FixtureHistory', side_effect=AssertionError('history read')), \
                patch('corpus_production.existing_release', return_value=self.signed) as existing:
            os.environ.pop('GITHUB_REPOSITORY', None)
            corpus_production.main()
        self.assertEqual(existing.call_args.args[:3], ('dannyota/trachuan', 'vn', REL))
        return output.getvalue()

    def test_prints_only_the_dispatch_of_the_verified_manifest(self):
        self.signed['report']['sha256'] = 'f' * 64
        self.assertEqual(self.run_check(), 'gh workflow run corpus-release.yml --repo dannyota/trachuan --ref main '
                                           f'-f country=vn -f rel={REL} -f report_sha256={"f" * 64}\n')

    def test_an_upload_directory_is_refused(self):
        with redirect_stdout(io.StringIO()), patch('sys.stderr', io.StringIO()), self.assertRaises(SystemExit) as stop:
            self.run_check(str(self.path))
        self.assertEqual(stop.exception.code, 2)

    def test_missing_signed_manifest_refuses(self):
        self.signed = None
        with self.assertRaisesRegex(ValueError, 'no signed manifest'):
            self.run_check()


if __name__ == '__main__':
    unittest.main()

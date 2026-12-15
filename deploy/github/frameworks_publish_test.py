from repositories_test_support import enable_dual_policy as setUpModule

import contextlib
import importlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from frameworks_test_support import (COMMIT, PREVIOUS, REL, SENTINEL, bind, calls, canonical, digest, install_fakes,
                                     link_previous, manifest_object, object_bytes, publish_tag, rebind_build,
                                     report_hash, state, state_four, write_objects)

MAIN = 'refs/heads/main'
REPOSITORY = 'ghcr.io/dannyota/trachuan-corpus-release'


class FrameworksPublishTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_publish')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        install_fakes(self.path / 'bin')
        self.registry = self.path / 'registry'
        self.registry.mkdir()
        self.log = self.path / 'calls.jsonl'
        self.directory = self.path / 'release'
        self.directory.mkdir()
        self.value = state()
        write_objects(self.directory / 'objects', self.value)
        patcher = patch.dict(os.environ, dict(PATH=str(self.path / 'bin') + os.pathsep + os.environ['PATH'],
                                              VERIFIED_DUMP_SHA256=digest(self.value['dump']), VERIFIED_SCHEMA_VERSION='2',
                                              FAKE_LOG=str(self.log), FAKE_REGISTRY=str(self.registry)))
        patcher.start()
        self.addCleanup(patcher.stop)

    def run_release(self, sequence=5, ref=MAIN, commit=COMMIT, report_sha256=None):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.module.release(REL, report_sha256 or report_hash(self.value), self.directory, ref, commit, sequence, 'dannyota/trachuan')
        return output.getvalue()

    def command(self):
        return ['python3', str(Path(__file__).with_name('frameworks_publish.py')), REL, report_hash(self.value), str(self.directory)]

    def pushed(self, tag):
        return json.loads((self.registry / tag / 'manifest.json').read_bytes())

    def test_four_pair_is_refused_before_signing(self):
        self.value = state_four()
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.run_release()
        self.assertEqual(calls(self.log), [])

    def test_four_manifest_is_refused_by_direct_publisher(self):
        sign_dir = self.directory / 'direct-sign'
        sign_dir.mkdir()
        (sign_dir / 'manifest.json').write_bytes(canonical(manifest_object(state_four(), sequence=5)))
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.module.publish(sign_dir, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan')
        self.assertEqual(calls(self.log), [])

    def test_signs_pushes_both_tags_and_keeps_signing_directory_clean(self):
        self.run_release()
        self.assertEqual(self.pushed('frameworks-' + REL), manifest_object(self.value, sequence=5))
        self.assertEqual(self.pushed('frameworks-production')['sequence'], 5)
        self.assertEqual({path.name for path in (self.directory / 'sign').iterdir()},
                         {'manifest.json', 'manifest.sigstore.json'})
        log = calls(self.log)
        sign = next(call for call in log if call['args'][0] == 'sign-blob')
        self.assertEqual(Path(sign['args'][-1]), self.directory / 'sign/manifest.json')
        verify = next(call['args'] for call in log if call['args'][0] == 'verify-blob')
        self.assertIn('https://github.com/dannyota/trachuan/.github/workflows/frameworks-release.yml@refs/heads/main', verify)
        push = next(call for call in log if call['args'][0] == 'push')
        self.assertEqual(push['args'][1], f'{REPOSITORY}:frameworks-{REL}')
        self.assertEqual(Path(push['cwd']).resolve(), (self.directory / 'sign').resolve())
        self.assertIn('application/vnd.trachuan.corpus-release.v1', push['args'])
        self.assertEqual(log[-1]['args'], ['tag', f'{REPOSITORY}:frameworks-{REL}', 'frameworks-production'])

    def test_production_moves_only_above_the_verified_sequence(self):
        for current, moved in ((4, True), (5, False), (6, False)):
            with self.subTest(current=current):
                publish_tag(self.registry, 'frameworks-production', manifest_object(state(PREVIOUS), sequence=current))
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                shutil.rmtree(self.directory / 'production', ignore_errors=True)
                shutil.rmtree(self.registry / ('frameworks-' + REL), ignore_errors=True)
                self.run_release()
                self.assertEqual(any(call['args'][0] == 'tag' for call in calls(self.log)), moved)
                self.assertEqual(self.pushed('frameworks-production')['sequence'], 5 if moved else current)
                self.assertEqual(self.pushed('frameworks-' + REL)['sequence'], 5)

    def tags(self):
        return {path.name: self.pushed(path.name)['sequence'] for path in self.registry.iterdir()}

    def test_an_older_sequence_never_moves_the_release_tag_back(self):
        self.run_release(sequence=6)
        self.assertEqual(self.tags(), {'frameworks-' + REL: 6, 'frameworks-production': 6})
        for sequence in (5, 6):
            with self.subTest(sequence=sequence):
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                with self.assertRaisesRegex(ValueError, f'frameworks-{REL} sequence 6 is not below release sequence {sequence}'):
                    self.run_release(sequence=sequence)
                self.assertEqual(self.tags(), {'frameworks-' + REL: 6, 'frameworks-production': 6})
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_unverifiable_release_tag_stops_before_signing(self):
        publish_tag(self.registry, 'frameworks-' + REL, manifest_object(self.value, sequence=4) | {'corpus_kind': 'law'})
        with self.assertRaisesRegex(ValueError, '^invalid frameworks corpus_kind$'):
            self.run_release()
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_unverifiable_production_stops_before_the_tag_moves(self):
        publish_tag(self.registry, 'frameworks-production', manifest_object(state(PREVIOUS), sequence=1) | {'corpus_kind': 'law'})
        with self.assertRaisesRegex(ValueError, '^invalid frameworks corpus_kind$'):
            self.run_release()
        self.assertFalse(any(call['args'][0] == 'tag' for call in calls(self.log)))

    def test_previous_is_checked_before_signing(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier)
        link_previous(self.value, earlier, earlier_manifest)
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, '^signed frameworks manifest missing: frameworks-' + PREVIOUS + '$'):
            self.run_release()
        self.assertFalse(any(call['name'] == 'cosign' and call['args'][0] == 'sign-blob' for call in calls(self.log)))
        shutil.rmtree(self.directory / 'previous', ignore_errors=True)
        shutil.rmtree(self.directory / 'existing', ignore_errors=True)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        self.run_release()
        self.assertEqual(self.pushed('frameworks-' + REL)['previous'], PREVIOUS)

    def test_previous_downstream_mismatch_stops_before_signing(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        for field, pattern in (('manifest_sha256', '^downstream previous manifest hash differs from its signed manifest$'),
                               ('identity_sha256', '^downstream previous identity hash differs from its signed manifest$')):
            with self.subTest(field=field):
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.directory / 'previous', ignore_errors=True)
                shutil.rmtree(self.directory / 'existing', ignore_errors=True)
                shutil.rmtree(self.directory / 'sign', ignore_errors=True)
                value = link_previous(state(), earlier, earlier_manifest)
                value['build']['downstream']['previous'][field] = '0' * 64
                if field == 'identity_sha256':
                    value['changes'] = value['changes'].replace(
                        digest(earlier['identity']).encode(), b'0' * 64)
                    bind(value)
                else:
                    rebind_build(value)
                write_objects(self.directory / 'objects', value)
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release(report_sha256=report_hash(value))
                self.assertFalse(any(call['name'] == 'cosign' and call['args'][0] == 'sign-blob' for call in calls(self.log)))

    def test_resign_retry_rollback_predecessor_failures_and_all_signed_fields(self):
        earlier = state(PREVIOUS)
        earlier_manifest = manifest_object(earlier, sequence=3)
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        link_previous(self.value, earlier, earlier_manifest)
        write_objects(self.directory / 'objects', self.value)
        self.run_release(sequence=5, commit=COMMIT)
        signed = self.pushed('frameworks-' + REL)

        def reset_dirs():
            self.log.unlink(missing_ok=True)
            for name in ('sign', 'previous', 'existing', 'production'):
                shutil.rmtree(self.directory / name, ignore_errors=True)

        reset_dirs()
        self.run_release(sequence=6, commit='b' * 40)
        retried = self.pushed('frameworks-' + REL)
        self.assertEqual(retried['sequence'], 6)
        self.assertEqual(retried['commit'], 'b' * 40)
        self.assertEqual(retried['downstream'], signed['downstream'])
        self.assertEqual(retried['previous'], signed['previous'])

        reset_dirs()
        rollback_dir = self.path / 'rollback-earlier'
        write_objects(rollback_dir / 'objects', earlier)
        with patch.dict(os.environ, VERIFIED_DUMP_SHA256=digest(earlier['dump']), VERIFIED_SCHEMA_VERSION='2'):
            with contextlib.redirect_stdout(io.StringIO()):
                self.module.release(PREVIOUS, report_hash(earlier), rollback_dir, MAIN, 'c' * 40, 7, 'dannyota/trachuan')
        rolled = self.pushed('frameworks-' + PREVIOUS)
        self.assertEqual(rolled['sequence'], 7)
        self.assertEqual(self.pushed('frameworks-production'), rolled)
        self.assertEqual(rolled['downstream'], earlier_manifest['downstream'])
        self.assertIsNone(rolled['previous'])

        reset_dirs()
        self.run_release(sequence=8, commit='d' * 40)
        resigned = self.pushed('frameworks-' + REL)
        self.assertEqual(resigned['sequence'], 8)
        self.assertEqual(resigned['downstream'], signed['downstream'])
        self.assertEqual(resigned['previous'], signed['previous'])

        resign_pred_failures = [
            ('predecessor rel mismatch',
             earlier_manifest | {'rel': '20981231', 'database': 'frameworks_20981231',
                                 'dump': dict(earlier_manifest['dump'], object='frameworks/20981231/frameworks.dump')},
             '^signed frameworks manifest differs from its tag: frameworks-' + PREVIOUS + '$'),
            ('predecessor report mismatch',
             earlier_manifest | {'report': dict(sha256='0' * 64, quality_pass=True)},
             '^previous report SHA-256 differs from its signed manifest$'),
            ('predecessor identity mismatch',
             earlier_manifest | {'downstream': dict(earlier_manifest['downstream'], identity_sha256='0' * 64)},
             '^downstream previous identity hash differs from its signed manifest$'),
        ]
        for name, bad_prev, pattern in resign_pred_failures:
            with self.subTest(resign_predecessor=name):
                reset_dirs()
                publish_tag(self.registry, 'frameworks-' + PREVIOUS, bad_prev)
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release(sequence=9, commit='e' * 40)
                self.assertFalse((self.directory / 'sign').exists())
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)
        (self.registry / ('frameworks-' + PREVIOUS) / 'manifest.sigstore.json').write_bytes(b'{"mediaType":"legacy"}')
        reset_dirs()
        with self.assertRaisesRegex(ValueError, '^unsupported bundle format$'):
            self.run_release(sequence=9, commit='e' * 40)
        self.assertIn(['resolve', f'{REPOSITORY}:frameworks-{PREVIOUS}'], [call['args'] for call in calls(self.log)])
        self.assertFalse((self.directory / 'sign').exists())
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))
        publish_tag(self.registry, 'frameworks-' + PREVIOUS, earlier_manifest)

        expected_immutable = {'kind', 'version', 'corpus_kind', 'repository', 'rel', 'database', 'previous', 'dump',
                              'report', 'build_artifact_sha256', 'schema_version', 'extensions', 'recipes',
                              'counts', 'downstream'}
        self.assertEqual(set(signed) - self.module.RESIGN_MAY_CHANGE, expected_immutable)
        for field in sorted(expected_immutable):
            with self.subTest(binding_field=field):
                candidate = manifest_object(self.value, sequence=9, commit='e' * 40)
                candidate[field] = 'changed'
                with self.assertRaisesRegex(ValueError, '^signing again would change signed fields: ' + field + '$'):
                    self.module.require_resign_binding(resigned, candidate, 'frameworks-' + REL)

        publish_altered = [
            ('repository', 'repository', 'dntmakers/trachuan', lambda m: m.update(repository='dntmakers/trachuan')),
            ('previous', 'previous', 'dannyota/trachuan', lambda m: m.update(previous=None)),
            ('dump', 'dump', 'dannyota/trachuan', lambda m: m['dump'].update(sha256='0' * 64)),
            ('report', 'report', 'dannyota/trachuan', lambda m: m['report'].update(sha256='0' * 64)),
            ('build_artifact_sha256', 'build_artifact_sha256', 'dannyota/trachuan', lambda m: m.update(build_artifact_sha256='0' * 64)),
            ('extensions', 'extensions', 'dannyota/trachuan', lambda m: m['extensions'].update(ltree='1.4')),
            ('recipes', 'recipes', 'dannyota/trachuan', lambda m: m['recipes']['dense'].update(dimensions=512)),
            ('counts', 'counts', 'dannyota/trachuan', lambda m: m['counts'].update(controls=99)),
            ('downstream_identity', 'downstream', 'dannyota/trachuan', lambda m: m['downstream'].update(identity_sha256='0' * 64)),
            ('downstream_changes', 'downstream', 'dannyota/trachuan', lambda m: m['downstream'].update(changes_sha256='0' * 64)),
        ]
        for name, field, repo, mutate in publish_altered:
            with self.subTest(publish_altered=name):
                self.log.unlink(missing_ok=True)
                sign_dir = self.directory / ('sign-' + name)
                sign_dir.mkdir()
                candidate = manifest_object(self.value, sequence=9, commit='e' * 40)
                mutate(candidate)
                (sign_dir / 'manifest.json').write_bytes(canonical(candidate))
                with self.assertRaisesRegex(ValueError, '^signing again would change signed fields: ' + field + '$'):
                    self.module.publish(sign_dir, self.directory / ('prod-' + name), MAIN, 'e' * 40, repo)
                self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

        reset_dirs()
        changed_value = link_previous(state(), earlier, earlier_manifest)
        changed_value['row']['control_count'] = 999
        write_objects(self.directory / 'objects', changed_value)
        with self.assertRaisesRegex(ValueError, '^signing again would change signed fields: counts$'):
            self.module.prepare(REL, report_hash(changed_value), self.directory, MAIN, 'e' * 40, 9, 'dannyota/trachuan')
        self.assertFalse((self.directory / 'sign').exists())
        self.assertFalse(any(call['args'][0] in ('sign-blob', 'push', 'tag') for call in calls(self.log)))

    def test_a_retry_of_a_signed_release_needs_no_active_previous(self):
        publish_tag(self.registry, 'frameworks-production', manifest_object(self.value, sequence=9))
        self.run_release(sequence=10)
        self.assertEqual(self.pushed('frameworks-' + REL)['sequence'], 10)
        self.assertEqual(self.pushed('frameworks-production')['sequence'], 10)

    def test_invalid_release_is_never_signed(self):
        self.value['report']['quality_pass'] = False
        write_objects(self.directory / 'objects', self.value)
        with self.assertRaisesRegex(ValueError, '^report quality_pass must be true$'):
            self.run_release()
        self.assertEqual(calls(self.log), [])
        self.assertFalse((self.directory / 'sign').exists())

    def test_report_must_have_the_dispatched_hash(self):
        for report_sha256, pattern in (('0' * 64, '^report differs from the dispatched SHA-256$'),
                                       ('short', '^invalid report SHA-256$')):
            with self.subTest(report_sha256=report_sha256), self.assertRaisesRegex(ValueError, pattern):
                self.run_release(report_sha256=report_sha256)
        self.assertEqual(calls(self.log), [])
        self.assertFalse((self.directory / 'sign').exists())

    def test_forged_consistent_set_is_refused_by_the_dispatched_hash(self):
        dispatched = report_hash(self.value)
        forged = state()
        forged['dump'] = b'forged dump'
        bind(forged)
        write_objects(self.directory / 'objects', forged)
        with self.assertRaisesRegex(ValueError, '^report differs from the dispatched SHA-256$'):
            self.run_release(report_sha256=dispatched)
        self.assertEqual(calls(self.log), [])

    def test_objects_other_than_the_verified_dump_are_never_signed(self):
        for name, verified, pattern in (
                ('dump', dict(VERIFIED_DUMP_SHA256='0' * 64), '^frameworks dump differs from the verified dump$'),
                ('schema', dict(VERIFIED_SCHEMA_VERSION='1'), '^frameworks dump differs from the verified dump$'),
                ('missing', dict(VERIFIED_DUMP_SHA256=''), '^invalid verified dump SHA-256$'),
                ('malformed', dict(VERIFIED_SCHEMA_VERSION='2.0'), '^invalid verified schema version$')):
            with self.subTest(name=name), patch.dict(os.environ, verified):
                with self.assertRaisesRegex(ValueError, pattern):
                    self.run_release()
                self.assertEqual(calls(self.log), [])
                self.assertFalse((self.directory / 'sign').exists())

    def test_wrong_ref_or_commit_prevents_signing(self):
        with self.assertRaisesRegex(ValueError, '^dispatch frameworks release from main$'):
            self.run_release(ref='refs/heads/other')
        with self.assertRaisesRegex(ValueError, '^invalid frameworks commit$'):
            self.run_release(commit='short')
        self.assertEqual(calls(self.log), [])

    def test_publish_refuses_a_manifest_from_another_commit(self):
        sign = self.directory / 'sign'
        sign.mkdir()
        (sign / 'manifest.json').write_bytes(canonical(manifest_object(self.value)))
        with self.assertRaisesRegex(ValueError, '^manifest source differs from workflow source$'):
            self.module.publish(sign, self.directory / 'production', MAIN, 'b' * 40, 'dannyota/trachuan')
        self.assertEqual(calls(self.log), [])

    def test_consistent_schema_1_is_refused_before_signing(self):
        value = state(schema_version=1)
        value['build']['recipe']['parameters']['schema_sha256'] = '0' * 64
        bind(value)
        write_objects(self.directory / 'objects', value)
        with patch.dict(os.environ, VERIFIED_DUMP_SHA256=digest(value['dump']), VERIFIED_SCHEMA_VERSION='1'):
            with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
                self.run_release(report_sha256=report_hash(value))
            self.assertEqual(calls(self.log), [])
            self.assertFalse((self.directory / 'sign').exists())
            sign = self.directory / 'sign'
            sign.mkdir()
            (sign / 'manifest.json').write_bytes(canonical(manifest_object(value, sequence=5)))
            with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
                self.module.publish(sign, self.directory / 'production', MAIN, COMMIT, 'dannyota/trachuan')
            self.assertEqual(calls(self.log), [])

    def test_failed_signing_pushes_nothing(self):
        with patch.dict(os.environ, FAKE_BAD_SIGNATURE='1'), self.assertRaises(subprocess.CalledProcessError):
            self.run_release()
        self.assertFalse(any(call['args'][0] in ('push', 'tag') for call in calls(self.log)))

    def test_log_holds_no_signature_or_release_content(self):
        result = subprocess.run(self.command(),
                                env=os.environ | dict(GITHUB_REF=MAIN, GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='5', GITHUB_REPOSITORY='dntmakers/trachuan',
                                                      PYTHONDONTWRITEBYTECODE='1'),
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        text = result.stdout + result.stderr
        self.assertNotIn(SENTINEL, text)
        self.assertNotIn('SIGNATURE-ON-STDOUT', text)

    def test_cli_failure_prints_a_fixed_message_without_a_traceback(self):
        self.value['report']['quality_pass'] = SENTINEL
        write_objects(self.directory / 'objects', self.value)
        result = subprocess.run(self.command(),
                                env=os.environ | dict(GITHUB_REF=MAIN, GITHUB_SHA=COMMIT, GITHUB_RUN_NUMBER='5', GITHUB_REPOSITORY='dntmakers/trachuan',
                                                      PYTHONDONTWRITEBYTECODE='1'),
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertNotIn(SENTINEL, result.stdout + result.stderr)
        self.assertNotIn('Traceback', result.stderr)


if __name__ == '__main__':
    unittest.main()

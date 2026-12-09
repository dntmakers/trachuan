import os
import unittest
import unittest.mock

from . import deploy_ingress_codec as codec
from .deploy_ingress_attempt import build_attempt
from .deploy_ingress_receipt import receipt_digest
from .ingress_projection_test import selection
from .ingress_support_test import A, B, C, ENABLED, SupportFixture


OTHER = dict(version=1, enable=['serving_state_v1'], baselines={'serving_state_v1': {'reader_floor': 13, 'producer_floor': 14}})


class AttemptRowsTest(SupportFixture):
    def setUp(self):
        super().setUp()
        self.attempt_path = self.deploy_dir / 'ingress-enable-attempt.json'

    def attempt(self, manifest=B, selection_hash=None, raw=None):
        data = raw if raw is not None else build_attempt(manifest, selection_hash or receipt_digest(ENABLED)).raw
        self.attempt_path.write_bytes(data)
        self.attempt_path.chmod(0o600)

    def outcome(self):
        try:
            return self.refresh()
        except ValueError:
            return 'refused'

    def test_record_table(self):
        rows = (
            ('valid, legacy, never-enabled', dict(projection='legacy', receipt=None), 'updated', 'deleted', 'legacy'),
            ('valid, legacy, enables covering', dict(projection='legacy', receipt=ENABLED), 'rebuilt', 'kept', 'blocked'),
            ('valid, legacy, enables other digest', dict(projection='legacy', receipt=ENABLED, selection='f' * 64),
             'refused', 'kept', 'legacy'),
            ('valid, blocked, same manifest', dict(projection='blocked', receipt=ENABLED), 'updated', 'kept', 'blocked'),
            ('valid, blocked, other manifest', dict(projection='blocked-other', receipt=ENABLED), 'updated', 'kept', 'blocked'),
            ('valid, absent, covering', dict(projection=None, receipt=ENABLED), 'rebuilt', 'kept', 'blocked'),
            ('valid, absent, never-enabled', dict(projection=None, receipt=None), 'rebuilt', 'kept', 'blocked'),
            ('valid, absent, other contracts only', dict(projection=None, receipt=OTHER, selection='f' * 64), 'rebuilt', 'kept',
             'blocked'),
            ('valid, absent, neither', dict(projection=None, receipt=ENABLED, selection='f' * 64), 'refused', 'kept', None),
            ('valid, enabled', dict(projection='enabled', receipt=ENABLED), 'updated', 'deleted', 'enabled'),
            ('unreadable, absent', dict(projection=None, receipt=None, raw=b'{}\n'), 'refused', 'kept', None),
            ('unreadable, enabled', dict(projection='enabled', receipt=ENABLED, raw=b'{}\n'), 'updated', 'deleted', 'enabled'),
            ('unreadable, legacy, never-enabled', dict(projection='legacy', receipt=None, raw=b'{}\n'), 'updated', 'deleted',
             'legacy'),
            ('unreadable, legacy, enables', dict(projection='legacy', receipt=ENABLED, raw=b'{}\n'), 'refused', 'kept', 'legacy'),
            ('no record, legacy, enables', dict(projection='legacy', receipt=ENABLED, record=False), 'refused', 'absent', 'legacy'),
            ('no record, legacy, receipt unreadable', dict(projection='legacy', receipt=ValueError('x'), record=False), 'refused',
             'absent', 'legacy'),
            ('unreadable, blocked', dict(projection='blocked', receipt=ENABLED, raw=b'{}\n'), 'updated', 'kept', 'blocked'),
            ('no record, absent, enables', dict(projection=None, receipt=ENABLED, record=False), 'refused', 'absent', None),
        )
        for label, case, outcome, record, mode in rows:
            with self.subTest(label):
                self.setUp()
                self.write_state(active=A, floor=15)
                self.receipt = case['receipt']
                projection = case['projection']
                if projection is not None:
                    manifest = C if projection == 'blocked-other' else B if projection == 'blocked' else A
                    self.seed_projection(selection(mode=projection.split('-')[0], manifest=manifest,
                                                   floor='0' if projection == 'legacy' else '15'))
                if case.get('record', True):
                    self.attempt(selection_hash=case.get('selection'), raw=case.get('raw'))
                before = self.projection.read_bytes() if self.projection.exists() else None
                self.assertEqual(self.outcome(), outcome)
                self.assertEqual({True: 'kept', False: 'deleted'}[self.attempt_path.exists()] if case.get('record', True)
                                 else 'absent', record)
                if mode is None:
                    self.assertFalse(self.projection.exists())
                    continue
                value = self.current()
                self.assertEqual(value['mode'], mode)
                if outcome == 'refused':
                    self.assertEqual(self.projection.read_bytes(), before)
                if outcome == 'rebuilt':
                    self.assertEqual((value['manifest'], value['floor'], value['updater']), (B, '15', self.version))
                    self.assertEqual(value['helper'], codec.hashlib.sha256(self.libexec.joinpath('ingress-hold.py').read_bytes())
                                     .hexdigest())
                if mode == 'blocked' and outcome != 'refused':
                    self.assertEqual(value['manifest'], C if projection == 'blocked-other' else B)
                    self.assertEqual(value['updater'], self.version)

    def test_rebuild_skips_the_retained_bundle_check(self):
        self.write_state(active=A, floor=15)
        self.receipt = ENABLED
        self.attempt()
        self.bundles = {}
        self.assertEqual(self.refresh(), 'rebuilt')
        self.assertEqual(self.loaded, [])

    def test_valid_record_without_state_writes_nothing(self):
        self.attempt()
        self.assertEqual(self.outcome(), 'refused')
        self.assertFalse(self.projection.exists())
        self.attempt_path.unlink()
        self.assertEqual(self.refresh(), 'absent')

    def test_rebuilt_blocked_needs_a_positive_floor(self):
        self.write_state(active=A, floor=0)
        self.receipt = ENABLED
        self.attempt()
        self.assertEqual(self.outcome(), 'refused')
        self.assertFalse(self.projection.exists())

    def test_transient_record_errors_abort(self):
        self.write_state(active=A, floor=15)
        self.attempt()
        self.attempt_path.chmod(0o000)
        if os.access(self.attempt_path, os.R_OK):
            self.skipTest('running with privileges that bypass file modes')
        self.attempt_path.chmod(0o600)
        real = os.open

        def denied(name, *args, **kwargs):
            if name == 'ingress-enable-attempt.json':
                raise PermissionError(13, 'denied')
            return real(name, *args, **kwargs)
        with unittest.mock.patch.object(os, 'open', side_effect=denied):
            self.assertEqual(self.outcome(), 'refused')
        self.assertFalse(self.projection.exists())


if __name__ == '__main__':
    unittest.main()

import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_support as support
from . import publish
from .deploy_contract import ContractError
from .deploy_ingress_attempt import build_attempt
from .deploy_ingress_receipt import receipt_digest
from .deploy_ingress_tree import valid
from .ingress_host_fixture import HELPER_BYTES, TINY
from .ingress_projection_test import selection
from .ingress_support_test import A, B, C, ENABLED, SupportFixture, bundle


def snapshot(root):
    result = {}
    for path in sorted(Path(root).rglob('*')):
        if path.is_symlink():
            result[str(path)] = ('link', os.readlink(path))
        elif path.is_file():
            result[str(path)] = ('file', path.read_bytes(), path.stat().st_mode)
        else:
            result[str(path)] = ('directory', path.stat().st_mode)
    return result


def write(path, data, mode):
    path.write_bytes(data)
    path.chmod(mode)


def attempt(fixture, selection_hash=None, raw=None):
    data = raw if raw is not None else build_attempt(B, selection_hash or receipt_digest(ENABLED)).raw
    write(fixture.deploy_dir / 'ingress-enable-attempt.json', data, 0o600)


CASES = (
    ('absent state', lambda t: None),
    ('absent state beside an enabled projection', lambda t: t.seed_projection(selection(mode='enabled', floor='9'))),
    ('fresh host without a deploy directory', lambda t: t.deploy_dir.rmdir()),
    ('legacy projection gets new support', lambda t: (t.write_state(active=A), t.seed_projection(selection(manifest=C)))),
    ('projection already current', lambda t: (t.write_state(active=A), t.seed_projection(selection(manifest=C)), t.refresh())),
    ('never-enabled history seeds legacy', lambda t: t.write_state(active=A)),
    ('enabled history without a projection', lambda t: (t.write_state(active=A), setattr(t, 'receipt', ENABLED))),
    ('unreadable receipt without a projection',
     lambda t: (t.write_state(active=A), setattr(t, 'receipt', ContractError('receipt disagrees')))),
    ('no retained release matches', lambda t: (t.write_state(active=A), t.bundles.update({A: bundle(helper=b'old\n')}))),
    ('started target does not match',
     lambda t: (t.write_state(journal=t.journal('started', target=B), active=A), t.bundles.update({B: bundle(helper=b'x')}))),
    ('retained bundle unreadable', lambda t: (t.write_state(active=A), t.bundles.update({A: OSError('unreadable')}))),
    ('corrupt projection', lambda t: (t.write_state(active=A), write(t.projection, b'{"version":1}\n', 0o644))),
    ('corrupt state', lambda t: write(t.deploy_dir / 'state.json', b'{broken', 0o600)),
    ('attempt record without state', lambda t: attempt(t)),
    ('covering attempt beside a legacy projection without state',
     lambda t: (t.seed_projection(selection()), setattr(t, 'receipt', ENABLED), attempt(t))),
    ('never-enabled attempt without a projection or state', lambda t: (setattr(t, 'receipt', None), attempt(t, 'f' * 64))),
    ('attempt covering a legacy projection rebuilds blocked',
     lambda t: (t.write_state(active=A, floor=15), t.seed_projection(selection()), setattr(t, 'receipt', ENABLED), attempt(t))),
    ('attempt with another selection',
     lambda t: (t.write_state(active=A, floor=15), t.seed_projection(selection()), setattr(t, 'receipt', ENABLED),
                attempt(t, 'f' * 64))),
    ('unreadable attempt without a projection', lambda t: (t.write_state(active=A), attempt(t, raw=b'{}\n'))),
    ('unreadable attempt beside an enabled projection',
     lambda t: (t.write_state(active=A, floor=15), t.seed_projection(selection(mode='enabled', floor='15')),
                setattr(t, 'receipt', ENABLED), attempt(t, raw=b'{}\n'))),
    ('legacy projection beside enabled history',
     lambda t: (t.write_state(active=A), t.seed_projection(selection()), setattr(t, 'receipt', ENABLED))),
    ('blocked rebuild needs a positive floor',
     lambda t: (t.write_state(active=A, floor=0), setattr(t, 'receipt', ENABLED), attempt(t))),
)
EXPECTED = {'absent state': 'absent', 'absent state beside an enabled projection': 'absent',
            'fresh host without a deploy directory': 'absent', 'legacy projection gets new support': 'updated',
            'projection already current': 'unchanged', 'never-enabled history seeds legacy': 'seeded',
            'attempt covering a legacy projection rebuilds blocked': 'rebuilt',
            'unreadable attempt beside an enabled projection': 'updated'}


class PlanAgreementTest(SupportFixture):
    def setUp(self):
        super().setUp()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.source = Path(temporary.name) / 'bundle/updater'
        (self.source / 'fixtures').mkdir(parents=True)
        for name, data in TINY.items():
            (self.source / name).write_bytes(data)
        (self.source.parent / 'ingress-hold.py').write_bytes(HELPER_BYTES)
        write(self.root / 'run/trachuan-deploy.lock', b'', 0o600)

    def observe(self, call):
        before = snapshot(self.root)
        try:
            result = ('ok', call())
        except (OSError, ValueError) as error:
            result = ('refused', type(error), str(error))
        return result, snapshot(self.root) == before

    def plan(self):
        return support.plan(self.root_fd, valid(self.root_fd, self.version, self.owner, self.group), owner=self.owner,
                            group=self.group, load_bundle=self.load, receipt=self.read_receipt).outcome

    def check(self):
        return publish.support_check(self.source, self.root, self.owner, self.group, environ={}, load_bundle=self.load,
                                     receipt=self.read_receipt)

    def test_plan_support_check_and_refresh_agree(self):
        for label, prepare in CASES:
            with self.subTest(label):
                self.setUp()
                prepare(self)
                planned, plan_quiet = self.observe(self.plan)
                checked, check_quiet = self.observe(self.check)
                refreshed, _ = self.observe(self.refresh)
                self.assertTrue(plan_quiet and check_quiet)
                if label in EXPECTED:
                    self.assertEqual(refreshed, ('ok', EXPECTED[label]))
                else:
                    self.assertEqual(refreshed[0], 'refused')
                self.assertEqual(planned, refreshed)
                self.assertEqual(checked, ('ok', None) if refreshed[0] == 'ok' else refreshed)

    def test_a_refusal_after_an_attempt_deletion_deletes_nothing(self):
        self.write_state(active=A, floor=15)
        self.seed_projection(selection(mode='enabled', floor='15'))
        self.receipt = ENABLED
        attempt(self, raw=b'{}\n')
        self.bundles[A] = bundle(helper=b'old\n')
        before = snapshot(self.root)
        with self.assertRaises(support.NotRetained):
            self.refresh()
        self.assertEqual(snapshot(self.root), before)

    def test_a_rebuild_without_state_is_refused(self):
        self.seed_projection(selection())
        self.receipt = ENABLED
        attempt(self)
        before = snapshot(self.root)
        for call in (self.plan, self.check, self.refresh):
            with self.subTest(call.__name__), self.assertRaisesRegex(support.SupportRefused, 'attempt record without state'):
                call()
        self.assertEqual(snapshot(self.root), before)

    def test_only_a_manifest_mismatch_is_not_retained(self):
        self.write_state(active=A)
        self.bundles[A] = bundle(helper=b'old\n')
        with self.assertRaises(support.NotRetained):
            self.check()
        self.bundles[A] = bundle()
        self.receipt = ENABLED
        with self.assertRaises(support.SupportRefused) as caught:
            self.check()
        self.assertNotIsInstance(caught.exception, support.NotRetained)


if __name__ == '__main__':
    unittest.main()

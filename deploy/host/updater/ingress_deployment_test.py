import json
import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_codec as codec
from . import deploy_ingress_deployment as deployment_refs
from .deploy_ingress_attempt import build_attempt
from .deploy_state import State
from .deploy_store import Paths, Store
from .ingress_vectors import canonical, deployment, h, journal


def prune_survivors(data, attempt=None, projection=None):
    with tempfile.TemporaryDirectory() as tmp:
        paths = Paths(Path(os.path.realpath(tmp)))
        paths.trusted_owner = os.getuid()
        paths.trusted_group = paths.root.stat().st_gid
        store = Store(paths, None, None)
        store.directory.mkdir(parents=True)
        (paths.root / 'run').mkdir()
        (paths.root / 'srv/trachuan/state').mkdir(parents=True)
        candidates = {h(name) for name in ('active', 'kept', 'failed', 'target', 'previous', 'other', 'candidate')}
        for value in candidates:
            (store.directory / value).mkdir()
            (store.directory / value / 'manifest.json').write_text(json.dumps({'host_bundle': {'sha256': h('bundle-' + value)}}))
            (paths.bundles / h('bundle-' + value)).mkdir(parents=True)
        for path, raw in ((paths.state / 'ingress-enable-attempt.json', attempt),
                          (paths.root / 'srv/trachuan/state/ingress-capability.json', projection)):
            if raw is not None:
                path.write_bytes(raw)
                path.chmod(0o600 if path.name.startswith('ingress-enable') else 0o644)
        store.prune(State(Path(tmp) / 'state.json', data))
        return {path.name for path in store.directory.iterdir()}, {path.name for path in paths.bundles.iterdir()}


class DeploymentArtifactsTest(unittest.TestCase):
    def test_prune_keeps_the_attempt_and_blocked_manifests_and_bundles(self):
        data = deployment(h('active'), bundle=h('installed'))
        base = {h('active')}
        self.assertEqual(prune_survivors(data)[0], base)
        attempt = build_attempt(h('candidate'), 'e' * 64).raw
        manifests, bundles = prune_survivors(data, attempt=attempt)
        self.assertEqual(manifests, base | {h('candidate')})
        self.assertIn(h('bundle-' + h('candidate')), bundles)
        blocked = codec.build('CapabilitySelection', dict(version=1, contract='ingress_recovery_v1', mode='blocked', selection='e' * 64,
                                                         manifest=h('other'), helper='c' * 64, updater='d' * 64, floor='9')).raw
        manifests, bundles = prune_survivors(data, projection=blocked)
        self.assertEqual(manifests, base | {h('other')})
        legacy = blocked.replace(b'"blocked"', b'"legacy"')
        self.assertEqual(prune_survivors(data, projection=legacy)[0], base)
        for raw in (b'{}\n',):
            with self.subTest('unreadable attempt'), self.assertRaises(ValueError):
                prune_survivors(data, attempt=raw)

    def test_matches_release_store_prune_keep_set(self):
        for status in ('started', 'recovering', 'activated', 'rolled_back', 'stopped', None):
            opened = None if status is None else journal(h('target'), h('previous'), status)
            data = deployment(h('active'), retained=[h('kept')], failed=[h('failed')], bundle=h('installed'), journal=opened)
            with self.subTest(status=status):
                manifests, bundles = deployment_refs.artifacts(canonical(data) + b'\n')
                self.assertEqual(set(manifests), prune_survivors(data)[0])
                self.assertEqual(bundles, frozenset({h('installed')}))

    def test_unknown_bundle_and_invalid_snapshot(self):
        manifests, bundles = deployment_refs.artifacts(canonical(deployment(h('active'))) + b'\n')
        self.assertEqual((manifests, bundles), (frozenset({h('active')}), frozenset()))
        for raw in (b'', b'{"active":"x"}', b'[]', b'\xff', canonical(deployment(h('active'))).replace(b'"version":1', b'"version":1.0'),
                    b'{"version":1,"version":1}'):
            with self.subTest(raw=raw[:20]):
                with self.assertRaises(codec.Invalid):
                    deployment_refs.artifacts(raw)


if __name__ == '__main__':
    unittest.main()

import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from . import deploy_io, publish
from .deploy_io import CommandError, canonical
from .deploy_verify import COSIGN
from .ingress_host_fixture import HELPER_BYTES, TINY
from .ingress_support_plan_test import write
from .ingress_support_test import B, SupportFixture, bundle
from .verification_test import FIXTURE_POLICY, FIXTURES, archive


NOT_RETAINED = 'install: bundle is not a retained release'
FAILED = 'install: support check failed: '


def retain(artifacts, sequence, files):
    data = archive(extra=files)
    manifest = json.loads((FIXTURES / 'manifest.json').read_bytes())
    manifest['sequence'] = sequence
    manifest['host_bundle'] = {'sha256': hashlib.sha256(data).hexdigest(), 'size': len(data)}
    raw = canonical(manifest)
    directory = artifacts / hashlib.sha256(raw).hexdigest()
    directory.mkdir(parents=True)
    for name, content in (('manifest.json', raw), ('manifest.sigstore.json', b'{}'), ('host-bundle.tar.gz', data)):
        (directory / name).write_bytes(content)
    return directory.name


class RetainedStoreSupportCheckTest(SupportFixture):
    def setUp(self):
        super().setUp()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.source = Path(temporary.name) / 'bundle/updater'
        (self.source / 'fixtures').mkdir(parents=True)
        for name, data in TINY.items():
            (self.source / name).write_bytes(data)
        (self.source.parent / 'ingress-hold.py').write_bytes(HELPER_BYTES)
        (self.source.parent / 'deploy-policy.json').write_bytes(canonical(FIXTURE_POLICY))
        write(self.root / 'run/trachuan-deploy.lock', b'', 0o600)
        self.artifacts = self.deploy_dir / 'artifacts'
        self.cosign, self.verified = None, []
        patch = mock.patch.object(deploy_io, 'command', side_effect=self.command)
        patch.start()
        self.addCleanup(patch.stop)

    def command(self, args, **kwargs):
        self.assertEqual(list(args[:2]), [COSIGN, 'verify-blob'])
        self.verified.append(Path(args[-1]).parent.name)
        if self.cosign is not None:
            raise self.cosign
        return b''

    def retain(self, sequence, files):
        return retain(self.artifacts, sequence, files)

    def check(self):
        try:
            publish.check_command(self.source, root=self.root, owner=self.owner, group=self.group, environ={})
        except SystemExit as error:
            return str(error.code)
        return None

    def test_a_retained_release_matches_through_the_real_store(self):
        old = self.retain(20, bundle(helper=b'old\n'))
        active = self.retain(21, bundle())
        self.write_state(journal=self.journal('activated', target=active, previous=old), active=active)
        self.assertIsNone(self.check())
        self.assertEqual(self.verified, [active])

    def test_a_failed_signature_check_is_a_refusal(self):
        self.write_state(active=self.retain(21, bundle()))
        self.cosign = CommandError('command failed', returncode=1)
        message = self.check()
        self.assertTrue(message.startswith(FAILED), message)
        self.assertIn('command failed', message)

    def test_a_pruned_release_is_not_retained(self):
        active = self.retain(20, bundle(helper=b'old\n'))
        for status, journal, expected in (
                ('rolled_back', self.journal('rolled_back', target=B, previous=active), NOT_RETAINED),
                ('started', self.journal('started', target=B, previous=active), NOT_RETAINED),
                ('activated', self.journal('activated', target=active, previous=B), NOT_RETAINED)):
            with self.subTest(status):
                self.write_state(journal=journal, active=active)
                self.assertEqual(self.check(), expected)
        matching = self.retain(21, bundle())
        self.write_state(journal=self.journal('rolled_back', target=B, previous=matching), active=matching)
        self.assertIsNone(self.check())

    def test_a_damaged_retained_release_still_fails_closed(self):
        active = self.retain(20, bundle(helper=b'old\n'))
        damaged = self.retain(21, bundle())
        (self.artifacts / damaged / 'manifest.json').unlink()
        self.write_state(journal=self.journal('rolled_back', target=damaged, previous=active), active=active)
        message = self.check()
        self.assertTrue(message.startswith(FAILED), message)


if __name__ == '__main__':
    unittest.main()

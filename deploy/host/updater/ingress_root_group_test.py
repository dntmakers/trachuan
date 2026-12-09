import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from . import deploy_ingress_attempt, deploy_ingress_claim, deploy_ingress_files, deploy_ingress_lock
from . import deploy_ingress_objects, deploy_ingress_receipt
from .ingress_objects_test import restat
from .ingress_witness_test import layout


class RootGroupRuleTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        layout(self.root)
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)

    def mapped(self, foreign):
        uid, real = os.getuid(), os.fstat

        def fake(descriptor):
            info = real(descriptor)
            if info.st_uid != uid:
                return info
            gid = 7 if foreign is not None and info.st_ino == foreign.stat().st_ino else 0
            return restat(info, st_uid=0, st_gid=gid)
        return mock.patch.multiple(deploy_ingress_files.os, fstat=fake)

    def with_site(self, make):
        site = deploy_ingress_lock.Site(self.root_fd, 0)
        try:
            make(site).close()
        finally:
            site.close()

    def walks(self):
        yield 'lock', lambda: deploy_ingress_lock.acquire(self.root_fd, 0, timeout=0).release()
        yield 'claims', lambda: self.with_site(lambda site: deploy_ingress_claim.ClaimStore(self.root_fd, 0, site=site))
        yield 'attempts', lambda: self.with_site(lambda site: deploy_ingress_attempt.AttemptStore(self.root_fd, 0, site=site))
        yield 'receipt', lambda: deploy_ingress_receipt.read_receipt(self.root_fd, 0)
        yield 'stores', lambda: deploy_ingress_objects.ProtectedStores(self.root_fd, 0).close()

    def test_root_owner_implies_root_group_on_every_walk(self):
        for directory in ('srv', 'srv/trachuan/state', 'srv/trachuan/state/holds', 'var/lib/trachuan-deploy', 'run'):
            for label, walk in self.walks():
                if (label, directory) in (('lock', 'srv'), ('lock', 'srv/trachuan/state'), ('lock', 'srv/trachuan/state/holds'),
                                          ('lock', 'var/lib/trachuan-deploy'), ('claims', 'srv'),
                                          ('claims', 'srv/trachuan/state'), ('claims', 'srv/trachuan/state/holds'),
                                          ('claims', 'run'), ('attempts', 'srv'), ('attempts', 'srv/trachuan/state'),
                                          ('attempts', 'srv/trachuan/state/holds'), ('attempts', 'run'),
                                          ('receipt', 'srv'), ('receipt', 'srv/trachuan/state'),
                                          ('receipt', 'srv/trachuan/state/holds'), ('receipt', 'run'),
                                          ('stores', 'run')):
                    continue
                with self.subTest(walk=label, directory=directory):
                    with self.mapped(None):
                        walk()
                    with self.mapped(self.root / directory), self.assertRaises(ValueError):
                        walk()

    def test_explicit_group_still_applies_for_other_owners(self):
        fd = deploy_ingress_files.open_directory(self.root_fd, ('run',), os.getuid(), group=self.root.stat().st_gid)
        os.close(fd)
        with self.assertRaises(ValueError):
            deploy_ingress_files.open_directory(self.root_fd, ('run',), os.getuid(), group=self.root.stat().st_gid + 1)


if __name__ == '__main__':
    unittest.main()

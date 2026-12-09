import json
import os
from pathlib import Path
import tempfile
import unittest

from . import deploy_ingress_receipt as receipt
from .deploy_contract import Contracts
from .deploy_store import Paths


VALUE = {'version': 1, 'enable': ['serving_state_v1'], 'baselines': {'serving_state_v1': {'reader_floor': 4, 'producer_floor': 5}}}


class ReceiptReaderTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(os.path.realpath(temporary.name))
        self.directory = self.root / 'var/lib/trachuan-deploy'
        self.directory.mkdir(parents=True, mode=0o700)
        self.root_fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        self.addCleanup(os.close, self.root_fd)
        self.owner = os.getuid()
        self.path = self.directory / 'contracts.json'

    def write(self, data, mode=0o600):
        self.path.write_bytes(data)
        self.path.chmod(mode)

    def read(self):
        return receipt.read_receipt(self.root_fd, self.owner)

    def test_matches_the_contract_store_without_state(self):
        self.assertIsNone(self.read())
        self.write(json.dumps(VALUE).encode())
        paths = Paths(self.root)
        self.assertEqual(self.read(), Contracts(paths, frozenset(), self.owner).read())
        self.assertFalse(receipt.receipt_enables(self.read()))
        self.assertEqual(receipt.receipt_digest(None), receipt.digest(receipt.NEVER_ENABLED))

    def test_unsafe_or_malformed_receipts_fail(self):
        for label, data, mode in (('mode', json.dumps(VALUE).encode(), 0o644), ('malformed', b'{', 0o600),
                                  ('empty enable', b'{"version":1,"baselines":{},"enable":[]}', 0o600),
                                  ('unknown contract', json.dumps({'version': 1, 'enable': ['ingress_recovery_v1'], 'baselines': {
                                      'ingress_recovery_v1': {'reader_floor': 1, 'producer_floor': 1}}}).encode(), 0o600)):
            with self.subTest(label), self.assertRaises(ValueError):
                self.write(data, mode)
                self.read()
        self.path.unlink()
        self.path.symlink_to(self.root / 'elsewhere')
        with self.assertRaises(ValueError):
            self.read()


if __name__ == '__main__':
    unittest.main()

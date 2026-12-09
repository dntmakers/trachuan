import os
import unittest

from . import deploy_ingress_codec as codec
from .deploy_ingress_exec_files import Effects
from .deploy_ingress_exec_services import aliases
from .deploy_ingress_payloads import check_payload
from .deploy_ingress_mode import ACTIVATE, VERIFY
from .ingress_exec_failure_test import FailureVectors
from .ingress_exec_fixture import ALIAS_TABLE, ref
from .ingress_exec_vectors import NEW, OLD, PENDING, STATE_NEW, STATE_OLD, held


RECEIPT = b'{"baselines":{"serving_state_v1":{"producer_floor":5,"reader_floor":4}},"enable":["serving_state_v1"],"version":1}\n'
VALID = {'state': (STATE_OLD, STATE_NEW), 'contracts': (RECEIPT,), 'public-secrets': (OLD, PENDING, NEW),
         'portal-secrets': (b'{"held":false,"last_success_at":null,"pending":{},"versions":{"server_admin_owner_email":1}}\n',),
         'connector-secrets': (b'{"held":false,"last_success_at":null,"pending":{},"versions":{}}\n',), 'deploy-mode': (VERIFY, ACTIVATE)}
INVALID = {'state': (b'{"other":1}\n', OLD, b'\xff'), 'contracts': (b'{"baselines":{},"enable":[],"version":1}\n', b'{', STATE_OLD),
           'public-secrets': (b'{', STATE_OLD, b'{"held":false,"last_success_at":null,"pending":{},"reconciled":{},"version":2}\n'),
           'portal-secrets': (OLD,), 'connector-secrets': (OLD,), 'deploy-mode': (b'verify', b'other\n', b'activate\n\n')}


class PayloadSchemaTest(unittest.TestCase):
    def test_every_alias_accepts_its_owning_schema_and_refuses_the_rest(self):
        self.assertEqual(set(VALID), set(ALIAS_TABLE))
        for alias, payloads in VALID.items():
            for data in payloads:
                with self.subTest(alias=alias, data=data):
                    check_payload(alias, data)
        for alias, payloads in INVALID.items():
            for data in payloads:
                with self.subTest(alias=alias, data=data), self.assertRaises(codec.Refused):
                    check_payload(alias, data)


class PayloadIntentTest(FailureVectors):
    def test_publication_refuses_a_file_payload_outside_its_alias_schema(self):
        raw, _, _ = self.committed_held()
        for alias, data in (('state', b'{"other":1}\n'), ('contracts', RECEIPT[:-2]), ('public-secrets', STATE_OLD)):
            with self.subTest(alias=alias):
                self.put(data)
                with self.assertRaises(codec.Refused):
                    self.repair(raw, [dict(kind='file', target=alias, before=None, after=ref(data))])
                self.assertEqual(self.ledger_path.read_bytes(), raw)

    def test_replay_fails_a_pending_file_payload_outside_its_schema_without_writing(self):
        raw, marker, canonical_pin = self.committed_held()
        bad = b'{"other":1}\n'
        for data in (bad, STATE_OLD):
            self.put(data)
        state_file = self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        _, root = self.pending(raw, [dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(bad))])
        result = self.executor('blocked').replay()
        self.assertEqual(result.status, 'blocked')
        value = codec.decode_ledger(self.ledger_path.read_bytes()).value()
        self.assertEqual((value['state']['phase'], value['state']['blocked'], value['state']['owner']), ('blocked', 'manual', 'unowned'))
        self.assertEqual((value['state']['holds'], value['state']['roots']), (held(marker, canonical_pin), [root]))
        self.assertEqual(state_file.read_bytes(), STATE_OLD)

    def test_the_file_effect_refuses_an_invalid_payload_before_any_read_or_write(self):
        owned = []
        effects = Effects(self.root_fd, aliases(ALIAS_TABLE), self.stores.objects, self.services, 0, lambda: owned.append(True))
        state_file = self.seed_alias('var/lib/trachuan-deploy/state.json', STATE_OLD)
        for data in (b'{"other":1}\n', NEW):
            self.put(data)
            with self.subTest(data=data), self.assertRaises(codec.Refused):
                effects.file(dict(kind='file', target='state', before=ref(STATE_OLD), after=ref(data)))
        os.unlink(state_file)
        with self.assertRaises(codec.Refused):
            effects.file(dict(kind='file', target='state', before=None, after=ref(NEW)))
        self.assertFalse(state_file.exists())
        self.assertEqual(owned, [])


if __name__ == '__main__':
    unittest.main()

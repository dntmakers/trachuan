import json
import tempfile
import unittest
from pathlib import Path

from updater import deploy_activation_record as records
from updater import deploy_corpus_sql as law


HASH = 'a' * 64
DUMP = 'b' * 64
OPERATION_ID = 'c' * 32
LAW = 'corpus_vn_20990102_1'
OLD = 'corpus_vn_20990101_1'


def v1():
    return dict(version=1,
                active=dict(database=LAW, oid=41001, manifest_hash=HASH, dump_sha256=DUMP),
                retired=[],
                operation=None,
                alerts={})


def v2():
    value = v1()
    value['version'] = 2
    value['unbound'] = [OLD]
    value['operation'] = dict(id=OPERATION_ID, mode='new', database='corpus_vn_20990103_1',
                              manifest_hash=HASH, dump_sha256=DUMP, expected=LAW, oid=None, step='swapping',
                              retirements=[dict(database=LAW, oid=41001, dump_sha256=DUMP)], retired_at=None)
    return value


class ActivationRecordV2Test(unittest.TestCase):
    def test_v2_record_with_bound_and_unbound_retirement_identities_is_readable(self):
        value = v2()
        value['operation']['retirements'].append(
            dict(database=OLD, oid=None, dump_sha256=None))
        self.assertEqual(records.parse(json.dumps(value).encode(), law.database), value)

    def test_v2_record_requires_exact_nullable_fields(self):
        original = v2()
        cases = []
        cases.append(dict(original, extra=True))
        missing_unbound = dict(original)
        del missing_unbound['unbound']
        cases.append(missing_unbound)
        missing_retirements = json.loads(json.dumps(original))
        del missing_retirements['operation']['retirements']
        cases.append(missing_retirements)
        missing_time = json.loads(json.dumps(original))
        del missing_time['operation']['retired_at']
        cases.append(missing_time)
        cases.append(dict(original, unbound=[OLD, OLD]))
        cases.append(dict(original, unbound=[LAW, OLD]))
        cases.append(dict(original, unbound=[OLD, 'frameworks_20990101']))
        for value in cases:
            with self.subTest(value=value):
                with self.assertRaises(records.Unreadable):
                    records.parse(json.dumps(value).encode(), law.database)

    def test_v2_rejects_invalid_retirement_identity_pairs_and_times(self):
        for identity, retired_at in ((dict(database=LAW, oid=None, dump_sha256=DUMP), None),
                                     (dict(database=LAW, oid=41001, dump_sha256=None), None),
                                     (dict(database=LAW, oid=True, dump_sha256=DUMP), None),
                                     (dict(database=LAW, oid=41001, dump_sha256=DUMP, extra=1), None),
                                     (dict(database='corpus_vn_20990103_1', oid=41001, dump_sha256=DUMP), None),
                                     (dict(database=LAW, oid=41001, dump_sha256=DUMP), 'not-a-time')):
            value = v2()
            value['operation']['retirements'] = [identity]
            value['operation']['retired_at'] = retired_at
            with self.subTest(identity=identity, retired_at=retired_at):
                with self.assertRaises(records.Unreadable):
                    records.parse(json.dumps(value).encode(), law.database)
        value = v2()
        value['operation']['retirements'].append(dict(database=LAW, oid=41001, dump_sha256=DUMP))
        with self.assertRaises(records.Unreadable):
            records.parse(json.dumps(value).encode(), law.database)

    def test_v2_rejects_duplicate_keys(self):
        raw = json.dumps(v2()).replace('"retired_at": null', '"retired_at": null, "retired_at": null')
        with self.assertRaises(records.Unreadable):
            records.parse(raw.encode(), law.database)

    def test_v1_save_keeps_exact_legacy_bytes_and_key_set(self):
        value = v1()
        raw = json.dumps(value, sort_keys=True, separators=(',', ':')).encode() + b'\n'
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'activation.json'
            path.write_bytes(raw)
            record = records.Record(path, law.database)
            self.assertEqual(record.load(), 'ok')
            record.save()
            self.assertEqual(path.read_bytes(), raw)
            self.assertEqual(set(json.loads(path.read_bytes())),
                             {'version', 'active', 'retired', 'operation', 'alerts'})

    def test_v2_serializer_is_available(self):
        value = v2()
        raw = records.serialize_v2(value, law.database)
        self.assertEqual(json.loads(raw), value)
        self.assertTrue(raw.endswith(b'\n'))

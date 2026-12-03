import hashlib
import importlib
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from frameworks_test_support import SENTINEL


VALID_HEADER = '{"kind":"header","law_basis":{"vn":"20990101_100"},"rel":"20990102_99","version":1}'
VALID_FREE_VER = ('{"access":"free","amends":null,"id":{"code":"fw-a","version":"1.0"},"kind":"version",'
                  '"language":"en","licence_kind":"cc-by-4.0","licence_url":"https://example.invalid/l",'
                  '"name":"A ' + SENTINEL + '","ordinal":1,"publisher":"Pub","released":"2099-01-01","supersedes":null}')
VALID_FREE_VER2 = ('{"access":"free","amends":null,"id":{"code":"fw-c","version":"1.0"},"kind":"version",'
                   '"language":"en","licence_kind":"cc-by-4.0","licence_url":"https://example.invalid/l",'
                   '"name":"C ' + SENTINEL + '","ordinal":1,"publisher":"Pub","released":"2099-01-01","supersedes":null}')
VALID_LIC_VER = ('{"access":"licensed","amends":null,"id":{"code":"fw-b","version":"1.0"},"kind":"version",'
                 '"language":"en","licence_kind":"proprietary","licence_url":null,'
                 '"name":"B ' + SENTINEL + '","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}')
VALID_FREE_CTRL = ('{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},'
                   '"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,'
                   '"text":{"body":"Line 1\\u000aLine 2 <&> ' + SENTINEL + '","notes":[],"tables":[],'
                   '"title_original":"t"},"title":{"terms":"pending","value":"Title ' + SENTINEL + '"}}')
VALID_LIC_CTRL = ('{"amends":null,"control_kind":"control","id":{"citation":"B-1","code":"fw-b","version":"1.0"},'
                  '"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,'
                  '"title":{"terms":"pending","value":"Title ' + SENTINEL + '"}}')
VALID_FREE_CROSS = ('{"edge_kind":"cross_version","evidence":"public cross note ' + SENTINEL + '",'
                    '"from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related",'
                    '"resolved":true,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}')
VALID_LAW_EDGE = ('{"edge_kind":"control_law","evidence":"law quote ' + SENTINEL + '",'
                  '"from":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related",'
                  '"resolved":true,"source":"reviewed-knowledge",'
                  '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}')

VALID_CH_HEADER = ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 +
                   '","rel":"20990101"},"rel":"20990102","version":1}')
VALID_BASE_HEADER = '{"baseline":true,"kind":"header","previous":null,"rel":"20990101","version":1}'
VALID_VER_ADDED = '{"id":{"code":"fw-a","version":"1.0"},"kind":"version_added"}'
VALID_VER_CHANGED = ('{"access":{"after":"licensed","before":"free"},"fields":["access"],'
                     '"id":{"code":"fw-b","version":"1.0"},"kind":"version_changed"}')


class FrameworksDownstreamIdentityTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_downstream')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)

    def write(self, data, name='identity.jsonl'):
        target = self.path / name
        target.write_bytes(data.encode('utf-8') if isinstance(data, str) else data)
        return target

    def test_accepts_valid_identity_and_returns_digest_and_size(self):
        text = '\n'.join([VALID_HEADER, VALID_FREE_CTRL, VALID_LIC_CTRL, VALID_FREE_CROSS,
                          VALID_LAW_EDGE, VALID_FREE_VER, VALID_LIC_VER, VALID_FREE_VER2]) + '\n'
        path = self.write(text)
        sha, size, header = self.module.validate_identity(path, '20990102_99')
        self.assertEqual(sha, hashlib.sha256(text.encode('utf-8')).hexdigest())
        self.assertEqual(size, len(text.encode('utf-8')))
        self.assertEqual(header['rel'], '20990102_99')

    def test_accepts_non_null_parent_supersedes_amends_and_within_version_edge(self):
        ctrl_root = ('{"amends":{"citation":"A-0","code":"fw-a","version":"1.5"},"control_kind":"control",'
                     '"id":{"citation":"A","code":"fw-a","version":"2.0"},"kind":"control","ordinal":1,"parent":null,'
                     '"status":"active","supersedes":{"citation":"A","code":"fw-a","version":"1.0"},'
                     '"text":{"body":"root","notes":["n1"],"tables":["t1"],"title_original":"orig"},'
                     '"title":{"terms":"pending","value":"Root"}}')
        ctrl_child = ('{"amends":{"citation":"A-1","code":"fw-a","version":"1.5"},"control_kind":"control",'
                      '"id":{"citation":"A-1","code":"fw-a","version":"2.0"},"kind":"control","ordinal":2,'
                      '"parent":{"citation":"A","code":"fw-a","version":"2.0"},"status":"active",'
                      '"supersedes":{"citation":"A-1","code":"fw-a","version":"1.0"},'
                      '"text":{"body":"child","notes":[],"tables":[],"title_original":"orig"},'
                      '"title":{"terms":"pending","value":"Child"}}')
        within = ('{"edge_kind":"within_version","evidence":"note",'
                  '"from":{"citation":"A","code":"fw-a","version":"2.0"},"kind":"edge","relation":"moved-to",'
                  '"resolved":true,"source":"invented","to":{"citation":"A-1","code":"fw-a","version":"2.0"}}')
        version = ('{"access":"free","amends":{"code":"fw-a","version":"1.5"},"id":{"code":"fw-a","version":"2.0"},'
                   '"kind":"version","language":"en","licence_kind":"cc-by-4.0","licence_url":"https://example.invalid/l",'
                   '"name":"A2","ordinal":9223372036854775807,"publisher":"Pub","released":"2099-01-01",'
                   '"supersedes":{"code":"fw-a","version":"1.0"}}')
        text = '\n'.join([VALID_HEADER, ctrl_root, ctrl_child, within, version]) + '\n'
        sha, size, header = self.module.validate_identity(self.write(text), '20990102_99')
        self.assertEqual(sha, hashlib.sha256(text.encode('utf-8')).hexdigest())
        self.assertEqual(size, len(text.encode('utf-8')))
        self.assertEqual(header['version'], 1)

    def test_refuses_every_identity_contract_violation_without_leaking_content(self):
        big_int = '9' * 4301
        cases = {
            'rel mismatch': (VALID_HEADER + '\n', '20990103', '^identity\\.jsonl release differs from request$'),
            'unknown top field': ('{"extra":"' + SENTINEL + '","kind":"header","law_basis":{},"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl header fields$'),
            'header version 2': ('{"kind":"header","law_basis":{},"rel":"20990102","version":2}\n', '20990102', '^unsupported identity\\.jsonl version$'),
            'header version bool': ('{"kind":"header","law_basis":{},"rel":"20990102","version":true}\n', '20990102', '^unsupported identity\\.jsonl version$'),
            'law_basis null': ('{"kind":"header","law_basis":null,"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl law_basis$'),
            'law_basis list': ('{"kind":"header","law_basis":[],"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl law_basis$'),
            'unsupported law_basis country': ('{"kind":"header","law_basis":{"us":"20990101"},"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl law_basis entry$'),
            'invalid law_basis rel suffix _0': ('{"kind":"header","law_basis":{"vn":"20990101_0"},"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl law_basis entry$'),
            'invalid law_basis rel date': ('{"kind":"header","law_basis":{"vn":"20990230"},"rel":"20990102","version":1}\n', '20990102', '^invalid identity\\.jsonl law_basis entry$'),
            'unknown kind': (VALID_HEADER + '\n{"kind":"other"}\n', '20990102_99', '^unknown identity\\.jsonl record kind$'),
            'non-string kind': (VALID_HEADER + '\n{"kind":1,"name":"' + SENTINEL + '"}\n', '20990102_99', '^invalid identity\\.jsonl kind$'),
            'version extra field': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"id":', '"extra":"' + SENTINEL + '","id":') + '\n', '20990102_99', '^invalid identity\\.jsonl version fields$'),
            'unknown nested field version id': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"code":"fw-b"', '"code":"fw-b","extra":"x"') + '\n', '20990102_99', '^invalid identity\\.jsonl version id$'),
            'invalid version code key': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('fw-b', 'BAD_CODE') + '\n', '20990102_99', '^invalid identity\\.jsonl version id$'),
            'invalid version string': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"version":"1.0"', '"version":"BAD_VER"') + '\n', '20990102_99', '^invalid identity\\.jsonl version id$'),
            'empty version name': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"name":"B ' + SENTINEL + '"', '"name":""') + '\n', '20990102_99', '^invalid identity\\.jsonl version metadata$'),
            'empty version publisher': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"publisher":"Pub"', '"publisher":""') + '\n', '20990102_99', '^invalid identity\\.jsonl version metadata$'),
            'empty version language': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"language":"en"', '"language":""') + '\n', '20990102_99', '^invalid identity\\.jsonl version metadata$'),
            'invalid released infinity': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"released":null', '"released":"-infinity"') + '\n', '20990102_99', '^invalid identity\\.jsonl version released date$'),
            'invalid released year 0000': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"released":null', '"released":"0000-01-01"') + '\n', '20990102_99', '^invalid identity\\.jsonl version released date$'),
            'version ordinal zero': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"ordinal":1', '"ordinal":0') + '\n', '20990102_99', '^invalid identity\\.jsonl version ordinal$'),
            'version ordinal bool': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"ordinal":1', '"ordinal":true') + '\n', '20990102_99', '^invalid identity\\.jsonl version ordinal$'),
            'version ordinal int64 overflow': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"ordinal":1', '"ordinal":9223372036854775808') + '\n', '20990102_99', '^invalid identity\\.jsonl version ordinal$'),
            'version ordinal 4301 digits': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"ordinal":1', '"ordinal":' + big_int) + '\n', '20990102_99', '^invalid identity\\.jsonl JSON$'),
            'version access enum': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"access":"licensed"', '"access":"public"') + '\n', '20990102_99', '^invalid identity\\.jsonl version access$'),
            'free version empty licence_kind': (VALID_HEADER + '\n' + VALID_FREE_VER.replace('"licence_kind":"cc-by-4.0"', '"licence_kind":""') + '\n', '20990102_99', '^invalid identity\\.jsonl version licence_kind$'),
            'version licence_kind non-string': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"licence_kind":"proprietary"', '"licence_kind":null') + '\n', '20990102_99', '^invalid identity\\.jsonl version licence_kind$'),
            'version empty licence_url': (VALID_HEADER + '\n' + VALID_FREE_VER.replace('"licence_url":"https://example.invalid/l"', '"licence_url":""') + '\n', '20990102_99', '^invalid identity\\.jsonl version licence_url$'),
            'version supersedes self': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"supersedes":null', '"supersedes":{"code":"fw-b","version":"1.0"}') + '\n', '20990102_99', '^invalid identity\\.jsonl version lineage$'),
            'version amends invalid key': (VALID_HEADER + '\n' + VALID_LIC_VER.replace('"amends":null', '"amends":{"code":"BAD","version":"1.0"}') + '\n', '20990102_99', '^invalid identity\\.jsonl version lineage$'),
            'control extra field': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"id":', '"extra":"' + SENTINEL + '","id":') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control fields$'),
            'control invalid code': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"code":"fw-b"', '"code":"BAD_CODE"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control id$'),
            'control invalid version': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"version":"1.0"', '"version":"BAD_VER"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control id$'),
            'control empty citation': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"citation":"B-1"', '"citation":""') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control id$'),
            'control leading space citation': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"citation":"B-1"', '"citation":" B-1"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control id$'),
            'control long citation': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"citation":"B-1"', '"citation":"' + 'A' * 65 + '"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control id$'),
            'control empty control_kind': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"control_kind":"control"', '"control_kind":""') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control_kind$'),
            'control parent self': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"parent":null', '"parent":{"citation":"B-1","code":"fw-b","version":"1.0"}') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control parent$'),
            'control parent other edition': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"parent":null', '"parent":{"citation":"A-1","code":"fw-a","version":"1.0"}') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control parent$'),
            'control ordinal zero': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"ordinal":1', '"ordinal":0') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control ordinal$'),
            'control ordinal bool': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"ordinal":1', '"ordinal":true') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control ordinal$'),
            'control ordinal int64 overflow': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"ordinal":1', '"ordinal":9223372036854775808') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control ordinal$'),
            'control ordinal 4301 digits': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"ordinal":1', '"ordinal":' + big_int) + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl JSON$'),
            'control empty status': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"status":"active"', '"status":""') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control status$'),
            'invalid title terms': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('pending', 'approved') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control title$'),
            'control supersedes self': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"supersedes":null', '"supersedes":{"citation":"B-1","code":"fw-b","version":"1.0"}') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control lineage$'),
            'control amends invalid': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"amends":null', '"amends":{"citation":"","code":"fw-b","version":"1.0"}') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control lineage$'),
            'text null on licensed': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"title":', '"text":null,"title":') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control text fields$'),
            'text body non-string': (VALID_HEADER + '\n' + VALID_FREE_CTRL.replace('"body":"Line 1\\u000aLine 2 <&> ' + SENTINEL + '"', '"body":1') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control text$'),
            'text notes null': (VALID_HEADER + '\n' + VALID_FREE_CTRL.replace('"notes":[]', '"notes":null') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control text list$'),
            'text tables non-string element': (VALID_HEADER + '\n' + VALID_FREE_CTRL.replace('"tables":[]', '"tables":[1]') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid identity\\.jsonl control text list$'),
            'text present on licensed': (VALID_HEADER + '\n' + VALID_LIC_CTRL.replace('"title":', '"text":{"body":"' + SENTINEL + '","notes":[],"tables":[],"title_original":"t"},"title":') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^identity\\.jsonl licensed control must omit text$'),
            'text missing on free': (VALID_HEADER + '\n{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"pending","value":"' + SENTINEL + '"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^identity\\.jsonl free control missing text$'),
            'control missing version': (VALID_HEADER + '\n' + VALID_LIC_CTRL + '\n', '20990102_99', '^identity\\.jsonl control references missing version$'),
            'edge extra field': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"from":', '"extra":"' + SENTINEL + '","from":') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid identity\\.jsonl edge fields$'),
            'edge invalid from': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"code":"fw-a"', '"code":"BAD"') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid edge from key$'),
            'edge empty source': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"source":"invented"', '"source":""') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid edge source$'),
            'edge unknown kind': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"edge_kind":"cross_version"', '"edge_kind":"other"') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^unknown edge_kind$'),
            'within_version invalid target': (VALID_HEADER + '\n{"edge_kind":"within_version","evidence":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid within_version target$'),
            'within_version target version mismatch': (VALID_HEADER + '\n{"edge_kind":"within_version","evidence":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^within_version target version mismatch$'),
            'within_version self link normalized': (VALID_HEADER + '\n{"edge_kind":"within_version","evidence":"' + SENTINEL + '","from":{"citation":"A 1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"a1","code":"fw-a","version":"1.0"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^within_version self-link$'),
            'within_version invalid relation': (VALID_HEADER + '\n{"edge_kind":"within_version","evidence":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"equivalent","resolved":true,"source":"invented","to":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid within_version relation$'),
            'cross_version invalid target': (VALID_HEADER + '\n{"edge_kind":"cross_version","evidence":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid cross_version target$'),
            'cross_version same edition': (VALID_HEADER + '\n{"edge_kind":"cross_version","evidence":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n' + VALID_FREE_VER + '\n', '20990102_99', '^cross_version target must differ in edition$'),
            'cross_version invalid relation': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"relation":"related"', '"relation":"moved-to"') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid cross_version relation$'),
            'control_law invalid target anchor tilde': (VALID_HEADER + '\n' + VALID_LAW_EDGE.replace('dieu-1', 'dieu-1~2') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid control_law target$'),
            'control_law invalid relation': (VALID_HEADER + '\n' + VALID_LAW_EDGE.replace('"relation":"related"', '"relation":"subset"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid control_law relation$'),
            'control_law invalid source': (VALID_HEADER + '\n' + VALID_LAW_EDGE.replace('"source":"reviewed-knowledge"', '"source":"invented"') + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^invalid control_law source$'),
            'control_law unresolved without evidence': (VALID_HEADER + '\n{"edge_kind":"control_law","from":{"citation":"' + SENTINEL + '","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":false,"source":"reviewed-knowledge","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}\n' + VALID_LIC_VER + '\n', '20990102_99', '^control_law edge requires resolved and evidence$'),
            'control_law resolved missing evidence': (VALID_HEADER + '\n{"edge_kind":"control_law","from":{"citation":"' + SENTINEL + '","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"reviewed-knowledge","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}\n' + VALID_LIC_VER + '\n', '20990102_99', '^control_law edge requires resolved and evidence$'),
            'edge resolved non-bool': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"resolved":true', '"resolved":1') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^invalid identity\\.jsonl edge resolved$'),
            'evidence null with resolved true': (VALID_HEADER + '\n{"edge_kind":"cross_version","evidence":null,"from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}\n' + VALID_FREE_VER + '\n' + VALID_FREE_VER2 + '\n', '20990102_99', '^invalid identity\\.jsonl edge evidence$'),
            'evidence empty with resolved true': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"evidence":"public cross note ' + SENTINEL + '"', '"evidence":""') + '\n' + VALID_FREE_VER + '\n' + VALID_FREE_VER2 + '\n', '20990102_99', '^invalid identity\\.jsonl edge evidence$'),
            'evidence on unresolved edge': (VALID_HEADER + '\n' + VALID_FREE_CROSS.replace('"resolved":true', '"resolved":false') + '\n' + VALID_FREE_VER + '\n' + VALID_FREE_VER2 + '\n', '20990102_99', '^invalid identity\\.jsonl edge evidence$'),
            'evidence on licensed cross edge': (VALID_HEADER + '\n{"edge_kind":"cross_version","evidence":"' + SENTINEL + '","from":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}\n' + VALID_LIC_VER + '\n' + VALID_FREE_VER2 + '\n', '20990102_99', '^identity\\.jsonl non-law edge evidence requires free endpoints$'),
            'evidence with absent to version': (VALID_HEADER + '\n' + VALID_FREE_CROSS + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^identity\\.jsonl non-law edge evidence requires free endpoints$'),
            'law_basis missing edge country': ('{"kind":"header","law_basis":{},"rel":"20990102","version":1}\n' + VALID_LAW_EDGE + '\n' + VALID_LIC_VER + '\n', '20990102', '^identity\\.jsonl control_law country missing from law_basis$'),
            'duplicate version': (VALID_HEADER + '\n' + VALID_LIC_VER + '\n' + VALID_LIC_VER + '\n', '20990102_99', '^identity\\.jsonl records out of order or duplicate$'),
            'wrong kind order': (VALID_HEADER + '\n' + VALID_LIC_VER + '\n' + VALID_LIC_CTRL + '\n', '20990102_99', '^identity\\.jsonl records out of order or duplicate$'),
            'wrong key order': (VALID_HEADER + '\n' + VALID_LIC_VER + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^identity\\.jsonl records out of order or duplicate$'),
            'noncanonical spaces': ('{"kind": "header","law_basis":{},"rel":"20990102","version":1}\n', '20990102', '^identity\\.jsonl line is not canonical JSON$'),
            'noncanonical key order': ('{"version":1,"kind":"header","law_basis":{},"rel":"20990102"}\n', '20990102', '^identity\\.jsonl line is not canonical JSON$'),
            'noncanonical escape': (VALID_HEADER + '\n' + VALID_FREE_CTRL.replace('"title_original":"t"', '"title_original":"\\u0074"') + '\n' + VALID_FREE_VER + '\n', '20990102_99', '^identity\\.jsonl line is not canonical JSON$'),
            'crlf': (VALID_HEADER + '\r\n', '20990102_99', '^identity\\.jsonl line is not canonical JSON$'),
            'missing lf': (VALID_HEADER, '20990102_99', '^identity\\.jsonl missing trailing LF$'),
            'empty': ('', '20990102_99', '^identity\\.jsonl missing header$'),
            'record first': (VALID_LIC_VER + '\n', '20990102_99', '^identity\\.jsonl first line must be header$'),
            'repeated header': (VALID_HEADER + '\n' + VALID_HEADER + '\n', '20990102_99', '^identity\\.jsonl repeated header$'),
            'invalid utf8': (b'\xff\n', '20990102_99', '^invalid identity\\.jsonl JSON$'),
        }
        for name, (payload, rel, pattern) in cases.items():
            with self.subTest(name=name):
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.module.validate_identity(self.write(payload), rel)
                self.assertNotIn(SENTINEL, str(caught.exception))

    def test_valid_law_key_refuses_every_invalid_rule_without_leaking_content(self):
        base = '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}'
        targets = {
            'non-dict': '"to":"vn:doc-1"',
            'missing anchor': '"to":{"country":"vn","key":"vn:doc-1"}',
            'extra field': '"to":{"anchor":"dieu-1","country":"vn","extra":"x","key":"vn:doc-1"}',
            'non-string country': '"to":{"anchor":"dieu-1","country":1,"key":"vn:doc-1"}',
            'unsupported country': '"to":{"anchor":"dieu-1","country":"us","key":"us:doc-1"}',
            'non-string key': '"to":{"anchor":"dieu-1","country":"vn","key":1}',
            'non-string anchor': '"to":{"anchor":1,"country":"vn","key":"vn:doc-1"}',
            'missing vn prefix': '"to":{"anchor":"dieu-1","country":"vn","key":"doc-1"}',
            'key length 3': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:"}',
            'key forbidden hash': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc#1"}',
            'key forbidden slash': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc/1"}',
            'key forbidden question': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc?1"}',
            'key forbidden backslash': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc\\\\1"}',
            'key whitespace': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc 1"}',
            'key control char': '"to":{"anchor":"dieu-1","country":"vn","key":"vn:doc\\u0001"}',
            'empty anchor': '"to":{"anchor":"","country":"vn","key":"vn:doc-1"}',
            'anchor tilde': '"to":{"anchor":"dieu-1~2","country":"vn","key":"vn:doc-1"}',
            'anchor whitespace': '"to":{"anchor":"dieu-1 2","country":"vn","key":"vn:doc-1"}',
            'anchor control char': '"to":{"anchor":"dieu-1\\u0001","country":"vn","key":"vn:doc-1"}',
            'anchor segment missing hyphen': '"to":{"anchor":"dieu1","country":"vn","key":"vn:doc-1"}',
            'anchor segment empty kind': '"to":{"anchor":"-1","country":"vn","key":"vn:doc-1"}',
            'anchor segment empty token': '"to":{"anchor":"dieu-","country":"vn","key":"vn:doc-1"}',
            'anchor segment uppercase': '"to":{"anchor":"dieu-A","country":"vn","key":"vn:doc-1"}',
            'anchor segment non-alpha kind': '"to":{"anchor":"d1eu-1","country":"vn","key":"vn:doc-1"}',
            'anchor segment non-ascii kind': '"to":{"anchor":"điều-1","country":"vn","key":"vn:doc-1"}',
            'anchor trailing slash': '"to":{"anchor":"dieu-1/","country":"vn","key":"vn:doc-1"}',
            'anchor leading slash': '"to":{"anchor":"/dieu-1","country":"vn","key":"vn:doc-1"}',
        }
        for name, target in targets.items():
            with self.subTest(name=name):
                payload = VALID_HEADER + '\n' + VALID_LAW_EDGE.replace(base, target) + '\n' + VALID_LIC_VER + '\n'
                with self.assertRaisesRegex(ValueError, '^invalid control_law target$') as caught:
                    self.module.validate_identity(self.write(payload), '20990102_99')
                self.assertNotIn(SENTINEL, str(caught.exception))

    def test_enforces_line_and_file_size_bounds(self):
        self.assertEqual(self.module.LINE_LIMIT, 1 << 20)
        self.assertEqual(self.module.FILE_LIMIT, 64 << 20)
        path = self.write(VALID_HEADER + '\n')
        with patch.object(self.module, 'LINE_LIMIT', 32):
            with self.assertRaisesRegex(ValueError, '^identity\\.jsonl line exceeds 1 MiB$'):
                self.module.validate_identity(path, '20990102_99')
        with patch.object(self.module, 'FILE_LIMIT', 32):
            with self.assertRaisesRegex(ValueError, '^identity\\.jsonl file exceeds 64 MiB$'):
                self.module.validate_identity(path, '20990102_99')


class FrameworksDownstreamChangesTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_downstream_changes')
        self.base = importlib.import_module('frameworks_downstream')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)

    def write(self, data, name='changes.jsonl'):
        target = self.path / name
        target.write_bytes(data.encode('utf-8') if isinstance(data, str) else data)
        return target

    def test_accepts_baseline_and_all_thirteen_change_kinds(self):
        base_text = VALID_BASE_HEADER + '\n'
        sha, size, header = self.module.validate_changes(self.write(base_text), '20990101')
        self.assertEqual(sha, hashlib.sha256(base_text.encode('utf-8')).hexdigest())
        self.assertEqual(size, len(base_text.encode('utf-8')))
        self.assertTrue(header['baseline'])
        self.assertIsNone(header['previous'])
        records = [
            '{"id":{"citation":"A-3","code":"fw-alpha","version":"2.0"},"kind":"control_added"}',
            '{"change":"removed","kind":"control_amended","predecessor":{"citation":"A-1","code":"fw-alpha","version":"2.0"},"successor":{"citation":"A-1","code":"fw-alpha","version":"2.1"}}',
            '{"fields":["ordinal","title"],"id":{"citation":"A-1","code":"fw-alpha","version":"2.0"},"kind":"control_changed"}',
            '{"id":{"citation":"A-9","code":"fw-alpha","version":"2.0"},"kind":"control_removed"}',
            '{"change":"added","kind":"control_superseded","predecessor":{"citation":"A-1","code":"fw-alpha","version":"1.0"},"successor":{"citation":"A-2","code":"fw-alpha","version":"2.0"}}',
            '{"edge_kind":"cross_version","from":{"citation":"A-1","code":"fw-alpha","version":"2.0"},"kind":"edge_added","relation":"subset","source":"invented","to":{"citation":"B-1","code":"fw-beta","version":"1.0"}}',
            '{"edge_kind":"within_version","fields":["evidence","resolved"],"from":{"citation":"A-1","code":"fw-alpha","version":"2.0"},"kind":"edge_changed","relation":"related","source":"invented","to":{"citation":"A-2","code":"fw-alpha","version":"2.0"}}',
            '{"edge_kind":"control_law","from":{"citation":"A-1","code":"fw-alpha","version":"2.0"},"kind":"edge_removed","relation":"related","source":"reviewed-knowledge","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}',
            '{"id":{"code":"fw-new","version":"1.0"},"kind":"version_added"}',
            '{"change":"removed","kind":"version_amended","predecessor":{"code":"fw-alpha","version":"2.0"},"successor":{"code":"fw-alpha","version":"2.1"}}',
            '{"access":{"after":"licensed","before":"free"},"fields":["access","name"],"id":{"code":"fw-alpha","version":"2.0"},"kind":"version_changed"}',
            '{"id":{"code":"fw-old","version":"1.0"},"kind":"version_removed"}',
            '{"change":"added","kind":"version_superseded","predecessor":{"code":"fw-alpha","version":"1.0"},"successor":{"code":"fw-alpha","version":"2.0"}}',
        ]
        full_text = '\n'.join([VALID_CH_HEADER, *records]) + '\n'
        sha, size, header = self.module.validate_changes(self.write(full_text), '20990102')
        self.assertEqual(sha, hashlib.sha256(full_text.encode('utf-8')).hexdigest())
        self.assertFalse(header['baseline'])
        self.assertEqual(header['previous']['rel'], '20990101')

    def test_refuses_every_changes_contract_violation(self):
        cases = {
            'rel mismatch': (VALID_BASE_HEADER + '\n', '20990102', '^changes\\.jsonl release differs from request$'),
            'unknown field': ('{"baseline":true,"extra":"' + SENTINEL + '","kind":"header","previous":null,"rel":"20990101","version":1}\n', '20990101', '^invalid changes\\.jsonl header fields$'),
            'header version 2': ('{"baseline":true,"kind":"header","previous":null,"rel":"20990101","version":2}\n', '20990101', '^unsupported changes\\.jsonl version$'),
            'header version bool': ('{"baseline":true,"kind":"header","previous":null,"rel":"20990101","version":true}\n', '20990101', '^unsupported changes\\.jsonl version$'),
            'header baseline int': ('{"baseline":1,"kind":"header","previous":null,"rel":"20990101","version":1}\n', '20990101', '^invalid changes\\.jsonl baseline$'),
            'header baseline str': ('{"baseline":"true","kind":"header","previous":null,"rel":"20990101","version":1}\n', '20990101', '^invalid changes\\.jsonl baseline$'),
            'previous rel suffix _01': ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 + '","rel":"20990101_01"},"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous release$'),
            'previous rel suffix _100': ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 + '","rel":"20990101_100"},"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous release$'),
            'previous rel impossible date': ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 + '","rel":"20990230"},"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous release$'),
            'previous rel equals rel': ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 + '","rel":"20990102"},"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous release$'),
            'invalid sha256': ('{"baseline":false,"kind":"header","previous":{"identity_sha256":"not-hex","rel":"20990101"},"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous identity hash$'),
            'unknown kind': (VALID_CH_HEADER + '\n{"id":{"code":"fw-a","version":"1.0"},"kind":"version_unknown"}\n', '20990102', '^unknown changes\\.jsonl record kind$'),
            'non-string kind': (VALID_CH_HEADER + '\n{"extra":"' + SENTINEL + '","kind":1}\n', '20990102', '^invalid changes\\.jsonl kind$'),
            'version_added extra field': (VALID_CH_HEADER + '\n{"extra":"' + SENTINEL + '","id":{"code":"fw-a","version":"1.0"},"kind":"version_added"}\n', '20990102', '^invalid changes\\.jsonl version record$'),
            'version_changed extra field': (VALID_CH_HEADER + '\n{"extra":"' + SENTINEL + '","fields":["name"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed record$'),
            'control_added extra field': (VALID_CH_HEADER + '\n{"extra":"' + SENTINEL + '","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control_added"}\n', '20990102', '^invalid changes\\.jsonl control record$'),
            'control_changed extra field': (VALID_CH_HEADER + '\n{"extra":"' + SENTINEL + '","fields":["title"],"id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^invalid changes\\.jsonl control_changed record$'),
            'version_superseded extra field': (VALID_CH_HEADER + '\n{"change":"added","extra":"' + SENTINEL + '","kind":"version_superseded","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl version lineage record$'),
            'version_superseded invalid successor': (VALID_CH_HEADER + '\n{"change":"added","kind":"version_superseded","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"BAD","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl version lineage record$'),
            'version_superseded invalid predecessor': (VALID_CH_HEADER + '\n{"change":"added","kind":"version_superseded","predecessor":{"code":"BAD","version":"1.0"},"successor":{"code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl version lineage record$'),
            'control_superseded extra field': (VALID_CH_HEADER + '\n{"change":"added","extra":"' + SENTINEL + '","kind":"control_superseded","predecessor":{"citation":"A-1","code":"fw-a","version":"1.0"},"successor":{"citation":"A-2","code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl control lineage record$'),
            'control_superseded invalid successor': (VALID_CH_HEADER + '\n{"change":"added","kind":"control_superseded","predecessor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"successor":{"citation":"","code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl control lineage record$'),
            'control_superseded invalid predecessor': (VALID_CH_HEADER + '\n{"change":"added","kind":"control_superseded","predecessor":{"citation":"","code":"fw-a","version":"1.0"},"successor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl control lineage record$'),
            'disallowed field on version_changed': (VALID_CH_HEADER + '\n{"fields":["title"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^unknown changes\\.jsonl changed field$'),
            'disallowed field on control_changed': (VALID_CH_HEADER + '\n{"fields":["name"],"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^unknown changes\\.jsonl changed field$'),
            'disallowed field on edge_changed': (VALID_CH_HEADER + '\n{"edge_kind":"within_version","fields":["relation"],"from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_changed","relation":"related","source":"invented","to":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n', '20990102', '^unknown changes\\.jsonl changed field$'),
            'unexpected access': (VALID_CH_HEADER + '\n{"access":{"after":"licensed","before":"free"},"fields":["name"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^unexpected changes\\.jsonl access field$'),
            'access null with access field': (VALID_CH_HEADER + '\n{"access":null,"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed access$'),
            'access enum invalid': (VALID_CH_HEADER + '\n{"access":{"after":"free","before":"public"},"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed access$'),
            'missing access': (VALID_CH_HEADER + '\n{"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed access$'),
            'same access': (VALID_CH_HEADER + '\n{"access":{"after":"free","before":"free"},"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed access$'),
            'version_changed invalid key': (VALID_CH_HEADER + '\n{"fields":["name"],"id":{"code":"BAD_CODE","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^invalid changes\\.jsonl version_changed record$'),
            'version_added then version_changed conflict': (VALID_CH_HEADER + '\n' + VALID_VER_ADDED + '\n{"fields":["name"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}\n', '20990102', '^conflicting or duplicate version change$'),
            'invalid version_added key': (VALID_CH_HEADER + '\n{"id":{"code":"BAD_CODE","version":"1.0"},"kind":"version_added"}\n', '20990102', '^invalid changes\\.jsonl version record$'),
            'invalid control_added key': (VALID_CH_HEADER + '\n{"id":{"citation":"","code":"fw-a","version":"1.0"},"kind":"control_added"}\n', '20990102', '^invalid changes\\.jsonl control record$'),
            'invalid control_removed key': (VALID_CH_HEADER + '\n{"id":{"citation":" ' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_removed"}\n', '20990102', '^invalid changes\\.jsonl control record$'),
            'invalid control_changed key': (VALID_CH_HEADER + '\n{"fields":["title"],"id":{"citation":"","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^invalid changes\\.jsonl control_changed record$'),
            'conflicting control_added and control_changed': (VALID_CH_HEADER + '\n{"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_added"}\n{"fields":["title"],"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^conflicting or duplicate control change$'),
            'conflicting control_added and control_removed': (VALID_CH_HEADER + '\n{"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_added"}\n{"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_removed"}\n', '20990102', '^conflicting or duplicate control change$'),
            'control_superseded self': (VALID_CH_HEADER + '\n{"change":"added","kind":"control_superseded","predecessor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"successor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"}}\n', '20990102', '^invalid changes\\.jsonl control lineage record$'),
            'control_amended bad change': (VALID_CH_HEADER + '\n{"change":"edited","kind":"control_amended","predecessor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"successor":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n', '20990102', '^invalid changes\\.jsonl control lineage record$'),
            'control_amended conflicting lineage': (VALID_CH_HEADER + '\n{"change":"added","kind":"control_amended","predecessor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"successor":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n{"change":"removed","kind":"control_amended","predecessor":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"successor":{"citation":"A-2","code":"fw-a","version":"1.0"}}\n', '20990102', '^conflicting or duplicate control lineage change$'),
            'version_superseded self': (VALID_CH_HEADER + '\n{"change":"added","kind":"version_superseded","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"fw-a","version":"1.0"}}\n', '20990102', '^invalid changes\\.jsonl version lineage record$'),
            'version_amended bad change': (VALID_CH_HEADER + '\n{"change":"edited","kind":"version_amended","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"fw-a","version":"2.0"}}\n', '20990102', '^invalid changes\\.jsonl version lineage record$'),
            'edge_added extra field': (VALID_CH_HEADER + '\n{"edge_kind":"cross_version","extra":"' + SENTINEL + '","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge_added","relation":"related","source":"invented","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}\n', '20990102', '^invalid changes\\.jsonl edge record$'),
            'edge_changed missing fields': (VALID_CH_HEADER + '\n{"edge_kind":"cross_version","from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_changed","relation":"related","source":"invented","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}\n', '20990102', '^invalid changes\\.jsonl edge record$'),
            'edge_added within_version self link': (VALID_CH_HEADER + '\n{"edge_kind":"within_version","from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_added","relation":"related","source":"invented","to":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"}}\n', '20990102', '^within_version self-link$'),
            'edge_removed control_law bad source': (VALID_CH_HEADER + '\n{"edge_kind":"control_law","from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_removed","relation":"related","source":"invented","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}\n', '20990102', '^invalid control_law source$'),
            'edge conflicting added and removed': (VALID_CH_HEADER + '\n{"edge_kind":"cross_version","from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_added","relation":"related","source":"invented","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}\n{"edge_kind":"cross_version","from":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"edge_removed","relation":"related","source":"invented","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}\n', '20990102', '^conflicting or duplicate edge change$'),
            'empty fields': (VALID_CH_HEADER + '\n{"fields":[],"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^invalid changes\\.jsonl fields set$'),
            'duplicate fields': (VALID_CH_HEADER + '\n{"fields":["title","title"],"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^changes\\.jsonl fields must be strictly sorted and unique$'),
            'unsorted fields': (VALID_CH_HEADER + '\n{"fields":["title","ordinal"],"id":{"citation":"' + SENTINEL + '","code":"fw-a","version":"1.0"},"kind":"control_changed"}\n', '20990102', '^changes\\.jsonl fields must be strictly sorted and unique$'),
            'duplicate record': (VALID_CH_HEADER + '\n' + VALID_VER_ADDED + '\n' + VALID_VER_ADDED + '\n', '20990102', '^conflicting or duplicate version change$'),
            'contradictory version op': (VALID_CH_HEADER + '\n' + VALID_VER_ADDED + '\n{"id":{"code":"fw-a","version":"1.0"},"kind":"version_removed"}\n', '20990102', '^conflicting or duplicate version change$'),
            'contradictory lineage op': (VALID_CH_HEADER + '\n{"change":"added","kind":"version_superseded","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"fw-a","version":"2.0"}}\n{"change":"removed","kind":"version_superseded","predecessor":{"code":"fw-a","version":"1.0"},"successor":{"code":"fw-a","version":"2.0"}}\n', '20990102', '^conflicting or duplicate version lineage change$'),
            'wrong order': (VALID_CH_HEADER + '\n' + VALID_VER_CHANGED + '\n' + VALID_VER_ADDED + '\n', '20990102', '^changes\\.jsonl records out of order or duplicate$'),
            'noncanonical json': ('{"baseline": true,"kind":"header","previous":null,"rel":"20990101","version":1}\n', '20990101', '^changes\\.jsonl line is not canonical JSON$'),
            'crlf': (VALID_BASE_HEADER + '\r\n', '20990101', '^changes\\.jsonl line is not canonical JSON$'),
            'missing lf': (VALID_BASE_HEADER, '20990101', '^changes\\.jsonl missing trailing LF$'),
            'missing header': (VALID_VER_ADDED + '\n', '20990102', '^changes\\.jsonl first line must be header$'),
            'repeated header': (VALID_CH_HEADER + '\n' + VALID_CH_HEADER + '\n', '20990102', '^changes\\.jsonl repeated header$'),
            'baseline with record': (VALID_BASE_HEADER + '\n' + VALID_VER_ADDED + '\n', '20990101', '^baseline changes\\.jsonl must have zero records$'),
            'baseline with previous': ('{"baseline":true,"kind":"header","previous":{"identity_sha256":"' + 'a' * 64 + '","rel":"20981231"},"rel":"20990101","version":1}\n', '20990101', '^baseline changes\\.jsonl must have null previous$'),
            'non-baseline with null previous': ('{"baseline":false,"kind":"header","previous":null,"rel":"20990102","version":1}\n', '20990102', '^invalid changes\\.jsonl previous reference$'),
        }
        for name, (payload, rel, pattern) in cases.items():
            with self.subTest(name=name):
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.module.validate_changes(self.write(payload), rel)
                self.assertNotIn(SENTINEL, str(caught.exception))

    def test_enforces_line_and_file_size_bounds_for_changes(self):
        path = self.write(VALID_BASE_HEADER + '\n')
        with patch.object(self.base, 'LINE_LIMIT', 32):
            with self.assertRaisesRegex(ValueError, '^changes\\.jsonl line exceeds 1 MiB$'):
                self.module.validate_changes(path, '20990101')
        with patch.object(self.base, 'FILE_LIMIT', 32):
            with self.assertRaisesRegex(ValueError, '^changes\\.jsonl file exceeds 64 MiB$'):
                self.module.validate_changes(path, '20990101')


if __name__ == '__main__':
    unittest.main()

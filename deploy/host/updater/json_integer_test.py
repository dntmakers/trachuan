import ast
import hashlib
import importlib.util
import json
import re
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock

from updater.deploy_activation_reconcile import Records
from updater.deploy_corpus_kind import LAW
from updater.deploy_io import decode
from updater.deploy_registry import Registry
from updater.deploy_store import Store
from updater.deploy_verify import rollback


def json_calls(source):
    tree = ast.parse(source)
    modules, functions, constructors, instances = set(), set(), set(), set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            modules.update(alias.asname or alias.name.split('.')[0] for alias in node.names
                           if alias.name in ('json', 'json.decoder'))
        elif isinstance(node, ast.ImportFrom) and node.module in ('json', 'json.decoder'):
            for alias in node.names:
                if alias.name == 'decoder' and node.module == 'json':
                    modules.add(alias.asname or alias.name)
                elif alias.name == '*':
                    functions.update(('load', 'loads'))
                    constructors.add('JSONDecoder')
                elif alias.name in ('load', 'loads'):
                    functions.add(alias.asname or alias.name)
                elif alias.name == 'JSONDecoder':
                    constructors.add(alias.asname or alias.name)
    def kind(value):
        if isinstance(value, ast.Name):
            if value.id in modules:
                return 'module'
            if value.id in functions:
                return 'function'
            if value.id in constructors:
                return 'constructor'
            if value.id in instances:
                return 'instance'
        if isinstance(value, ast.Attribute) and kind(value.value) == 'module':
            if value.attr in ('load', 'loads'):
                return 'function'
            if value.attr == 'decoder':
                return 'module'
            if value.attr == 'JSONDecoder':
                return 'constructor'
        if isinstance(value, ast.Call) and kind(value.func) == 'constructor':
            return 'instance'
        return None
    groups = {'module': modules, 'function': functions, 'constructor': constructors, 'instance': instances}
    while True:
        before = sum(map(len, groups.values()))
        for node in ast.walk(tree):
            if isinstance(node, (ast.Assign, ast.AnnAssign)):
                category = kind(node.value)
                targets = node.targets if isinstance(node, ast.Assign) else [node.target]
                if category:
                    groups[category].update(target.id for target in targets if isinstance(target, ast.Name))
        if before == sum(map(len, groups.values())):
            break
    found = []
    class Scan(ast.NodeVisitor):
        def __init__(self):
            self.scope = ['<module>']
        def visit_FunctionDef(self, node):
            self.scope.append(node.name)
            self.generic_visit(node)
            self.scope.pop()
        visit_AsyncFunctionDef = visit_FunctionDef
        def visit_Call(self, node):
            func = node.func
            if (kind(func) in ('function', 'constructor') or
                    isinstance(func, ast.Attribute) and func.attr in ('decode', 'raw_decode')
                    and kind(func.value) == 'instance'):
                found.append((self.scope[-1], node.lineno, node))
            self.generic_visit(node)
    Scan().visit(tree)
    return found


def included_host_python(path):
    return not path.name.endswith('_test.py') or (path.parent.name == 'updater' and path.name.startswith('deploy_'))


def unbounded_shell_json(path, text):
    allowed = {'render-units.sh': {
        'ba3db7e0e96ffd4be9cce11baef2df0bf4e2381fa644d7f1971e3866dcf72027',
        '36e22317f605885ce7466baaebfc873e62adff83b0b2c9f13653482b629795e3'}}
    pending = set(allowed.get(path, ()))
    def strip(match):
        block = match.group()
        digest = hashlib.sha256(block.encode()).hexdigest()
        if digest in pending:
            pending.remove(digest)
            return ''
        return block
    text = re.sub(r"python3 -I -c '[^']*'", strip, text)
    return bool(pending or re.search(r'(?<![.\w])json\b|\bJSONDecoder\b', text))


class IntegerBoundTest(unittest.TestCase):
    def setUp(self):
        if hasattr(sys, 'set_int_max_str_digits'):
            previous = sys.get_int_max_str_digits()
            sys.set_int_max_str_digits(0)
            self.addCleanup(sys.set_int_max_str_digits, previous)
        self.raw = b'{"value":' + b'9' * 4301 + b'}'

    def test_standalone_bounded_parsers_preserve_json_errors(self):
        root = Path(__file__).resolve().parents[1]
        names = ('backup_result.py', 'backup_status.py', 'ingress-hold.py', 'check-mounts.py',
                 'metrics/publish-metrics.py', 'updater/deploy_corpus_download.py')
        for name in names:
            with self.subTest(name=name):
                spec = importlib.util.spec_from_file_location('standalone_test', root / name)
                module = importlib.util.module_from_spec(spec)
                spec.loader.exec_module(module)
                with self.assertRaises(json.JSONDecodeError):
                    module.bounded_json(b'{')
                with self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
                    module.bounded_json(self.raw)
        from watch import network, storage
        for module in (network, storage):
            with self.subTest(name=module.__name__), self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
                module.bounded_json(self.raw)

    def test_standalone_helpers_match_shared_parser(self):
        from updater.deploy_io import parse_json
        from watch import network, storage
        root = Path(__file__).resolve().parents[1]
        modules = [network, storage]
        for name in ('backup_result.py', 'backup_status.py', 'ingress-hold.py', 'check-mounts.py',
                     'metrics/publish-metrics.py', 'updater/deploy_corpus_download.py'):
            spec = importlib.util.spec_from_file_location('standalone_test', root / name)
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            modules.append(module)
        inputs = (b'{"n":1,"flag":true,"f":1.5}', b'-' + b'9' * 4300,
                  b'9' * 4301, b'-' + b'9' * 4301, b'{', b'null')
        def outcome(parser, data):
            try:
                return 'ok', json.dumps(parser(data), sort_keys=True), type(parser(data))
            except (ValueError, RecursionError) as error:
                return 'error', type(error)
        for data in inputs:
            expected = outcome(parse_json, data)
            for module in modules:
                with self.subTest(module=module.__name__, size=len(data)):
                    self.assertEqual(outcome(module.bounded_json, data), expected)

    def test_embedded_shell_json_has_only_bounded_snippets(self):
        root = Path(__file__).resolve().parents[1]
        for path in root.rglob('*.sh'):
            if path.name.endswith('-test.sh'):
                continue
            with self.subTest(path=path):
                self.assertFalse(unbounded_shell_json(path.relative_to(root).as_posix(), path.read_text()))
        samples = ("python3 -c 'import json as j; j.loads(\"1\")'",
                   "python3 -c 'from json import loads; loads(\"1\")'",
                   "python3 -c 'from json.decoder import JSONDecoder; JSONDecoder()'")
        for sample in samples:
            with self.subTest(sample=sample):
                self.assertTrue(unbounded_shell_json('new.sh', sample))
        self.assertFalse(unbounded_shell_json('new.sh', 'cp input.json output.json'))
        original = (root / 'render-units.sh').read_text()
        self.assertTrue(unbounded_shell_json('render-units.sh', original.replace('> 4300', '> 4301', 1)))

    def test_guard_includes_installable_test_named_modules(self):
        self.assertTrue(included_host_python(Path('updater/deploy_example_test.py')))
        self.assertFalse(included_host_python(Path('updater/example_test.py')))
        self.assertFalse(included_host_python(Path('watch/example_test.py')))
        self.assertTrue(included_host_python(Path('watch/runtime.py')))

    def test_guard_recognizes_json_aliases_and_decoders(self):
        samples = ('import json as j\nj.loads("{}")', 'from json import loads as read\nread("{}")',
                   'from json import JSONDecoder as D\nD()',
                   'import json as j\nd = j.JSONDecoder()\nd.raw_decode("{}")',
                   'import json as j\nf = j.loads\nf("{}")', 'from json import *\nloads("{}")',
                   'import json as j\nf: object = j.loads\nf("{}")',
                   'from json.decoder import JSONDecoder as D\nD()',
                   'import json.decoder as jd\njd.JSONDecoder()')
        for source in samples:
            with self.subTest(source=source):
                self.assertTrue(json_calls(source))
        for method in ('decode', 'raw_decode'):
            source = 'import json as j\nd = j.JSONDecoder()\nd.' + method + '("{}")'
            self.assertTrue(any(isinstance(node.func, ast.Attribute) and node.func.attr == method
                                for _, _, node in json_calls(source)))

    def test_attestation_envelopes_reject_oversized_integer(self):
        from updater.deploy_verify import envelopes
        with self.assertRaisesRegex(ValueError, '^invalid attestation envelope$'):
            envelopes(b'{"payload":"e30=","number":' + b'9' * 4301 + b'}')

    def test_json_readers_use_bounded_helper(self):
        root = Path(__file__).resolve().parents[1]
        allowed = {
            ('updater/deploy_io.py', 'decoder'): 'shared bounded streaming decoder',
            ('updater/deploy_io.py', 'parse_json'): 'shared bounded parser',
            ('updater/deploy_embedding_pairs.py', 'parse_exact'): 'number tokens stay text for Go parity; docs/design/embedding-registry-rules.md',
            ('watch/network.py', 'bounded_json'): 'installed standalone watch module',
            ('watch/storage.py', 'bounded_json'): 'installed standalone watch module',
            ('backup_result.py', 'bounded_json'): 'installed standalone backup module',
            ('backup_status.py', 'bounded_json'): 'installed standalone backup module',
            ('ingress-hold.py', 'bounded_json'): 'installed standalone ingress gate',
            ('check-mounts.py', 'bounded_json'): 'standalone mount checker',
            ('metrics/publish-metrics.py', 'bounded_json'): 'installed standalone metrics publisher',
            ('updater/deploy_corpus_download.py', 'bounded_json'): 'isolated SDK subprocess',
            ('updater/released_pins.py', 'release_floor'): 'test harness reads checked-in policy',
            ('updater/released_host_fixture.py', 'serve'): 'disposable host fixture reads its installed policy',
            ('updater/released_host_fixture.py', 'calls'): 'disposable host fixture reads its own stub logs',
            ('updater/ingress_gate_driver.py', 'gate_verdict'): 'test driver reads its own subprocess output',
            ('updater/ingress_table_space.py', 'body'): 'test model reads its own generated data',
            ('updater/ingress_vectors.py', 'fixtures'): 'test fixture reader',
            ('updater/proof.py', 'run'): 'proof reads its own log',
            ('updater/deploy_ingress_alias_groups.py', '<module>'): 'generated constants',
        }
        found, counts = [], {}
        for path in root.rglob("*.py"):
            if not included_host_python(path):
                continue
            relative = path.relative_to(root).as_posix()
            for scope, line, node in json_calls(path.read_text()):
                key = (relative, scope)
                if key not in allowed:
                    found.append((relative, scope, line))
                else:
                    counts[key] = counts.get(key, 0) + 1
                    if scope in ("bounded_json", "parse_json", "decoder"):
                        self.assertTrue(any(option.arg == "parse_int" for option in node.keywords), key)
        self.assertEqual(found, [])
        self.assertEqual(counts, dict.fromkeys(allowed, 1))

    def test_unwrapped_parser_preserves_json_error_class(self):
        from updater.deploy_io import parse_json
        with self.assertRaises(json.JSONDecodeError):
            parse_json(b'{')
        with self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
            parse_json(self.raw)

    def test_shared_decode_rejects_long_integer_by_default(self):
        with self.assertRaisesRegex(ValueError, '^invalid input JSON$'):
            decode(self.raw, 'input')

    def test_rollback_rejects_long_integer(self):
        with self.assertRaisesRegex(ValueError, '^invalid rollback manifest JSON$'):
            rollback(self.raw)

    def test_registry_artifact_rejects_long_integer(self):
        registry = Registry({}, lambda *args, **kwargs: self.raw)
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(ValueError, '^invalid artifact manifest JSON$'):
                registry._fetch_digest('example', 'sha256:' + 'a' * 64, directory, 'release', False)

    def test_store_retained_manifest_rejects_long_integer(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            paths = SimpleNamespace(state=root, bundles=root / 'bundles')
            store = Store(paths, {}, None)
            digest = 'a' * 64
            artifact = store.directory / digest
            artifact.mkdir(parents=True)
            (artifact / 'manifest.json').write_bytes(self.raw)
            state = SimpleNamespace(data={'active': digest, 'retained': [], 'journal': None, 'installed_bundle': None})
            with mock.patch('updater.deploy_store.pinned', return_value=set()):
                with self.assertRaisesRegex(ValueError, '^invalid retained manifest JSON$'):
                    store.prune(state)

    def test_reconcile_retained_manifest_rejects_long_integer(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            digest = hashlib.sha256(self.raw).hexdigest()
            artifact = root / LAW.artifacts / digest
            artifact.mkdir(parents=True)
            (artifact / 'manifest.json').write_bytes(self.raw)
            records = Records(root, LAW, None)
            self.assertIsNone(records.manifest(LAW, digest))

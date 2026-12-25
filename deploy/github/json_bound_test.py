import ast
import hashlib
import json
import re
from pathlib import Path
import sys
import unittest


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


def unbounded_shell_json(path, text):
    allowed = {}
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


class JsonBoundTest(unittest.TestCase):
    def setUp(self):
        if hasattr(sys, 'set_int_max_str_digits'):
            previous = sys.get_int_max_str_digits()
            sys.set_int_max_str_digits(0)
            self.addCleanup(sys.set_int_max_str_digits, previous)

    def test_helper_bounds_custom_and_default_integer_parsers(self):
        from json_parse import loads
        for digits in (4300, 4301):
            data = b'{"value":' + b'9' * digits + b'}'
            for parser in (int, str, float):
                with self.subTest(digits=digits, parser=parser):
                    if digits == 4300:
                        self.assertIsInstance(loads(data, parse_int=parser)['value'], parser)
                    else:
                        with self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
                            loads(data, parse_int=parser)
        with self.assertRaises(json.JSONDecodeError):
            loads(b'{')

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

    def test_cache_pages_rejects_oversized_integer(self):
        from cache_prune import pages
        with self.assertRaisesRegex(ValueError, '^JSON integer too long$'):
            list(pages('{"actions_caches":[],"number":' + '9' * 4301 + '}'))

    def test_embedded_shell_json_is_refused(self):
        root = Path(__file__).resolve().parent
        scripts = list(root.rglob('*.sh'))
        self.assertTrue(scripts)
        for path in scripts:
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

    def test_json_readers_use_bounded_helper(self):
        root = Path(__file__).resolve().parent
        allowed = {
            ('json_parse.py', 'decoder'): 'shared bounded streaming decoder',
            ('json_parse.py', 'loads'): 'shared bounded parser preserves JSON decoder errors',
            ('corpus_projection.py', 'canonical_payload'): 'integer tokens stay text for Go parity; docs/design/release-changes-encoding.md',
            ('embedding_pairs.py', 'parse_exact'): 'number tokens stay text for Go parity; docs/design/embedding-registry-rules.md',
            ('corpus_gap_wire.py', 'predecessor_json'): 'integer parser enforces int64',
        }
        found, counts = [], {}
        for path in root.rglob("*.py"):
            if path.name.endswith(("_test.py", "_test_support.py")):
                continue
            relative = path.relative_to(root).as_posix()
            for scope, line, node in json_calls(path.read_text()):
                key = (relative, scope)
                if key not in allowed:
                    found.append((relative, scope, line))
                else:
                    counts[key] = counts.get(key, 0) + 1
                    if scope in ("loads", "decoder"):
                        self.assertTrue(any(option.arg == "parse_int" for option in node.keywords), key)
        self.assertEqual(found, [])
        self.assertEqual(counts, dict.fromkeys(allowed, 1))

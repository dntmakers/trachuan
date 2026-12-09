import importlib.util
import json
import os
from pathlib import Path
import pkgutil
import subprocess
import sys
import sysconfig
import unittest

from . import deploy_ingress_codec as codec


HELPER = Path(__file__).resolve().parent.parent / 'ingress-hold.py'
CORPUS = Path(__file__).resolve().parent / 'fixtures/ingress/projection.json'


def load_helper():
    spec = importlib.util.spec_from_file_location('ingress_gate_helper', HELPER)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def stdlib_names():
    paths = sysconfig.get_paths()
    places = [paths['stdlib'], os.path.join(paths['platstdlib'], 'lib-dynload')]
    return set(sys.builtin_module_names) | {module.name for module in pkgutil.iter_modules(places)}


def vectors():
    return json.loads(CORPUS.read_bytes())['vectors']


class GateParityTest(unittest.TestCase):
    def test_corpus_covers_each_projection_kind(self):
        items = vectors()
        self.assertEqual((len(items), sum(item['accept'] for item in items)), (85, 8))
        for kind in ('CapabilitySelection', 'BootElection', 'Permit'):
            self.assertTrue(any(item['kind'] == kind and item['accept'] for item in items))
            self.assertTrue(any(item['kind'] == kind and not item['accept'] for item in items))

    def test_updater_and_in_process_gate_agree(self):
        helper = load_helper()
        for item in vectors():
            raw = bytes.fromhex(item['raw_hex'])
            with self.subTest(kind=item['kind'], raw=raw[:60]):
                if item['accept']:
                    self.assertEqual(codec.decode(item['kind'], raw).value(), item['value'])
                    self.assertEqual(helper.decode_gate_record(item['kind'], raw), item['value'])
                    continue
                if item['kind'] in ('CapabilitySelection', 'BootElection', 'Permit'):
                    with self.assertRaises(codec.Invalid):
                        codec.decode(item['kind'], raw)
                with self.assertRaises(ValueError):
                    helper.decode_gate_record(item['kind'], raw)

    def test_isolated_standalone_gate_agrees(self):
        program = ('import json, runpy, sys\n'
                   'ns = runpy.run_path(sys.argv[1])\n'
                   'out = []\n'
                   'for item in json.loads(sys.stdin.read()):\n'
                   '    try:\n'
                   '        out.append(ns["decode_gate_record"](item["kind"], bytes.fromhex(item["raw_hex"])))\n'
                   '    except ValueError:\n'
                   '        out.append(None)\n'
                   'print(json.dumps([sorted(sys.modules), out]))\n')
        items = vectors()
        result = subprocess.run([sys.executable, '-I', '-c', program, str(HELPER)], input=json.dumps(items),
                                capture_output=True, text=True, check=True, cwd='/')
        modules, outcome = json.loads(result.stdout)
        self.assertEqual(outcome, [item['value'] if item['accept'] else None for item in items])
        self.assertFalse([name for name in modules if name.startswith(('updater', 'deploy_'))])
        bare = program.split('ns = ')[0] + 'print(json.dumps(sorted(sys.modules)))\n'
        baseline = subprocess.run([sys.executable, '-I', '-c', bare], capture_output=True, text=True, check=True, cwd='/')
        added = {name.split('.')[0] for name in set(modules) - set(json.loads(baseline.stdout))}
        self.assertEqual(added - stdlib_names(), set())


if __name__ == '__main__':
    unittest.main()

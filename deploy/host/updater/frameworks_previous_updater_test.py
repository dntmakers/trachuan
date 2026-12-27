import importlib
import importlib.util
import json
import sys
import unittest
from unittest import mock

from updater.released_pins import pinned
from updater.world_test import FrameworksCase


PACKAGE = 'previous_released_updater'


def released(name):
    if PACKAGE not in sys.modules:
        root = pinned()[-1] / 'updater'
        spec = importlib.util.spec_from_file_location(PACKAGE, root / '__init__.py', submodule_search_locations=[str(root)])
        package = importlib.util.module_from_spec(spec)
        sys.modules[PACKAGE] = package
        spec.loader.exec_module(package)
    return importlib.import_module(PACKAGE + '.' + name)


class PreviousUpdaterTest(FrameworksCase, unittest.TestCase):
    def setUp(self):
        with mock.patch.object(sys, 'dont_write_bytecode', True):
            self.corpus, self.kinds = released('deploy_corpus'), released('deploy_corpus_kind')
        super().setUp()
        self.m['previous'] = None

    def publish(self, schema_version):
        self.m['schema_version'] = schema_version
        self.write_manifest()

    def run_previous(self):
        phase = self.corpus.Corpus(self.state, self.store, self.host, self.rules, self.registry, database=self.db,
                                   prepare=self.prepare, clock=lambda: self.now, kind=self.kinds.FRAMEWORKS)
        phase.resources = mock.Mock()
        phase.engine.steps = self.db
        phase.download = mock.Mock(return_value=self.paths.root / 'dump')
        return phase.run(self.paths.state / 'run', 'activate'), phase.download

    def test_the_previous_updater_activates_schema_two(self):
        self.publish(2)
        done, _ = self.run_previous()
        self.assertTrue(done)
        self.assertEqual(self.result()['message'], 'frameworks release activated')
        self.assertEqual(self.db.pointer_value, self.m['database'])

    def test_the_previous_updater_refuses_schema_three_and_the_new_one_activates_it(self):
        self.publish(3)
        accepted = json.dumps(self.state.data['accepted'], sort_keys=True)
        done, download = self.run_previous()
        self.assertFalse(done)
        result = self.result()
        self.assertEqual((result['status'], result['step'], result['message']),
                         ('failed', 'manifest', 'unsupported frameworks schema version'))
        self.assertEqual(json.dumps(self.state.data['accepted'], sort_keys=True), accepted)
        self.assertEqual(self.records_of_kind(), {})
        self.assertEqual((self.db.rows, self.db.log, self.db.databases, self.db.swaps), ([], [], {}, []))
        self.assertIsNone(self.db.pointer_value)
        download.assert_not_called()
        self.assertTrue(self.again())
        self.assertEqual((self.result()['status'], self.result()['step']), ('waiting', 'compatibility'))
        self.assertEqual((self.db.rows, self.db.log), ([], []))
        self.db.describe.return_value = dict(self.description(self.m), schema_versions=[2, 3])
        self.assertTrue(self.again())
        self.assertEqual(self.result()['message'], 'frameworks release activated')
        self.assertEqual(self.db.pointer_value, self.m['database'])


if __name__ == '__main__':
    unittest.main()

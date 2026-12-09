import unittest
from types import SimpleNamespace
from pathlib import Path
from unittest.mock import Mock

from updater.deploy_store import Store


class InstalledBundleTest(unittest.TestCase):
    def test_installed_resolves_only_active_or_journal_members(self):
        candidates = {name: SimpleNamespace(manifest={'host_bundle': {'sha256': digest}})
                      for name, digest in (('active', 'a'), ('target', 'b'), ('previous', 'c'), ('retired', 'd'))}
        store = Store(SimpleNamespace(state=Path('/synthetic')), None, None)
        store.load = Mock(side_effect=lambda name: candidates[name])
        state = SimpleNamespace(data={'active': 'active', 'installed_bundle': 'b',
                                      'journal': {'target': 'target', 'previous': 'previous', 'status': 'started'}})
        self.assertIs(store.installed(state), candidates['target'])
        state.data['installed_bundle'] = 'c'
        self.assertIs(store.installed(state), candidates['previous'])
        for value in (None, 'd'):
            state.data['installed_bundle'] = value
            with self.assertRaises(ValueError):
                store.installed(state)

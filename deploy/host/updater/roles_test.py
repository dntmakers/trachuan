import unittest

from updater import deploy_roles as r


class RestoreRoleTest(unittest.TestCase):
    def test_legacy_map_gives_both_kinds_to_activator(self):
        for kind in ('law', 'frameworks'):
            with self.subTest(kind=kind):
                self.assertEqual(r.restore_role('legacy', kind), ('activator', 'activator_db_password'))

    def test_split_map_gives_frameworks_its_own_login_and_secret(self):
        self.assertEqual(r.restore_role('split', 'law'), ('activator', 'activator_db_password'))
        self.assertEqual(r.restore_role('split', 'frameworks'),
                         ('frameworks_activator', 'frameworks_activator_db_password'))

    def test_unknown_kinds_and_maps_are_refused(self):
        for mode, kind in (('legacy', 'auth'), ('split', ''), ('split', None), ('split', 'Law'),
                           ('shared', 'law'), (None, 'law'), ('', 'frameworks'), ('SPLIT', 'frameworks')):
            with self.subTest(mode=mode, kind=kind), self.assertRaises(ValueError):
                r.restore_role(mode, kind)


class RolesTest(unittest.TestCase):
    def test_default_is_the_legacy_map(self):
        roles = r.Roles()
        self.assertEqual(roles.mode, 'legacy')
        self.assertFalse(roles.split)

    def test_an_unknown_map_is_refused_at_construction(self):
        for mode in ('shared', '', None, 'Split'):
            with self.subTest(mode=mode), self.assertRaises(ValueError):
                r.Roles(mode)

    def test_lock_holder_is_activator_before_split_and_auth_owner_after(self):
        self.assertEqual(r.Roles('legacy').lock(), ('activator', 'activator_db_password'))
        self.assertEqual(r.Roles('split').lock(), ('auth_owner', 'auth_db_password'))

    def test_restorers_lists_each_restore_login_once(self):
        self.assertEqual([role.name for role in r.Roles('legacy').restorers()], ['activator'])
        self.assertEqual([role.name for role in r.Roles('split').restorers()], ['activator', 'frameworks_activator'])

    def test_each_restore_client_reaches_only_postgres_and_its_kind(self):
        roles = r.Roles('split')
        self.assertEqual(roles.database('law', 'corpus_vn_20990101_1'), 'corpus_vn_20990101_1')
        self.assertEqual(roles.database('frameworks', 'frameworks_20990101'), 'frameworks_20990101')
        for kind in ('law', 'frameworks'):
            self.assertEqual(roles.database(kind, 'postgres'), 'postgres')
        for kind, name in (('law', 'frameworks_20990101'), ('frameworks', 'corpus_vn_20990101_1'),
                           ('law', 'auth'), ('frameworks', 'auth'), ('law', 'template1'), ('law', None),
                           ('frameworks', 'postgres '), ('auth', 'postgres')):
            with self.subTest(kind=kind, name=name), self.assertRaises(ValueError):
                roles.database(kind, name)

    def test_entrants_follow_the_split_host_policy_only(self):
        self.assertIsNone(r.Roles('legacy').entrants('law'))
        self.assertIsNone(r.Roles('legacy').entrants('frameworks'))
        self.assertEqual(r.Roles('split').entrants('law'), ('activator', 'corpus_reader', 'postgres'))
        self.assertEqual(r.Roles('split').entrants('frameworks'), ('frameworks_activator', 'corpus_reader', 'postgres'))

    def test_preparation_owner_is_postgres_only_in_the_split_map(self):
        self.assertEqual(r.Roles('legacy').preparer('frameworks'), 'activator')
        self.assertEqual(r.Roles('split').preparer('law'), 'postgres')
        self.assertEqual(r.Roles('split').preparer('frameworks'), 'postgres')


if __name__ == '__main__':
    unittest.main()

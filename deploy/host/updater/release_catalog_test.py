import unittest

from updater import deploy_frameworks_check as frameworks
from updater import deploy_release_catalog as catalog
from updater.corpus_verify_test import manifest
from updater.frameworks_check_test import UNQUALIFIED


class LawCatalogTest(unittest.TestCase):
    def setUp(self):
        self.sql = catalog.law(manifest()['extensions'])

    def test_frameworks_and_law_compare_the_same_snapshot(self):
        self.assertIs(frameworks.snapshot, catalog.snapshot)
        self.assertIs(frameworks.KINDS, catalog.KINDS)
        self.assertIn(catalog.SNAPSHOT, self.sql)

    def test_only_the_manifest_extensions_are_expected_in_public_and_owned_by_a_superuser(self):
        self.assertIn("('extension','ltree','1.3 public superuser')", self.sql)
        self.assertIn("('extension','vector','0.8.1 public superuser')", self.sql)
        self.assertEqual(self.sql.count("('extension',"), 2)
        self.assertNotIn("('setting',", self.sql)

    def test_pg_prewarm_is_optional_but_must_be_in_public_and_owned_by_a_superuser(self):
        self.assertIn("f.kind='extension' AND f.identity='pg_prewarm' AND f.definition LIKE '% public superuser'", self.sql)
        self.assertNotIn("('extension','pg_prewarm'", self.sql)

    def test_every_catalog_name_is_qualified_and_only_the_first_kind_is_returned(self):
        self.assertEqual(UNQUALIFIED.findall(self.sql), [])
        self.assertTrue(self.sql.endswith("SELECT coalesce((SELECT kind FROM differences ORDER BY kind LIMIT 1),'ok');\n"))
        self.assertNotIn('identity FROM differences', self.sql)

    def test_access_entries_are_in_the_snapshot_and_refused_before_the_owner_grants(self):
        self.assertIn('access', catalog.KINDS)
        for word in ('pg_catalog.aclexplode(c.relacl)', 'pg_catalog.aclexplode(a.attacl)',
                     'pg_catalog.aclexplode(n.nspacl)', 'pg_catalog.pg_default_acl d', 'x.grantee<>c.relowner',
                     "pg_catalog.aclexplode(coalesce(d.datacl,pg_catalog.acldefault('d',d.datdba)))",
                     'x.grantee<>d.datdba',
                     "x.privilege_type='USAGE'"):
            self.assertIn(word, catalog.SNAPSHOT)
        self.assertNotIn("'relation corpus_reader SELECT'", self.sql)
        self.assertNotIn("'database corpus_reader CONNECT'", self.sql)

    def test_after_the_owner_grants_only_the_reader_grants_are_allowed(self):
        sql = catalog.law(manifest()['extensions'], 'corpus_reader', True)
        for allowed in ("'relation corpus_reader SELECT'", "'schema corpus_reader USAGE'",
                        "'database corpus_reader CONNECT'", "'default superuser public r corpus_reader SELECT'",
                        "'default superuser public S corpus_reader SELECT'"):
            self.assertIn(allowed, sql)
        self.assertNotIn('INSERT', sql)
        with self.assertRaises(ValueError):
            catalog.law(manifest()['extensions'], 'reader"; DROP', True)

    def test_retained_database_compares_extensions_without_their_versions(self):
        sql = catalog.law(manifest()['extensions'], 'corpus_reader', True, True)
        self.assertIn("('extension','vector',NULL)", sql)
        self.assertNotIn('0.8.1', sql)
        self.assertIn("f.kind='extension' AND f.definition NOT LIKE '% public superuser'", sql)

    def test_split_map_compares_role_settings_only_for_logins_the_host_admits(self):
        sql = catalog.law(manifest()['extensions'], entrants=('activator', 'corpus_reader', 'postgres'))
        self.assertIn("WHERE d.datname=pg_catalog.current_database() AND (s.setrole=0::oid OR "
                      "pg_catalog.pg_get_userbyid(s.setrole)::text IN ('activator','corpus_reader','postgres'))", sql)
        self.assertNotIn('pg_get_userbyid(s.setrole)::text IN', self.sql)
        self.assertEqual(catalog.snapshot(), catalog.SNAPSHOT)
        with self.assertRaises(ValueError):
            catalog.snapshot(("activator') OR TRUE --",))

    def test_new_targets_refuse_large_objects_and_any_login_that_can_create_one(self):
        self.assertIn('large object', catalog.KINDS)
        self.assertIn("SELECT 'large object' WHERE EXISTS(SELECT FROM pg_catalog.pg_largeobject_metadata)", self.sql)
        for word in ("ARRAY['pg_catalog.lo_creat(integer)','pg_catalog.lo_create(oid)',"
                     "'pg_catalog.lo_from_bytea(oid,bytea)','pg_catalog.lo_import(text)',"
                     "'pg_catalog.lo_import(text,oid)']::pg_catalog.regprocedure[]",
                     'r.rolcanlogin AND NOT r.rolsuper',
                     "pg_catalog.has_function_privilege(r.oid,f.p,'EXECUTE')"):
            self.assertIn(word, self.sql)
        retained = catalog.law(manifest()['extensions'], 'corpus_reader', True, True)
        self.assertIn('pg_catalog.pg_largeobject_metadata', retained)
        self.assertNotIn('has_function_privilege', retained)

    def test_extension_names_must_be_plain(self):
        with self.assertRaises(ValueError):
            catalog.law({'vector; DROP': '1'})


if __name__ == '__main__':
    unittest.main()

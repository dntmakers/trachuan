from pathlib import Path
import re
import tempfile
import unittest

from updater.auth_session_test import KINDS, UNQUALIFIED_TABLE
from updater.deploy_corpus_kind import FRAMEWORKS, LAW
from updater.deploy_host import Host
from updater.deploy_io import CommandError
from updater.deploy_release_shape import HEALTHY, SHAPE, TABLES
from updater.deploy_release_tables import TableFailure, TableShapeChanged, Tables
from updater.deploy_release_target import Waiting
from updater.deploy_store import Paths
from updater.test_user_support import fake_runner


def shape(**changes):
    rows = []
    for table in TABLES:
        row = dict(relkind='r', security='f', forced='f', triggers='0', rules='0', policies='0', children='0',
                   references='0', dependencies='0')
        row.update(changes.get(table, {}))
        rows.append('|'.join((table, row['relkind'], row['security'], row['forced'], row['triggers'],
                              row['rules'], row['policies'], row['children'], row['references'],
                              row['dependencies'])))
    return '\n'.join(rows)


class Fixture:
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.calls = []
        self.shape = shape()
        self.reply = ''
        self.failure = None
        self.host = Host(Paths(Path(self.work.name)), self.runner)

    @fake_runner(sees_shape=True)
    def runner(self, args, **kwargs):
        self.calls.append((args, kwargs))
        if self.failure:
            raise self.failure
        return (self.shape if kwargs['input'] == SHAPE.encode() else self.reply).encode()

    def inputs(self):
        return [kwargs['input'].decode() for _, kwargs in self.calls]

    def modes(self):
        return [re.search(r'default_transaction_read_only=(\w+)', next(arg for arg in args if arg.startswith('PGOPTIONS='))).group(1)
                for args, _ in self.calls]


class HealthyShapeTest(Fixture, unittest.TestCase):
    def test_the_catalog_is_checked_once_and_before_the_first_statement(self):
        for _, kind, _, _ in KINDS:
            self.calls.clear()
            tables = Tables(self.host, kind)
            tables.pointer()
            tables.pointer()
            self.assertEqual(self.inputs()[0], SHAPE)
            self.assertEqual(self.inputs().count(SHAPE), 1)
            self.assertEqual(len(self.calls), 3)

    def test_a_write_is_preceded_by_a_read_only_check(self):
        for _, kind, sql, row in KINDS:
            self.calls.clear()
            self.reply = ''
            Tables(self.host, kind).forget(row()['database_name'])
            self.assertEqual(self.inputs()[0], SHAPE)
            self.assertEqual(self.modes(), ['on', 'off'])
            self.assertNotEqual(self.inputs()[1], SHAPE)

    def test_every_path_checks_before_its_first_table_access(self):
        calls = ((lambda tables: tables.pointer(), ''), (lambda tables: tables.protected(), '[]'),
                 (lambda tables: tables.operations(), '[]'), (lambda tables: tables.close_open(), ''),
                 (lambda tables: tables.forget('corpus_vn_20990101_1'), ''))
        for call, reply in calls:
            self.calls.clear()
            self.reply = reply
            call(Tables(self.host, LAW))
            self.assertEqual(self.inputs()[0], SHAPE)
            self.assertEqual(len(self.calls), 2)

    def test_each_instance_checks_for_itself(self):
        Tables(self.host, LAW).pointer()
        Tables(self.host, FRAMEWORKS).pointer()
        self.assertEqual(self.inputs().count(SHAPE), 2)

    def test_the_healthy_answer_is_the_four_ordinary_tables(self):
        self.assertEqual(HEALTHY, shape())
        self.assertEqual(TABLES, ('corpus_release', 'frameworks_release', 'release_journal', 'retired_release'))


class DeviationTest(Fixture, unittest.TestCase):
    CASES = (
        ('relkind', dict(relkind='v')), ('relkind', dict(relkind='m')), ('relkind', dict(relkind='f')),
        ('relkind', dict(relkind='p')), ('trigger', dict(triggers='1')), ('rule', dict(rules='1')),
        ('policy', dict(policies='1')), ('row security', dict(security='t')), ('row security', dict(forced='t')),
        ('inheritance', dict(children='1')), ('reference', dict(references='1')),
        ('dependency', dict(dependencies='1')), ('dependency', dict(dependencies='7')),
    )

    def test_each_deviation_waits_with_a_fixed_cause_and_sends_nothing_else(self):
        for table in TABLES:
            for kind, change in self.CASES:
                with self.subTest(table=table, kind=kind, change=change):
                    self.calls.clear()
                    self.shape = shape(**{table: change})
                    with self.assertRaises(TableShapeChanged) as raised:
                        Tables(self.host, LAW).pointer()
                    self.assertIsInstance(raised.exception, TableFailure)
                    self.assertIsInstance(raised.exception, Waiting)
                    self.assertEqual(str(raised.exception), 'release table shape changed: ' + table + ' ' + kind)
                    self.assertEqual(self.inputs(), [SHAPE])

    def test_a_write_is_never_sent_after_a_deviation(self):
        self.shape = shape(release_journal=dict(triggers='2'))
        for _, kind, sql, row in KINDS:
            self.calls.clear()
            tables = Tables(self.host, kind)
            for call in (lambda: tables.append(row(), 'started'), lambda: tables.close_open(),
                         lambda: tables.forget(row()['database_name']), lambda: tables.swap(sql.activate(row()), row())):
                with self.assertRaises(TableShapeChanged):
                    call()
            self.assertEqual(self.inputs(), [SHAPE] * 4)

    def test_a_deviation_is_not_remembered_as_checked(self):
        tables = Tables(self.host, LAW)
        self.shape = shape(corpus_release=dict(relkind='v'))
        with self.assertRaises(TableShapeChanged):
            tables.pointer()
        self.shape = shape()
        tables.pointer()
        self.assertEqual(self.inputs()[-1], law_current())

    def test_the_first_deviation_in_table_order_is_named(self):
        self.shape = shape(frameworks_release=dict(rules='1'), corpus_release=dict(policies='1', triggers='1'))
        with self.assertRaisesRegex(TableShapeChanged, 'corpus_release trigger$'):
            Tables(self.host, LAW).pointer()


def law_current():
    return LAW.sql.current(LAW.pointer_country)


def broken(row):
    return shape().replace('|r|f|f|0|0|0|0|0|0', row, 1)


class MalformedAnswerTest(Fixture, unittest.TestCase):
    ANSWERS = (
        '', '\n', shape().rsplit('\n', 1)[0], shape() + '\n' + shape().split('\n')[0],
        shape().replace('corpus_release|', 'other_table|'),
        shape().replace('release_journal|', 'corpus_release|'),
        broken('|r|f|f|0|0|0|0|0'), broken('|r|f|f|0|0|0|0|0|0|0'), broken('|r|x|f|0|0|0|0|0|0'),
        broken('|rr|f|f|0|0|0|0|0|0'), broken('|r|f|f|x|0|0|0|0|0'), broken('|r|f|f|-1|0|0|0|0|0'),
        broken('|r|f|f| 0|0|0|0|0|0'), broken('|r|f|f||0|0|0|0|0'), broken('|r|f|f|0|0|0|0|0|0\r'),
        broken('|r|f|f|0|0|0|0|x|0'), broken('|r|f|f|0|0|0|0|0|1234567890'), broken('|r|f|f|0|0|0|0|0|'),
        'ERROR: relation does not exist', 'null', '[]',
        shape().replace('corpus_release|r', 'Corpus_Release|r', 1),
    )

    def test_a_malformed_answer_waits_without_the_reply_and_without_a_deviation_cause(self):
        for answer in self.ANSWERS:
            with self.subTest(answer=answer):
                self.calls.clear()
                self.shape = answer
                with self.assertRaises(TableFailure) as raised:
                    Tables(self.host, LAW).pointer()
                self.assertNotIsInstance(raised.exception, TableShapeChanged)
                self.assertEqual(str(raised.exception), 'auth tables unreadable')
                self.assertEqual(self.inputs(), [SHAPE])

    def test_a_hostile_answer_is_never_echoed(self):
        self.shape = shape().replace('corpus_release|r', "x'; DROP TABLE y;--|r", 1)
        with self.assertRaises(TableFailure) as raised:
            Tables(self.host, LAW).pointer()
        self.assertNotIn('DROP', str(raised.exception))

    def test_a_failed_client_is_a_table_failure_before_any_statement(self):
        self.failure = CommandError('command failed', detail='psql: exit 2')
        with self.assertRaises(TableFailure) as raised:
            Tables(self.host, LAW).pointer()
        self.assertNotIsInstance(raised.exception, TableShapeChanged)
        self.assertEqual(str(raised.exception), 'auth tables unavailable')
        self.assertEqual(self.inputs()[0], SHAPE)
        self.assertNotIn(law_current(), self.inputs())

    def test_an_undecodable_answer_is_a_table_failure(self):
        def bad(args, **kwargs):
            raise UnicodeDecodeError('utf-8', b'\xff', 0, 1, 'invalid')

        with self.assertRaises(TableFailure):
            Tables(Host(Paths(Path(self.work.name)), fake_runner(sees_shape=True)(bad)), LAW).pointer()


class ShapeQueryTest(unittest.TestCase):
    def test_the_query_is_one_read_only_pg_catalog_select(self):
        self.assertTrue(SHAPE.startswith('SELECT '))
        self.assertEqual(SHAPE.count(';'), 1)
        self.assertTrue(SHAPE.rstrip().endswith(';'))
        self.assertIsNone(re.search(r'\b(INSERT|UPDATE|DELETE|ALTER|DROP|CREATE|GRANT|REVOKE|TRUNCATE|SET|COPY)\b', SHAPE))

    def test_every_object_is_schema_qualified(self):
        self.assertEqual(UNQUALIFIED_TABLE.findall(SHAPE), [])
        for catalog in ('pg_class', 'pg_namespace', 'pg_trigger', 'pg_rewrite', 'pg_policy', 'pg_inherits',
                        'pg_constraint', 'pg_depend', 'pg_index', 'pg_attrdef', 'pg_attribute', 'pg_type', 'pg_proc',
                        'pg_operator', 'pg_opclass', 'pg_opfamily'):
            self.assertIn('pg_catalog.' + catalog, SHAPE)
        for name in re.findall(r'(?:FROM|JOIN)\s+([a-z_.]+)', SHAPE):
            self.assertTrue(name.startswith('pg_catalog.'), name)
        self.assertIn("n.nspname OPERATOR(pg_catalog.=) 'public'", SHAPE)

    def test_every_operator_is_schema_qualified(self):
        text = re.sub(r"'[^']*'", "''", SHAPE)
        text = re.sub(r'OPERATOR\(pg_catalog\.[-+*/<>=~!@#%^&|?]+\)', 'OPERATOR', text)
        text = text.replace('count(*)', 'count')
        self.assertEqual(re.findall(r'[-+*/<>=~!@#%^&|?]+', text), [])
        self.assertEqual(re.findall(r'::(?!pg_catalog\.)\w+', re.sub(r"'[^']*'", "''", SHAPE)), [])
        self.assertIn('OPERATOR(pg_catalog.+)', SHAPE)

    def test_it_asks_for_every_checked_property_of_each_table(self):
        for part in ('c.relkind', 'c.relrowsecurity', 'c.relforcerowsecurity', 'NOT t.tgisinternal',
                     'r.ev_class', 'p.polrelid', 'h.inhparent', 'h.inhrelid', 'k.confrelid', 'k.conrelid',
                     "k.contype OPERATOR(pg_catalog.=) 'f'", 'ORDER BY 1'):
            self.assertIn(part, SHAPE)
        for table in TABLES:
            self.assertIn("'" + table + "'", SHAPE)


if __name__ == '__main__':
    unittest.main()

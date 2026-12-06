import re


TABLES = ('corpus_release', 'frameworks_release', 'release_journal', 'retired_release')
SHAPE = """SELECT c.relname, c.relkind, c.relrowsecurity, c.relforcerowsecurity,
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_trigger t
    WHERE t.tgrelid OPERATOR(pg_catalog.=) c.oid AND NOT t.tgisinternal),
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_rewrite r
    WHERE r.ev_class OPERATOR(pg_catalog.=) c.oid),
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_policy p
    WHERE p.polrelid OPERATOR(pg_catalog.=) c.oid),
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_inherits h
    WHERE h.inhparent OPERATOR(pg_catalog.=) c.oid OR h.inhrelid OPERATOR(pg_catalog.=) c.oid),
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_constraint k
    WHERE k.contype OPERATOR(pg_catalog.=) 'f'
      AND (k.conrelid OPERATOR(pg_catalog.=) c.oid OR k.confrelid OPERATOR(pg_catalog.=) c.oid)),
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_depend d
    WHERE (
      (d.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_class'::pg_catalog.regclass
        AND (d.objid OPERATOR(pg_catalog.=) c.oid OR EXISTS (SELECT FROM pg_catalog.pg_index i
          WHERE i.indexrelid OPERATOR(pg_catalog.=) d.objid AND i.indrelid OPERATOR(pg_catalog.=) c.oid)))
      OR (d.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_attrdef'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_attrdef a
          WHERE a.oid OPERATOR(pg_catalog.=) d.objid AND a.adrelid OPERATOR(pg_catalog.=) c.oid))
      OR (d.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_constraint'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_constraint x
          WHERE x.oid OPERATOR(pg_catalog.=) d.objid AND x.conrelid OPERATOR(pg_catalog.=) c.oid))
    ) AND (
      (d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_proc'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_proc o WHERE o.oid OPERATOR(pg_catalog.=) d.refobjid
          AND o.pronamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace))
      OR (d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_operator'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_operator o WHERE o.oid OPERATOR(pg_catalog.=) d.refobjid
          AND o.oprnamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace))
      OR (d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_type'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_type o WHERE o.oid OPERATOR(pg_catalog.=) d.refobjid
          AND o.typnamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace))
      OR (d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_opclass'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_opclass o WHERE o.oid OPERATOR(pg_catalog.=) d.refobjid
          AND o.opcnamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace))
      OR (d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_opfamily'::pg_catalog.regclass
        AND EXISTS (SELECT FROM pg_catalog.pg_opfamily o WHERE o.oid OPERATOR(pg_catalog.=) d.refobjid
          AND o.opfnamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace))
    ))
  OPERATOR(pg_catalog.+)
  (SELECT pg_catalog.count(*) FROM pg_catalog.pg_attribute b
    JOIN pg_catalog.pg_type y ON y.oid OPERATOR(pg_catalog.=) b.atttypid
    WHERE b.attrelid OPERATOR(pg_catalog.=) c.oid AND b.attnum OPERATOR(pg_catalog.>) 0 AND NOT b.attisdropped
      AND y.typnamespace OPERATOR(pg_catalog.<>) 'pg_catalog'::pg_catalog.regnamespace)
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
WHERE n.nspname OPERATOR(pg_catalog.=) 'public'
  AND c.relname OPERATOR(pg_catalog.=) ANY (ARRAY['corpus_release',
    'frameworks_release', 'release_journal', 'retired_release']::pg_catalog.name[])
ORDER BY 1;
"""
HEALTHY = '\n'.join(table + '|r|f|f|0|0|0|0|0|0' for table in TABLES)
COUNT = '([0-9]{1,9})'
ROW = re.compile('([a-z_]+)\\|([a-zA-Z])\\|([tf])\\|([tf])' + ('\\|' + COUNT) * 6)
KINDS = ('trigger', 'rule', 'policy', 'inheritance', 'reference', 'dependency')


class Malformed(ValueError):
    pass


def deviation(row):
    _, relkind, security, forced, *counts = row
    if relkind != 'r':
        return 'relkind'
    kinds = dict(zip(KINDS, counts))
    for kind in ('trigger', 'rule', 'policy'):
        if kinds[kind] != '0':
            return kind
    if 't' in (security, forced):
        return 'row security'
    for kind in ('inheritance', 'reference', 'dependency'):
        if kinds[kind] != '0':
            return kind
    return None


def inspect(reply):
    if not isinstance(reply, str):
        raise Malformed
    rows = []
    for line in reply.split('\n'):
        found = ROW.fullmatch(line)
        if found is None:
            raise Malformed
        rows.append(found.groups())
    if sorted(row[0] for row in rows) != sorted(TABLES):
        raise Malformed
    for row in sorted(rows, key=lambda row: TABLES.index(row[0])):
        kind = deviation(row)
        if kind is not None:
            return row[0], kind
    return None

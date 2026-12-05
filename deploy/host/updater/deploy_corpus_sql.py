import json
import re

from .deploy_corpus_heading import headings_approved
from .deploy_io import decode


COUNTRY = '[a-z]{2}'
RELEASE = r'[0-9]{8}(?:_[1-9][0-9]*)?'
OPERATION = '[0-9a-f]{32}'
DIGEST = '[0-9a-f]{64}'
MODES = ('new', 'retained', 'prune')
STEPS = ('started', 'creating', 'created', 'restoring', 'restored', 'validated', 'checked',
         'activated', 'reverted', 'aborted', 'pruning', 'pruned')
ROW_FIELDS = ('operation_id', 'country', 'rel', 'mode', 'database_name', 'manifest_hash',
              'dump_sha256', 'expected_active_db', 'manifest')
REFUSED = 'invalid release journal row'
CLOSED = "('activated','reverted','aborted','pruned')"


class JournalRefused(ValueError):
    pass


def literal(value):
    if value is None:
        return 'NULL'
    if not isinstance(value, str) or '\0' in value:
        raise ValueError('invalid SQL literal')
    return "'" + value.replace("'", "''") + "'"


def plain(name):
    if not isinstance(name, str) or not re.fullmatch('[a-z_][a-z0-9_]{0,62}', name):
        raise ValueError('invalid role or extension name')
    return name


def dollar_body(value):
    if value is not None and (not isinstance(value, str) or '$' in value or '\\' in value):
        raise ValueError('invalid activation value')
    return literal(value)


def shaped(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def database(name):
    if not shaped('corpus_' + COUNTRY + '_' + RELEASE, name):
        raise ValueError('invalid corpus database name')
    return '"' + name + '"'


def named(check, value):
    try:
        check(value)
    except ValueError:
        return False
    return True


def journal_row(row, check=database, country=COUNTRY, release=RELEASE):
    if not isinstance(row, dict):
        raise JournalRefused(REFUSED)
    prune = row.get('mode') == 'prune'
    expected = row.get('expected_active_db')
    if not (shaped(OPERATION, row.get('operation_id')) and shaped(country, row.get('country'))
            and shaped(release, row.get('rel')) and row.get('mode') in MODES
            and named(check, row.get('database_name')) and (expected is None or named(check, expected))
            and row.get('step') in STEPS
            and all(shaped(DIGEST, row.get(field)) or (prune and row.get(field) is None)
                    for field in ('manifest_hash', 'dump_sha256'))
            and (isinstance(row.get('manifest'), dict) or (prune and row.get('manifest') is None))):
        raise JournalRefused(REFUSED)
    return row


def journal_json(raw):
    try:
        return decode(raw, 'release journal')
    except (ValueError, RecursionError):
        raise JournalRefused(REFUSED) from None


def same_row(returned, inserted):
    if any(returned.get(field) != inserted.get(field)
           for field in ROW_FIELDS + ('step', 'state', 'message', 'corpus_kind')):
        raise JournalRefused(REFUSED)


def activation_values(row, check=database, country=COUNTRY):
    if not shaped(country, row['country']):
        raise ValueError('invalid activation country')
    check(row['database_name'])
    if row['expected_active_db'] is not None:
        check(row['expected_active_db'])
    return tuple(dollar_body(row[field]) for field in ('country', 'database_name', 'expected_active_db'))


CATALOG_PATH = '-c search_path=pg_catalog'
LOCK_OPTIONS = CATALOG_PATH + ' -c idle_session_timeout=0'
SCHEMA_PATH = '-c search_path=pg_catalog,public'
AUTH_SCHEMA_VERSION = 'SELECT coalesce(pg_catalog.max(version_id),0) FROM public.goose_db_version;'
AUTH_ACTIVE_DATABASE = "SELECT active_db FROM public.corpus_release WHERE country = 'vn';"
SUPERUSER_REFUSED = 'a role other than postgres is a superuser or a member of one'
SUPERUSER_ROLES = ('SELECT EXISTS(SELECT FROM pg_catalog.pg_roles r WHERE r.rolname <> {owner} AND (r.rolsuper OR '
                   'EXISTS(SELECT FROM pg_catalog.pg_roles s WHERE s.rolsuper AND '
                   "pg_catalog.pg_has_role(r.oid,s.oid,'MEMBER'))))")
SUPERUSER_CHECK = SUPERUSER_ROLES.format(owner='current_user') + ' AS release_superuser \\gset\n'
RESTORED = "SELECT pg_catalog.to_regclass('public.release') IS NOT NULL;"
RELEASE_ROW = ("SELECT pg_catalog.json_build_object('country',country,'rel',rel,'schema_version',schema_version,"
               "'recipes',pg_catalog.json_build_object('dense',dense_recipe,'chunk',chunk_recipe,"
               "'lexical',lexical_recipe,'retrieval',retrieval_recipe)) FROM public.release WHERE singleton;")
SUMMARY_TABLE = "SELECT pg_catalog.to_regclass('public.document_summary') IS NOT NULL;"
SUMMARY_PROJECTED = 'SELECT NOT EXISTS(SELECT FROM public.document_summary WHERE projection <> 1);'
PREWARM_SKIPPED = 'skipped'
PREWARM = ('SET statement_timeout=0;\nSET lock_timeout=0;\nSET idle_in_transaction_session_timeout=0;\n'
           'SET transaction_timeout=0;\n'
           'SELECT EXISTS(SELECT FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace '
           "JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_proc'::pg_catalog.regclass AND d.objid=p.oid "
           "AND d.deptype='e' JOIN pg_catalog.pg_extension x ON x.oid=d.refobjid "
           "JOIN pg_catalog.pg_roles r ON r.oid=x.extowner WHERE n.nspname='public' AND p.proname='pg_prewarm' "
           "AND x.extname='pg_prewarm' AND r.rolsuper) AS corpus_prewarm \\gset\n"
           '\\if :corpus_prewarm\n'
           'SELECT pg_catalog.sum(public.pg_prewarm(c.oid::pg_catalog.regclass)) FROM pg_catalog.pg_class c '
           'JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace '
           "WHERE n.nspname IN ('public','pg_toast') AND c.relkind IN ('r','i','t') "
           "AND pg_catalog.has_table_privilege(c.oid,'SELECT');\n"
           '\\else\n'
           "SELECT '" + PREWARM_SKIPPED + "';\n"
           '\\endif\n')


LARGE_OBJECT_FUNCTIONS = ('pg_catalog.lo_creat(integer)', 'pg_catalog.lo_create(oid)', 'pg_catalog.lo_from_bytea(oid,bytea)',
                          'pg_catalog.lo_import(text)', 'pg_catalog.lo_import(text,oid)')
REVOKE_LARGE_OBJECTS = 'REVOKE EXECUTE ON FUNCTION ' + ', '.join(LARGE_OBJECT_FUNCTIONS) + ' FROM PUBLIC;\n'


def other_superuser(owner='postgres'):
    return SUPERUSER_ROLES.format(owner=literal(owner)) + ';'


def database_owner(name):
    return ('SELECT pg_catalog.pg_get_userbyid(datdba) FROM pg_catalog.pg_database WHERE datname=' +
            literal(name) + ';')


def extension_versions(extensions):
    if not isinstance(extensions, dict):
        raise ValueError('invalid manifest extensions')
    if not all(isinstance(version, str) for version in extensions.values()):
        raise ValueError('invalid manifest extension version')
    return [(plain(name), version) for name, version in extensions.items()]


def create_extensions(extensions):
    return ''.join('CREATE EXTENSION IF NOT EXISTS ' + extension + ' WITH SCHEMA public VERSION ' +
                   literal(version) + ';\n' for extension, version in extension_versions(extensions))


def prepare(name, extensions):
    return (SUPERUSER_CHECK +
            '\\if :release_superuser\n'
            "SELECT 'superuser';\n"
            '\\else\n'
            'BEGIN;\n'
            'REVOKE ALL ON DATABASE ' + database(name) + ' FROM PUBLIC;\n' + REVOKE_LARGE_OBJECTS +
            create_extensions(extensions) +
            'CREATE EXTENSION IF NOT EXISTS pg_prewarm WITH SCHEMA public;\n'
            'COMMIT;\n'
            "SELECT 'configured';\n"
            '\\endif\n')


def owner_grants(target, reader, guard=''):
    role = '"' + plain(reader) + '"'
    return ('BEGIN;\n' + guard + 'REVOKE ALL ON DATABASE ' + target + ' FROM PUBLIC;\n'
            'GRANT CONNECT ON DATABASE ' + target + ' TO ' + role + ';\n'
            'REVOKE CREATE ON SCHEMA public FROM PUBLIC;\n'
            'GRANT USAGE ON SCHEMA public TO ' + role + ';\n'
            'GRANT SELECT ON ALL TABLES IN SCHEMA public TO ' + role + ';\n'
            'GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO ' + role + ';\n'
            'COMMIT;\n')


def grants(name, reader='corpus_reader'):
    return owner_grants(database(name), reader)


def kind(name):
    return 'corpus_kind=' + literal(name)


def current(country):
    return 'SELECT active_db FROM public.corpus_release WHERE country=' + literal(country) + ';'


LATEST = ('SELECT DISTINCT ON (operation_id) * FROM public.release_journal WHERE {kind} '
          'AND operation_id IS NOT NULL ORDER BY operation_id,id DESC')


def operations(corpus='law', own=None):
    wanted = 'j.step NOT IN ' + CLOSED
    if own is not None:
        wanted += ' OR j.operation_id=' + literal(own)
    return ("SELECT coalesce(pg_catalog.json_agg(j ORDER BY j.id),'[]') FROM (" + LATEST.format(kind=kind(corpus)) +
            ') j WHERE ' + wanted + ';')


def forget(name, corpus='law'):
    return 'DELETE FROM public.retired_release WHERE ' + kind(corpus) + ' AND db_name=' + literal(name) + ';'


def written(step, label='corpus'):
    terminal = step in ('activated', 'reverted', 'aborted', 'pruned')
    return dict(state='complete' if terminal else 'open', message=label + ' ' + step)


def journal_values(row, step, corpus, label):
    fields = ROW_FIELDS + ('step', 'state', 'message', 'corpus_kind')
    value = dict(row, step=step, corpus_kind=corpus, **written(step, label))
    value['manifest'] = json.dumps(row['manifest'], separators=(',', ':')) if row['manifest'] else None
    return fields, value


def journal(row, step, corpus='law', label='corpus'):
    fields, value = journal_values(row, step, corpus, label)
    if corpus == 'law':
        fields = fields[:-1]
    return ('INSERT INTO public.release_journal (' + ','.join(fields) + ') VALUES (' +
            ','.join(literal(value[f]) for f in fields) +
            ') RETURNING pg_catalog.row_to_json(release_journal);')


def other_operation(operation, alias=''):
    return '' if operation is None else ' AND ' + alias + 'operation_id <> ' + literal(operation)


def close_open(keep=None, corpus='law', label='corpus'):
    columns = ','.join(ROW_FIELDS)
    return ('INSERT INTO public.release_journal (' + columns + ',step,state,message,corpus_kind) '
            "SELECT " + columns + ",'aborted','complete'," + literal(label + ' aborted') + ',corpus_kind FROM (' +
            LATEST.format(kind=kind(corpus)) + ") j WHERE mode <> 'prune' AND step NOT IN " + CLOSED +
            other_operation(keep) + ';')


def protected_names(operation=None):
    return f"""SELECT coalesce(pg_catalog.json_agg(DISTINCT p.name),'[]') FROM (
 SELECT active_db AS name FROM public.corpus_release
 UNION ALL SELECT active_db FROM public.frameworks_release
 UNION ALL SELECT db_name FROM public.retired_release WHERE retain_until > pg_catalog.now()
 UNION ALL SELECT j.database_name FROM (
  SELECT DISTINCT ON (operation_id) operation_id, database_name, mode, step FROM public.release_journal
  WHERE operation_id IS NOT NULL ORDER BY operation_id, id DESC
 ) j WHERE j.mode <> 'prune' AND j.step NOT IN {CLOSED}{other_operation(operation, 'j.')}
 UNION ALL SELECT 'corpus_'||country||'_'||rel FROM public.release_journal
  WHERE operation_id IS NULL AND step NOT IN {CLOSED}
  AND state NOT IN ('complete','done','activated','reverted','aborted','pruned')
) p WHERE p.name IS NOT NULL;
"""


def retire_values(retire, check=database):
    name, digest = retire
    check(name)
    if digest is not None and not shaped(DIGEST, digest):
        raise ValueError('invalid activation value')
    return dollar_body(name), dollar_body(digest)


def retirement(country, retire, check=database, kind_column='', kind_value=''):
    if retire is None:
        return ''
    name, digest = retire_values(retire, check)
    kind_update = ',corpus_kind=EXCLUDED.corpus_kind' if kind_column else ''
    return f"""INSERT INTO public.retired_release (country,db_name,retired_at,retain_until,dropped_at,dump_sha256{kind_column})
    VALUES ({country},{name},now(),now()+interval '7 days',NULL,{digest}{kind_value})
    ON CONFLICT (country,db_name) DO UPDATE SET retired_at=EXCLUDED.retired_at,
      retain_until=EXCLUDED.retain_until,dropped_at=NULL,dump_sha256=EXCLUDED.dump_sha256{kind_update};"""


RECORDED = 'trachuan.activation_recorded'
SETTLED = 'trachuan.activation_settled'


def recorded_match(row, corpus, label):
    fields, value = journal_values(row, 'activated', corpus, label)
    return ' AND '.join(f + ' IS NOT DISTINCT FROM ' + literal(value[f]) + ('::jsonb' if f == 'manifest' else '')
                        for f in fields)


def recorded_prelude(row, corpus='law', label='corpus'):
    body = ("\nBEGIN\n  PERFORM pg_catalog.set_config('" + RECORDED + "', EXISTS (SELECT FROM public.release_journal WHERE " +
            recorded_match(row, corpus, label) + ")::text, true);\nEND;\n")
    tag = next(name for name in ('recorded' + str(n) for n in range(len(body))) if '$' + name + '$' not in body)
    return 'DO $' + tag + '$' + body + '$' + tag + '$;'


def settled_check(target):
    return ('settled := current_db IS NOT DISTINCT FROM ' + target + " AND pg_catalog.current_setting('" +
            RECORDED + "')::boolean;\n  PERFORM pg_catalog.set_config('" + SETTLED + "', settled::text, true);")


def finish_journal(row, corpus='law', label='corpus'):
    fields, value = journal_values(row, 'activated', corpus, label)
    values = ','.join(literal(value[f]) + ('::jsonb' if f == 'manifest' else '') for f in fields)
    settled = "pg_catalog.current_setting('" + SETTLED + "')::boolean"
    return ('WITH inserted AS (INSERT INTO public.release_journal (' + ','.join(fields) + ') SELECT ' + values +
            ' WHERE NOT ' + settled + ' RETURNING *)\n'
            'SELECT pg_catalog.row_to_json(r) FROM (SELECT * FROM inserted UNION ALL SELECT * FROM '
            'public.release_journal WHERE ' + settled + ' AND ' + recorded_match(row, corpus, label) +
            ' ORDER BY id DESC LIMIT 1) r;')


def activate(row, projection=0, retire=None):
    if type(projection) is not int or projection not in (0, 1):
        raise ValueError('invalid activation projection')
    approved = 'true' if projection == 1 and headings_approved(row['manifest']) else 'false'
    country, target, expected = activation_values(row)
    retained = ("DELETE FROM public.retired_release WHERE corpus_kind='law' AND country=" + country +
                ' AND db_name=' + target + ';' if row['mode'] == 'retained' else '')
    return f"""BEGIN;
{recorded_prelude(row)}
DO $activation$
DECLARE current_db text; changed bigint; settled boolean;
BEGIN
  SELECT active_db INTO current_db FROM public.corpus_release WHERE country={country} FOR UPDATE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'active corpus pointer missing';
  END IF;
  IF current_db IS DISTINCT FROM {target} AND current_db IS DISTINCT FROM {expected} THEN
    RAISE EXCEPTION 'active corpus changed';
  END IF;
  {settled_check(target)}
  IF NOT settled THEN
    UPDATE public.corpus_release SET active_db={target},activated_at=now(),activated_by='activator',
      summary_database={target},summary_projection={projection},headings_approved={approved}
      WHERE country={country} AND (active_db={target} OR active_db IS NOT DISTINCT FROM {expected});
    GET DIAGNOSTICS changed = ROW_COUNT;
    IF changed <> 1 THEN
      RAISE EXCEPTION 'active corpus update must affect exactly one row';
    END IF;
    {retirement(country, retire)}
    {retained}
  END IF;
END;
$activation$;
{finish_journal(row)}
COMMIT;
"""

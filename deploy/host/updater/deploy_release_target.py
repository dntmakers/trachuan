import re

from .deploy_corpus_sql import literal, plain


MISMATCH = 'target-identity-differs'
REFUSED = 'activation target database identity changed'
BACKEND_LEFT = 'leftover backend'
DATABASE_LEFT = 'leftover database in use'
OWNER_DIFFERS = 'activation target owner differs'
IDENTITY_DIFFERS = 'activation target identity differs'
SUPERUSER = 'postgres'
SHARED = 'release database carries a shared comment or label'
DATABASE_CLASS = "'pg_catalog.pg_database'::pg_catalog.regclass"
OWNED = 'pg_catalog.pg_get_userbyid(d.datdba)=current_user'
DROP = ("SELECT pg_catalog.format('ALTER DATABASE %I IS_TEMPLATE false',s.datname),"
        "pg_catalog.format('DROP DATABASE %I',s.datname) FROM ({source}) s \\gexec\n")


class Waiting(Exception):
    pass


class Leftover(Waiting):
    pass


class Held(Waiting):
    pass


class LockBusy(Waiting):
    pass


class LockUnavailable(Waiting):
    pass


class LockLost(Waiting):
    pass


class Unreachable(Waiting):
    pass


class SharedValue(ValueError):
    pass


def number(value):
    if not isinstance(value, str) or not re.fullmatch('[1-9][0-9]*', value):
        raise ValueError(REFUSED)
    return value


def end_backends(keep):
    if type(keep) is not int or keep < 0:
        raise ValueError('invalid activation lock backend')
    others = ('FROM pg_catalog.pg_stat_activity a WHERE a.usename=current_user '
              'AND a.pid NOT IN (pg_catalog.pg_backend_pid(),' + str(keep) + ')')
    return ('SELECT pg_catalog.count(pg_catalog.pg_terminate_backend(a.pid,5000)) ' + others + ';\n'
            'SELECT EXISTS(SELECT ' + others + ');\n')


def unprotected(protected):
    names = ','.join(literal(name) for name in sorted(protected))
    return ('SELECT d.datname FROM pg_catalog.pg_database d WHERE ' + OWNED +
            ' AND d.datname::pg_catalog.text <> ALL(ARRAY[' + names + ']::pg_catalog.text[])')


def strays(protected):
    source = unprotected(protected)
    return ('\\set ON_ERROR_STOP off\n' + DROP.format(source=source) +
            '\\set ON_ERROR_STOP on\n'
            'SELECT EXISTS(' + source + ');\n')


def drop(name, oid=None):
    source = 'SELECT d.datname FROM pg_catalog.pg_database d WHERE d.datname=' + literal(name) + ' AND ' + OWNED
    if oid is not None:
        source += ' AND d.oid=' + number(str(oid)) + '::pg_catalog.oid'
    return '\\set ON_ERROR_STOP off\n' + DROP.format(source=source) + '\\set ON_ERROR_STOP on\n'


def target_oid(name):
    return 'SELECT oid AS target_oid FROM pg_catalog.pg_database WHERE datname=' + literal(name) + ';'


def owned_by(owner):
    return 'pg_catalog.pg_get_userbyid(d.datdba)=' + literal(plain(owner))


def guard(oid, statements='', owner=None):
    body = statements if not statements or statements.endswith('\n') else statements + '\n'
    owned = '' if owner is None else owned_by(owner) + ' AND '
    return ('SELECT ' + owned + "d.oid::pg_catalog.text='" + number(oid) + "' AS release_target "
            'FROM pg_catalog.pg_database d WHERE d.datname=pg_catalog.current_database() \\gset\n'
            '\\if :release_target\n' + body +
            '\\else\n'
            "SELECT '" + MISMATCH + "';\n"
            '\\endif\n')


def private(name, oid, statements, outcome, closed=False):
    identity = ('d.datname=' + literal(name) + ' AND d.oid=' + number(str(oid)) + '::pg_catalog.oid AND ' +
                owned_by(SUPERUSER) + (' AND NOT d.datallowconn' if closed else ''))
    return ('SELECT EXISTS(SELECT FROM pg_catalog.pg_database d WHERE ' + identity + ') AS private_target \\gset\n'
            '\\if :private_target\n' + statements + "SELECT '" + outcome + "';\n"
            '\\else\n'
            "SELECT '" + MISMATCH + "';\n"
            '\\endif\n')


def create_private(database):
    return 'CREATE DATABASE ' + database + ' TEMPLATE template0 ALLOW_CONNECTIONS false;\n'


def open_private(name, database, oid):
    return private(name, oid, 'REVOKE ALL ON DATABASE ' + database + ' FROM PUBLIC;\n'
                   'ALTER DATABASE ' + database + ' ALLOW_CONNECTIONS true;\n', 'opened')


def hand_off(name, database, oid, role):
    return private(name, oid, 'ALTER DATABASE ' + database + ' OWNER TO "' + plain(role) + '";\n', 'handed')


def drop_private(name, database, oid, closed):
    return ('\\set ON_ERROR_STOP off\n' +
            private(name, oid, 'DROP DATABASE ' + database + ';\n', 'dropped', closed) +
            '\\set ON_ERROR_STOP on\n')


def shared_values(oid):
    target = number(str(oid)) + '::pg_catalog.oid'
    return ('SELECT EXISTS(SELECT FROM pg_catalog.pg_shdescription s WHERE s.classoid=' + DATABASE_CLASS +
            ' AND s.objoid=' + target + ') OR EXISTS(SELECT FROM pg_catalog.pg_shseclabel l WHERE l.classoid=' +
            DATABASE_CLASS + ' AND l.objoid=' + target + ');')


def clear_comment(name, database, oid):
    return ('SELECT EXISTS(SELECT FROM pg_catalog.pg_database d WHERE d.datname=' + literal(name) + ' AND d.oid=' +
            number(str(oid)) + '::pg_catalog.oid) AS shared_target \\gset\n'
            '\\if :shared_target\n'
            'COMMENT ON DATABASE ' + database + ' IS NULL;\n'
            '\\endif\n')

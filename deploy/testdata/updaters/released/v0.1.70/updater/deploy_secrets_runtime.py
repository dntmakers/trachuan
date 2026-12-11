from .deploy_io import CommandError, interrupted


HOST_URLS = {'auth_owner_database_url': 'auth_db_password', 'auth_runtime_database_url': 'auth_runtime_db_password'}
RUNTIME_URL = 'auth_runtime_database_url'
RUNTIME = ('auth_runtime_db_password',)
PASSWORDS = ('auth_db_password', 'corpus_reader_password', 'auth_admin_portal_db_password') + RUNTIME
FAILURES = (CommandError, ValueError, OSError)


class InvalidPassword(ValueError):
    pass


def password_form(value):
    try:
        text = value.decode('utf-8')
    except (AttributeError, UnicodeDecodeError) as error:
        raise InvalidPassword('invalid password form') from error
    if not 1 <= len(value) <= 1024 or any(char in text for char in '\0\r\n'):
        raise InvalidPassword('invalid password form')
    return value


def problem(secrets, name):
    if not secrets.exists(name):
        return 'missing'
    try:
        password_form(secrets.host.secret_value(name))
    except InvalidPassword:
        return 'invalid'
    except FAILURES as error:
        if interrupted(error):
            raise
        return 'unreadable'
    return None


def missing(secrets, declared, skipped):
    for name in declared:
        if name in skipped:
            continue
        source = HOST_URLS.get(name)
        if source is None:
            if not secrets.exists(name):
                return name
            continue
        found = problem(secrets, source)
        if found is not None:
            secrets.reason = found
            return source
    return None


def same(secrets, name, value):
    try:
        return secrets.equal(name, value)
    except FAILURES as error:
        if interrupted(error):
            raise
        return False


def admit(secrets, declared):
    if RUNTIME_URL not in declared:
        return None
    name = RUNTIME[0]
    if name not in secrets.rules['secrets']:
        return 'missing', name
    try:
        _, value = secrets.fetch(name)
    except InvalidPassword:
        return 'invalid', name
    except FAILURES as error:
        if interrupted(error):
            raise
        return 'unreadable', name
    try:
        if not (secrets.exists(name) and same(secrets, name, value)):
            secrets.host.user('podman', 'secret', 'create', '--replace', name, '-', input=value, timeout=60)
    except FAILURES as error:
        if interrupted(error):
            raise
        return 'unreadable', name
    return None

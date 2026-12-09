import os

from .deploy_contract import contract_failure
from .deploy_ingress_edges import UnreachableHost, close_edges, closing, hold_present
from .deploy_io import interrupted
from .deploy_secrets_state import SecretsState


URLS = {'auth_admin_portal_db_password': ('auth_admin_portal_database_url',),
        'auth_db_password': ('server_auth_database_url', 'auth_owner_database_url'),
        'auth_runtime_db_password': ('auth_runtime_database_url',),
        'corpus_reader_password': ('server_corpus_database_url',)}


class InstalledUnknown(ValueError):
    pass


class UnknownScope(ValueError):
    pass


class IngressClosed(ValueError):
    pass


def install_interrupted(data):
    return data.get('installed_bundle') is None and (data.get('journal') or {}).get('status') in ('started', 'recovering')


def close_ingress(host):
    blocked = close_edges(host).blocked()
    if blocked is not None:
        raise blocked


def close_for_failure(host, close=True):
    closed = host.last_close
    if close and (closed is None or closed.held != hold_present(host.paths)):
        close_edges(host)
    host.announce = True


def contract_closed(error, make_host):
    if not contract_failure(error):
        return None
    try:
        host = make_host()
    except Exception:
        return UnreachableHost()
    close_for_failure(host)
    return host


def attempt(action, *args):
    late = closing(lambda: action(*args))
    if late is not None:
        raise late


def declared(text):
    section, found = None, []
    for line in text.splitlines():
        line = line.strip()
        if line.startswith('['):
            section = line
        if section == '[Container]' and line.startswith('Secret='):
            found.append(line.split('=', 1)[1].split(',', 1)[0].strip())
    return found


def consumers(directory, secrets):
    found = set()
    required = ('postgres', 'migrate', 'queryembed', 'server', 'web', 'caddy')
    if any(not (directory / ('trachuan-' + name + '.container')).is_file() for name in required):
        raise ValueError('rendered Quadlet unit missing')
    for path in sorted(directory.glob('trachuan-*.container')):
        if any(name in secrets for name in declared(path.read_text())):
            service = path.name[len('trachuan-'):-len('.container')]
            if service not in ('postgres', 'migrate', 'queryembed', 'server', 'web', 'caddy', 'cloudflared'):
                raise ValueError('unsupported secret consumer')
            found.add(service)
    return found


def ingress_scope(directory, secrets, candidate=None):
    if candidate is not None:
        expected = {name[len('quadlet/'):]: data for name, data in candidate.files.items()
                    if name.startswith('quadlet/') and name.endswith('.container') and name.count('/') == 1}
        actual = {path.name: path for path in directory.glob('trachuan-*.container')}
        if set(expected) != set(actual):
            raise ValueError('rendered units differ from signed bundle')
        images = dict(candidate.manifest['images'], **candidate.manifest['upstream'])
        for name, template in expected.items():
            if actual[name].is_symlink():
                raise ValueError('unsafe rendered unit')
            for image, value in images.items():
                template = template.replace(('@' + image.upper() + '_IMAGE@').encode(), value.encode())
            if actual[name].read_bytes() != template.rstrip(b'\n') + b'\n':
                raise ValueError('rendered unit differs from signed bundle')
    targets = set(secrets)
    for password, urls in URLS.items():
        if password in secrets:
            targets.update(urls)
    active = consumers(directory, targets)
    if active - {'cloudflared'}:
        return 'public'
    if secrets & {'auth_admin_portal_db_password', 'auth_admin_portal_database_url', 'server_admin_owner_email'}:
        return 'portal'
    if secrets and secrets <= {'cloudflared_tunnel_token'}:
        return 'connector'
    return 'none'


def classify(host, directory, secrets):
    if host.installed_candidate is None:
        raise ValueError('installed candidate unavailable')
    try:
        candidate = host.installed_candidate()
    except InstalledUnknown:
        try:
            return ingress_scope(directory, secrets, None)
        except (OSError, ValueError) as error:
            raise UnknownScope('rendered units unreadable during an interrupted install') from error
    return ingress_scope(directory, secrets, candidate)


def classified(host, directory, names):
    try:
        return classify(host, directory, set(names))
    except UnknownScope:
        raise
    except Exception as error:
        if interrupted(error):
            raise
        return None


def public_pending(paths, host, rules):
    before = host.closes
    try:
        return _public_pending(paths, host, rules)
    except Exception as error:
        if interrupted(error) and host.closes == before:
            close_edges(host)
        raise


def pending_names(path):
    try:
        return set(SecretsState(path).data['pending'])
    except (OSError, ValueError):
        return None


def partition_public(host, directory, pending, names, scope='portal'):
    if pending is not None and not pending:
        return False
    try:
        found = classified(host, directory, names if pending is None else pending)
    except UnknownScope:
        return False
    return found == 'public' or (found is None and scope == 'portal')


def _public_pending(paths, host, rules):
    unreadable = False
    try:
        pending = SecretsState(paths.state / 'secrets-state.json').data['pending']
        close = bool(pending) and classified(host, paths.quadlet, pending) in ('public', None)
    except (OSError, ValueError) as error:
        if interrupted(error):
            raise
        close, unreadable = True, True
    if close:
        close_ingress(host)
        if unreadable:
            attempt(host.note, 'secrets', 'secret state unreadable; recovery withheld')
        return True
    path = paths.state / 'portal-secrets-state.json'
    names = {'auth_admin_portal_db_password', 'server_admin_owner_email'}
    if not names.intersection(rules['secrets']) and not os.path.lexists(path):
        return False
    public = partition_public(host, paths.quadlet, pending_names(path), names)
    if public:
        close_ingress(host)
    return public

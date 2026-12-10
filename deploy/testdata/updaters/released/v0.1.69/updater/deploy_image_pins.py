import re

from .deploy_host_caddy import read_regular


IMAGE_KEYS = ('SERVER_IMAGE', 'WEB_IMAGE', 'QUERYEMBED_IMAGE', 'CADDY_IMAGE', 'POSTGRES_IMAGE', 'CLOUDFLARED_IMAGE')
DIGEST_REFERENCE = re.compile(rb'sha256:[0-9a-f]{64}')


def read_pins(path):
    try:
        data = read_regular(path)
    except (OSError, ValueError) as error:
        raise ValueError('images.env is not a readable regular file') from error
    found = {}
    for line in data.replace(b'\0', b'').split(b'\n'):
        if not line or line.startswith(b'#'):
            continue
        key, separator, value = line.partition(b'=')
        if not separator:
            raise ValueError('invalid image assignment')
        if key.decode('latin-1') not in IMAGE_KEYS:
            raise ValueError('unknown image key')
        key = key.decode('ascii')
        if key in found:
            raise ValueError('duplicate ' + key)
        if not DIGEST_REFERENCE.fullmatch(value.split(b'@', 1)[-1]):
            raise ValueError('invalid digest reference for ' + key)
        found[key] = value.decode('utf-8', 'surrogateescape')
    for key in IMAGE_KEYS[:-1]:
        if key not in found:
            raise ValueError('missing ' + key)
    return found


def manifest_pins(manifest):
    from .deploy_host import pins
    return dict(line.split('=', 1) for line in pins(manifest).decode().splitlines())


def require_pins(path, manifest, message):
    try:
        found = read_pins(path)
    except ValueError as error:
        raise ValueError('%s: %s' % (message, error)) from error
    if found != manifest_pins(manifest):
        raise ValueError(message)

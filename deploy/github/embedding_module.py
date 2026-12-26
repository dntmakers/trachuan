import base64
import json
import re

if __package__:
    from .deploy_embedding_pairs import load, parse_exact
else:
    from embedding_pairs import load, parse_exact


MODULE = re.compile(rb'DATA = "([A-Za-z0-9+/]+={0,2})"\n')
MODULE_LIMIT = 4 * 1024 * 1024


def encode_module(files):
    listed = {name: base64.b64encode(files[name]).decode('ascii') for name in sorted(files)}
    payload = json.dumps(listed, separators=(',', ':')).encode('ascii')
    raw = b'DATA = "' + base64.b64encode(payload) + b'"\n'
    if len(raw) > MODULE_LIMIT:
        raise ValueError('embedding registry module has %d bytes, over the limit of %d' % (len(raw), MODULE_LIMIT))
    return raw


def decode_module(raw):
    if len(raw) > MODULE_LIMIT:
        raise ValueError('embedding registry module too large')
    match = MODULE.fullmatch(raw)
    try:
        listed = parse_exact(base64.b64decode(match[1], validate=True))
        files = {name: base64.b64decode(data, validate=True) for name, data in listed.items()}
        canonical = encode_module(files) == raw
    except (AttributeError, RecursionError, TypeError, ValueError) as error:
        raise ValueError('invalid embedding registry module') from error
    if not canonical:
        raise ValueError('invalid embedding registry module')
    return files


def parse_module(raw):
    return load(decode_module(raw))

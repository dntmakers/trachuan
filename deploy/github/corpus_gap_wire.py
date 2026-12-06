import json
import re
import unicodedata

from signing import unique_object


MAX_INT = 2**63 - 1
PROOF_JSON_LIMIT = 16 * 1024**2


def predecessor_json(data):
    if type(data) is not bytes or len(data) > PROOF_JSON_LIMIT:
        raise ValueError('invalid proof JSON size or type')

    def integer(token):
        if token == '-0' or len(token.lstrip('-')) > 19:
            raise ValueError('invalid predecessor integer')
        value = int(token)
        if value < -(2**63) or value > MAX_INT:
            raise ValueError('predecessor integer outside int64')
        return value

    def invalid(_):
        raise ValueError('invalid predecessor JSON number')

    try:
        obj = json.loads(data.decode('utf-8'), object_pairs_hook=unique_object,
                         parse_int=integer, parse_float=invalid, parse_constant=invalid)
    except (UnicodeDecodeError, ValueError, RecursionError) as exc:
        raise ValueError('invalid predecessor JSON') from exc
    pending = [(obj, 0)]
    while pending:
        value, depth = pending.pop()
        if depth > 64:
            raise ValueError('predecessor JSON nesting limit')
        if isinstance(value, str):
            try:
                value.encode('utf-8')
            except UnicodeEncodeError as exc:
                raise ValueError('invalid predecessor Unicode') from exc
        elif isinstance(value, dict):
            pending.extend((item, depth + 1) for pair in value.items() for item in pair)
        elif isinstance(value, list):
            pending.extend((item, depth + 1) for item in value)
    return obj


def valid_identity(value):
    return isinstance(value, str) and bool(value) and not any(c.isspace() or unicodedata.category(c) == 'Cc' for c in value)


def valid_anchor(value):
    if not valid_identity(value):
        return False
    for component in value.split('/'):
        kind, sep, token = component.partition('-')
        if not sep or not token or component.lower() != component or re.fullmatch(r'[a-z]+', kind) is None:
            return False
    return True

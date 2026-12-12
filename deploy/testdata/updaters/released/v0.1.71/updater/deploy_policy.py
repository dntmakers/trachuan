import re

from .deploy_io import parse_json


PATTERN = re.compile(r'(?:[A-Za-z0-9:/@_-]|\\[.-]|\[0-9\]\+)+')


def identity(expression, field):
    if (not isinstance(expression, str) or len(expression) < 2
            or expression[0] != '^' or expression[-1] != '$'
            or not PATTERN.fullmatch(expression[1:-1])):
        raise ValueError('invalid ' + field)


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('duplicate policy key')
        result[key] = value
    return result


def decode_policy(data):
    try:
        value = parse_json(data.decode('utf-8'), object_pairs_hook=unique,
                           parse_constant=lambda _: (_ for _ in ()).throw(ValueError('invalid number')))
        pending = [(value, 0)]
        while pending:
            item, depth = pending.pop()
            if depth > 900:
                raise ValueError('policy nesting limit')
            if isinstance(item, dict):
                pending.extend((child, depth + 1) for child in item.values())
                for key in item:
                    key.encode('utf-8')
            elif isinstance(item, list):
                pending.extend((child, depth + 1) for child in item)
            elif isinstance(item, str):
                item.encode('utf-8')
        return value
    except (UnicodeError, ValueError, RecursionError) as error:
        raise ValueError('invalid policy JSON') from error

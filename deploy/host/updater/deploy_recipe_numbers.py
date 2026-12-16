from decimal import Decimal, InvalidOperation
import math
import re


class Number(Decimal):
    def __new__(cls, token):
        mantissa, marker, exponent = token.lower().partition('e')
        digits = sum('0' <= char <= '9' for char in mantissa)
        exponent_digits = exponent.lstrip('+-').lstrip('0') if marker else ''
        valid = digits <= 400 and len(exponent_digits) <= 3 and (not exponent_digits or int(exponent_digits) <= 400)
        try:
            value = super().__new__(cls, token)
        except InvalidOperation:
            value = super().__new__(cls, 'NaN')
            valid = False
        value.admissible = valid and value.is_finite()
        return value


class LawNumber(float):
    def __new__(cls, token):
        value = super().__new__(cls, token)
        value.exact = Number(str(token))
        return value

    def __reduce__(self):
        return type(self), (str(self.exact),)


def parse_law_float(token):
    return LawNumber(token)


def signing_number(token, kind):
    if kind not in ('integer', 'float', 'opaque') or not isinstance(token, str):
        return False
    if re.fullmatch(r'-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?', token) is None:
        return False
    value = Number(token)
    if not value.admissible or value.is_zero() and token.startswith('-'):
        return False
    if '.' not in token and kind in ('integer', 'opaque'):
        return kind == 'opaque' or integer(int(token))
    if kind == 'integer':
        return False
    try:
        number = float(value)
    except (OverflowError, ValueError):
        return False
    if not math.isfinite(number) or (number != 0 and abs(number) < 1e-4) or abs(number) >= 1e21:
        return False
    rendered = format(Decimal(repr(number)), 'f')
    if '.' in rendered:
        rendered = rendered.rstrip('0').rstrip('.')
    return token == rendered


def preserve_recipes(value, inside=False):
    result = [None]
    pending = [(result, 0, value, inside)]
    while pending:
        parent, key, item, recipe = pending.pop()
        if isinstance(item, dict):
            recipe = recipe or ('version' in item and ('algorithm' in item or 'rrf' in item))
            output = dict.fromkeys(item)
            parent[key] = output
            for name, child in item.items():
                nested = recipe or name.endswith('_recipe') or name.endswith('_recipes') or name in (
                    'recipes', 'recipe', 'dense', 'chunk', 'lexical', 'retrieval')
                pending.append((output, name, child, nested))
        elif isinstance(item, list):
            output = [None] * len(item)
            parent[key] = output
            for index, child in enumerate(item):
                pending.append((output, index, child, recipe))
        else:
            parent[key] = float(item) if isinstance(item, LawNumber) and not recipe else item
    return result[0]


def exact(value):
    if isinstance(value, LawNumber):
        return value.exact
    if type(value) is float:
        return Number(repr(value))
    return value


def parse_float(token):
    return Number(token)


def admissible(value):
    value = exact(value)
    if type(value) is int:
        return len(str(abs(value))) <= 400
    if isinstance(value, Number):
        return value.admissible
    return isinstance(value, Decimal) and value.is_finite() and len(value.as_tuple().digits) <= 400


def integer(value):
    return type(value) is int and -(2 ** 63) <= value < 2 ** 63


def floating(value):
    value = exact(value)
    if not admissible(value):
        return False
    try:
        converted = float(value)
    except (OverflowError, ValueError):
        return False
    return math.isfinite(converted) and Decimal(repr(converted)) == value


def known(value):
    return (value is None or type(value) in (bool, int, float, str, dict, list)
            or isinstance(value, (LawNumber, Decimal)))


def json_key(value):
    pending, result = [(False, value)], []
    while pending:
        is_key, item = pending.pop()
        if is_key:
            result.append(('key', item))
        elif not known(item):
            raise TypeError('unknown JSON type: ' + type(item).__name__)
        elif item is None:
            result.append(('null',))
        elif type(item) is bool:
            result.append(('bool', item))
        elif type(item) is str:
            result.append(('string', item))
        elif type(item) is list:
            result.append(('list', len(item)))
            pending.extend((False, child) for child in reversed(item))
        elif type(item) is dict:
            if not all(type(key) is str for key in item):
                raise TypeError('unknown JSON key type')
            result.append(('dict', len(item)))
            for key in sorted(item, reverse=True):
                pending.append((False, item[key]))
                pending.append((True, key))
        else:
            if not admissible(item):
                raise ValueError('inadmissible recipe number')
            result.append(('number', Decimal(exact(item)).as_integer_ratio()))
    return tuple(result)


def admissible_tree(value):
    pending, valid = [value], True
    while pending:
        item = pending.pop()
        if not known(item):
            raise TypeError('unknown JSON type: ' + type(item).__name__)
        if type(item) is dict:
            for key, child in item.items():
                if type(key) is not str:
                    raise TypeError('unknown JSON key type: ' + type(key).__name__)
                pending.append(child)
        elif type(item) is list:
            pending.extend(item)
        elif type(item) in (int, float) or isinstance(item, (LawNumber, Decimal)):
            if not admissible(item):
                valid = False
    return valid


def fold_key(value):
    return ''.join(chr(ord(char) + 32) if 'A' <= char <= 'Z' else char for char in value)


def admissible_recipe(value):
    pending = [(value, 0)]
    valid = admissible_tree(value) and type(value) is dict
    while pending:
        item, depth = pending.pop()
        if depth > 64:
            valid = False
        if type(item) is dict:
            if any(any(not 0x20 <= ord(char) <= 0x7e for char in key) for key in item):
                valid = False
            folded = [fold_key(key) for key in item]
            if len(set(folded)) != len(folded):
                valid = False
            pending.extend((child, depth + 1) for child in item.values())
        elif type(item) is list:
            pending.extend((child, depth + 1) for child in item)
    return valid


def same_json(left, right):
    left_valid = admissible_tree(left)
    right_valid = admissible_tree(right)
    return left_valid and right_valid and equal_values(left, right)


def equal_values(left, right):
    pending = [(left, right)]
    while pending:
        a, b = pending.pop()
        if type(a) is dict and type(b) is dict:
            if a.keys() != b.keys():
                return False
            pending.extend((a[key], b[key]) for key in a)
        elif type(a) is list and type(b) is list:
            if len(a) != len(b):
                return False
            pending.extend(zip(a, b))
        elif (type(a) is int or isinstance(a, (float, Decimal))) and (type(b) is int or isinstance(b, (float, Decimal))):
            if exact(a) != exact(b):
                return False
        elif type(a) is not type(b) or a != b:
            return False
    return True

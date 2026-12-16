from decimal import Decimal, InvalidOperation
import math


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


def parse_float(token):
    return Number(token)


def admissible(value):
    if type(value) is int:
        return len(str(abs(value))) <= 400
    if isinstance(value, Number):
        return value.admissible
    return isinstance(value, Decimal) and value.is_finite() and len(value.as_tuple().digits) <= 400


def integer(value):
    return type(value) is int and -(2 ** 63) <= value < 2 ** 63


def floating(value):
    if not admissible(value):
        return False
    try:
        converted = float(value)
    except (OverflowError, ValueError):
        return False
    return math.isfinite(converted) and Decimal(repr(converted)) == value


def same_json(left, right):
    if isinstance(left, dict) and isinstance(right, dict):
        return left.keys() == right.keys() and all(same_json(left[key], right[key]) for key in left)
    if isinstance(left, list) and isinstance(right, list):
        return len(left) == len(right) and all(same_json(a, b) for a, b in zip(left, right))
    if (type(left) is int or isinstance(left, Decimal)) and (type(right) is int or isinstance(right, Decimal)):
        return admissible(left) and admissible(right) and left == right
    return type(left) is type(right) and left == right

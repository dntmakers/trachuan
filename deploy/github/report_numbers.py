from decimal import Decimal
import math


def finite_number(value):
    if type(value) is bool or not isinstance(value, (int, float, Decimal)):
        return False
    try:
        return math.isfinite(value)
    except (OverflowError, ValueError):
        return False


def finite_values(value, recipe=False):
    numeric = isinstance(value, float) if recipe else type(value) is not bool and isinstance(value, (int, float, Decimal))
    if numeric and not finite_number(value):
        raise ValueError('non-finite report value')
    if isinstance(value, dict):
        for child in value.values():
            finite_values(child, recipe=recipe)
    elif isinstance(value, list):
        for child in value:
            finite_values(child, recipe=recipe)


def finite_report_values(report):
    for key, value in report.items():
        finite_values(value, recipe=key == 'retrieval_recipe')

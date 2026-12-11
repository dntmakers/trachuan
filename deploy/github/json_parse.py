import json


def bounded_int(value, parser=int):
    if len(value.lstrip('-')) > 4300:
        raise ValueError('JSON integer too long')
    return parser(value)


def loads(data, parse_int=int, **options):
    def integer(value):
        return bounded_int(value, parse_int)
    return json.loads(data, parse_int=integer, **options)


def decoder():
    return json.JSONDecoder(parse_int=bounded_int)


def load(source, **options):
    return loads(source.read(), **options)

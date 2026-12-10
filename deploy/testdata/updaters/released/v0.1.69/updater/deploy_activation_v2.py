from .deploy_activation_record import (
    OPERATION,
    TOP,
    hexadecimal,
    named,
    positive,
    require,
    section,
    timestamp,
    validate_v1,
)


TOP_V2 = TOP | {'unbound'}
OPERATION_V2 = OPERATION | {'retirements', 'retired_at'}
RETIREMENT_IDENTITY = {'database', 'oid', 'dump_sha256'}


def validate_v2(value, check):
    section(value, TOP_V2)
    require(type(value['version']) is int and value['version'] == 2)
    require(isinstance(value['unbound'], list))
    unbound = value['unbound']
    for database in unbound:
        named(database, check)
    require(unbound == sorted(set(unbound)))
    legacy = dict(value, version=1)
    del legacy['unbound']
    operation = value['operation']
    if operation is not None:
        section(operation, OPERATION_V2)
        retirements = operation['retirements']
        require(isinstance(retirements, list) and len(retirements) <= 2)
        seen = set()
        for identity in retirements:
            section(identity, RETIREMENT_IDENTITY)
            database, oid, digest = identity['database'], identity['oid'], identity['dump_sha256']
            named(database, check)
            require(database != operation['database'] and database not in seen)
            seen.add(database)
            require((oid is None) == (digest is None))
            if oid is not None:
                positive(oid)
                hexadecimal(digest, 64)
        if operation['retired_at'] is not None:
            timestamp(operation['retired_at'])
        legacy['operation'] = {key: item for key, item in operation.items()
                               if key not in ('retirements', 'retired_at')}
    validate_v1(legacy, check)

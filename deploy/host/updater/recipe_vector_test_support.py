def validate_cases(cases, spelling=False):
    kinds = {'integer', 'float', 'opaque'} if spelling else {'dense', 'lexical', 'retrieval', 'chunk'}
    verdict = 'signable' if spelling else 'valid'
    if not isinstance(cases, list) or not cases:
        raise ValueError('empty vector cases')
    seen, outcomes = set(), {kind: {verdict: set()} for kind in kinds}
    if not spelling:
        for kind in kinds - {'chunk'}:
            outcomes[kind]['shape_valid'] = set()
    for case in cases:
        if not isinstance(case, dict) or case.get('kind') not in kinds:
            raise ValueError('unknown vector kind')
        kind = case['kind']
        fields = {'name', 'kind', 'token' if spelling else 'recipe', verdict}
        if not spelling and kind != 'chunk':
            fields.add('shape_valid')
        if set(case) != fields or not isinstance(case['name'], str) or not case['name'] or case['name'] in seen:
            raise ValueError('invalid vector fields or duplicate name')
        if not isinstance(case['token' if spelling else 'recipe'], str):
            raise ValueError('invalid vector input')
        seen.add(case['name'])
        for field in outcomes[kind]:
            if type(case[field]) is not bool:
                raise ValueError('invalid vector verdict')
            outcomes[kind][field].add(case[field])
    if any(values != {True, False} for fields in outcomes.values() for values in fields.values()):
        raise ValueError('missing vector kind or verdict')

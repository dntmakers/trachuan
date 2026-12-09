RELEASE_ORDER = {'forbidden': 0, 'operator': 1, 'automatic': 2}


class Invalid(ValueError):
    pass


class Refused(Invalid):
    pass


def obj(**fields):
    return ('object', fields)


def enum(*values):
    return ('enum', values)


def array(item, maximum, minimum=0):
    return ('array', item, minimum, maximum)


def nullable(value):
    return ('nullable', value)


def union(*values):
    return ('union', *values)


def tagged(variants):
    return union(*(obj(kind=enum(kind), **fields) for kind, fields in variants.items()))


def integer(low, high):
    return ('integer', low, high)


S = {}
S['H'] = ('pattern', '[0-9a-f]{64}')
S['I128'] = ('pattern', '[0-9a-f]{32}')
S['U64'] = ('u64',)
S['N'] = integer(0, 16777216)
S['Ref'] = obj(sha256='H', bytes=integer(1, 16777216))
S['RawRef'] = obj(sha256='H', bytes=integer(0, 16777216))
S['SavedRef'] = tagged({kind: dict(value='Ref') for kind in ('verification', 'refusal', 'provisioning', 'inventory', 'payload')})
S['Pin'] = obj(id='H', dev='U64', ino='U64', uid=enum(0), mode=enum(420), bytes=integer(1, 16384), sha256='H')
S['Process'] = obj(pid=integer(1, 2147483647), start_ticks='U64')
S['Episode'] = obj(id='H', attempts=integer(0, 3), known=('boolean',))
S['Stability'] = tagged({
    'observed': dict(boot='I128', invocation='I128', first_ms='U64'),
    'stable': dict(boot='I128', invocation='I128', first_ms='U64', last_ms='U64'),
})
S['Holds'] = tagged({
    'none': {},
    'held': dict(marker='Pin', canonical='Pin'),
    'cleared': dict(marker='Pin', canonical='Pin', clearing='Pin'),
})
S['SecretFiles'] = obj(public=nullable('Ref'), portal=nullable('Ref'), connector=nullable('Ref'))
S['Gate'] = obj(manifest='H', bundle='H', contracts='Ref', floor='U64')
S['Input'] = tagged({
    'absent': {},
    'bytes': dict(value='Ref'),
    'unreadable': dict(reason=enum('unsafe', 'denied', 'io', 'oversize', 'corrupt'), fingerprint='H'),
})
S['Verification'] = obj(
    version=enum(1), nonce='H', generation='H', transaction='H',
    purpose=enum('secrets', 'bootstrap', 'journal', 'steady'), holds='H', state='Ref', gate='Gate',
    mode=enum('verify', 'activate'), secrets='SecretFiles', provisioning=nullable('Ref'), refusal=nullable('Ref'),
    caddyfile='H', quadlet='H', generated='H', boot='I128', history=enum('preserved', 'new-baseline'), journal=nullable('Ref'),
)
S['Refusal'] = obj(version=enum(1), category=enum('contract', 'secret', 'unit', 'loopback', 'edge', 'assertion'),
                   state='Input', contracts='Input', manifest=nullable('H'), floor='U64', secrets='SecretFiles', attempt=nullable('H'))
S['Provisioning'] = obj(version=enum(1), candidate='H', secrets='Ref', shell='H', sql='H', hba='H')
S['Authority'] = tagged({'automatic': {}, 'resume': dict(verification='H')})
S['Scope'] = enum('public', 'all-clear')
S['Admission'] = tagged({
    'reserved': dict(boot='I128', attempt=integer(1, 3), authority='Authority', controller='Process', scope='Scope'),
    'bound': dict(boot='I128', attempt=integer(1, 3), authority='Authority', job=integer(1, 4294967295), invocation='I128',
                  gate='Process', controller='Process', issued_ms='U64', expires_ms='U64', scope='Scope'),
    'admitted': dict(boot='I128', attempt=integer(1, 3), authority='Authority', invocation='I128', scope='Scope'),
})
S['State'] = obj(
    generation='H', transaction='H', owner=enum('steady', 'activation', 'public-secret', 'contract-refusal', 'bootstrap', 'unowned'),
    phase=enum('held', 'verified', 'open-pending', 'opening', 'open', 'blocked'), release=enum('automatic', 'operator', 'forbidden'),
    episode='Episode', stability=nullable('Stability'), holds='Holds', verification=nullable('Ref'), refusal=nullable('Ref'),
    admission=nullable('Admission'), roots=array('H', 8), blocked=nullable(enum('manual', 'budget', 'evidence', 'capacity', 'quarantine')),
)
S['Step'] = tagged({
    'link-hold': dict(target=enum('marker', 'canonical'), before=nullable('Pin'), after='Pin'),
    'unlink-hold': dict(target=enum('marker', 'canonical'), before='Pin'),
    'work': dict(root='H', effect=integer(0, 15)),
    'quarantine': dict(root='H'),
})
ALIASES = ('state', 'contracts', 'public-secrets', 'portal-secrets', 'connector-secrets', 'deploy-mode')
S['Effect'] = tagged({
    'file': dict(target=enum(*ALIASES), before=nullable('Ref'), after='Ref'),
    'secrets': dict(partition=enum('public', 'portal', 'connector'), before=nullable('Ref'), pending='Ref', after='Ref'),
    'unit': dict(action=enum('reset-caddy', 'reload-manager'), gate='Gate'),
    'install': dict(gate='Gate'),
})
S['WorkRoot'] = tagged({'work': dict(version=enum(1), effects=array('Effect', 16, 1)), 'quarantine': dict(version=enum(1), inventory='Ref')})
S['Inventory'] = obj(version=enum(1), nonce='H', ledger='RawRef', objects=array('RawRef', 256), pins=array('Pin', 256))
S['CapabilitySelection'] = obj(version=enum(1), contract=enum('ingress_recovery_v1'), mode=enum('legacy', 'blocked', 'enabled'),
                               selection='H', manifest='H', helper='H', updater='H', floor='U64')
S['EnableClaim'] = obj(version=enum(1), nonce='H', manifest='H', marker='Pin', canonical='Pin')
S['EnableAttempt'] = obj(version=enum(1), manifest='H', selection='H')
S['BootElection'] = obj(version=enum(1), boot='I128', projection='H', mode=enum('legacy', 'enabled'))
DETAIL = {
    'close': union(obj(cause=enum('assertion', 'failure', 'steady')), obj(cause=enum('enablement'), claim='H')),
    'verify': obj(purpose=enum('secrets', 'bootstrap', 'journal', 'steady')),
    'reserve': obj(authority='Authority'), 'clear': tagged({'owned': {}, 'manual': {}}),
    'launch': obj(), 'bind': obj(), 'admit': obj(),
    'transfer': obj(route=enum('recovery', 'rollback', 'fix-forward', 'takeover', 'activate'), source='Ref', target='Ref', verification=nullable('Ref')),
    'health': obj(), 'retry': obj(), 'discharge': obj(roots=array('H', 8)),
    'repair': obj(action=enum('quarantine', 'reconcile', 'diagnose', 'signed-install')),
}
S['WAL'] = union(*(obj(id='H', kind=enum(kind), before=nullable('H'), after='H', prior_release=enum('automatic', 'operator', 'forbidden'), detail=spec, steps=array('Step', 16),
                      next=integer(0, 16), retain=obj(roots=array('H', 8), objects=array('SavedRef', 64), pins=array('Pin', 8)))
                   for kind, spec in DETAIL.items()))
S['Ledger'] = obj(version=enum(1), state='State', wal=nullable('WAL'))
S['Permit'] = obj(version=enum(1), generation='H', transaction='H', binding=S['Admission'][2])


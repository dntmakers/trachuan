PHASES = ('held', 'verified', 'open-pending', 'opening', 'open', 'blocked')
BLOCKERS = ('manual', 'budget', 'evidence', 'capacity', 'quarantine')
ANY_BLOCKED = (None,) + BLOCKERS
KEEP_PHASE = {phase: (phase,) for phase in PHASES}
ANY_TO_CLOSE = {phase: ('held', 'blocked') for phase in PHASES}
ANY_TO_BLOCKED = {phase: ('blocked',) for phase in PHASES}

FIELDS = ('generation', 'owner', 'release', 'phase', 'blocked', 'episode', 'stability', 'holds', 'verification', 'refusal',
          'admission', 'roots')


def _row(source, phase, owner, release, blocked, generation, episode, stability, holds, verification, refusal, admission, roots,
         owner_class='any', from_blocked=(None,), from_admission=None, attempts=None, proof=None, resume=False, checks=None):
    return dict(source=source, phase=phase, owner=owner, release=release, blocked=blocked, generation=generation, episode=episode,
                stability=stability, holds=holds, verification=verification, refusal=refusal, admission=admission, roots=roots,
                owner_class=owner_class, from_blocked=from_blocked, from_admission=from_admission, attempts=attempts, proof=proof,
                resume=resume, checks=checks)


COMMITTED = ('committed',)
EVENTS = {
    'initialize': _row(('absent',), {None: ('held', 'blocked')}, 'unowned', 'forbidden', 'initial', 'mint', 'initial', 'null',
                       'links', 'null', 'null', 'null', 'empty', checks='InitializationChecks'),
    'enablement': _row(('absent',), {None: ('held',)}, 'activation', 'grant', 'none', 'mint', 'initial', 'null', 'links', 'null',
                       'null', 'null', 'empty', checks='EnablementChecks'),
    'repair-quarantine': _row(('corrupt',), {None: ('blocked',)}, 'unowned', 'forbidden', 'quarantine', 'mint', 'new-unknown',
                              'null', 'none', 'null', 'null', 'null', 'steps', checks='RepairLedgerChecks'),
    'close': _row(('committed', 'pending'), ANY_TO_CLOSE, 'close-owner', 'cap', 'close', 'mint', 'close', 'null', 'links', 'null',
                  'close-refusal', 'null', 'closure', from_blocked=ANY_BLOCKED),
    'manual': _row(COMMITTED, ANY_TO_BLOCKED, 'unowned', 'cap', 'manual', 'mint', 'close', 'null', 'none', 'null', 'kept', 'null',
                   'kept', from_blocked=(None, 'manual')),
    'verify': _row(COMMITTED, {'held': ('verified',), 'verified': ('verified',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'null',
                   'kept', 'fresh', 'kept', 'null', 'staged', from_admission=(None,), proof='always'),
    'reserve': _row(COMMITTED, {'verified': ('verified',)}, 'kept', 'cap', 'none', 'kept', 'plus-one', 'null', 'kept', 'kept', 'kept',
                    'reserve', 'kept', from_admission=(None,), proof='always', resume=True),
    'owned': _row(COMMITTED, {'verified': ('open-pending',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'null', 'clearing', 'kept',
                  'kept', 'kept', 'kept', from_admission=('reserved',), proof='always', resume=True),
    'launch': _row(COMMITTED, {'open-pending': ('opening',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'null', 'kept', 'kept', 'kept',
                   'kept', 'kept', from_admission=('reserved',), proof='always', resume=True),
    'bind': _row(COMMITTED, {'opening': ('opening',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'null', 'kept', 'kept', 'kept', 'bind',
                 'kept', from_admission=('reserved',), proof='always', resume=True),
    'admit': _row(COMMITTED, {'opening': ('open',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'null', 'kept-or-none', 'kept', 'kept',
                  'admit', 'kept', from_admission=('bound',), proof='always', resume=True),
    'health': _row(COMMITTED, {'open': ('open',)}, 'kept', 'cap', 'none', 'kept', 'kept', 'forward', 'kept-or-none', 'kept', 'kept',
                   'kept', 'kept', proof='always'),
    'retry': _row(COMMITTED, {'held': ('held',), 'verified': ('verified',), 'blocked': ('held',)}, 'kept', 'kept', 'none', 'kept',
                  'new', 'null', 'kept', 'kept', 'kept', 'null', 'kept', owner_class='owned', from_blocked=(None, 'budget'),
                  from_admission=(None,), attempts=3, proof='present', checks='RetryChecks'),
    'discharge': _row(COMMITTED, KEEP_PHASE, 'kept', 'cap', 'kept', 'kept', 'kept', 'kept', 'kept', 'kept', 'kept', 'kept',
                      'discharge', from_blocked=ANY_BLOCKED),
    'repair': _row(COMMITTED, {'held': ('held',), 'blocked': ('blocked',)}, 'kept', 'cap', 'kept', 'kept', 'kept', 'null', 'kept',
                   'kept', 'kept', 'null', 'staged', from_blocked=ANY_BLOCKED),
    'takeover': _row(COMMITTED, {'verified': ('verified',)}, 'route', 'route', 'none', 'mint', 'kept', 'null', 'kept', 'rebound',
                     'kept', 'null', 'kept', owner_class='unowned', proof='always', checks='TakeoverChecks'),
    'activate': _row(COMMITTED, {'open': ('open',)}, 'route', 'route', 'none', 'kept', 'kept', 'kept', 'kept', 'rebound', 'kept',
                     'kept', 'kept', proof='always', checks='ActivateChecks'),
    'journal': _row(COMMITTED, {'held': ('held', 'verified'), 'verified': ('held', 'verified'), 'blocked': ('held', 'verified')},
                    'journal-owner', 'journal-release', 'none', 'mint', 'journal', 'null', 'links', 'journal', 'kept', 'null', 'staged',
                    from_blocked=(None, 'budget'), proof='present', checks='JournalTransferChecks'),
}
PROOFS = (None, 'always', 'present')
CHECK_NAMES = (None, 'InitializationChecks', 'EnablementChecks', 'RepairLedgerChecks', 'RetryChecks', 'TakeoverChecks',
               'ActivateChecks', 'JournalTransferChecks')
for _name, _item in EVENTS.items():
    if _item['proof'] not in PROOFS or _item['checks'] not in CHECK_NAMES:
        raise ValueError('transition table row %s names an unknown proof or checks value' % _name)
CLOSE_OWNERS = ('unowned', 'steady', 'public-secret', 'contract-refusal')
SCOPES = {'steady': 'all-clear', 'activation': 'public', 'public-secret': 'public', 'contract-refusal': 'public'}
ADMISSION_KEPT = {'bind': ('boot', 'attempt', 'authority', 'controller', 'scope'),
                  'admit': ('boot', 'attempt', 'authority', 'invocation', 'scope')}
ADMISSION_ANY = {'reserve': ('controller',), 'bind': ('job', 'invocation', 'gate', 'issued_ms', 'expires_ms'), 'admit': ()}

BLOCKER_EXITS = {
    ('manual', 'any'): (('phase-one', 'phase-one'),),
    ('budget', 'owned'): (('retry', 'retry'), ('journal', 'target-changing')),
    ('budget', 'unowned'): (('phase-one', 'phase-one'),),
    ('quarantine', 'any'): (('phase-one', 'no-quarantine'),),
    ('evidence', 'any'): (('phase-one', 'local-files'),),
    ('capacity', 'any'): (('phase-one', 'local-files'),),
}
BLOCKER_ENTRIES = {
    ('close', 'budget'): 'exhausted',
    ('close', 'evidence'): 'deterministic-cause',
    ('close', 'capacity'): 'none',
    ('close', 'manual'): 'commit-failure',
    ('manual', 'manual'): 'none',
    ('initialize', 'evidence'): 'deterministic-cause',
    ('repair-quarantine', 'quarantine'): 'corrupt-source',
}
ADMISSION = {'reserve': 'reserved', 'launch': 'reserved', 'bind': 'bound', 'admit': 'admitted', 'health': 'admitted',
             'owned': 'reserved', 'activate': 'admitted'}


def event(wal):
    if wal['kind'] == 'transfer':
        route = wal['detail']['route']
        return route if route in ('takeover', 'activate') else 'journal'
    if wal['kind'] == 'clear':
        return wal['detail']['kind']
    return wal['kind']


def rule_event(wal):
    name = event(wal)
    if name == 'repair' and wal['detail']['action'] == 'quarantine':
        return 'repair-quarantine'
    if name == 'close' and wal['before'] is None:
        return 'enablement' if wal['detail']['cause'] == 'enablement' else 'initialize'
    return name


def row(wal):
    return EVENTS[rule_event(wal)]


def derived_scope(owner, authority):
    return 'all-clear' if authority['kind'] == 'resume' else SCOPES.get(owner)


def target_phases(name):
    if name not in EVENTS:
        return None
    return tuple(sorted({phase for targets in EVENTS[name]['phase'].values() for phase in targets}))

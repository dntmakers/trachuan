import weakref


_TOKEN = object()
_LIVE = weakref.WeakValueDictionary()


class _Issued:
    __slots__ = ('__weakref__',)

    def __init__(self, token, **values):
        if token is not _TOKEN:
            raise TypeError('%s comes only from the ingress validator' % type(self).__name__)
        for name, value in values.items():
            object.__setattr__(self, name, value)
        _LIVE[id(self)] = self

    def __setattr__(self, name, value):
        raise AttributeError('immutable %s' % type(self).__name__)

    def __delattr__(self, name):
        raise AttributeError('immutable %s' % type(self).__name__)

    def __copy__(self):
        raise TypeError('%s cannot be copied' % type(self).__name__)

    def __deepcopy__(self, memo):
        raise TypeError('%s cannot be copied' % type(self).__name__)

    def __reduce__(self):
        raise TypeError('%s cannot be pickled' % type(self).__name__)

    def __reduce_ex__(self, protocol):
        raise TypeError('%s cannot be pickled' % type(self).__name__)


class PublishedIntent(_Issued):
    __slots__ = ('ledger', 'stage')

    def __init__(self, token, ledger, stage):
        super().__init__(token, ledger=ledger, stage=tuple(stage))


class _Written(_Issued):
    __slots__ = ('ledger', 'before')

    def __init__(self, token, ledger, before):
        super().__init__(token, ledger=ledger, before=before)

    @property
    def raw(self):
        return self.ledger.raw

    def value(self):
        return self.ledger.value()


class Checkpoint(_Written):
    __slots__ = ()


class Committed(_Written):
    __slots__ = ()


def issued(obj):
    return type(obj) in (PublishedIntent, Checkpoint, Committed) and _LIVE.get(id(obj)) is obj


def _checkpoint(ledger, before):
    return Checkpoint(_TOKEN, ledger, before)


def _committed(ledger, before):
    return Committed(_TOKEN, ledger, before)


def _published(ledger, stage):
    return PublishedIntent(_TOKEN, ledger, stage)

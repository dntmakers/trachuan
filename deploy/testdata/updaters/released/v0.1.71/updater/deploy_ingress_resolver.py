from .deploy_ingress_closure import ROOT_LIMIT
from .deploy_ingress_schema import Refused


ROLES = ('root', 'verification', 'refusal', 'provisioning', 'inventory', 'payload', 'deployment')


class Resolver:
    def __init__(self, stores, secret_policy=None):
        self._stores, self._secret_policy = stores, secret_policy

    def secret_policy(self):
        if self._secret_policy is None:
            raise Refused('the deploy policy secret set is unavailable')
        return frozenset(self._secret_policy())

    def object(self, role, ref):
        if role not in ROLES:
            raise ValueError('invalid object role')
        if role == 'root' and isinstance(ref, dict) and set(ref) == {'sha256', 'bytes'} and ref['bytes'] is None:
            return self._stores.objects.read_named(ref['sha256'], ROOT_LIMIT)
        return self._stores.objects.read(ref)

    def pin(self, pin):
        self._stores.pins.verify(pin)

    def quarantined_object(self, nonce, ref):
        with self._stores.objects.quarantine(nonce) as store:
            return store.read_raw(ref)

    def quarantined_pin(self, nonce, pin):
        with self._stores.pins.quarantine(nonce) as store:
            store.verify(pin)

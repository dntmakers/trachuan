from .deploy_host_admin import PORTAL_INPUTS
from .deploy_ingress_exec_services import Superseded
from .deploy_ingress_secret_rules import settled, snapshots, staged
from .deploy_io import CommandError, interrupted, trusted_input
from .deploy_secret_scope import ingress_scope
from .deploy_secrets import derived
from .deploy_secrets_runtime import InvalidPassword
from .deploy_secrets_work import PASSWORD, connector_work, portal_work, public_work


class SecretAdapter:
    def __init__(self, host, secrets):
        self.host, self.secrets = host, secrets

    def policy(self):
        return frozenset(self.secrets.rules['secrets'])

    def approved(self, partition, before, pending, after):
        names = snapshots(partition, before, pending, after, self.policy())[1]['pending']
        return self._signed(partition, names) and self._work(names) is not None

    def reconcile(self, partition, pending):
        work = self._work(staged(partition, pending)['pending'])
        if work is None:
            raise Superseded('%s secret approval changed during reconciliation' % partition)
        if partition == 'public':
            public_work(self.secrets, work)
        elif partition == 'portal':
            portal_work(self.secrets, work, self.host.holds(), connector=False)
        else:
            connector_work(self.secrets, work, self.host.holds(), self.host.connector_rendered())

    def verify(self, partition, after):
        versions = settled(partition, after)['versions']
        if not self._signed(partition, versions):
            return 'blocked'
        work = self._work(versions)
        if work is None:
            return 'blocked'
        for values in work.values():
            for target, data in values.items():
                if not self.secrets.exists(target) or not self.secrets.equal(target, data):
                    return 'incomplete'
        return 'complete' if self._live(partition, work) else 'incomplete'

    def _candidate(self):
        if self.host.installed_candidate is None:
            raise ValueError('installed candidate unavailable')
        return self.host.installed_candidate()

    def _signed(self, partition, names):
        candidate = self._candidate()
        try:
            ingress_scope(self.host.paths.quadlet, set(names), candidate)
            if partition == 'portal':
                return all(trusted_input(self.host.paths, name) == candidate.files.get(name) for name in PORTAL_INPUTS)
        except ValueError:
            return False
        return True

    def _work(self, versions):
        if not set(versions) <= set(self.secrets.rules['secrets']):
            return None
        values = {}
        for name, version in sorted(versions.items()):
            try:
                fetched, values[name] = self.secrets.fetch(name)
            except InvalidPassword:
                return None
            if fetched != version:
                return None
        try:
            return {name: dict({name: value}, **derived(name, value)) for name, value in values.items()}
        except ValueError:
            return None

    def _live(self, partition, work):
        try:
            if partition == 'portal' and PASSWORD in work:
                self.host.provision_admin_portal(False)
            if partition == 'connector':
                self.secrets.verify_connector(self.host.holds())
            else:
                self.host.probe()
        except (CommandError, ValueError) as error:
            if interrupted(error):
                raise
            return False
        return True

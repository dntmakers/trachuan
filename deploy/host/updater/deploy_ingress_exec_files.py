import hashlib
import os
import stat

from .deploy_ingress_exec_services import SECRET_STATUSES, Foreign, ProbeHeld, Superseded
from .deploy_ingress_files import Missing, Unreadable, open_directory, open_file, read_stable
from .deploy_ingress_payloads import check_payload
from .deploy_ingress_writes import replace


ABSENT = object()


def _matches(current, ref):
    if ref is ABSENT or ref is None:
        return current is None
    return current is not None and len(current) == ref['bytes'] and hashlib.sha256(current).hexdigest() == ref['sha256']


class Effects:
    def __init__(self, root_fd, aliases, objects, services, owner, owned, spend=None):
        self.root_fd, self.aliases, self.objects, self.services, self.owner = root_fd, aliases, objects, services, owner
        self.owned, self.spend = owned, spend

    def _directory(self, alias):
        path = self.aliases[alias]
        try:
            return path, open_directory(self.root_fd, path.directory, self.owner)
        except Missing:
            raise Foreign('%s directory is missing' % alias) from None
        except Unreadable as error:
            if error.reason != 'unsafe':
                raise
            raise Foreign('%s directory is unsafe' % alias) from None

    def _read(self, path, directory, alias):
        try:
            fd = open_file(path.name, directory, alias)
        except Unreadable as error:
            if error.reason != 'unsafe':
                raise
            raise Foreign('%s is not a regular file' % alias) from None
        if fd is None:
            return None

        def check(info):
            if not stat.S_ISREG(info.st_mode) or info.st_uid != self.owner or stat.S_IMODE(info.st_mode) != path.mode:
                raise Unreadable('unsafe', 'unsafe ' + alias, info)
            if info.st_size > path.limit:
                raise Unreadable('oversize', 'oversize ' + alias, info)
        try:
            return read_stable(fd, path.limit, alias, check)[1]
        except Unreadable as error:
            if error.reason not in ('unsafe', 'oversize'):
                raise
            raise Foreign('%s is %s' % (alias, error.reason)) from None
        finally:
            os.close(fd)

    def current(self, alias):
        path, directory = self._directory(alias)
        try:
            return self._read(path, directory, alias)
        finally:
            os.close(directory)

    def _sync(self, alias):
        path, directory = self._directory(alias)
        try:
            fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
            os.fsync(directory)
        finally:
            os.close(directory)

    def _write(self, alias, data, expected):
        self.owned()
        path, directory = self._directory(alias)
        try:
            if not _matches(self._read(path, directory, alias), expected):
                raise Foreign('%s changed before its write' % alias)
            replace(directory, path.name, data, mode=path.mode)
            if self._read(path, directory, alias) != data:
                raise Foreign('%s does not hold the written bytes' % alias)
        finally:
            os.close(directory)

    def file(self, effect):
        alias, before, after = effect['target'], effect['before'], effect['after']
        data = self.objects.read(after)
        check_payload(alias, data)
        current = self.current(alias)
        if _matches(current, after):
            self._sync(alias)
            return 'present'
        if not _matches(current, ABSENT if before is None else before):
            raise Foreign('%s is neither the effect before nor after bytes' % alias)
        self._write(alias, data, ABSENT if before is None else before)
        return 'applied'

    def secrets(self, effect):
        partition = effect['partition']
        alias = partition + '-secrets'
        before = None if effect['before'] is None else self.objects.read(effect['before'])
        pending, after = self.objects.read(effect['pending']), self.objects.read(effect['after'])
        if self.services.secrets_approved(partition, before, pending, after) is not True:
            raise Superseded('%s secret approval changed' % partition)
        current, expected = self.current(alias), None
        if _matches(current, effect['after']):
            if self._verified(partition, after):
                return 'present'
            expected = effect['after']
        elif _matches(current, effect['pending']):
            pass
        elif _matches(current, ABSENT if effect['before'] is None else effect['before']):
            expected = ABSENT if effect['before'] is None else effect['before']
        else:
            raise Foreign('%s secrets are neither before, pending nor after' % partition)
        self.spend()
        if expected is not None:
            self._write(alias, pending, expected)
        self.services.reconcile_secrets(partition, pending)
        self._write(alias, after, effect['pending'])
        if not self._verified(partition, after):
            raise ProbeHeld('%s secret live checks stay incomplete after reconciliation' % partition)
        return 'applied'

    def _verified(self, partition, after):
        status = self.services.verify_secrets(partition, after)
        if status not in SECRET_STATUSES:
            raise ValueError('unknown secret live-check status')
        if status == 'blocked':
            raise Superseded('%s secret live checks are blocked' % partition)
        return status == 'complete'

    def unit(self, effect, earlier=()):
        after_install = any(item['kind'] == 'install' and item['gate'] == effect['gate'] for item in earlier)
        self.services.unit(effect['action'], effect['gate'], after_install, self.spend)
        return 'applied'

    def install(self, effect):
        self.services.install(effect['gate'], self.spend)
        return 'applied'

    def run(self, effects, index):
        effect = effects[index]
        if effect['kind'] == 'unit':
            return self.unit(effect, effects[:index])
        return getattr(self, effect['kind'])(effect)

import os

from .deploy_ingress_codec import Invalid, Record, build, decode
from .deploy_ingress_files import Unreadable, open_directory, owner_id
from .deploy_ingress_lock import NotHeld, Site
from .deploy_ingress_private import PrivateFile


NAME = 'ingress-enable-attempt.json'
LIMIT = 4096
DIRECTORY = ('var', 'lib', 'trachuan-deploy')


class Exists(ValueError):
    pass


def build_attempt(manifest, selection):
    return build('EnableAttempt', dict(version=1, manifest=manifest, selection=selection))


class AttemptStore:
    def __init__(self, root_fd, owner=0, *, site):
        owner_id(owner)
        if type(site) is not Site or site.owner != owner:
            raise NotHeld('attempt store needs the holds lock site')
        self._site, self.owner = site, owner
        self._fd = open_directory(root_fd, DIRECTORY, owner)
        try:
            self._file = PrivateFile(self._fd, NAME, LIMIT, owner, 'attempt')
        except BaseException:
            os.close(self._fd)
            raise

    def close(self):
        fd, self._fd, self._file = self._fd, None, None
        if fd is not None:
            os.close(fd)

    def _opened(self):
        if self._file is None:
            raise ValueError('attempt store closed')
        return self._file

    def load(self):
        raw = self._opened().current()
        if raw is None:
            return None
        try:
            return decode('EnableAttempt', raw)
        except Invalid:
            raise Unreadable('corrupt', 'malformed attempt', None, raw) from None

    def create(self, record, lock):
        if type(record) is not Record or record.kind != 'EnableAttempt':
            raise ValueError('attempt store writes only EnableAttempt records')
        self._site.require(lock)
        try:
            self._opened().create(record.raw)
        except FileExistsError:
            raise Exists('an attempt record already exists') from None

    def delete(self, lock):
        self._site.require(lock)
        return self._opened().remove()


def present(store):
    try:
        return store.load() is not None
    except Unreadable:
        return True

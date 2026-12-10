import os

from .deploy_ingress_codec import Invalid, Record, decode
from .deploy_ingress_files import Unreadable, open_directory, owner_id
from .deploy_ingress_lock import NotHeld, Site
from .deploy_ingress_private import Corrupt, PrivateFile


__all__ = ('NAME', 'LIMIT', 'DIRECTORY', 'Unreadable', 'Corrupt', 'Exists', 'ClaimStore')
NAME = 'ingress-enable-claim.json'
LIMIT = 4096
DIRECTORY = ('var', 'lib', 'trachuan-deploy')


class Exists(ValueError):
    pass


class ClaimStore:
    def __init__(self, root_fd, owner=0, *, site):
        owner_id(owner)
        if type(site) is not Site or site.owner != owner:
            raise NotHeld('claim store needs the holds lock site')
        self._site, self.owner = site, owner
        self._fd = open_directory(root_fd, DIRECTORY, owner)
        try:
            self._file = PrivateFile(self._fd, NAME, LIMIT, owner, 'claim')
        except BaseException:
            os.close(self._fd)
            raise

    def close(self):
        fd, self._fd, self._file = self._fd, None, None
        if fd is not None:
            os.close(fd)

    def _opened(self):
        if self._file is None:
            raise ValueError('claim store closed')
        return self._file

    def read(self):
        return self._opened().current()

    def load(self):
        raw = self.read()
        if raw is None:
            return None
        try:
            return decode('EnableClaim', raw)
        except Invalid:
            raise Unreadable('corrupt', 'malformed claim', None, raw) from None

    def write(self, claim, lock):
        if type(claim) is not Record or claim.kind != 'EnableClaim':
            raise ValueError('claim store writes only EnableClaim records')
        self._site.require(lock)
        try:
            self._opened().create(claim.raw)
        except FileExistsError:
            raise Exists('a claim already exists') from None

    def delete(self, lock):
        self._site.require(lock)
        return self._opened().remove()

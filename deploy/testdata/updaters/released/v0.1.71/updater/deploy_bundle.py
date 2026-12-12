import gzip
import hashlib
from pathlib import PurePosixPath
import tarfile

from .deploy_contract import DESCRIPTOR, LIMIT as DESCRIPTOR_LIMIT
from .deploy_floor import bundle_floor, check_floor
from .deploy_io import JSON_LIMIT


STREAM_LIMIT = 64 * 1024 * 1024 + 8192 * (512 + 512) + 2 * 512


class CappedReader:
    def __init__(self, source, limit):
        self.source, self.remaining = source, limit

    def read(self, size):
        if not size:
            return b''
        if self.remaining <= 0:
            raise ValueError('bundle decompressed stream limit')
        data = self.source.read(min(size, self.remaining))
        self.remaining -= len(data)
        return data


def bundle(path, manifest):
    metadata = manifest['host_bundle']
    if path.stat().st_size != metadata['size']:
        raise ValueError('bundle size mismatch')
    if hashlib.sha256(path.read_bytes()).hexdigest() != metadata['sha256']:
        raise ValueError('bundle hash mismatch')
    try:
        files = contents(path)
        if ('quadlet/trachuan-cloudflared.container' in files) != ('cloudflared' in manifest['upstream']):
            raise ValueError('connector unit and upstream disagree')
        check_floor(manifest['sequence'], bundle_floor(files))
        return files
    except (tarfile.TarError, EOFError, OSError) as error:
        raise ValueError('invalid bundle archive') from error


def contents(path):
    files, seen, total = {}, set(), 0
    with gzip.open(path, 'rb') as source, tarfile.open(fileobj=CappedReader(source, STREAM_LIMIT), mode='r|', bufsize=512) as archive:
        for member in archive:
            parts = PurePosixPath(member.name).parts
            normalized = '/'.join(parts)
            if member.name.startswith('/') or '..' in parts or normalized in seen:
                raise ValueError('unsafe bundle path')
            seen.add(normalized)
            if len(seen) > 8192 or not (member.isdir() or member.isfile()):
                raise ValueError('unsafe bundle member')
            if parts in (('deploy',), ('deploy', 'host')) and member.isdir():
                continue
            if parts[:2] != ('deploy', 'host') or len(parts) < 3:
                raise ValueError('unsafe bundle root')
            if member.isdir():
                continue
            total += member.size
            if member.size < 0 or total > 64 * 1024 * 1024:
                raise ValueError('bundle expanded size limit')
            name = '/'.join(parts[2:])
            if name == 'deploy-policy.json' and member.size > JSON_LIMIT:
                raise ValueError('policy too large')
            if name == DESCRIPTOR and member.size > DESCRIPTOR_LIMIT:
                raise ValueError('contract descriptor too large')
            files[name] = archive.extractfile(member).read()
    if not {'install.sh', 'server.env', 'web.env', 'deploy-policy.json',
            'quadlet/trachuan-postgres.container'} <= files.keys():
        raise ValueError('incomplete host bundle')
    for name in ('server.env', 'web.env'):
        if b'REPLACE' in files[name]:
            raise ValueError('placeholder env')
    return files

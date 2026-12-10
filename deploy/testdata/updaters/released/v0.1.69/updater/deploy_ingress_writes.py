import os
import secrets


def _staged(temp_fd, name, data, mode):
    temporary = '.%s.%s' % (name, secrets.token_hex(32))
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=temp_fd)
    try:
        os.fchmod(fd, mode)
        view = memoryview(data)
        while view:
            count = os.write(fd, view)
            if count <= 0:
                raise OSError('short write')
            view = view[count:]
        os.fsync(fd)
    except BaseException:
        os.close(fd)
        os.unlink(temporary, dir_fd=temp_fd)
        raise
    os.close(fd)
    return temporary


def create(directory_fd, name, data, temp_fd=None, mode=0o644):
    temp_fd = directory_fd if temp_fd is None else temp_fd
    temporary = _staged(temp_fd, name, data, mode)
    try:
        try:
            os.link(temporary, name, src_dir_fd=temp_fd, dst_dir_fd=directory_fd, follow_symlinks=False)
        except FileExistsError:
            return False
        os.fsync(directory_fd)
        return True
    finally:
        try:
            os.unlink(temporary, dir_fd=temp_fd)
        except FileNotFoundError:
            pass
        os.fsync(temp_fd)


def replace(directory_fd, name, data, temp_fd=None, mode=0o644):
    temp_fd = directory_fd if temp_fd is None else temp_fd
    temporary = _staged(temp_fd, name, data, mode)
    try:
        os.rename(temporary, name, src_dir_fd=temp_fd, dst_dir_fd=directory_fd)
        os.fsync(directory_fd)
        if os.fstat(temp_fd).st_ino != os.fstat(directory_fd).st_ino:
            os.fsync(temp_fd)
    finally:
        try:
            os.unlink(temporary, dir_fd=temp_fd)
        except FileNotFoundError:
            pass


def remove(directory_fd, name):
    try:
        os.unlink(name, dir_fd=directory_fd)
        removed = True
    except FileNotFoundError:
        removed = False
    os.fsync(directory_fd)
    return removed

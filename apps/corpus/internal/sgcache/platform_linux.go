package sgcache

import "golang.org/x/sys/unix"

func checkACL(_ int, _ bool) error { return nil }

func install(dir int, temp, name string) error {
	return unix.Renameat2(dir, temp, dir, name, unix.RENAME_NOREPLACE)
}

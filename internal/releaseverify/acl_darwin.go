//go:build darwin

package releaseverify

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

func aclKinds(fd int) ([]uint32, error) {
	attr := unix.Attrlist{Bitmapcount: 5, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	buffer := make([]byte, 8192)
	//nolint:staticcheck // x/sys has no fgetattrlist wrapper.
	_, _, errno := unix.Syscall6(unix.SYS_FGETATTRLIST, uintptr(fd), uintptr(unsafe.Pointer(&attr)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), 0, 0)
	if errno != 0 {
		return nil, fmt.Errorf("inspect ACL: %w", errno)
	}
	return parseACL(buffer)
}

func parseACL(buffer []byte) ([]uint32, error) {
	length := int(binary.LittleEndian.Uint32(buffer[:4]))
	offset := int(int32(binary.LittleEndian.Uint32(buffer[4:8]))) + 4
	size := int(binary.LittleEndian.Uint32(buffer[8:12]))
	if length < 12 || length > len(buffer) || size < 0 {
		return nil, errors.New("invalid ACL attributes")
	}
	if size == 0 {
		return nil, nil
	}
	if offset < 12 || size < 44 || offset > length-size {
		return nil, errors.New("invalid ACL attributes")
	}
	security := buffer[offset : offset+size]
	if binary.LittleEndian.Uint32(security[:4]) != 0x012cc16d {
		return nil, errors.New("invalid ACL attributes")
	}
	count := binary.LittleEndian.Uint32(security[36:40])
	if count == 0xffffffff {
		return nil, nil
	}
	if uint64(count) > uint64((size-44)/24) || size != 44+int(count)*24 {
		return nil, errors.New("invalid ACL entries")
	}
	kinds := make([]uint32, 0, count)
	for i := 0; i < int(count); i++ {
		start := 44 + i*24 + 16
		kinds = append(kinds, binary.LittleEndian.Uint32(security[start:start+4])&0xf)
	}
	return kinds, nil
}
func noACLAt(dir int, name string) error {
	path, err := unix.BytePtrFromString(name)
	if err != nil {
		return err
	}
	attr := unix.Attrlist{Bitmapcount: 5, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	buffer := make([]byte, 8192)
	//nolint:staticcheck // x/sys has no getattrlistat wrapper.
	_, _, errno := unix.Syscall6(unix.SYS_GETATTRLISTAT, uintptr(dir), uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&attr)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), unix.FSOPT_NOFOLLOW)
	if errno != 0 {
		return fmt.Errorf("inspect ACL: %w", errno)
	}
	kinds, err := parseACL(buffer)
	if err != nil {
		return err
	}
	if len(kinds) != 0 {
		return errors.New("ACL entry present")
	}
	return nil
}

func noACL(fd int) error {
	kinds, err := aclKinds(fd)
	if err != nil {
		return err
	}
	if len(kinds) != 0 {
		return errors.New("ACL entry present")
	}
	return nil
}
func denyOnlyACL(fd int) error {
	kinds, err := aclKinds(fd)
	if err != nil {
		return err
	}
	for _, kind := range kinds {
		if kind != 2 {
			return errors.New("unsafe ACL entry")
		}
	}
	return nil
}

//go:build !darwin

package releaseverify

import "errors"

func noACLAt(int, string) error { return errors.New("ACL inspection unsupported") }
func noACL(int) error           { return errors.New("ACL inspection unsupported") }
func denyOnlyACL(int) error     { return errors.New("ACL inspection unsupported") }

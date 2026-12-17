package build

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func (o RunOptions) lockFailure(err error) error {
	if o.classifyFailure != nil && errors.Is(err, unix.EWOULDBLOCK) {
		return o.classifyFailure("locked", err)
	}
	return hide("release locked", err)
}

func (o RunOptions) stepFailure(step string, err error) error {
	if o.classifyFailure != nil {
		return o.classifyFailure(step, err)
	}
	return fmt.Errorf("%s: %w", step, err)
}

// Design: docs/architecture/vpp-direct-start.md -- vm.memfd_noexec belongs to the pid namespace.
// Overview: register_vpp_memory.go -- the fixture that needs a namespace of its own.

//go:build !linux

package fixture

import (
	"context"
	"errors"
)

func enterVPPMemoryPIDNamespace(context.Context) (bool, error) {
	return false, errors.New("vpp/bundle-memory-forbidden needs a Linux pid namespace")
}

// Design: docs/architecture/appliance/installer-initrd.md -- PID-1 installer initrd binary

//go:build linux && ze_installer

package main

import (
	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/install/disk"
)

func main() {
	// The installer downloads through the default HTTP transport. It is changed
	// here because net/http reads it without a lock: no goroutine exists yet.
	certpath.EnforceDefaultTransport()

	disk.RunInitrd()
}

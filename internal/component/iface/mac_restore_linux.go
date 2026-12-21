// Design: docs/features/interfaces.md -- Boot-scoped pre-override MAC snapshot
// Related: mac_restore.go -- snapshot load/save and restore coordination
// Related: mac_restore_other.go -- non-Linux boot ID stub

//go:build linux

package iface

import (
	"os"
	"strings"
)

// readBootIDFunc reads the running Linux kernel boot ID. Unit tests substitute
// it to simulate kernel reboots without modifying /proc.
var readBootIDFunc = func() (string, error) {
	data, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func currentBootID() (string, error) {
	return readBootIDFunc()
}

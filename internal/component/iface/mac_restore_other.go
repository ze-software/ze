// Design: docs/features/interfaces.md -- Boot-scoped pre-override MAC snapshot
// Related: mac_restore.go -- snapshot load/save and restore coordination
// Related: mac_restore_linux.go -- Linux boot ID reader

//go:build !linux

package iface

// readBootIDFunc is stubbed on non-Linux hosts where /proc/sys/kernel/random/boot_id
// does not exist. Unit tests may substitute it to exercise boot-ID gating.
var readBootIDFunc = func() (string, error) {
	return "", nil
}

func currentBootID() (string, error) {
	return readBootIDFunc()
}

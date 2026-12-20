//go:build !linux

// Design: docs/architecture/container/image-store.md -- non-mutating store root writability probe
// Related: layout.go -- storeReadOnly and storeNotWritable refusals
// Related: writable_linux.go -- Linux fstatfs and faccessat probe

package imagestore

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// checkStoreWritable reports whether path accepts writes by the current user
// without creating or modifying any file.
func checkStoreWritable(_ *os.File, path string) error {
	if err := unix.Access(path, unix.W_OK); err != nil {
		if errors.Is(err, unix.EROFS) {
			return storeReadOnly(path)
		}
		return storeNotWritable(path, err)
	}
	return nil
}

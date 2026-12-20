//go:build linux

// Design: docs/architecture/container/image-store.md -- non-mutating store root writability probe
// Related: layout.go -- storeReadOnly and storeNotWritable refusals
// Related: writable_other.go -- fallback probe on non-Linux systems

package imagestore

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// checkStoreWritable reports whether the already-opened store root directory
// dir at path sits on a writable filesystem and accepts writes by the current
// effective user, without creating or modifying any file.
func checkStoreWritable(dir *os.File, path string) error {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(dir.Fd()), &stat); err != nil {
		return storeCannotOpen(path, err)
	}
	if stat.Flags&unix.ST_RDONLY != 0 {
		return storeReadOnly(path)
	}
	if err := unix.Faccessat(int(dir.Fd()), ".", unix.W_OK, 0); err != nil {
		if errors.Is(err, unix.EROFS) {
			return storeReadOnly(path)
		}
		return storeNotWritable(path, err)
	}
	return nil
}

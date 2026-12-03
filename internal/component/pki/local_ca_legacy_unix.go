// Design: docs/architecture/pki/pki-store.md -- historical loose CA generation guard.
// Related: local_ca_source.go -- runs the guard before writing a first root.

//go:build linux || darwin || freebsd

package pki

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const localCALegacyDirectoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// CheckLegacyLocalCA inspects names only. It MUST be called before automatic
// generation, never as an eligibility check on an already valid CA.
func CheckLegacyLocalCA() (retErr error) {
	cwd, err := os.Getwd()
	if err != nil {
		return localCALegacyError("the daemon working directory", err)
	}
	current, err := unix.Open(".", localCALegacyDirectoryFlags, 0)
	if err != nil {
		return localCALegacyError(cwd, err)
	}
	path := cwd
	defer func() {
		if err := unix.Close(current); err != nil {
			retErr = errors.Join(retErr, localCALegacyError(path, err))
		}
	}()
	for _, component := range []string{"meta", "ca"} {
		nextPath := filepath.Join(path, component)
		next, err := unix.Openat(current, component, localCALegacyDirectoryFlags, 0)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return localCALegacyError(nextPath, err)
		}
		closeErr := unix.Close(current)
		path, current = nextPath, next
		if closeErr != nil {
			return localCALegacyError(path, closeErr)
		}
	}
	for _, name := range []string{"cert", "key"} {
		var stat unix.Stat_t
		err := unix.Fstatat(current, name, &stat, unix.AT_SYMLINK_NOFOLLOW)
		if !errors.Is(err, fs.ErrNotExist) {
			return localCALegacyError(filepath.Join(path, name), err)
		}
	}
	return nil
}

// Design: docs/architecture/diagnostics/crash-capture.md -- skip root crash writes inside stores owned by another account

//go:build unix

package crashlog

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func dirOwnedByOtherUser(dir string) (bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, fmt.Errorf("stat %s returned unexpected metadata type %T", dir, info.Sys())
	}
	euid := os.Geteuid()
	if euid < 0 {
		return false, errors.New("effective uid is negative")
	}
	return uint64(st.Uid) != uint64(euid), nil
}

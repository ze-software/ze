//go:build unix

// Design: docs/architecture/doctor-and-health-checks.md -- Ze home ownership and writability probe on Unix hosts
// Related: doctor.go -- checkZeHomeWritable

package system

import (
	"os"
	"os/user"
	"strconv"
	"syscall"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const zeServiceUser = "ze"

// defaultProbeZeHomeWritable checks whether zeHome is writable by the running
// user and, when invoked as root on a host with a ze service account, by that
// service user as well. It also returns the directory's owner name and whether
// the ze service account exists on the host.
func defaultProbeZeHomeWritable(zeHome string) (writable bool, owner string, zeUserExists bool, err error) {
	info, err := os.Stat(zeHome)
	if err != nil {
		return false, unknownLabel, false, err
	}

	owner = fileOwnerName(info)
	zeAccount, zeErr := user.Lookup(zeServiceUser)
	zeUserExists = zeErr == nil

	perm := info.Mode().Perm()
	if perm&0o222 == 0 {
		return false, owner, zeUserExists, nil
	}

	if os.Geteuid() == 0 {
		if zeUserExists {
			if !serviceUserCanWrite(info, zeAccount) {
				return false, owner, true, nil
			}
		}
	}

	if writeErr := diagnostic.DoctorProbeWritableDir(zeHome); writeErr != nil {
		return false, owner, zeUserExists, writeErr
	}
	return true, owner, zeUserExists, nil
}

func fileOwnerName(info os.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return unknownLabel
	}
	var uidBuf textbuf.Buffer
	uidStr := uidBuf.Uint(uint64(stat.Uid)).String()
	account, err := user.LookupId(uidStr)
	if err == nil {
		if account.Username != "" {
			return account.Username
		}
	}
	return "uid " + uidStr
}

func serviceUserCanWrite(info os.FileInfo, account *user.User) bool {
	perm := info.Mode().Perm()
	if perm&0o002 != 0 {
		return true
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
	if uidErr == nil {
		if uint64(stat.Uid) == uid {
			if perm&0o200 != 0 {
				return true
			}
		}
	}
	gid, gidErr := strconv.ParseUint(account.Gid, 10, 32)
	if gidErr == nil {
		if uint64(stat.Gid) == gid {
			if perm&0o020 != 0 {
				return true
			}
		}
	}
	return false
}

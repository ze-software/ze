//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux RLIMIT_MEMLOCK and CAP_IPC_LOCK pre-flight check for VPP exec mode.

package vpp

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const capIPCLockBit = 14

var errVPPNoCapEff = errors.New("no CapEff line in /proc/self/status")

func defaultCheckExecVPPMemlock() (hasCapIPCLock bool, limitBytes uint64, err error) {
	var limit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_MEMLOCK, &limit); err != nil {
		return false, 0, err
	}
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false, limit.Cur, err
	}
	for line := range strings.SplitSeq(string(status), "\n") {
		hexVal, found := strings.CutPrefix(line, "CapEff:\t")
		if !found {
			continue
		}
		effective, parseErr := strconv.ParseUint(strings.TrimSpace(hexVal), 16, 64)
		if parseErr != nil {
			return false, limit.Cur, parseErr
		}
		return effective&(1<<capIPCLockBit) != 0, limit.Cur, nil
	}
	return false, limit.Cur, errVPPNoCapEff
}

//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux systemd unit membership and pidfd_send_signal.

package vpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func terminatePeerDescriptor(d processDescriptor) error {
	ld, ok := d.(*linuxProcessDescriptor)
	if !ok {
		return errors.New("vpp: peer descriptor does not carry a Linux pidfd")
	}
	if ld.fd < 0 {
		return errors.New("vpp: peer pidfd is closed")
	}
	return unix.PidfdSendSignal(ld.fd, unix.SIGKILL, nil, 0)
}

func defaultPeerInSystemdUnit(pid int, expectedUnit string) (bool, error) {
	if pid <= 0 {
		return false, fmt.Errorf("invalid VPP pid %d", pid)
	}
	cgroupPath := filepath.Join("/proc", strconv.Itoa(pid), "cgroup")
	data, err := os.ReadFile(cgroupPath) //nolint:gosec // G304: procfs cgroup path for start-record pid
	if err != nil {
		return false, err
	}
	if !strings.Contains(string(data), expectedUnit) {
		return false, nil
	}
	out, err := exec.CommandContext(context.Background(), "systemctl", "show", "-p", "MainPID", "--value", expectedUnit).Output() //nolint:gosec // G204: validated unit template name
	if err != nil {
		return false, err
	}
	mainPID, err := parseMainPID(string(out))
	if err != nil {
		return false, err
	}
	return mainPID == pid, nil
}

func parseMainPID(raw string) (int, error) {
	pid, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid unit MainPID %q", strings.TrimSpace(raw))
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid unit MainPID %q", strings.TrimSpace(raw))
	}
	return pid, nil
}

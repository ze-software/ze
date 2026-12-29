//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux systemd unit membership and pidfd_send_signal.

package vpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

var zeVPPUnitCgroupRE = regexp.MustCompile(`ze-vpp@([A-Za-z0-9._-]+)\.service`)

func terminatePeerDescriptor(d processDescriptor) error {
	if sig, ok := d.(signalableProcessDescriptor); ok {
		return sig.Kill()
	}
	ld, ok := d.(*linuxProcessDescriptor)
	if !ok {
		return errors.New("vpp: peer descriptor does not carry a Linux pidfd")
	}
	if ld.fd < 0 {
		return errors.New("vpp: peer pidfd is closed")
	}
	return pidfdSendSignalFn(ld.fd, unix.SIGKILL, nil, 0)
}

func defaultPeerInOtherReleaseUnit(peer *processWitness, rec StartRecord, expectedUnit string) (string, bool, error) {
	if peer == nil {
		return "", false, nil
	}
	if rec.PID <= 0 {
		return "", false, nil
	}
	cgroupPath := "/proc/" + strconv.Itoa(rec.PID) + "/cgroup"
	data, err := os.ReadFile(cgroupPath) //nolint:gosec // G304: procfs cgroup path for start-record pid; never reads /proc/<pid>/exe
	if err != nil {
		return "", false, err
	}
	matches := zeVPPUnitCgroupRE.FindStringSubmatch(string(data))
	if len(matches) < 2 {
		return "", false, nil
	}
	candidate := "ze-vpp@" + matches[1] + ".service"
	if candidate == expectedUnit {
		return "", false, nil
	}
	if err := peer.alive(); err != nil {
		return "", false, err
	}
	out, err := exec.CommandContext(context.Background(), "systemctl", "show", "-p", "ControlGroup", "--value", candidate).Output() //nolint:gosec // G204: candidate matched strict ze-vpp@<release>.service pattern
	if err != nil {
		return "", false, err
	}
	controlGroup := strings.TrimSpace(string(out))
	if controlGroup == "" {
		return "", false, nil
	}
	if !strings.Contains(string(data), controlGroup) {
		return "", false, nil
	}
	return candidate, true, nil
}

func defaultPeerInSystemdUnit(pid int, expectedUnit string) (bool, error) {
	if pid <= 0 {
		return false, fmt.Errorf("invalid VPP pid %d", pid)
	}
	cgroupPath := "/proc/" + strconv.Itoa(pid) + "/cgroup"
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

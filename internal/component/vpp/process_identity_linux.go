//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux pidfd-anchored systemd unit membership and pidfd_send_signal.

package vpp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/systemdunit"
)

var zeVPPUnitNameRE = regexp.MustCompile(`^ze-vpp@[A-Za-z0-9._-]+\.service$`)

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

func bestEffortPeerCgroup(peer *processWitness) (string, error) {
	if peer == nil {
		return "", errors.New("API peer has no retained pidfd witness")
	}
	pid, err := peer.pid()
	if err != nil {
		return "", err
	}
	return systemdunit.ReadProcessCgroupUnderPidfd(pid, peer.alive)
}

func defaultPeerInOtherReleaseUnit(peer *processWitness, _ StartRecord, expectedUnit string) (string, bool, error) {
	if peer == nil {
		return "", false, nil
	}
	pid, err := peer.pid()
	if err != nil {
		return "", false, err
	}
	procCG, err := systemdunit.ReadProcessCgroupUnderPidfd(pid, peer.alive)
	if err != nil {
		return "", false, err
	}
	candidate, inSys := systemdunit.UnitFromCgroupPath(procCG)
	if !inSys {
		return "", false, nil
	}
	if candidate == expectedUnit {
		return "", false, nil
	}
	if !zeVPPUnitNameRE.MatchString(candidate) {
		return "", false, nil
	}
	qCtx, cancel := context.WithTimeout(context.Background(), unitQueryTimeout)
	defer cancel()
	props, err := showVPPUnitPropsFn(qCtx, candidate, "ControlGroup")
	if err != nil {
		return "", false, err
	}
	unitCG, ok := props.ControlGroup()
	if !ok {
		return "", false, nil
	}
	trimmedCG := strings.TrimSpace(unitCG)
	if trimmedCG == "" {
		return "", false, nil
	}
	if trimmedCG == "/" {
		return "", false, nil
	}
	if !systemdunit.MatchesControlGroup(procCG, unitCG) {
		return "", false, nil
	}
	return candidate, true, nil
}

func defaultPeerInSystemdUnit(peer *processWitness, expectedUnit string) (bool, string, error) {
	if peer == nil {
		return false, "", errors.New("API peer has no retained pidfd witness")
	}
	pid, err := peer.pid()
	if err != nil {
		return false, "", err
	}
	procCG, err := systemdunit.ReadProcessCgroupUnderPidfd(pid, peer.alive)
	if err != nil {
		return false, "", err
	}
	qCtx, cancel := context.WithTimeout(context.Background(), unitQueryTimeout)
	defer cancel()
	props, err := showVPPUnitPropsFn(qCtx, expectedUnit, "ActiveState", "ControlGroup")
	if err != nil {
		return false, procCG, err
	}
	unitCG, ok := props.ControlGroup()
	if !ok {
		return false, procCG, fmt.Errorf("systemd unit %q omitted ControlGroup", expectedUnit)
	}
	trimmedCG := strings.TrimSpace(unitCG)
	if trimmedCG == "" || trimmedCG == "/" {
		activeState, _ := props.ActiveState()
		switch activeState {
		case unitStateInactive, unitStateFailed:
			return false, procCG, nil
		default:
			return false, procCG, fmt.Errorf("systemd unit %q reported empty/root ControlGroup %q while %q", expectedUnit, unitCG, activeState)
		}
	}
	return systemdunit.MatchesControlGroup(procCG, unitCG), procCG, nil
}

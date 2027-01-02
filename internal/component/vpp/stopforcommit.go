// Design: docs/architecture/vpp-direct-start.md -- a commit that needs another VPP stops the one in the systemd unit.
// Related: startup_lifecycle.go -- asks for the stop, in the commit path alone
// Related: unit_restart.go -- reads the state of the unit
package vpp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// vppStop ends the VPP of the configuration that a commit leaves, and answers once
// it is gone.
type vppStop func(ctx context.Context) error

// vppReadsAtStart is why a commit has to end the VPP that runs.
const vppReadsAtStart = "VPP reads its settings only when it starts, so this one would go on with the settings before the commit."

func nothingToStop(context.Context) error { return nil }

// prepareVPPStopForCommit answers how to stop the VPP that runs now, or refuses the
// commit when that VPP is in no unit of Ze on a host with systemd. The manager of such a
// host leaves VPP running when it ends, because a VPP that forwards MUST survive a planned
// restart of Ze. Only a commit may call this: endVPPLeftByManager is for a stop of ze.
//
// It MUST be called before the manager ends: after an upgrade that kept VPP, the process
// tells in which unit it is, the one of the release before.
func prepareVPPStopForCommit() (vppStop, error) {
	if !vppUsesSystemdUnit() {
		return endRecordedVPP, nil // The VPP that the manager used ends with it.
	}
	own, ownErr := resolveVPPUnitName()
	process, pid, release, err := runningVPP()
	if err != nil {
		return nil, opererr.Wrap(err, "VPP cannot take this commit: Ze cannot tell whether its VPP runs", vppReadsAtStart, processReportFix)
	}
	if process == nil {
		return stopOwnUnit(own, ownErr), nil
	}
	defer release()
	unit, cgroupErr := zeVPPUnitOf(process)
	if unit != "" {
		return stopUnit(unit), nil
	}
	if processGone(process) {
		// The manager can start the next one with the settings before the commit, until
		// the commit ends that manager.
		return stopOwnUnit(own, ownErr), nil
	}
	if cgroupErr != nil {
		return nil, opererr.Wrap(cgroupErr, "VPP cannot take this commit: Ze cannot tell which unit holds its VPP (process "+strconv.Itoa(pid)+")",
			vppReadsAtStart, processReportFix)
	}
	if ownErr != nil {
		own = "ze-vpp@*.service"
	}
	return nil, opererr.New("VPP cannot take this commit: it runs outside "+own,
		"VPP reads these settings only when it starts, and Ze does not end a VPP that no unit holds (process "+strconv.Itoa(pid)+
			"). Nothing was changed. Run the command, which stops the traffic until VPP is back, and commit again",
		moveIntoUnitCommand(pid, "", own))
}

// stopOwnUnit stops the unit of this release. Without a name for it, which nameErr says,
// this ze started none.
func stopOwnUnit(unit string, nameErr error) vppStop {
	if nameErr != nil {
		return nothingToStop
	}
	return stopUnit(unit)
}

func stopUnit(unit string) vppStop {
	return func(ctx context.Context) error { return stopVPPUnit(ctx, unit, vppReadsAtStart) }
}

// runningVPP answers the process of Ze's VPP and its PID, and nil when none runs. The
// start record and the start lock find one that has no connection at this moment. The
// caller MUST call release.
func runningVPP() (process *processWitness, pid int, release func(), failure error) {
	if connector := GetActiveConnector(); connector != nil {
		if lease, peer, err := connector.retainCurrentPeer(); err == nil {
			pid, err := peer.pid()
			if err != nil {
				record, _ := readStartRecord(vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile)) //nolint:errcheck // Without a PID the message names 0.
				pid = record.PID
			}
			return peer, pid, func() { _ = lease.Close() }, nil
		}
	}
	process, record, err := runningOwnVPP(vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile))
	if err != nil {
		return nil, 0, func() {}, err
	}
	if process == nil {
		return nil, 0, func() {}, nil
	}
	return process, record.PID, func() { _ = process.release() }, nil
}

// stopVPPUnit stops unit and waits until systemd reports it as ended, which is after the
// last process of it is gone. why tells the operator what it means when that fails.
func stopVPPUnit(ctx context.Context, unit, why string) error {
	bounded, cancel := context.WithTimeout(ctx, unitPrepareTimeout)
	defer cancel()
	ended, err := vppUnitEnded(bounded, unit)
	if err == nil && !ended {
		err = stopVPPUnitFn(bounded, unit)
	}
	if err == nil && !ended {
		err = awaitVPPUnitEnd(bounded, unit)
	}
	if err == nil {
		return nil
	}
	return opererr.Wrap(err, "Ze cannot stop the VPP in "+unit, why, "systemctl status "+unit)
}

// awaitVPPUnitEnd waits until systemd reports unit as ended.
func awaitVPPUnitEnd(ctx context.Context, unit string) error {
	bounded, cancel := context.WithTimeout(ctx, unitPrepareTimeout)
	defer cancel()
	for {
		ended, err := vppUnitEnded(bounded, unit)
		if err != nil {
			return err
		}
		if ended {
			return nil
		}
		if err := realWaitDuration(bounded, max(unitPollInterval, time.Millisecond)); err != nil {
			return err
		}
	}
}

// vppUnitEnded says whether unit runs nothing. A unit that systemd does not know
// runs nothing either.
func vppUnitEnded(ctx context.Context, unit string) (bool, error) {
	bounded, cancel := context.WithTimeout(ctx, unitQueryTimeout)
	defer cancel()
	props, err := showVPPUnitPropsFn(bounded, unit, "ActiveState")
	if err != nil {
		return false, err
	}
	state, ok := props.ActiveState()
	if !ok {
		return false, errors.New("systemd answered no state for " + unit)
	}
	state = strings.TrimSpace(state)
	if state == "" {
		return false, errors.New("systemd answered an empty state for " + unit)
	}
	return state == unitStateInactive || state == unitStateFailed, nil
}

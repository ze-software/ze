// Design: docs/architecture/vpp-direct-start.md -- a commit that needs another VPP stops the one in the systemd unit.
// Related: startup_lifecycle.go -- asks for the stop, in the commit path alone
// Related: unit_restart.go -- reads the state of the unit
package vpp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

// vppStop ends the VPP of the configuration that a commit leaves, and answers once
// it is gone.
type vppStop func(ctx context.Context) error

func nothingToStop(context.Context) error { return nil }

// prepareVPPStopForCommit answers how to stop the VPP that runs now. The manager of
// a host with systemd leaves VPP running when it ends, because a VPP that forwards
// MUST survive a stop and a restart of Ze. So only a commit may call this.
//
// It MUST be called before the manager ends. Only the manager's connection tells in
// which unit VPP runs: after an upgrade that kept VPP, that is the unit of the
// release before. A VPP that Ze uses outside every unit of its own stays, and
// doctor-vpp-outside-unit reports it.
func prepareVPPStopForCommit() vppStop {
	if !vppUsesSystemdUnit() {
		return nothingToStop // VPP is a child of the manager, and ended with it.
	}
	unit, connected := connectedVPPUnit()
	if !connected {
		own, err := resolveVPPUnitName()
		if err != nil {
			return nothingToStop // Without a name for its unit, this ze started none.
		}
		unit = own
	}
	return func(ctx context.Context) error { return stopVPPUnitForCommit(ctx, unit) }
}

// connectedVPPUnit answers the unit of the VPP that the manager is connected to, and
// false when there is no connection or VPP is in no unit of Ze.
func connectedVPPUnit() (string, bool) {
	connector := GetActiveConnector()
	if connector == nil {
		return "", false
	}
	peer, err := connector.currentPeerWitness()
	if err != nil {
		return "", false
	}
	cgroup, err := peerCgroupFn(peer)
	if err != nil {
		return "", false
	}
	unit, ok := systemdunit.UnitFromCgroupPath(cgroup)
	if !ok {
		return "", false
	}
	return unit, strings.HasPrefix(unit, "ze-vpp@")
}

// stopVPPUnitForCommit stops unit and waits until systemd reports it as ended, which
// is after the last process of it is gone.
func stopVPPUnitForCommit(ctx context.Context, unit string) error {
	bounded, cancel := context.WithTimeout(ctx, unitPrepareTimeout)
	defer cancel()
	ended, err := vppUnitEnded(bounded, unit)
	if err == nil && !ended {
		err = stopVPPUnitFn(bounded, unit)
	}
	for err == nil && !ended {
		ended, err = vppUnitEnded(bounded, unit)
		if err == nil && !ended {
			err = realWaitDuration(bounded, max(unitPollInterval, time.Millisecond))
		}
	}
	if err == nil {
		return nil
	}
	return opererr.Wrap(err, "Ze cannot stop the VPP in "+unit,
		"VPP reads its settings only when it starts, so this one would go on with the settings before the commit.",
		"systemctl status "+unit)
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

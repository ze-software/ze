// Design: docs/research/vpp-deployment-reference.md -- D-6 systemd unit inspection, restart decisions, upgrade stop-before-start, and AC-24 signal rights.

package vpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

const (
	unitQueryTimeout       = 5 * time.Second
	maxSyncedNRestartExtra = 1000
	unitStateInactive      = "inactive"
	unitStateFailed        = "failed"
	unitLoadStateLoaded    = "loaded"
)

var (
	showVPPUnitPropsFn = systemdunit.Show
	resetVPPUnitFn     = systemdunit.ResetFailed
	unitPollInterval   = 200 * time.Millisecond
	unitPrepareTimeout = startupReadyTimeout
	vppEuidFn          = os.Geteuid
	vppCurrentUserFn   = defaultCurrentUsername
)

var vppUnitQueryProps = []string{
	"LoadState",
	"ActiveState",
	"SubState",
	"Result",
	"InvocationID",
	"NRestarts",
	"Restart",
	"RestartUSec",
	"ControlGroup",
	"User",
}

type unitRestartAction uint8

const (
	unitActionWait unitRestartAction = iota + 1
	unitActionConnect
	unitActionStart
	unitActionResetAndStart
)

func defaultCurrentUsername() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// decideUnitRestartAction selects D-6's next step from fresh unit properties
// and the previously connected InvocationID (empty when no prior invocation
// must be superseded).
func decideUnitRestartAction(props systemdunit.Properties, prevInvocationID string) (unitRestartAction, error) {
	activeState, ok := props.ActiveState()
	if !ok {
		return 0, errors.New("systemd unit response omitted ActiveState")
	}
	activeState = strings.TrimSpace(activeState)
	if activeState == "" {
		return 0, errors.New("systemd unit reported empty ActiveState")
	}
	subState, _ := props.SubState()
	subState = strings.TrimSpace(subState)
	result, _ := props.Result()
	result = strings.TrimSpace(result)
	invID, _ := props.InvocationID()
	invID = strings.TrimSpace(invID)

	if subState == "auto-restart" {
		return unitActionWait, nil
	}
	switch activeState {
	case "activating", "deactivating":
		return unitActionWait, nil
	case "active":
		if prevInvocationID != "" {
			if invID == "" {
				return unitActionWait, nil
			}
			if invID == prevInvocationID {
				return unitActionWait, nil
			}
		}
		return unitActionConnect, nil
	case unitStateInactive:
		return unitActionStart, nil
	case unitStateFailed:
		if result == "start-limit-hit" {
			return unitActionResetAndStart, nil
		}
		return unitActionStart, nil
	default:
		return 0, fmt.Errorf("unexpected systemd unit ActiveState %q", activeState)
	}
}

// systemdUnitTracker tracks the last observed unit InvocationID and NRestarts
// so restarts performed by systemd's own Restart= policy without Ze connecting
// are counted toward D-6's crash-loop window.
type systemdUnitTracker struct {
	mu               sync.Mutex
	lastInvocationID string
	haveNRestarts    bool
	lastNRestarts    uint64
	pendingAccounted uint64
}

func newSystemdUnitTracker() *systemdUnitTracker {
	return &systemdUnitTracker{}
}

func (t *systemdUnitTracker) previousInvocationID() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastInvocationID
}

func (t *systemdUnitTracker) clearInvocationID() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastInvocationID = ""
	t.mu.Unlock()
}

func (t *systemdUnitTracker) beginRestartAttempt() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.pendingAccounted = 1
	t.mu.Unlock()
}

func (t *systemdUnitTracker) noteResetFailed() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.haveNRestarts = true
	t.lastNRestarts = 0
	t.mu.Unlock()
}

func (t *systemdUnitTracker) observeConnected(props systemdunit.Properties) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if invID, ok := props.InvocationID(); ok && strings.TrimSpace(invID) != "" {
		t.lastInvocationID = strings.TrimSpace(invID)
	}
	if n, present, err := props.NRestarts(); err == nil && present {
		t.lastNRestarts = n
		t.haveNRestarts = true
	}
	t.pendingAccounted = 0
}

func (t *systemdUnitTracker) syncUnseenRestarts(props systemdunit.Properties, now time.Time, window time.Duration, restarts *restartWindow) int {
	if t == nil {
		return 0
	}
	if restarts == nil {
		return 0
	}
	n, present, err := props.NRestarts()
	// refuse-by-default: guards syncSystemdUnitRestarts -- unparseable NRestarts is ignored rather than zeroing baseline
	if err != nil {
		return 0
	}
	// refuse-by-default: guards syncSystemdUnitRestarts -- omitted NRestarts property adds zero unseen restarts
	if !present {
		return 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.haveNRestarts {
		t.lastNRestarts = n
		t.haveNRestarts = true
		return 0
	}

	var delta uint64
	if n >= t.lastNRestarts {
		delta = n - t.lastNRestarts
	} else {
		// NRestarts reset externally (e.g. administrator ran systemctl reset-failed).
		delta = n
	}
	t.lastNRestarts = n

	if delta == 0 {
		return 0
	}
	if delta <= t.pendingAccounted {
		t.pendingAccounted -= delta
		return 0
	}
	extra := delta - t.pendingAccounted
	t.pendingAccounted = 0
	added := int(min(extra, uint64(maxSyncedNRestartExtra)))
	for range added {
		restarts.record(now, window)
	}
	return added
}

func (m *VPPManager) syncSystemdUnitRestarts(now time.Time, window time.Duration, restarts *restartWindow) {
	if m.unitName == "" {
		return
	}
	if m.unitTracker == nil {
		return
	}
	if restarts == nil {
		return
	}
	m.unitTracker.beginRestartAttempt()
	qCtx, cancel := context.WithTimeout(context.Background(), unitQueryTimeout)
	defer cancel()
	props, err := showVPPUnitPropsFn(qCtx, m.unitName, "NRestarts")
	if err != nil {
		return
	}
	added := m.unitTracker.syncUnseenRestarts(props, now, window, restarts)
	for range added {
		recordVPPRestartMetric(string(StartMethodSystemd), vppStarterSystemd)
	}
}

func (m *VPPManager) prepareSystemdUnitForConnect(ctx context.Context, isRestart bool, prevInv string) (bool, error) {
	deadline := time.Now().Add(unitPrepareTimeout)
	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		qCtx, cancel := context.WithTimeout(ctx, unitQueryTimeout)
		props, err := showVPPUnitPropsFn(qCtx, m.unitName, vppUnitQueryProps...)
		cancel()
		if err != nil {
			return false, opererr.Wrap(err,
				"query VPP systemd unit "+m.unitName,
				"Ze must read the unit state afresh before acting so OS unit updates take effect.",
				"systemctl status "+m.unitName,
			)
		}
		if isRestart && m.unitTracker != nil && m.history != nil {
			window := timingFromRecovery(m.settings.Recovery).crashLoopWindow
			added := m.unitTracker.syncUnseenRestarts(props, time.Now(), window, &m.history.restarts)
			for range added {
				recordVPPRestartMetric(string(StartMethodSystemd), vppStarterSystemd)
			}
		}

		action, err := decideUnitRestartAction(props, prevInv)
		if err != nil {
			return false, opererr.Wrap(err,
				"inspect VPP systemd unit "+m.unitName,
				"Systemd reported an unrecognized unit state for VPP.",
				"systemctl status "+m.unitName,
			)
		}

		switch action {
		case unitActionConnect:
			if isRestart {
				recordVPPRestartMetric(string(StartMethodSystemd), vppStarterSystemd)
			}
			return false, nil
		case unitActionStart:
			// Only a start asks the host: a VPP that runs is adopted without it.
			if err := m.checkStartFromMemory(); err != nil {
				return false, err
			}
			if isRestart {
				recordVPPRestartMetric(string(StartMethodSystemd), vppStarterZe)
			}
			if err := startVPPUnitFn(ctx, m.unitName); err != nil {
				return false, opererr.Wrap(err,
					"start VPP systemd unit "+m.unitName,
					"Failed to start VPP unit.",
					"journalctl -u "+m.unitName,
				)
			}
			return true, nil
		case unitActionResetAndStart:
			if err := m.checkStartFromMemory(); err != nil {
				return false, err
			}
			if isRestart {
				recordVPPRestartMetric(string(StartMethodSystemd), vppStarterZe)
			}
			if err := resetVPPUnitFn(ctx, m.unitName); err != nil {
				return false, opererr.Wrap(err,
					"reset failed VPP systemd unit "+m.unitName,
					"VPP unit reached systemd start-limit-hit and could not be reset.",
					"sudo systemctl reset-failed "+m.unitName,
				)
			}
			if m.unitTracker != nil {
				m.unitTracker.noteResetFailed()
			}
			if err := startVPPUnitFn(ctx, m.unitName); err != nil {
				return false, opererr.Wrap(err,
					"start VPP systemd unit "+m.unitName,
					"Failed to start VPP unit after resetting failed state.",
					"journalctl -u "+m.unitName,
				)
			}
			return true, nil
		case unitActionWait:
			if !time.Now().Before(deadline) {
				return false, errors.New("timed out waiting for systemd unit " + m.unitName + " to complete restart")
			}
			wait := max(unitPollInterval, time.Millisecond)
			if err := realWaitDuration(ctx, wait); err != nil {
				return false, err
			}
		}
	}
}

func (m *VPPManager) stopOtherReleaseUnitProcess(ctx context.Context, otherUnit string, peer *ProcessLease) (stopUnitResult, error) {
	qCtx, cancel := context.WithTimeout(ctx, unitQueryTimeout)
	props, showErr := showVPPUnitPropsFn(qCtx, otherUnit, "ActiveState", "SubState", "Result", "InvocationID", "ControlGroup")
	cancel()

	alreadyStopped := false
	if showErr == nil {
		activeState, _ := props.ActiveState()
		activeState = strings.TrimSpace(activeState)
		if activeState == unitStateInactive || activeState == unitStateFailed {
			alreadyStopped = true
		}
	}
	if !alreadyStopped {
		stopErr := stopVPPUnitFn(ctx, otherUnit)
		if stopErr != nil && peer != nil {
			_ = peer.Kill()
		}
	}

	deadline := time.Now().Add(unitPrepareTimeout)
	for {
		peerExited := peer == nil
		if peer != nil {
			proof, err := peerExitProof(peer)
			if err == nil && proof != nil {
				peerExited = true
			}
		}

		unitStopped := false
		pollCtx, pollCancel := context.WithTimeout(ctx, unitQueryTimeout)
		pollProps, pollErr := showVPPUnitPropsFn(pollCtx, otherUnit, "ActiveState")
		pollCancel()
		if pollErr == nil {
			st, ok := pollProps.ActiveState()
			st = strings.TrimSpace(st)
			if ok && (st == unitStateInactive || st == unitStateFailed) {
				unitStopped = true
			}
		}

		if peerExited && unitStopped {
			return stopUnitResult{terminated: true}, nil
		}
		if ctx.Err() != nil {
			return stopUnitResult{}, ctx.Err()
		}
		if !time.Now().Before(deadline) {
			return stopUnitResult{}, errors.New("timed out waiting for previous Ze release VPP unit " + otherUnit + " to stop and exit")
		}
		wait := max(unitPollInterval, time.Millisecond)
		if err := realWaitDuration(ctx, wait); err != nil {
			return stopUnitResult{}, err
		}
	}
}

func checkVPPUnitSignalPermissionForCommit(ctx context.Context) error {
	if conn := GetActiveConnector(); conn != nil {
		if peer, err := conn.currentPeerWitness(); err == nil && peer != nil {
			if sigErr := peer.probeSignal(); sigErr != nil {
				if !errors.Is(sigErr, errSignalProbeUnsupported) {
					return opererr.New(
						"Ze cannot signal the running VPP process via its retained pidfd: "+sigErr.Error(),
						"Running VPP under systemd requires permission for Ze to send SIGKILL to its own VPP process when recovery fails.",
						vppInstallFix,
					)
				}
			}
		}
	}

	unitName, err := resolveVPPUnitName()
	// refuse-by-default: guards checkVPPStartMethodForCommit -- unit User check applies only when the binary carries a release name
	if err != nil {
		return nil
	}
	if vppEuidFn() == 0 {
		return nil
	}
	qCtx, cancel := context.WithTimeout(ctx, unitQueryTimeout)
	defer cancel()
	props, showErr := showVPPUnitPropsFn(qCtx, unitName, "LoadState", "User")
	// refuse-by-default: guards checkVPPStartMethodForCommit -- unreadable systemd manager state defers to runtime vpp-start-method check
	if showErr != nil {
		return nil
	}
	loadState, ok := props.LoadState()
	// refuse-by-default: guards checkVPPStartMethodForCommit -- omitted LoadState defers to runtime vpp-start-method check
	if !ok {
		return nil
	}
	if strings.TrimSpace(loadState) != unitLoadStateLoaded {
		return nil
	}
	unitUser, ok := props.User()
	// refuse-by-default: guards checkVPPStartMethodForCommit -- omitted User property leaves runtime vpp-start-method check to report
	if !ok {
		return nil
	}
	effectiveUser := strings.TrimSpace(unitUser)
	if effectiveUser == "" {
		effectiveUser = "root"
	}
	zeUser, userErr := vppCurrentUserFn()
	// refuse-by-default: guards checkVPPStartMethodForCommit -- unresolved current OS user skips User mismatch comparison
	if userErr != nil {
		return nil
	}
	if zeUser == "" {
		return nil
	}
	if effectiveUser != zeUser {
		return opererr.New(
			unitName+" is configured with User="+effectiveUser+", which prevents user "+zeUser+" from signaling VPP via pidfd",
			"B-1 requires ze-vpp@<release>.service to run as Ze's own user so Ze can kill a hung VPP through its retained pidfd.",
			vppInstallFix,
		)
	}
	return nil
}

// Design: docs/architecture/policyroute/policy-routing.md -- queued install and hold reasons
// Related: installer.go -- reconcileAnswer, move, finish
// Related: hold_state.go -- holdQueued, holdUnsettled

package policyroute

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/slogutil"
)

type queuedReasonBackend struct {
	notReady bool
	failErr  error
}

func (b *queuedReasonBackend) Apply([]firewall.Table) error {
	if b.notReady {
		return firewall.ErrBackendNotReady
	}
	return b.failErr
}

func (*queuedReasonBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (*queuedReasonBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (*queuedReasonBackend) Close() error                                         { return nil }
func (*queuedReasonBackend) PrepareTableRestore(context.Context, []firewall.Table, []firewall.Table, string) (firewall.TableRestoreBackendPlan, error) {
	return nil, errors.New("this test prepares no restore")
}

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- policyroute's
// reconcile error, move info log, finish refusal warning, holdQueued error, and
// holdUnsettled error each name "VPP is not connected" when the backend answered
// ErrBackendNotReady, and "a filter restore is in progress" when a filter restore
// owns the firewall writer.
// PREVENTS: an operator seeing a filter-restore error or log when VPP is
// disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	const backendName = "policyroute-queued-reason"
	backend := &queuedReasonBackend{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	if err := firewall.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	prevLog := logger()
	var logBuf bytes.Buffer
	setLogger(slogutil.LoggerWithOutput("policy.routes", "info", &logBuf))
	t.Cleanup(func() {
		setLogger(prevLog)
		_ = firewall.RegisterTables(pluginName, nil)
		_ = firewall.CloseBackend()
	})

	newRealFirewallState := func(k *fakeKernel) *policyState {
		return &policyState{
			openKernel: func() (policyKernel, error) { return k, nil },
			register:   func(tables []firewall.Table) error { return firewall.RegisterTables(pluginName, tables) },
			reconcile:  reconcileTables,
		}
	}

	assertReasonText := func(t *testing.T, label, got, want, forbid string) {
		t.Helper()
		if !strings.Contains(got, want) {
			t.Errorf("%s = %q, want substring %q", label, got, want)
		}
		if strings.Contains(got, forbid) {
			t.Errorf("%s = %q, must not contain %q", label, got, forbid)
		}
	}

	type reasonOutputs struct {
		reconcileErr  string
		moveLog       string
		finishWarnLog string
		holdQueuedErr string
		holdUnsetErr  string
	}

	captureReason := func(t *testing.T, vppNotConnected bool) reasonOutputs {
		t.Helper()
		var out reasonOutputs
		var restore *firewall.TableRestore
		var err error

		beginQueued := func() {
			t.Helper()
			if vppNotConnected {
				backend.notReady = true
				return
			}
			backend.notReady = false
			restore, err = firewall.StageTableRestoreForBackend(t.Context(), []string{"policyroute-queued-reason-restore"}, backendName)
			if err != nil {
				t.Fatal(err)
			}
		}
		endQueued := func() {
			t.Helper()
			backend.notReady = false
			if restore != nil {
				if err := restore.Settle(); err != nil {
					t.Fatal(err)
				}
				restore = nil
			}
		}
		defer endQueued()

		// 1. Install + holdQueued.
		k1 := movingKernel(place{})
		s1 := newRealFirewallState(k1)
		backend.notReady, backend.failErr = false, nil
		if err := s1.apply(moveConfig(place{}, 100)); err != nil {
			t.Fatal(err)
		}
		beginQueued()
		reconcileErr := reconcileTables()
		if !errors.Is(reconcileErr, errTablesQueued) {
			t.Fatalf("reconcileTables() = %v, want %v", reconcileErr, errTablesQueued)
		}
		out.reconcileErr = reconcileErr.Error()
		holdErr := s1.hold(moves("eth5"))
		if !errors.Is(holdErr, errTablesQueued) {
			t.Fatalf("hold() = %v, want %v", holdErr, errTablesQueued)
		}
		out.holdQueuedErr = wholeText(holdErr)
		endQueued()

		// 2. Queued move() info log, holdUnsettled() error, then finish() refusal warning.
		k2 := movingKernel(place{})
		s2 := newRealFirewallState(k2)
		backend.notReady, backend.failErr = false, nil
		if err := s2.apply(moveConfig(place{}, 100)); err != nil {
			t.Fatal(err)
		}
		beginQueued()
		logBuf.Reset()
		if err := s2.apply(moveConfig(place{}, 200)); err != nil {
			t.Fatalf("queued apply = %v, want nil", err)
		}
		out.moveLog = logBuf.String()
		unsetErr := s2.hold(moves("eth5"))
		if !errors.Is(unsetErr, errTablesQueued) {
			t.Fatalf("hold() while unsettled = %v, want %v", unsetErr, errTablesQueued)
		}
		out.holdUnsetErr = wholeText(unsetErr)
		endQueued()

		backend.failErr = errRefusedByTest
		logBuf.Reset()
		s2.endReload()
		s2.settle()
		out.finishWarnLog = logBuf.String()
		backend.failErr = nil

		return out
	}

	const (
		vppReason     = "VPP is not connected"
		restoreReason = "a filter restore is in progress"
		forbidRestore = "restore"
		forbidVPP     = "VPP"
	)

	vpp := captureReason(t, true)
	restore := captureReason(t, false)

	assertReasonText(t, "VPP reconcile error", vpp.reconcileErr, vppReason, forbidRestore)
	assertReasonText(t, "VPP move log", vpp.moveLog, vppReason, forbidRestore)
	assertReasonText(t, "VPP finish warn log", vpp.finishWarnLog, "after VPP connected", forbidRestore)
	assertReasonText(t, "VPP holdQueued error", vpp.holdQueuedErr, vppReason, forbidRestore)
	assertReasonText(t, "VPP holdUnsettled error", vpp.holdUnsetErr, vppReason, forbidRestore)

	assertReasonText(t, "restore reconcile error", restore.reconcileErr, restoreReason, forbidVPP)
	assertReasonText(t, "restore move log", restore.moveLog, restoreReason, forbidVPP)
	assertReasonText(t, "restore finish warn log", restore.finishWarnLog, "after a filter restore", forbidVPP)
	assertReasonText(t, "restore holdQueued error", restore.holdQueuedErr, restoreReason, forbidVPP)
	assertReasonText(t, "restore holdUnsettled error", restore.holdUnsetErr, restoreReason, forbidVPP)

	if vpp == restore {
		t.Errorf("both queued reasons produced identical outputs: %+v", vpp)
	}
}

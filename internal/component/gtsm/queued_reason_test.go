// Design: docs/architecture/gtsm.md -- GTSM queued filter reasons
// Overview: gtsm.go -- publishFilter and queuedFilterError
// Related: doctor.go -- queuedDiagnostic

package gtsm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// queuedReasonBackend is a restorable firewall backend whose Apply answers
// firewall.ErrBackendNotReady while notReady is true.
type queuedReasonBackend struct {
	notReady bool
}

func (b *queuedReasonBackend) Apply([]firewall.Table) error {
	if b.notReady {
		return firewall.ErrBackendNotReady
	}
	return nil
}

func (*queuedReasonBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (*queuedReasonBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (*queuedReasonBackend) Close() error                                         { return nil }
func (*queuedReasonBackend) PrepareTableRestore(context.Context, []firewall.Table, []firewall.Table, string) (firewall.TableRestoreBackendPlan, error) {
	return nil, errors.New("this test prepares no restore")
}

// VALIDATES: spec-firewall-vpp-apply-before-connect AC-19 -- GTSM's queued
// publication error and doctor diagnostic name "VPP is not connected" when the
// backend answered ErrBackendNotReady, and "a filter restore is in progress"
// when a filter restore owns the firewall writer.
// PREVENTS: an operator seeing a filter-restore message when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	realPublish := publishFilter
	captureSeams(t)
	publishFilter = realPublish

	const backendName = "gtsm-queued-reason"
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
	t.Cleanup(func() {
		if err := firewall.RegisterTables(filterOwner, nil); err != nil {
			t.Error(err)
		}
		if err := firewall.CloseBackend(); err != nil {
			t.Error(err)
		}
		firewall.StoreLastApplied(nil)
	})

	check := registeredKernelStateCheck(t)

	backend.notReady = true
	vppErr := SetPeers([]Peer{gtsmPeer()}, nil)
	if !errors.Is(vppErr, errFilterQueued) {
		t.Fatalf("SetPeers while VPP not connected = %v, want %v", vppErr, errFilterQueued)
	}
	vppDiags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(vppDiags) == 0 {
		t.Fatal("doctor reported no diagnostic while VPP is not connected")
	}
	vppDiag := vppDiags[0].Message
	if !strings.Contains(vppErr.Error(), "VPP is not connected") {
		t.Errorf("VPP not connected error = %q, want VPP reason", vppErr.Error())
	}
	if strings.Contains(vppErr.Error(), "restore") {
		t.Errorf("VPP not connected error = %q, must not mention restore", vppErr.Error())
	}
	if !strings.Contains(vppDiag, "VPP is not connected") {
		t.Errorf("VPP not connected diagnostic = %q, want VPP reason", vppDiag)
	}
	if strings.Contains(vppDiag, "restore") {
		t.Errorf("VPP not connected diagnostic = %q, must not mention restore", vppDiag)
	}

	backend.notReady = false
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"gtsm-queued-reason-restore"}, backendName)
	if err != nil {
		t.Fatal(err)
	}
	restoreErr := SetPeers([]Peer{otherPeer()}, nil)
	restoreDiags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(restoreErr, errFilterQueued) {
		t.Fatalf("SetPeers during filter restore = %v, want %v", restoreErr, errFilterQueued)
	}
	if len(restoreDiags) == 0 {
		t.Fatal("doctor reported no diagnostic during filter restore")
	}
	restoreDiag := restoreDiags[0].Message
	if !strings.Contains(restoreErr.Error(), "a filter restore is in progress") {
		t.Errorf("filter restore error = %q, want filter restore reason", restoreErr.Error())
	}
	if strings.Contains(restoreErr.Error(), "VPP") {
		t.Errorf("filter restore error = %q, must not mention VPP", restoreErr.Error())
	}
	if !strings.Contains(restoreDiag, "a filter restore is in progress") {
		t.Errorf("filter restore diagnostic = %q, want filter restore reason", restoreDiag)
	}
	if strings.Contains(restoreDiag, "VPP") {
		t.Errorf("filter restore diagnostic = %q, must not mention VPP", restoreDiag)
	}
	if vppErr.Error() == restoreErr.Error() {
		t.Errorf("both queued reasons produced identical error %q", vppErr.Error())
	}
	if vppDiag == restoreDiag {
		t.Errorf("both queued reasons produced identical diagnostic %q", vppDiag)
	}
}

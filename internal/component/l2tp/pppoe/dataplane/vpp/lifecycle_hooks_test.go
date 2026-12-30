// Design: docs/architecture/l2tp/bng-5-pppoe.md -- tests for VPP Form-1 presence check and Form-2 recovery condition
package vpp

import (
	"context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/report"
)

func TestCheckPresencePassesWhenEmpty(t *testing.T) {
	called := false
	orig := dumpPresentInterfacesFn
	dumpPresentInterfacesFn = func(context.Context, *vppcomp.Connector) (map[uint32]bool, error) {
		called = true
		return map[uint32]bool{}, nil
	}
	t.Cleanup(func() { dumpPresentInterfacesFn = orig })

	if err := CheckPresence(context.Background(), nil); err != nil {
		t.Fatalf("CheckPresence with no active sessions: %v", err)
	}
	if called {
		t.Fatal("CheckPresence queried VPP despite zero active sessions")
	}
}

func TestCheckPresenceDetectsMissingAndPresentActiveSession(t *testing.T) {
	sess := &session{identity: ppp.SessionIdentity{NativeIndex: 77, InterfaceName: "pppoe_session77"}}
	registerPPPoESession(sess)
	t.Cleanup(func() { unregisterPPPoESession(sess) })

	orig := dumpPresentInterfacesFn
	presentSet := map[uint32]bool{77: true}
	dumpPresentInterfacesFn = func(context.Context, *vppcomp.Connector) (map[uint32]bool, error) {
		return presentSet, nil
	}
	t.Cleanup(func() { dumpPresentInterfacesFn = orig })

	if err := CheckPresence(context.Background(), nil); err != nil {
		t.Fatalf("CheckPresence with present session: %v", err)
	}

	presentSet = map[uint32]bool{12: true}
	err := CheckPresence(context.Background(), nil)
	if err == nil {
		t.Fatal("CheckPresence succeeded when active session sw_if_index was absent")
	}
	if !strings.Contains(err.Error(), "pppoe_session77") || !strings.Contains(err.Error(), "77") {
		t.Fatalf("error = %q, want session name and sw_if_index", err.Error())
	}
}

func TestCheckRecoveryPendingReflectsWarningsAndRetainedState(t *testing.T) {
	report.ClearWarning(pppoeLifecycleSource, codeDoctorPPPoEBackendLost, "backend")
	t.Cleanup(func() {
		report.ClearWarning(pppoeLifecycleSource, codeDoctorPPPoEBackendLost, "backend")
	})

	if pending, detail := CheckRecoveryPending(context.Background()); pending {
		t.Fatalf("CheckRecoveryPending clean = (%v, %q), want false", pending, detail)
	}

	report.RaiseWarningFix(pppoeLifecycleSource, codeDoctorPPPoEBackendLost, "backend", "pppoe backend lost", "show warnings", nil)
	pending, detail := CheckRecoveryPending(context.Background())
	if !pending || detail == "" {
		t.Fatalf("CheckRecoveryPending with backend-lost warning = (%v, %q), want true", pending, detail)
	}
	report.ClearWarning(pppoeLifecycleSource, codeDoctorPPPoEBackendLost, "backend")

	mac := [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x99}
	macReservations.Lock()
	macReservations.held[mac] = &macReservation{pending: &pendingMutation{}}
	macReservations.Unlock()
	t.Cleanup(func() {
		macReservations.Lock()
		delete(macReservations.held, mac)
		macReservations.Unlock()
	})

	pending, detail = CheckRecoveryPending(context.Background())
	if !pending || !strings.Contains(detail, "sessions=1") {
		t.Fatalf("CheckRecoveryPending with retained session = (%v, %q), want sessions=1", pending, detail)
	}
}

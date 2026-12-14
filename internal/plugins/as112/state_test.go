package as112

import (
	"net/netip"
	"testing"
)

// VALIDATES: buildState/loadState/storeState round-trip.
func TestState_RoundTrip(t *testing.T) {
	cfg := as112Config{Enabled: true, Hostname: "node1"}
	st := buildState(cfg, 42)
	storeState(st)
	t.Cleanup(func() { storeState(nil) })

	got := loadState()
	if got == nil || got.cfg.Hostname != "node1" || got.serial != 42 {
		t.Fatalf("loadState() = %+v, want hostname=node1 serial=42", got)
	}
}

// VALIDATES: an absent source access list produces an open policy (answer-all).
func TestState_AbsentAccessListsAdmitAll(t *testing.T) {
	st := buildState(defaultConfig(), 1)
	if st.access == nil {
		t.Fatal("access == nil for defaultConfig, want compiled open policy")
	}
	if !st.access.Allows(netip.MustParseAddr("203.0.113.1")) {
		t.Fatal("default open policy refused 203.0.113.1, want admitted")
	}
}

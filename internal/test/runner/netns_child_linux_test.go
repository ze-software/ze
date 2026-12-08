//go:build linux

// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)

package runner

import (
	"slices"
	"testing"
)

// VALIDATES: a dropped helper starts with the le copy's grant
// (netnsFixtureCapBits) as ambient capabilities, while a dropped ze gets the
// credential alone and keeps its file capabilities as its whole grant.
// PREVENTS: `ip link set lo up` (test/static/static-rollback-keeps-committed.ci)
// or a namespace-programming fixture losing the authority it held as root, and
// the fixture's process control and inspection reaching the daemon.
func TestADroppedHelperHoldsTheFixtureGrantAndZeOnlyItsOwn(t *testing.T) {
	registerFixtureHarness(t)
	want := make([]uintptr, 0, len(netnsFixtureCapBits()))
	for _, bit := range netnsFixtureCapBits() {
		want = append(want, uintptr(bit))
	}
	for _, argv := range [][]string{{"ip", "link", "set", "lo", "up"}, {"python3", "check-pre-connect.py"}, {binNameLE, "test", "fixture", "x"}} {
		proc := netnsChildCredential(t, true, false, argv...)
		if proc.SysProcAttr == nil {
			t.Fatalf("%v: not dropped, so it starts as the root runner with no attributes", argv)
		}
		if !slices.Equal(proc.SysProcAttr.AmbientCaps, want) {
			t.Errorf("%v: ambient %v, want the fixture grant %v", argv, proc.SysProcAttr.AmbientCaps, want)
		}
	}
	ze := netnsChildCredential(t, true, false, binNameZe, "start", "running.conf")
	if ze.SysProcAttr == nil {
		t.Fatal("ze: not dropped, so it starts as the root runner with no attributes")
	}
	if len(ze.SysProcAttr.AmbientCaps) != 0 {
		t.Errorf("ze: ambient %v, want none: its file capabilities are its grant", ze.SysProcAttr.AmbientCaps)
	}
}

// VALIDATES: the fixture grant is the daemon grant plus exactly CAP_KILL and
// CAP_SYS_PTRACE, the bits NetnsFixtureSetcap writes by name.
// PREVENTS: the helpers' ambient grant drifting from the le copy's file grant.
func TestTheFixtureGrantBitsAreTheDaemonGrantPlusProcessControl(t *testing.T) {
	got := netnsFixtureCapBits()
	// include/uapi/linux/capability.h: CAP_KILL is 5, CAP_SYS_PTRACE is 19.
	want := append(slices.Clone(netnsDaemonCapBits), 5, 19)
	if !slices.Equal(got, want) {
		t.Fatalf("netnsFixtureCapBits() = %v, want %v", got, want)
	}
}

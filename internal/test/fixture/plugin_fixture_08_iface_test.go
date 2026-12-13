package fixture

import (
	"os"
	"path/filepath"
	"testing"
)

// VALIDATES: the second daemon consumes only the first daemon's ifindex,
// recorded in the test work directory before the barrier released the stop.
// PREVENTS: a local file in daemon-2 from concealing a missing first sample
// or making a replaced tunnel appear to have kept its original ifindex.
func TestTunnelRestartFirstIndex08(t *testing.T) {
	work := t.TempDir()
	second := filepath.Join(work, "daemon-2")
	if err := os.Mkdir(second, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(second)
	const artifact = "restart-ifindex"
	if err := os.WriteFile(artifact, []byte("42"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := firstTunnelIndex08(); err == nil {
		t.Errorf("accepted second daemon's file as the first sample: %q", got)
	}
	first := filepath.Join(work, artifact)
	for _, bad := range []string{"", "0", "-1", "21 extra"} {
		if err := os.WriteFile(first, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := firstTunnelIndex08(); err == nil {
			t.Errorf("accepted invalid first sample %q as %q", bad, got)
		}
	}
	if err := os.WriteFile(first, []byte("21"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := firstTunnelIndex08()
	if err != nil {
		t.Fatal(err)
	}
	if got != "21" {
		t.Errorf("first ifindex = %q, want 21", got)
	}
	t.Chdir(work)
	if got, err := firstTunnelIndex08(); err == nil {
		t.Errorf("accepted unexpected daemon working directory: %q", got)
	}
}

// VALIDATES: each parent receives the leaf's length refusal for its own VLAN.
// PREVENTS: an argument error before ensure or a refusal for the previous
// parent from making the rollback assertion pass without exercising the leaf.
func TestEnsureVLANRefusal08(t *testing.T) {
	t.Parallel()
	const kept = `iface: name "zeensrollback01.100" length 19 not in [1, 15]`
	const rolled = `iface: name "zeensrollback02.100" length 19 not in [1, 15]`
	if err := checkVLANRefusal08(ensureParentKept, statusError, kept); err != nil {
		t.Fatal(err)
	}
	if err := checkVLANRefusal08(ensureParentRolled, statusError, rolled); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status, message string
	}{
		{statusDone, rolled},
		{"", rolled},
		{statusError, kept},
		{statusError, "VLAN ID out of range"},
		{statusError, `iface: name "zeensrollback02" length 15 not in [1, 14]`},
		{statusError, `iface: name "zeensrollback02.100" length 19 not in [1, 16]`},
	} {
		if err := checkVLANRefusal08(ensureParentRolled, tc.status, tc.message); err == nil {
			t.Errorf("accepted status=%q message=%q", tc.status, tc.message)
		}
	}
}

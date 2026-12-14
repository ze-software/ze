// Design: docs/features/dns-resolver.md -- local `ze resolve` never reads resolv.conf
// Related: local_servers.go -- localServers implementation

package cli

import (
	"slices"
	"testing"
)

// TestLocalServersNeverReadsResolvConf verifies that offline `ze resolve` uses
// only an explicit --server flag and never falls back to /etc/resolv.conf on
// any platform.
//
// VALIDATES: plan/records/ruling-appliance-no-resolv-conf.md -- Ze never reads
// /etc/resolv.conf on any platform.
// PREVENTS: offline resolve CLI reading /etc/resolv.conf.
func TestLocalServersNeverReadsResolvConf(t *testing.T) {
	if got := localServers(""); len(got) != 0 {
		t.Fatalf("localServers(\"\") = %v, want none", got)
	}
	want := []string{"198.51.100.53"}
	if got := localServers("198.51.100.53"); !slices.Equal(got, want) {
		t.Fatalf("localServers(explicit) = %v, want %v", got, want)
	}
}

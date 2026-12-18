// Design: docs/architecture/testing/interop.md -- the SR anycast next-hop scenario.
// Related: check_ospf_sr_anycast.go -- ospfSPFMaxHold, the copy compared here

package bgp

import (
	"testing"

	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
)

// VALIDATES: the checker's copy of the engine's default SPF hold ceiling is the engine's
// own value.
// PREVENTS: a raised engine default leaving the SR anycast checker with a hold window
// too short to see the pop replaced.
func TestOSPFSPFMaxHoldMatchesTheEngine(t *testing.T) {
	if ospfSPFMaxHold != ospfspf.DefaultSPFMaxHold {
		t.Fatalf("ospfSPFMaxHold = %v, the engine default is %v", ospfSPFMaxHold, ospfspf.DefaultSPFMaxHold)
	}
}

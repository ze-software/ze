package ifacevpp

import (
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

var _ iface.UnlistedHolder = (*vppBackendImpl)(nil)

// VALIDATES: a bridge domain is reported as a device that no interface read shows.
// PREVENTS: a failed delete of a bridge on VPP that counts as done, because the read finds no
// interface with its name.
//
// MUTATION: answer false in HoldsUnlisted, and br0 is not held.
func TestBridgeDomainIsHeldUnlisted(t *testing.T) {
	b := &vppBackendImpl{backendState: &backendState{bridgeDomains: map[string]uint32{"br0": 1}}}
	if !b.HoldsUnlisted("br0") {
		t.Error("br0 is a bridge domain, and is not reported")
	}
	if b.HoldsUnlisted("loop0") {
		t.Error("loop0 is no bridge domain, and is reported")
	}
}

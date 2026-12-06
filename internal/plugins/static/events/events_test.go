// Design: docs/architecture/static-routes.md -- static protocol LDP-decoration declaration.
//
// VALIDATES: static declares LDP-decoration eligibility in its own init() via
// redistevents.RegisterLDPDecoratable so sysrib queries eligibility by protocol
// ID without hardcoding plugin names (spec-fib-kernel-label-ownership AC-4).
// PREVENTS: unlabeled static routes failing closed as non-decoratable in sysrib.

package staticevents

import (
	"testing"

	"github.com/ze-software/ze/internal/core/redistevents"
)

func TestStaticDeclaresLDPDecoratable(t *testing.T) {
	decoratable, known := redistevents.LDPDecoratable(ProtocolID)
	if !known || !decoratable {
		t.Fatalf("LDPDecoratable(static) = (%v, %v), want (true, true)", decoratable, known)
	}
}

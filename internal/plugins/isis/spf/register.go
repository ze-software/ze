// Design: docs/architecture/isis/isis-9-spf-rib.md -- IS-IS LDP-decoratable protocol registration
// Related: install.go -- isisProtocolID and Loc-RIB route installation

package spf

import "github.com/ze-software/ze/internal/core/redistevents"

func init() {
	redistevents.RegisterLDPDecoratable(isisProtocolID)
}

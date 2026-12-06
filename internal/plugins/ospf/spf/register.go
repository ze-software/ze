// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- OSPF LDP-decoratable protocol registration
// Related: install.go -- ospfProtocolID and Loc-RIB route installation

package spf

import "github.com/ze-software/ze/internal/core/redistevents"

func init() {
	redistevents.RegisterLDPDecoratable(ospfProtocolID)
}

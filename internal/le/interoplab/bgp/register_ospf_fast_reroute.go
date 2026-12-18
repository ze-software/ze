// Design: docs/architecture/testing/interop.md -- the OSPF fast-reroute scenarios.
// Related: check_special.go -- checkOSPFFastReroute, which reads these links.
// Related: prepare.go -- linkDeclarations, which hands these links to the core.
package bgp

import (
	"net/netip"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ospfLFAScenario   = "ospf-lfa-frr"
	ospfTILFAScenario = "ospf-ti-lfa-frr"

	// The names of the two links between Ze and FRR. Declaration order makes
	// the primary eth1 and the backup eth2 in both containers, the devices both
	// scenarios' configs give OSPF cost 10 and 20.
	ospfFastReroutePrimaryLink = "primary"
	ospfFastRerouteBackupLink  = "backup"
)

func init() {
	// Both paths are links of their own rather than eth0 and one link: a link
	// is a VLAN over eth0, so a cut of eth0 would take the backup with it.
	links := []interoplab.Link{
		{Name: ospfFastReroutePrimaryLink, VLAN: 111, IPv4: netip.MustParsePrefix("10.111.0.0/24"), Members: []string{"ze", peerFRR}},
		{Name: ospfFastRerouteBackupLink, VLAN: 112, IPv4: netip.MustParsePrefix("10.112.0.0/24"), Members: []string{"ze", peerFRR}},
	}
	linkDeclarations[ospfLFAScenario] = links
	linkDeclarations[ospfTILFAScenario] = links
}

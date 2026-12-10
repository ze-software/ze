// Design: docs/architecture/doctor-and-health-checks.md -- actionable BGP config findings.
package bgpconfig

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func TestBGPConfigurationFindingsCarryOperatorCommand(t *testing.T) {
	strictTree := strictDoctorTree(t, strictPeerConfig)
	rejected := parsedTree(t, peerConfigWithFamily("ipv4/mpls-unicast"))
	policyTree := config.NewTree()
	filters := policyTree.GetOrCreateContainer("bgp").GetOrCreateContainer("filter").GetOrCreateContainer("import")
	filters.SetSlice("filters", []string{"missing-filter"})
	filters.Set("final", "deny")
	var peer textbuf.Buffer

	require.Equal(t, "set bfd enabled true", checkBFDStrictHasEngine(diagnosticContext(strictTree))[0].Fix)
	require.Contains(t, doctorCheckBGPPeerConfig(diagnosticContext(rejected))[0].Fix, "ze config edit")
	require.Contains(t, filterReferenceDiags(policyTree)[0].Fix, "ze config edit")
	require.Contains(t, filterRegistryDiagnostic(errors.New("policy namespace unavailable")).Fix, "ze ")
	require.Contains(t, md5Unsupported(peer.Str("BGP peer test")).Fix, "ze doctor")
	replaceNeighborTableRead(t, func() ([]network.Neighbor, error) { return nil, network.ErrNeighborTableNotRegistered })
	require.Equal(t, "ze show neighbor | limit family ipv6", checkBGPNeighborTable(diagnosticContext(strictTree))[0].Fix)
}

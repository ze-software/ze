// Design: docs/architecture/testing/interop.md -- an IPv4 FlowSpec route an ExaBGP script announces through the bridge, judged by FRR.
// Related: test/interop/scenarios/bgp-exabgp-bridge-flowspec-frr/ze.conf -- the script and bridge config.
// Related: register_exabgp_bridge_vpnv4.go -- the same shape for VPN-IPv4.
package bgp

import "time"

// scenarioExaBGPBridgeFlowSpecFRR verifies that an ExaBGP script announcing an
// IPv4 FlowSpec rule (`announce ipv4 flow destination-ipv4 ... protocol =tcp
// destination-port =80 extended-community [rate-limit:0]`) reaches FRR's
// ipv4 flowspec RIB with its destination prefix intact (RFC 8955).
const (
	scenarioExaBGPBridgeFlowSpecFRR = "bgp-exabgp-bridge-flowspec-frr"

	exabgpBridgeFlowSpecPrefix = "192.0.2.0/24"
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeFlowSpecFRR] = []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opRequireContains, peer: peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowZeNeighborJSON},
			contains: []string{"ipv4Flowspec", frrCapabilityNegotiated}},
		{kind: opWaitContains, peer: peerFRR,
			command:  []string{cmdVtysh, "-c", "show bgp ipv4 flowspec json"},
			contains: []string{exabgpBridgeFlowSpecPrefix},
			timeout:  60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

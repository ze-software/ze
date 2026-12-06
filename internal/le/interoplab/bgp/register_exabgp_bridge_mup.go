// Design: docs/architecture/testing/interop.md -- an IPv4 MUP route an ExaBGP script announces through the bridge, judged by GoBGP.
// Related: test/interop/scenarios/bgp-exabgp-bridge-mup-gobgp/ze.conf -- the script and bridge config.
// Related: register_exabgp_bridge_rtc.go -- the same GoBGP gobgp-paths shape.
package bgp

import "time"

// scenarioExaBGPBridgeMUPGoBGP verifies that an ExaBGP script announcing an
// IPv4 MUP Interwork Segment Discovery route (`announce ipv4 mup mup-isd ...
// rd 65001:100 next-hop ...`) is translated through the bridge to `update text
// mp ipv4/mup add ...` and received intact by GoBGP (AFI 1, SAFI 85).
const (
	scenarioExaBGPBridgeMUPGoBGP = "bgp-exabgp-bridge-mup-gobgp"

	gobgpSAFIMUP          = "85"
	exabgpBridgeMUPPrefix = "10.0.1.0/24"
	exabgpBridgeMUPRD     = "65001:100"
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeMUPGoBGP] = []operation{
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: peerGoBGP,
			command:  []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFIMUP},
			contains: []string{exabgpBridgeMUPPrefix, exabgpBridgeMUPRD},
			timeout:  60 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
	}
}

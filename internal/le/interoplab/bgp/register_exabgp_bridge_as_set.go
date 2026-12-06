// Design: docs/architecture/testing/interop.md -- an AS_SET route an ExaBGP script announces through the bridge, judged by FRR.
// Related: test/interop/scenarios/bgp-exabgp-bridge-as-set-frr/ze.conf -- the script and bridge config.
// Related: test/interop/scenarios/bgp-exabgp-bridge-as-set-frr/frr.conf -- FRR peer with no bgp reject-as-sets.
package bgp

import "time"

// scenarioExaBGPBridgeASSetFRR proves AC-11 of
// spec-exabgp-bridge-refuses-untranslated against FRR (`no bgp reject-as-sets`).
// An ExaBGP script running via `ze exabgp plugin` announces `10.97.74.0/24`
// with `as-path [ 65001 ] ( 65002 65003 )`. FRR must hold `10.97.74.0/24` with
// the AS_SET `{65002,65003}` intact. With the Session.writeUpdateBody bridge
// exemption disabled, Ze withdraws the route and the wait below times out.
const (
	scenarioExaBGPBridgeASSetFRR = "bgp-exabgp-bridge-as-set-frr"

	exabgpBridgeASSetPrefix = "10.97.74.0/24"
	exabgpBridgeASSetPath   = "{65002,65003}"
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeASSetFRR] = []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: peerFRR,
			command:  []string{cmdVtysh, "-c", "show bgp ipv4 unicast " + exabgpBridgeASSetPrefix + " json"},
			contains: []string{exabgpBridgeASSetPrefix, exabgpBridgeASSetPath},
			timeout:  60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

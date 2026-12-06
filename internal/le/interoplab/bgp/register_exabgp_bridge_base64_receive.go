// Design: docs/architecture/testing/interop.md -- live FRR UPDATEs delivered over base64 to an ExaBGP script through the bridge.
// Related: test/interop/scenarios/bgp-exabgp-bridge-base64-receive-frr/ze.conf -- the script and bridge config.
// Related: register_exabgp_bridge_vpnv4.go -- the outbound bridge interop shape.
package bgp

import "time"

// scenarioExaBGPBridgeBase64ReceiveFRR verifies the live inbound path from a
// real peer (FRR) through Ze's FormatBase64 wire-event transport to
// `ze exabgp plugin` and its hot unicast wire renderer (`bridge_raw_render_emit.go`).
// Matching `"type": "update"` (with the space the wire renderer emits, unlike
// Go's compact encoding/json `"type":"update"`) together with both FRR prefixes
// and FRR's ASN proves the script received rendered ExaBGP JSON events from
// live wire bytes.
const (
	scenarioExaBGPBridgeBase64ReceiveFRR = "bgp-exabgp-bridge-base64-receive-frr"

	exabgpBridgeBase64LogPath   = "/tmp/exabgp-events.log"
	exabgpBridgeBase64PrefixA   = "198.51.100.0/24"
	exabgpBridgeBase64PrefixB   = "203.0.113.0/24"
	exabgpBridgeBase64PeerASN   = "65002"
	exabgpBridgeBase64EventType = `"type": "update"`
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeBase64ReceiveFRR] = []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: "ze",
			command:  []string{cmdCat, exabgpBridgeBase64LogPath},
			contains: []string{exabgpBridgeBase64EventType, exabgpBridgeBase64PrefixA, exabgpBridgeBase64PrefixB, exabgpBridgeBase64PeerASN},
			timeout:  60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

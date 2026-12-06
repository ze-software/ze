// Design: docs/architecture/testing/interop.md -- ExaBGP bridge on-exit withdraw lifecycle judged by FRR.
// Related: test/interop/scenarios/bgp-exabgp-bridge-on-exit-withdraw-frr/ze.conf -- control and ephemeral endpoints.
// Related: register_exabgp_bridge_respawn.go -- respawn lifecycle against FRR.
package bgp

import "time"

// scenarioExaBGPBridgeOnExitWithdrawFRR proves that an ExaBGP wrapper endpoint
// configured with `on-exit withdraw` withdraws its announced route from FRR
// when its script exits, while a sibling `on-exit keep` control endpoint's
// route stays advertised on the live session.
const (
	scenarioExaBGPBridgeOnExitWithdrawFRR = "bgp-exabgp-bridge-on-exit-withdraw-frr"

	exabgpBridgeWithdrawControlPrefix   = "198.51.100.0/24"
	exabgpBridgeWithdrawEphemeralPrefix = "192.0.2.0/24"
	exabgpBridgeWithdrawTriggerFile     = "/tmp/exit-ephemeral"
	exabgpBridgeCmdTouch                = "touch"
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeOnExitWithdrawFRR] = []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: exabgpBridgeWithdrawControlPrefix, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: exabgpBridgeWithdrawEphemeralPrefix, timeout: 60 * time.Second},
		{kind: opExec, peer: "ze", command: []string{exabgpBridgeCmdTouch, exabgpBridgeWithdrawTriggerFile}},
		{kind: opFRRRouteAbsent, argument: exabgpBridgeWithdrawEphemeralPrefix, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: exabgpBridgeWithdrawControlPrefix, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

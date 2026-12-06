// Design: docs/architecture/testing/interop.md -- ExaBGP bridge respawn lifecycle judged by FRR.
// Related: test/interop/scenarios/bgp-exabgp-bridge-respawn-frr/ze.conf -- crash-and-respawn script config.
// Related: register_exabgp_bridge_on_exit_withdraw.go -- on-exit withdraw without respawn.
package bgp

import "time"

// scenarioExaBGPBridgeRespawnFRR proves that an ExaBGP wrapper endpoint
// configured with `respawn true` and `on-exit withdraw` withdraws the crashed
// instance's prefix and respawns a second instance whose new prefix reaches FRR.
const (
	scenarioExaBGPBridgeRespawnFRR = "bgp-exabgp-bridge-respawn-frr"

	exabgpBridgeRespawnRun1Prefix = "192.0.2.0/24"
	exabgpBridgeRespawnRun2Prefix = "198.51.100.0/24"
	exabgpBridgeRespawnCrashFile  = "/tmp/crash-run1"
)

func init() {
	scenarioOperations[scenarioExaBGPBridgeRespawnFRR] = []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: exabgpBridgeRespawnRun1Prefix, timeout: 60 * time.Second},
		{kind: opExec, peer: "ze", command: []string{exabgpBridgeCmdTouch, exabgpBridgeRespawnCrashFile}},
		{kind: opFRRRoute, argument: exabgpBridgeRespawnRun2Prefix, timeout: 60 * time.Second},
		{kind: opFRRRouteAbsent, argument: exabgpBridgeRespawnRun1Prefix, timeout: 60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

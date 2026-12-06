package bgp

import "testing"

// VALIDATES: all six broader ExaBGP bridge Docker interop scenarios register
// typed operation plans in scenarioOperations covering base64 receive, on-exit
// withdraw, respawn, FlowSpec, MUP, and AS_SET origination.
// PREVENTS: a scenario directory landing without its typed checker operations.
func TestExaBGPBridgeInteropScenariosRegistered(t *testing.T) {
	scenarios := []string{
		scenarioExaBGPBridgeBase64ReceiveFRR,
		scenarioExaBGPBridgeOnExitWithdrawFRR,
		scenarioExaBGPBridgeRespawnFRR,
		scenarioExaBGPBridgeFlowSpecFRR,
		scenarioExaBGPBridgeMUPGoBGP,
		scenarioExaBGPBridgeASSetFRR,
	}
	for _, name := range scenarios {
		ops := scenarioOperations[name]
		if len(ops) < 3 {
			t.Errorf("scenario %s registered %d operations, want at least 3", name, len(ops))
		}
	}
}

// Design: docs/architecture/testing/interop.md -- stop-drain and restart-GR FRR interop scenarios.
// Related: check_drain.go -- the five scenario checkers registered here.
package bgp

func init() {
	specialCheckers[bgpGracefulShutdownDrainScenario] = checkBGPGracefulShutdownDrainFRR
	specialCheckers[ospfDrainOnShutdownScenario] = checkOSPFDrainOnShutdownFRR
	specialCheckers[ospfv3DrainOnShutdownScenario] = checkOSPFv3DrainOnShutdownFRR
	specialCheckers[ospfGracefulRestartOnRestartScenario] = checkOSPFGracefulRestartOnRestartFRR
	specialCheckers[isisDrainOnShutdownScenario] = checkISISDrainOnShutdownFRR
}

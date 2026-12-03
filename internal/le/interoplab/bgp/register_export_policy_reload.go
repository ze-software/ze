// Design: docs/architecture/testing/interop.md -- committed export-policy reload reconciliation judged by FRR.
// Related: check_export_policy_reload.go -- the checker this file registers.
// Related: test/interop/scenarios/bgp-export-policy-reload-readvertise-frr -- declarative Ze and FRR inputs.
package bgp

func init() {
	specialCheckers[exportPolicyReloadScenario] = checkExportPolicyReloadFRR
}

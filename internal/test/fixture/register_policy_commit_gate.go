// Design: docs/architecture/config/apply-ordering.md -- where a section apply runs in a commit that moves an interface
// Related: policy_commit_gate_fixture.go -- the fixture registered here

package fixture

func init() {
	Register("reload/policy-commit-gate", policyCommitGateDriver)
}

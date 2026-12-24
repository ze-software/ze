// Design: docs/architecture/config/transaction-protocol.md -- fixture registration for risk-warning functional test
// Related: commit_verify_risk_fixture.go -- plugin and SSH driver implementations

package fixture

func init() {
	Register("plugin/commit-verify-risk-plugin", commitVerifyRiskPlugin)
	Register("plugin/commit-verify-risk-driver", commitVerifyRiskDriver)
}

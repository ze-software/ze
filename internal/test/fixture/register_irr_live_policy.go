// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: irr_live_policy_fixture.go -- the observers registered here.
// Related: irr_commit_gate_fixture.go -- the commit gate and the UPDATE stream.

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	observers := map[string]ObserverScenario{
		"reload/irr-one-session-changes-set":   irrOneSessionChangesSet,
		"reload/irr-policy-rollback":           irrPolicyRollback,
		"reload/irr-opt-out-commit-window":     irrOptOutCommitWindow,
		"reload/irr-reference-change-readmits": irrReferenceChangeReadmits,
		"plugin/filter-irr-dynamic-member":     irrDynamicMember,
	}
	for name, scenario := range observers {
		n, s := name, scenario
		Register(n, func(ctx context.Context, _ []string) error {
			return Observe(ctx, n, &sdk.Registration{}, s)
		}, StopsDaemon)
	}
	Register("reload/irr-commit-gate", irrCommitGateDriver)
	Register("reload/irr-update-stream", irrUpdateStream)
}

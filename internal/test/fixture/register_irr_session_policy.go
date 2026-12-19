// Design: docs/architecture/testing/ci-format.md -- compiled plugin observers.
// Related: irr_session_policy_fixture.go -- the observers registered here.
// Related: irr_shared_set_fixture.go -- the observers of update and clear, and of a restart.

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	observers := map[string]ObserverScenario{
		"plugin/filter-irr-two-sets-one-as":        irrTwoSetsOneAS(irrTransportInternal),
		"plugin/filter-irr-two-sets-one-as-forked": irrTwoSetsOneAS(irrTransportForked),
		"plugin/filter-irr-named-set":              irrNamedSet,
		"plugin/filter-irr-hierarchical-set":       irrHierarchicalSet,
		"plugin/filter-irr-group-policy":           irrGroupPolicy,
		"plugin/filter-irr-shared-set-commands":    irrSharedSetCommands,
		"plugin/irr-restart-two-sets-one-as":       irrRestartTwoSetsOneAS,
		"plugin/filter-irr-peer-case":              irrPeerCase,
	}
	for name, scenario := range observers {
		n, s := name, scenario
		Register(n, func(ctx context.Context, _ []string) error {
			return Observe(ctx, n, &sdk.Registration{}, s)
		}, StopsDaemon)
	}
}

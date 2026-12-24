// Design: docs/architecture/testing/interop.md -- RADIUS interop scenario catalog registration

package radius

import (
	"context"
	"path/filepath"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/suites"
)

// The catalog resolves through the same Discover call and checker map this
// lab's runner builds its scenarios from, so a scenario a feature cites is one
// the lab runs. RunScenario runs one of them through this lab's own runner,
// with the scenario name as its selector. The last four fields say where this
// lab lives and how the repository runs it.
func init() {
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: suites.RADIUS.Suite,
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "", scenarioCheckerMap(interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout))
		},
		RunScenario: func(ctx context.Context, root, scenario string) interoplab.SuiteReport {
			report, _ := RunAt(ctx, root, scenario)
			return report.SuiteReport
		},
		Package:          suites.RADIUS.Package,
		ScenarioRoot:     suites.RADIUS.ScenarioRoot,
		SelectorVariable: suites.RADIUS.SelectorVariable,
		Action:           suites.RADIUS.Action,
	})
}

const (
	// scenarioDirectory holds one directory per scenario, under the checkout.
	scenarioDirectory = suites.RADIUSScenarioRoot
	// selectorVariable names the one scenario a run selects.
	selectorVariable = suites.RADIUSSelectorVariable
)

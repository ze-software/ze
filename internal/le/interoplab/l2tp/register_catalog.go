// Design: docs/architecture/testing/interop.md -- L2TP interop scenario catalog registration

package l2tp

import (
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
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: suites.L2TP.Suite,
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "", scenarioCheckerMap(interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout))
		},
		RunScenario:      RunAt,
		Package:          suites.L2TP.Package,
		ScenarioRoot:     suites.L2TP.ScenarioRoot,
		SelectorVariable: suites.L2TP.SelectorVariable,
		Action:           suites.L2TP.Action,
	})
}

const (
	// scenarioDirectory holds one directory per scenario, under the checkout.
	scenarioDirectory = suites.L2TPScenarioRoot
	// selectorVariable names the one scenario a run selects.
	selectorVariable = suites.L2TPSelectorVariable
)

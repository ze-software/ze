package topology

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/suites"
)

// The catalog resolves through the same Discover call and checker map this
// lab's runner builds its scenarios from, so a scenario a feature cites is
// one the lab runs.
func init() {
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: suites.Topology.Suite,
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "", checkers())
		},
		RunScenario:      RunScenario,
		Package:          suites.Topology.Package,
		ScenarioRoot:     suites.Topology.ScenarioRoot,
		SelectorVariable: suites.Topology.SelectorVariable,
		Action:           suites.Topology.Action,
	})
}

const (
	// scenarioDirectory holds one directory per scenario, under the checkout.
	scenarioDirectory = suites.TopologyScenarioRoot
	// selectorVariable names the one scenario a run selects.
	selectorVariable = suites.TopologySelectorVariable
)

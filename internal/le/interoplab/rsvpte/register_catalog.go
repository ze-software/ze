// Design: docs/architecture/testing/interop.md -- RSVP-TE interop scenario catalog registration

package rsvpte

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
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: suites.RSVPTE.Suite,
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "", scenarioCheckerMap(interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout))
		},
		RunScenario:      RunAt,
		Package:          suites.RSVPTE.Package,
		ScenarioRoot:     suites.RSVPTE.ScenarioRoot,
		SelectorVariable: suites.RSVPTE.SelectorVariable,
		Action:           suites.RSVPTE.Action,
	})
}

const (
	// scenarioDirectory holds one directory per scenario, under the checkout.
	scenarioDirectory = suites.RSVPTEScenarioRoot
	// selectorVariable names the one scenario a run selects.
	selectorVariable = suites.RSVPTESelectorVariable
)

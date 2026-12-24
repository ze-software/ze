// Design: docs/architecture/testing/interop.md -- RADIUS subscriber interop scenario catalog registration

package radiussubscriber

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/suites"
)

// The catalog resolves through the same Discover call and checker map this
// lab's runner builds its scenarios from, so a scenario a feature cites is one
// the lab runs. The last four fields say where this lab lives and how the
// repository runs it.
func init() {
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: suites.RADIUSSubscriber.Suite,
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, filepath.FromSlash(scenarioDirectory)), "",
				scenarioCheckerMap(interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout))
		},
		RunScenario:      RunAt,
		Package:          suites.RADIUSSubscriber.Package,
		ScenarioRoot:     suites.RADIUSSubscriber.ScenarioRoot,
		SelectorVariable: suites.RADIUSSubscriber.SelectorVariable,
		Action:           suites.RADIUSSubscriber.Action,
	})
}

const (
	// scenarioDirectory holds one directory per scenario, under the checkout.
	scenarioDirectory = suites.RADIUSSubscriberScenarioRoot
	// selectorVariable names the one scenario a run selects.
	selectorVariable = suites.RADIUSSubscriberSelectorVariable
)

// Design: docs/architecture/core-design.md -- address-family policy filter
// Related: filter_family.go -- instancesByName, the state an install replaces

package filter_family

import (
	"context"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// pluginName is the name the filter's refs carry ("bgp-filter-family:<name>").
const pluginName = "bgp-filter-family"

// newFamilyConfigTx is the filter's side of the config transaction: the
// family-filter instances and chain references are its config, and an install
// stores them whole, so a filter-update reads the old set or the new one and
// never a mix. Its verify is the parse, so a tear-down instance in an export
// chain (AC-7) is refused before any participant applies. Before any install
// none is defined. notifier tells the reactor which instances an apply or a
// rollback changed (bgp:filter-definition-changed): the instances serve export
// chains too (FilterBoth), and their definitions are invisible to the chain text.
func newFamilyConfigTx(notifier filterapi.DefinitionNotifier) *sdk.ConfigTx[familyConfigState] {
	parse := policy.SectionsParser("filter-family", errFilterFamilyInvalidBgpConfigJSON, configRootBGP, parseFamilyConfigState)
	definitions := filterapi.NewDefinitionPublisher(notifier, pluginName,
		changedFamilyDefinitions, publishFamilyState)
	install := func(state familyConfigState) error {
		return installFamilyFilters(definitions, state)
	}
	return sdk.NewConfigTx(familyConfigState{}, parse, install)
}

func changedFamilyDefinitions(prev, next familyConfigState) []string {
	return filterapi.ChangedDefinitions(prev.instances, next.instances)
}

// installFamilyFilters makes the instances every later filter-update reads,
// then tells the reactor which instances changed, so a peer whose export
// chain runs one re-judges its stale routes. When the reactor cannot be told,
// the installed instances are put back (filterapi.DefinitionPublisher).
func installFamilyFilters(definitions *filterapi.DefinitionPublisher[familyConfigState], state familyConfigState) error {
	if err := definitions.Publish(context.Background(), state); err != nil {
		return err
	}
	logger().Debug("configured", "family-filters", len(state.instances))
	return nil
}

// publishFamilyState stores the instances and chain references whole, for the
// hot path and runtime doctor check to read without a lock. It cannot fail.
func publishFamilyState(state familyConfigState) {
	instances := state.instances
	instancesByName.Store(&instances)
	refs := state.chainRefs
	referencedFilters.Store(&refs)
}

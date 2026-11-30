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
// family-filter instances are its config, and an install stores them whole,
// so a filter-update reads the old set or the new one and never a mix. Its
// verify is the parse, so a tear-down instance in an export chain (AC-7) is
// refused before any participant applies. Before any install none is defined.
// notifier tells the reactor which instances an apply or a rollback changed
// (bgp:filter-definition-changed): the instances serve export chains too
// (FilterBoth), and their definitions are invisible to the chain text.
func newFamilyConfigTx(notifier filterapi.DefinitionNotifier) *sdk.ConfigTx[map[string]*familyFilter] {
	parse := policy.SectionsParser("filter-family", errFilterFamilyInvalidBgpConfigJSON, configRootBGP, parseFamilyFilters)
	definitions := filterapi.NewDefinitionPublisher(notifier, pluginName,
		filterapi.ChangedDefinitions[*familyFilter], publishFamilyFilters)
	install := func(instances map[string]*familyFilter) error {
		return installFamilyFilters(definitions, instances)
	}
	return sdk.NewConfigTx(map[string]*familyFilter(nil), parse, install)
}

// installFamilyFilters makes the instances every later filter-update reads,
// then tells the reactor which instances changed, so a peer whose export
// chain runs one re-judges its stale routes. When the reactor cannot be told,
// the installed instances are put back (filterapi.DefinitionPublisher).
func installFamilyFilters(definitions *filterapi.DefinitionPublisher[map[string]*familyFilter], instances map[string]*familyFilter) error {
	if err := definitions.Publish(context.Background(), instances); err != nil {
		return err
	}
	logger().Debug("configured", "family-filters", len(instances))
	return nil
}

// publishFamilyFilters stores the instances whole, for the hot path to read
// without a lock. It cannot fail.
func publishFamilyFilters(instances map[string]*familyFilter) {
	instancesByName.Store(&instances)
}

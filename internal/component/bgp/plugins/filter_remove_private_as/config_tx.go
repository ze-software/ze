// Design: docs/architecture/core-design.md -- remove-private-as policy action filter
// Related: filter_remove_private_as.go -- defsByName, the state an install replaces

package filter_remove_private_as

import (
	"context"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// pluginName is the name the filter's refs carry
// ("bgp-filter-remove-private-as:<name>").
const pluginName = "bgp-filter-remove-private-as"

// newRemovePrivateASConfigTx is the filter's side of the config transaction: the remove-private-as definitions
// are its config, and an install stores them whole, so a filter-update reads
// the old set or the new one and never a mix. Before any install none is
// defined. notifier tells the reactor which definitions an apply or a
// rollback changed (bgp:filter-definition-changed): a definition serves export
// chains too (FilterBoth), and its body is invisible to the chain text.
func newRemovePrivateASConfigTx(notifier filterapi.DefinitionNotifier) *sdk.ConfigTx[map[string]*removePrivateASDef] {
	parse := policy.SectionParser("filter-remove-private-as", errRemovePrivateASInvalidBgpConfigJSON, parseRemovePrivateASDefs)
	definitions := filterapi.NewDefinitionPublisher(notifier, pluginName,
		filterapi.ChangedDefinitions[*removePrivateASDef], publishRemovePrivateASDefs)
	install := func(defs map[string]*removePrivateASDef) error {
		if err := definitions.Publish(context.Background(), defs); err != nil {
			return err
		}
		logger().Debug("configured", "remove-private-as", len(defs))
		return nil
	}
	return sdk.NewConfigTx(map[string]*removePrivateASDef(nil), parse, install)
}

// publishRemovePrivateASDefs makes the definitions every later filter-update
// reads, stored whole. It cannot fail.
func publishRemovePrivateASDefs(defs map[string]*removePrivateASDef) {
	defsByName.Store(&defs)
}

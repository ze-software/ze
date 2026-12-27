// Design: docs/architecture/bgp/README.md -- address-family policy filter
// Related: filter_family.go -- instancesByName, the state an install replaces

package filter_family

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// pluginName is the name the filter's refs carry ("bgp-filter-family:<name>").
const pluginName = "bgp-filter-family"

// newFamilyConfigTx is the filter's side of the config transaction: the
// family-filter instances and chain references are its config, and an install
// stores them whole, so a filter-update reads the old set or the new one and
// never a mix. Its verify is the parse, so a tear-down instance in an export
// chain (AC-7) is refused before any participant applies. Before any install
// none is defined. notifier tells the reactor which instances an apply,
// rollback, or commit changed (bgp:filter-definition-changed): the instances
// serve export chains too (FilterBoth), and their definitions are invisible to
// the chain text.
// familyParseBase holds the raw delivered policy and per-instance BGP maps
// outside familyConfigState so sdk.ConfigTx's reflect.DeepEqual compares only
// parsed family-filter definitions and chain references.
type familyParseBase struct {
	policyCfg     map[string]any
	bgpByInstance map[string]map[string]any
}

func newFamilyConfigTx(notifier filterapi.DefinitionNotifier) *filterapi.DefinitionTx[familyConfigState] {
	var (
		mu      sync.Mutex
		current *familyParseBase
		pending *familyParseBase
	)
	definitions := filterapi.NewDefinitionPublisher(notifier, pluginName,
		changedFamilyDefinitions, publishFamilyState)
	parse := func(sections []sdk.ConfigSection) (familyConfigState, bool, error) {
		mu.Lock()
		base := current
		mu.Unlock()
		state, nextBase, present, err := parseFamilyConfigSectionsWithBase(base, sections)
		if err != nil {
			return familyConfigState{}, false, err
		}
		if present {
			mu.Lock()
			pending = nextBase
			mu.Unlock()
		}
		return state, present, nil
	}
	install := func(state familyConfigState) error {
		if err := installFamilyFilters(definitions, state); err != nil {
			return err
		}
		mu.Lock()
		if len(state.instances) == 0 && len(state.chainRefs) == 0 && len(state.instanceRefs) == 0 && pending == nil {
			current = nil
		} else if pending != nil {
			current = pending
		}
		mu.Unlock()
		return nil
	}
	return filterapi.NewDefinitionTx(familyConfigState{}, parse, definitions, install)
}

func parseFamilyConfigSections(sections []sdk.ConfigSection) (familyConfigState, bool, error) {
	state, _, present, err := parseFamilyConfigSectionsWithBase(nil, sections)
	return state, present, err
}

func parseFamilyConfigSectionsWithBase(base *familyParseBase, sections []sdk.ConfigSection) (familyConfigState, *familyParseBase, bool, error) {
	var policyCfg map[string]any
	bgpByInstance := make(map[string]map[string]any)
	if base != nil {
		policyCfg = base.policyCfg
		maps.Copy(bgpByInstance, base.bgpByInstance)
	}
	present := false

	for _, section := range sections {
		switch section.Root {
		case policy.RootName:
			var tree map[string]any
			if err := json.Unmarshal([]byte(section.Data), &tree); err != nil {
				return familyConfigState{}, nil, false, errFilterFamilyInvalidBgpConfigJSON
			}
			if inner, ok := tree[policy.RootName].(map[string]any); ok {
				policyCfg = inner
			} else {
				policyCfg = tree
			}
			present = true
		case configRootBGP:
			subtree, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return familyConfigState{}, nil, false, errFilterFamilyInvalidBgpConfigJSON
			}
			bgpByInstance[""] = subtree
			present = true
		case instanceRootBGP:
			subtree, inst, err := parseInstanceBGPSection(section)
			if err != nil {
				return familyConfigState{}, nil, false, err
			}
			if len(subtree) > 0 {
				bgpByInstance[inst] = subtree
			} else {
				delete(bgpByInstance, inst)
			}
			present = true
		}
	}
	if !present {
		return familyConfigState{}, nil, false, nil
	}
	state, err := parseFamilyConfigStateByInstance(policyCfg, bgpByInstance)
	if err != nil {
		return familyConfigState{}, nil, false, fmt.Errorf("filter-family: %w", err)
	}
	nextBase := &familyParseBase{
		policyCfg:     policyCfg,
		bgpByInstance: bgpByInstance,
	}
	return state, nextBase, true, nil
}

func parseInstanceBGPSection(section sdk.ConfigSection) (map[string]any, string, error) {
	if section.NetworkInstance == "" {
		return nil, "", errors.New("filter-family: network instance bgp section: missing network-instance name")
	}
	if section.NetworkInstance == ni.DefaultName {
		return nil, "", fmt.Errorf("filter-family: network instance %s bgp section: default instance belongs at top-level bgp", section.NetworkInstance)
	}
	inst, err := rpc.NormalizeWireNetworkInstance(section.NetworkInstance)
	if err != nil {
		return nil, "", fmt.Errorf("filter-family: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
		return nil, inst, errFilterFamilyInvalidBgpConfigJSON
	}
	if root == nil {
		return nil, inst, errFilterFamilyInvalidBgpConfigJSON
	}
	if len(root) == 0 {
		return nil, inst, nil
	}
	networkMap := configvalue.Section(ni.ConfigRoot, root)
	if networkMap == nil {
		return nil, inst, fmt.Errorf("filter-family: network instance %s bgp section: missing %s container", inst, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
	if len(entries) == 0 {
		return nil, inst, nil
	}
	if len(entries) > 1 {
		return nil, inst, fmt.Errorf("filter-family: network instance %s bgp section: holds %d instances, want 1", inst, len(entries))
	}
	if entries[0].Key != inst {
		return nil, inst, fmt.Errorf("filter-family: network instance %s bgp section: holds instance %q", inst, entries[0].Key)
	}
	rawBGP, present := entries[0].Fields[configRootBGP]
	// refuse-by-default: guards parseFamilyConfigSectionsWithBase -- an instance entry with no bgp container removes that instance's family-filter references
	if !present {
		return nil, inst, nil
	}
	subtree, ok := rawBGP.(map[string]any)
	if !ok {
		return nil, inst, fmt.Errorf("filter-family: network instance %s bgp section: bgp value holds %T, not an object", inst, rawBGP)
	}
	return subtree, inst, nil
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

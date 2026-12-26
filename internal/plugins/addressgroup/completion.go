// Design: docs/architecture/address-group-owner.md -- daemon-side completion of configured sourced address groups
// Related: register_cmd.go -- wires completeGroupName onto update/clear and ValueKind.Enumerate

package addressgroup

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const (
	helpURLAddressGroup     = "URL-sourced policy address group"
	helpDNSAddressGroup     = "DNS-sourced policy address group"
	helpCountryAddressGroup = "Country-sourced policy address group"
)

// sourcedGroupCandidate is one completion candidate derived from the daemon's
// running configuration (only URL-, DNS-, or country-sourced groups, never static cidr).
type sourcedGroupCandidate struct {
	name   string
	source string
}

func (c sourcedGroupCandidate) help() string {
	switch c.source {
	case sourceKindURL:
		return helpURLAddressGroup
	case sourceKindDNS:
		return helpDNSAddressGroup
	case sourceKindCountry:
		return helpCountryAddressGroup
	default:
		return "Sourced policy address group"
	}
}

// completeGroupName offers configured URL-, DNS-, and country-sourced policy
// address-group names after `update policy address-group` and `clear policy address-group`.
// Static cidr-only and placeholder groups are never offered (AC-18).
// Safe for concurrent use.
func completeGroupName(s plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	if len(completed) > 0 {
		if len(completed) != 1 {
			return nil
		}
		if completed[0] != leafName {
			return nil
		}
	}
	var tree map[string]any
	if acc, ok := s.(interface{ ReactorAny() any }); ok {
		tree = configTreeFromAccessor(acc)
	}
	if tree == nil {
		tree = runningDaemonConfigTree()
	}
	return candidatesFromConfigTree(tree)
}

// enumerateSourcedGroups returns the sorted names of all configured URL-, DNS-,
// and country-sourced address groups from the running daemon configuration for the
// `| limit name` value kind (AC-18). Safe for concurrent use.
func enumerateSourcedGroups() []string {
	cands := candidatesFromConfigTree(runningDaemonConfigTree())
	if len(cands) == 0 {
		return nil
	}
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.Value
	}
	return out
}

func runningDaemonConfigTree() map[string]any {
	ps := registry.GetPluginServer()
	if ps == nil {
		return nil
	}
	return configTreeFromAccessor(ps)
}

func configTreeFromAccessor(accessor interface{ ReactorAny() any }) map[string]any {
	if accessor == nil {
		return nil
	}
	reactor, ok := accessor.ReactorAny().(interface{ GetConfigTree() map[string]any })
	// refuse-by-default: guards completeGroupName -- nil config tree yields empty completion list when daemon is inactive
	if !ok {
		return nil
	}
	return config.ActiveConfigMap(reactor.GetConfigTree())
}

// candidatesFromConfigTree extracts completion candidates strictly for URL-,
// DNS-, and country-sourced address groups from an active config map.
func candidatesFromConfigTree(tree map[string]any) []plugindispatch.Completion {
	if tree == nil {
		return nil
	}
	cfg, err := extractSourcedGroupsFromTree(tree)
	// refuse-by-default: guards completeGroupName -- invalid config tree yields no completion candidates
	if err != nil {
		return nil
	}
	if len(cfg.groups) == 0 {
		return nil
	}
	out := make([]plugindispatch.Completion, 0, len(cfg.groups))
	for i := range cfg.groups {
		g := &cfg.groups[i]
		cand := sourcedGroupCandidate{name: g.Name, source: g.Source.Kind}
		out = append(out, plugindispatch.Completion{
			Value:     cand.name,
			ShortHelp: cand.help(),
		})
	}
	slices.SortFunc(out, func(a, b plugindispatch.Completion) int {
		return strings.Compare(a.Value, b.Value)
	})
	return out
}

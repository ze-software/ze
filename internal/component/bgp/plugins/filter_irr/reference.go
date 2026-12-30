// Design: docs/architecture/bgp/filter-irr.md -- refusing a reference the filter does not serve
// Related: policy.go -- chainEntries and referenceOf, the forms a reference takes
// Related: config_tx.go -- parseIRRDelivery runs the refusal at verify and configure

package filter_irr

import (
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// chainLevel is one config level that can hold an import chain.
type chainLevel struct {
	what   string // what a refusal calls it: "peer london", "the bgp root"
	path   string // its config path, as a set or delete command names it
	values map[string]any
}

// chainLevels answers every level of the bgp root an import chain can sit at,
// in one fixed order, so a config with two bad references always has the same
// one named first.
func chainLevels(bgpCfg map[string]any) []chainLevel {
	levels := []chainLevel{{what: "the bgp root", path: configRootBGP, values: bgpCfg}}
	addPeers := func(level map[string]any, levelPath string) {
		peers, ok := level["peer"].(map[string]any)
		if !ok {
			return
		}
		for _, name := range slices.Sorted(maps.Keys(peers)) {
			if values, ok := peers[name].(map[string]any); ok {
				levels = append(levels, chainLevel{what: "peer " + name, path: levelPath + " peer " + name, values: values})
			}
		}
	}
	addPeers(bgpCfg, configRootBGP)
	groups, ok := bgpCfg["group"].(map[string]any)
	if !ok {
		return levels
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		values, ok := groups[name].(map[string]any)
		if !ok {
			continue
		}
		path := "bgp group " + name
		levels = append(levels, chainLevel{what: "group " + name, path: path, values: values})
		addPeers(values, path)
	}
	return levels
}

// refuseBadReferences refuses an import chain entry that names this plugin with
// a filter it does not serve: an AS number, a name holding a config variable, a
// misspelled AS-SET. An export chain is not judged here: the declaration runs
// on import only, so the engine refuses any export entry, whatever it names.
func refuseBadReferences(bgpCfg map[string]any) error {
	for _, level := range chainLevels(bgpCfg) {
		for _, entry := range chainEntries(level.values, chainImport) {
			if _, err := referenceOf(entry); err != nil {
				return badReferenceError(level, entry, err)
			}
		}
	}
	return nil
}

func badReferenceError(level chainLevel, entry string, reason error) error {
	_, filter, _ := strings.Cut(entry, ":")
	// The verifier receives only the BGP subtree. A policy statement might
	// own the bare name, so spell out the session filter in the fix.
	const sessionFilter = pluginName + ":" + filterDefault
	wanted := sessionFilter
	if !namesSessionAS(filter) {
		wanted = pluginName + ":<as-set>"
	}
	var what, why, fix textbuf.Buffer
	what.Str("bgp-filter-irr: the import filters of ").Str(level.what).Str(" hold ").Quoted(entry).
		Str(", which names no IRR filter")
	// The chain is an ordered list: a set adds to it, so the old entry has to be
	// deleted as well.
	why.Str("write ").Str(sessionFilter).Str(" to enforce the AS-SET of each session, or ").Str(pluginName).
		Str(":AS-SET-NAME to enforce one AS-SET by name (").Err(reason).
		Str("); also remove the old entry, with `delete ").Str(level.path).Str(" filter import filters ").Str(entry).Byte('`')
	fix.Str("set ").Str(level.path).Str(" filter import filters ").Str(wanted)
	return opererr.New(what.String(), why.String(), fix.String())
}

// namesSessionAS reports whether a refused filter name stands for the AS number
// of a session: a decimal number, a config variable such as $remote_as, or
// nothing at all.
func namesSessionAS(filter string) bool {
	if strings.ContainsRune(filter, '$') {
		return true
	}
	return strings.Trim(filter, "0123456789") == ""
}

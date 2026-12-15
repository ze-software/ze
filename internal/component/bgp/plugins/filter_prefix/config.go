// Design: docs/architecture/core-design.md -- prefix-list filter config parsing
// Related: match.go -- prefix matching algorithm
//
// Config parsing for the bgp-filter-prefix plugin.
//
// Reads named pure-data prefix-list definitions out of the top-level policy root:
//
//	policy { prefix-list NAME { entry ENTRY_NAME { prefix P; ge G; le L; } } }
//
// Each list becomes a *prefixList with ordered named entries. Keying entries by
// name lets multiple length ranges on the same base prefix coexist in one list.
// When neither ge nor le is set, an entry matches only its exact prefix length;
// ge alone matches ge..familyMax; le alone matches prefix-length..le.
// An entry naming @group expands each resolved member (in both families,
// including complement prefixes from invert yes) with that entry's own ge/le
// bounds.
//
// The entry order is the operator's. It is delivered beside the list by
// Tree.ToPluginMap and read by internal/core/configorder.
package filter_prefix

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// parsePrefixLists walks policy { prefix-list ... } and returns a
// map of name -> *prefixList ready for runtime evaluation.
func parsePrefixLists(policyCfg map[string]any) (map[string]*prefixList, error) {
	result := make(map[string]*prefixList)

	pflBlock, ok := policyCfg["prefix-list"].(map[string]any)
	if !ok {
		return result, nil
	}
	lookup := policygroup.FromSection(policyCfg)

	for _, name := range slices.Sorted(maps.Keys(pflBlock)) {
		raw := pflBlock[name]
		listMap, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("prefix-list %q: not a map", name)
		}
		entries, err := parsePrefixListEntries(name, listMap, lookup)
		if err != nil {
			return nil, err
		}
		result[name] = &prefixList{name: name, entries: entries}
	}
	return result, nil
}

// parsePrefixListEntries reads the inner entry list for one prefix-list, in
// the order the operator wrote the entries, expanding any @group references
// through lookup.
//
// The `entry` list is `ordered-by user` (yang/ze-filter-prefix.yang), keyed by
// entry name, so configorder.Entries is the reader. A list of two or more
// entries delivered with no order is refused by configorder.
func parsePrefixListEntries(listName string, listMap map[string]any, lookup policygroup.Lookup) ([]policy.PrefixEntry, error) {
	entries, err := configorder.Entries(listMap, "entry", "name")
	if err != nil {
		return nil, fmt.Errorf("prefix-list %q: %w", listName, err)
	}

	out := make([]policy.PrefixEntry, 0, len(entries))
	for _, entry := range entries {
		parsed, err := parseOneEntry(listName, entry.Key, entry.Map, lookup)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed...)
	}
	return out, nil
}

// parseOneEntry reads a single named entry's prefix (canonical CIDR, bare host,
// @group reference, or none) and optional ge/le leaves into zero or more
// validated policy.PrefixEntry values.
func parseOneEntry(listName, entryName string, m map[string]any, lookup policygroup.Lookup) ([]policy.PrefixEntry, error) {
	if entryName == "" {
		return nil, fmt.Errorf("prefix-list %q: entry missing name", listName)
	}
	rawPrefix, exists := m["prefix"]
	if !exists {
		return nil, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}
	if rawPrefix == nil {
		return nil, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}
	prefixStr, ok := rawPrefix.(string)
	if !ok {
		return nil, fmt.Errorf("prefix-list %q entry %q: prefix leaf is %T, want CIDR string", listName, entryName, rawPrefix)
	}
	if prefixStr == "" {
		return nil, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}

	entryPath := formatPrefixListEntryPath(listName, entryName)
	leaf := entryPath + " prefix"
	res, err := policygroup.ResolveStatic(leaf, []string{prefixStr}, lookup)
	if err != nil {
		return nil, formatPrefixResolveError(entryPath, prefixStr, err)
	}
	return policy.ExpandPrefixBounds(entryPath, res.Values[0], m["ge"], m["le"])
}

func formatPrefixListEntryPath(listName, entryName string) string {
	var tb textbuf.Buffer
	return tb.Str(policy.RootName).Byte(' ').Str(filterTypeName).Byte(' ').
		Str(configtext.QuoteCommandWord(listName)).Str(" entry ").
		Str(configtext.QuoteCommandWord(entryName)).String()
}

func formatPrefixResolveError(entryPath, prefixStr string, err error) error {
	if strings.Contains(err.Error(), "is not an IPv4 or IPv6 address or prefix") {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			var tb textbuf.Buffer
			what := tb.Str(entryPath).Str(": invalid prefix ").Quoted(prefixStr).Str(": ").Str(opErr.Problem()).String()
			return opererr.New(what, opErr.Why(), opErr.Fix())
		}
	}
	return err
}

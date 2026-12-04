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
//
// The entry order is the operator's. It is delivered beside the list by
// Tree.ToPluginMap and read by internal/core/configorder.
package filter_prefix

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
)

// parsePrefixLists walks policy { prefix-list ... } and returns a
// map of name -> *prefixList ready for runtime evaluation.
func parsePrefixLists(policyCfg map[string]any) (map[string]*prefixList, error) {
	result := make(map[string]*prefixList)

	pflBlock, ok := policyCfg["prefix-list"].(map[string]any)
	if !ok {
		return result, nil
	}

	for name, raw := range pflBlock {
		listMap, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("prefix-list %q: not a map", name)
		}
		entries, err := parsePrefixListEntries(name, listMap)
		if err != nil {
			return nil, err
		}
		result[name] = &prefixList{name: name, entries: entries}
	}
	return result, nil
}

// parsePrefixListEntries reads the inner entry list for one prefix-list, in
// the order the operator wrote the entries.
//
// The `entry` list is `ordered-by user` (yang/ze-filter-prefix.yang), keyed by
// entry name, so configorder.Entries is the reader. A list of two or more
// entries delivered with no order is refused by configorder.
func parsePrefixListEntries(listName string, listMap map[string]any) ([]policy.PrefixEntry, error) {
	entries, err := configorder.Entries(listMap, "entry", "name")
	if err != nil {
		return nil, fmt.Errorf("prefix-list %q: %w", listName, err)
	}

	out := make([]policy.PrefixEntry, 0, len(entries))
	for _, entry := range entries {
		parsed, err := parseOneEntry(listName, entry.Key, entry.Map)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

// parseOneEntry reads a single named entry's prefix and optional ge/le leaves
// into a policy.PrefixEntry using policy.ParsePrefixBounds.
func parseOneEntry(listName, entryName string, m map[string]any) (policy.PrefixEntry, error) {
	if entryName == "" {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q: entry missing name", listName)
	}
	rawPrefix, exists := m["prefix"]
	if !exists {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}
	if rawPrefix == nil {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}
	prefixStr, ok := rawPrefix.(string)
	if !ok {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q entry %q: prefix leaf is %T, want CIDR string", listName, entryName, rawPrefix)
	}
	if prefixStr == "" {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q entry %q: missing prefix leaf; set prefix to an IPv4 or IPv6 CIDR", listName, entryName)
	}
	entry, err := policy.ParsePrefixBounds(prefixStr, m["ge"], m["le"])
	if err != nil {
		return policy.PrefixEntry{}, fmt.Errorf("prefix-list %q entry %q (%s): %w", listName, entryName, prefixStr, err)
	}
	return entry, nil
}

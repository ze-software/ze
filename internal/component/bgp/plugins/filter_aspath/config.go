// Design: docs/architecture/core-design.md -- AS-path filter config parsing
// Related: match.go -- AS-path regex matching algorithm
// Related: filter_aspath.go -- SDK entry point and the installed definitions
//
// Config parsing for the bgp-filter-aspath plugin.
//
// Reads named pure-data as-path-list definitions out of the top-level policy root:
//
//	policy { as-path-list NAME { entry REGEX; } }
//
// Each list becomes an *aspathList with ordered entries whose regexes are
// compiled at config load time. Invalid or overly long regexes are rejected
// immediately. Go's regexp package uses RE2 semantics (linear time, no
// backtracking), providing inherent ReDoS protection.
package filter_aspath

import (
	"fmt"
	"regexp"

	"github.com/ze-software/ze/internal/core/configorder"
)

const (
	// maxRegexLen is the maximum allowed regex string length (defense in depth).
	maxRegexLen = 512
	// maxNameLen is the maximum allowed as-path-list name length.
	maxNameLen = 256
)

// parseAsPathLists walks policy { as-path-list ... } and returns a
// map of name -> *aspathList ready for runtime evaluation.
func parseAsPathLists(policyCfg map[string]any) (map[string]*aspathList, error) {
	result := make(map[string]*aspathList)

	aplBlock, ok := policyCfg["as-path-list"].(map[string]any)
	if !ok {
		return result, nil
	}

	for name, raw := range aplBlock {
		if len(name) > maxNameLen {
			return nil, fmt.Errorf("as-path-list name %q exceeds maximum length %d", name, maxNameLen)
		}
		listMap, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("as-path-list %q: not a map", name)
		}
		entries, err := parseAsPathEntries(name, listMap)
		if err != nil {
			return nil, err
		}
		result[name] = &aspathList{name: name, entries: entries}
	}
	return result, nil
}

// parseAsPathEntries reads the inner entry list for one as-path-list, in the
// order the operator wrote the entries.
//
// The `entry` list is `ordered-by user` (yang/ze-filter-aspath.yang), so
// configorder.Entries is the reader. A list of two or more entries delivered
// with no order is refused by configorder.
func parseAsPathEntries(listName string, listMap map[string]any) ([]aspathEntry, error) {
	entries, err := configorder.Entries(listMap, "entry", "regex")
	if err != nil {
		return nil, fmt.Errorf("as-path-list %q: %w", listName, err)
	}

	out := make([]aspathEntry, 0, len(entries))
	for _, entry := range entries {
		parsed, err := parseOneASPathEntry(listName, entry.Key)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

// parseOneASPathEntry validates and compiles a single regex entry.
//
// regexStr is the entry's key. It arrives as an argument because the delivered
// map form keys the list by the regex and omits the leaf from the entry
// (configorder.Entry).
func parseOneASPathEntry(listName, regexStr string) (aspathEntry, error) {
	if regexStr == "" {
		return aspathEntry{}, fmt.Errorf("as-path-list %q: entry missing regex leaf", listName)
	}
	if len(regexStr) > maxRegexLen {
		return aspathEntry{}, fmt.Errorf("as-path-list %q: regex %q exceeds maximum length %d", listName, regexStr, maxRegexLen)
	}
	compiled, err := regexp.Compile(regexStr)
	if err != nil {
		return aspathEntry{}, fmt.Errorf("as-path-list %q: invalid regex %q: %w", listName, regexStr, err)
	}
	return aspathEntry{regex: compiled}, nil
}

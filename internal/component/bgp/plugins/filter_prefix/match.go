// Design: docs/architecture/core-design.md -- pure-data prefix-list membership matching
// Related: config.go -- prefix-list config parsing
// Related: condition.go -- the prefix-list condition of a policy statement or match
//
// Package filter_prefix implements bgp-filter-prefix.
//
// A prefix-list is a pure-data set of CIDR entries with validated ge/le length
// bounds. Membership answers true when any entry matches the candidate prefix
// (matching address family, CIDR containment, and inclusive ge <= bits <= le),
// and false otherwise.
package filter_prefix

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/policy"
)

// prefixList is a named pure-data set of CIDR prefix entries.
type prefixList struct {
	name    string
	entries []policy.PrefixEntry
}

// Matches reports whether route matches any entry in l.
// It allocates nothing.
func (l *prefixList) Matches(route netip.Prefix) bool {
	return policy.MatchesAnyPrefix(l.entries, route)
}

// matchesPrefix reports whether route matches any entry in entries.
// It allocates nothing.
func matchesPrefix(entries []policy.PrefixEntry, route netip.Prefix) bool {
	return policy.MatchesAnyPrefix(entries, route)
}

// Design: docs/architecture/core-design.md -- pure-data AS-path regex membership matching
// Related: config.go -- AS-path list config parsing
// Related: condition.go -- the as-path condition of a policy statement or match
//
// A pure-data as-path-list holds compiled RE2 regular expression entries.
// Matching checks whether any entry matches the UPDATE's space-separated
// decimal AS-path text (pure membership, no per-entry action).
package filter_aspath

import "regexp"

// aspathEntry is one compiled regex entry inside an as-path-list.
type aspathEntry struct {
	regex *regexp.Regexp
}

// aspathList is a named pure-data set of compiled AS-path regex entries.
type aspathList struct {
	name    string
	entries []aspathEntry
}

// Matches reports whether any regex entry in l matches asPath.
func (l *aspathList) Matches(asPath string) bool {
	for i := range l.entries {
		if l.entries[i].regex.MatchString(asPath) {
			return true
		}
	}
	return false
}

// matchesASPathText reports whether any entry's regex matches the AS-path text
// in the bytes the BGP view answers (condition.go), so no string is allocated
// on the hot path.
func matchesASPathText(entries []aspathEntry, text []byte) bool {
	for i := range entries {
		if entries[i].regex.Match(text) {
			return true
		}
	}
	return false
}

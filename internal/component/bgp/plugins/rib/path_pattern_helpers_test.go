package rib

import "github.com/ze-software/ze/internal/core/bgp/aspathmatch"

// validatePathPattern answers the problem aspathmatch.ParsePattern gives a
// `path` value, or "" when it accepts it. The grammar moved to the core leaf
// the `rib-path-pattern` value kind reads too, and the grammar tests of this
// package keep driving it through this helper.
func validatePathPattern(pattern string) string {
	_, problem := aspathmatch.ParsePattern(pattern)
	return problem
}

// matchASPath reports whether asPath matches the `path` value pattern, as the
// path filter matches it once the value is parsed. A value ParsePattern
// refuses matches no path.
func matchASPath(asPath []uint32, pattern string) bool {
	parsed, problem := aspathmatch.ParsePattern(pattern)
	if problem != "" {
		return false
	}
	return parsed.Matches(asPath)
}

// mustPathPattern parses a `path` value a test names as accepted.
func mustPathPattern(pattern string) aspathmatch.Pattern {
	parsed, problem := aspathmatch.ParsePattern(pattern)
	if problem != "" {
		panic("BUG: test path pattern " + pattern + " is refused: " + problem)
	}
	return parsed
}

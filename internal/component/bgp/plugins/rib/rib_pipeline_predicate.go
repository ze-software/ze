// Design: docs/architecture/plugin/rib-storage-design.md — iterator pipeline for RIB show commands
// Related: rib_pipeline.go — parsePipelineOperations and stage dispatch

package rib

import (
	"fmt"
	"net/netip"
	"regexp"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type routePredicateFilter struct {
	upstream pipelineIterator
	matches  func(RouteItem) bool
	count    int
}

func (f *routePredicateFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if f.matches(item) {
			f.count++
			return item, true
		}
	}
}

func (f *routePredicateFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// hasNonClassfulMask reports whether the IPv4 unicast prefix differs from
// the natural mask determined by its first octet. IPv4 prefixes outside
// classes A through C have no natural unicast mask.
func hasNonClassfulMask(item RouteItem) bool {
	if item.Family != family.IPv4Unicast {
		return false
	}
	prefix := item.route
	if !prefix.IsValid() {
		var err error
		prefix, err = netip.ParsePrefix(item.Prefix)
		if err != nil {
			return false
		}
	}
	if !prefix.Addr().Is4() {
		return false
	}
	first := prefix.Addr().As4()[0]
	switch {
	case first < 128:
		return prefix.Bits() != 8
	case first < 192:
		return prefix.Bits() != 16
	case first < 224:
		return prefix.Bits() != 24
	default:
		return true
	}
}

// compileASPathRegexp compiles bounded RE2 syntax, adding the usual BGP
// separator shorthand for an unescaped underscore outside a character class.
func compileASPathRegexp(pattern string) (*regexp.Regexp, error) {
	const maxPatternBytes = 512
	if len(pattern) > maxPatternBytes {
		return nil, fmt.Errorf("AS-path regular expression exceeds %d bytes", maxPatternBytes)
	}
	var expression textbuf.Buffer
	escaped, inClass := false, false
	for i := range len(pattern) {
		char := pattern[i]
		if escaped {
			expression.Byte(char)
			escaped = false
			continue
		}
		switch char {
		case '\\':
			escaped = true
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '_':
			if !inClass {
				expression.Str("(?:^|$| )")
				continue
			}
		}
		expression.Byte(char)
	}
	compiled, err := regexp.Compile(expression.String())
	if err != nil {
		return nil, fmt.Errorf("invalid AS-path regular expression %q: %w", pattern, err)
	}
	return compiled, nil
}

func asPathRegexpMatch(pattern *regexp.Regexp) func(RouteItem) bool {
	var path []byte
	return func(item RouteItem) bool {
		path = path[:0]
		for i, number := range extractASPathFromItem(item) {
			if i > 0 {
				path = append(path, ' ')
			}
			path = asn.Append(path, number, asn.NotationPlain)
		}
		return pattern.Match(path)
	}
}

// Design: docs/architecture/plugin/rib-storage-design.md — iterator pipeline for RIB show commands
//
// Package aspathmatch holds the two AS-path grammars `show bgp rib` takes
// under `| limit`: the `path` pattern and the `regexp` dialect. They live in
// one core leaf so the value kinds that judge a typed value
// (internal/component/bgp/plugin) and the RIB that converts the accepted
// value (internal/component/bgp/plugins/rib) read one grammar: two readers
// would let a value be accepted by the dispatcher and then match nothing in
// the RIB, which reads as "no route has that path".
package aspathmatch

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RegexpBytesMax bounds an AS-path regular expression, so compiling one
// typed by an operator costs a bounded amount of work.
const RegexpBytesMax = 512

// errRegexpTooLong is the refusal of a regular expression past RegexpBytesMax.
var errRegexpTooLong = errors.New("AS-path regular expression exceeds 512 bytes")

// Pattern is a parsed `path` filter value: the run of AS numbers to find, and
// the ends of the AS path the run is tied to. Only ParsePattern builds one, so
// a Pattern that exists was accepted.
type Pattern struct {
	run     []uint32
	atStart bool // the pattern opened with ^
	atEnd   bool // the pattern closed with $
}

// ParsePattern reads a `path` filter value. It returns the pattern and an
// empty problem, or the problem as text and no pattern. The problem names no
// part of the pattern, so a refusal that never echoes a malformed value (the
// `rib-path-pattern` value kind's) can give it as its reason.
//
// The grammar is `[^] <asn>[,<asn>...] [$]`:
//   - "64501": the AS is anywhere in the path
//   - "64501,64502": the two ASes follow each other, anywhere in the path
//   - "^64501,64502": the path starts with that run
//   - "64502$": the path ends with that run, so 64502 is the origin AS
//   - "^64501,64502$": the path is exactly that run
//   - "": no filter, every path matches
//
// An AS number is read by asn.Parse, in any RFC 5396 spelling. The $ is read
// only once, directly after the last AS number: anywhere else, or with no AS
// number before it, the pattern is refused. A pattern with no $ keeps the
// reading it had before the end anchor existed: spaces around a number and
// empty elements are skipped, and a pattern holding no number matches every
// path. The work is bounded by the length of pattern.
func ParsePattern(pattern string) (Pattern, string) {
	var parsed Pattern
	text := pattern
	if strings.HasPrefix(text, "^") {
		parsed.atStart = true
		text = text[1:]
	}
	if strings.HasSuffix(text, "$") {
		parsed.atEnd = true
		text = text[:len(text)-1]
	}
	if strings.Contains(text, "$") {
		return Pattern{}, problemEndAnchor
	}

	parsed.run = make([]uint32, 0, strings.Count(text, ",")+1)
	elementLast := ""
	for element := range strings.SplitSeq(text, ",") {
		elementLast = element
		element = strings.TrimSpace(element)
		if element == "" {
			continue
		}
		number, err := asn.Parse(element)
		if err != nil {
			return Pattern{}, problemInvalidASN
		}
		parsed.run = append(parsed.run, number)
	}

	if !parsed.atEnd {
		return parsed, ""
	}
	// Every element above parsed, so the $ follows an AS number unless the
	// last element is empty or a space separates the two.
	if strings.TrimSpace(elementLast) == "" {
		return Pattern{}, problemEndAnchor
	}
	if strings.TrimRightFunc(elementLast, unicode.IsSpace) != elementLast {
		return Pattern{}, problemEndAnchor
	}
	return parsed, ""
}

// The problems ParsePattern answers. Neither names the pattern or a part of
// it: a refusal of a malformed value never echoes it.
const (
	// problemEndAnchor refuses a pattern whose $ is not directly after its
	// last AS number.
	problemEndAnchor = "The path pattern has an invalid end anchor: $ is read only directly after the last AS number, " +
		"as in 64501,64502$"
	// problemInvalidASN refuses a pattern an element of which is not an AS
	// number.
	problemInvalidASN = "The path pattern holds an invalid ASN: each element between commas is an AS number, " +
		"in plain decimal such as 64501 or in asdot such as 1.10"
)

// Matches reports whether asPath holds the pattern's run where the anchors
// tie it. asPath is the flat list of every AS number of every segment in wire
// order, AS_SET and confederation members included. The end anchor therefore
// reads the last AS number of that list. A path that ends with an AS_SET ends,
// for this filter, with the last member of the set.
//
// The comparison is literal, with prepending left as received. "64502$"
// matches a path ending 64502 64502 64502, because its last AS is 64502.
// "^64501,64502$" does not match 64501 64502 64502: it names two ASes and
// the path holds three.
func (p Pattern) Matches(asPath []uint32) bool {
	if len(p.run) == 0 {
		return true
	}
	if len(p.run) > len(asPath) {
		return false
	}
	if p.atStart {
		if p.atEnd {
			return slices.Equal(asPath, p.run)
		}
		return slices.Equal(asPath[:len(p.run)], p.run)
	}
	if p.atEnd {
		return slices.Equal(asPath[len(asPath)-len(p.run):], p.run)
	}
	for first := 0; first <= len(asPath)-len(p.run); first++ {
		if slices.Equal(asPath[first:first+len(p.run)], p.run) {
			return true
		}
	}
	return false
}

// CompileRegexp compiles a `regexp` filter value: RE2 syntax of at most
// RegexpBytesMax bytes, where an unescaped underscore outside a character
// class is the usual BGP separator shorthand, matching the start, the end or
// one space of the AS path written as plain AS numbers separated by spaces.
func CompileRegexp(pattern string) (*regexp.Regexp, error) {
	if len(pattern) > RegexpBytesMax {
		return nil, errRegexpTooLong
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
		var problem textbuf.Buffer
		problem.Str("invalid AS-path regular expression ").Quoted(pattern).Str(": ").Str(err.Error())
		return nil, errors.New(problem.String())
	}
	return compiled, nil
}

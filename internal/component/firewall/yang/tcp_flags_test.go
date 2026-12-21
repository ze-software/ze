// Design: docs/architecture/core-design.md -- Firewall YANG schema parity tests
// Related: ze-firewall-conf.yang -- typedef tcp-flags and grouping when-block
// Related: rate_unit_test.go -- sibling YANG pattern parity test

package yang_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	fwyang "github.com/ze-software/ze/internal/component/firewall/yang"
)

// TestTCPFlagsYANGPatternMatchesGo ties the TCP flag names an operator can
// write in ze-firewall-conf.yang to the single Go table in firewall/config.go.
//
// VALIDATES: typedef tcp-flags in ze-firewall-conf.yang accepts exactly the
// flag names firewall.TCPFlagNames returns in both the first and repeated
// pattern alternations, and grouping when-block includes leaf tcp-flags without
// a ze:backend restriction so both kernel and vpp accept it.
// PREVENTS: a TCP flag name drifting between the YANG pattern and
// ParseTCPFlags, or leaf tcp-flags disappearing from grouping when-block.
func TestTCPFlagsYANGPatternMatchesGo(t *testing.T) {
	body, ok := typedefBody(fwyang.ZeFirewallConf.SourceText(), "tcp-flags")
	if !ok {
		t.Fatal("ze-firewall-conf.yang no longer declares typedef tcp-flags")
	}

	first, repeated, ok := tcpFlagAlternations(body)
	if !ok {
		t.Fatalf("typedef tcp-flags no longer carries expected comma-list pattern: %s", body)
	}

	declared := firewall.TCPFlagNames()
	if !slices.Equal(first, declared) {
		t.Errorf("typedef tcp-flags leading alternation accepts %v, and firewall accepts %v", first, declared)
	}
	if !slices.Equal(repeated, declared) {
		t.Errorf("typedef tcp-flags repeated alternation accepts %v, and firewall accepts %v", repeated, declared)
	}

	leafBody := tcpFlagsLeaf(t)
	if !strings.Contains(leafBody, "type tcp-flags;") {
		t.Errorf("leaf tcp-flags does not reference typedef tcp-flags: %s", leafBody)
	}
	if strings.Contains(leafBody, "ze:backend") {
		t.Errorf("leaf tcp-flags must not carry ze:backend because both kernel and vpp support MatchTCPFlags: %s", leafBody)
	}
}

// tcpFlagsLeaf follows the grouping used by the firewall's when block.
func tcpFlagsLeaf(t *testing.T) string {
	t.Helper()
	source := fwyang.ZeFirewallConf.SourceText()
	whenBlock, ok := blockBody(source, "grouping when-block")
	if !ok {
		t.Fatal("ze-firewall-conf.yang no longer declares grouping when-block")
	}
	if !strings.Contains(whenBlock, "uses transport-match;") {
		t.Fatal("grouping when-block no longer uses transport-match")
	}
	transport, ok := blockBody(source, "grouping transport-match")
	if !ok {
		t.Fatal("ze-firewall-conf.yang no longer declares grouping transport-match")
	}
	leaf, ok := blockBody(transport, "leaf tcp-flags")
	if !ok {
		t.Fatal("grouping transport-match no longer declares leaf tcp-flags")
	}
	return leaf
}

// tcpFlagAlternations extracts the sorted flag-name lists from the leading
// `(a|b|...)` group and the trailing `(,(a|b|...))*` group of typedef tcp-flags.
func tcpFlagAlternations(body string) (first, repeated []string, ok bool) {
	_, afterPattern, found := strings.Cut(body, "pattern '")
	if !found {
		return nil, nil, false
	}
	pattern, _, closed := strings.Cut(afterPattern, "'")
	if !closed {
		return nil, nil, false
	}
	leadPart, tailPart, split := strings.Cut(pattern, "(,(")
	if !split {
		return nil, nil, false
	}
	if !strings.HasPrefix(leadPart, "(") {
		return nil, nil, false
	}
	if !strings.HasSuffix(leadPart, ")") {
		return nil, nil, false
	}
	tailGroup, _, hasClose := strings.Cut(tailPart, "))")
	if !hasClose {
		return nil, nil, false
	}
	first = strings.Split(leadPart[1:len(leadPart)-1], "|")
	repeated = strings.Split(tailGroup, "|")
	slices.Sort(first)
	slices.Sort(repeated)
	return first, repeated, true
}

// blockBody returns the text of a named YANG block (`<header> { ... }`), braces included.
func blockBody(module, header string) (string, bool) {
	start := strings.Index(module, header+" {")
	if start < 0 {
		return "", false
	}
	depth := 0
	for i := start; i < len(module); i++ {
		switch module[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return module[start : i+1], true
			}
		}
	}
	return "", false
}

// TestTCPFlagsYANGMaskGrammar checks that typedef tcp-flags accepts <flags>,
// <flags>/<mask>, and none/<mask>, refuses invalid flag/mask combinations,
// matches firewall.TCPFlagNames across every flag alternation in its full
// concatenated pattern, and leaves leaf tcp-flags free of ze:backend.
//
// VALIDATES: AC-4 -- typedef tcp-flags accepts <flags>, <flags>/<mask>, and
// none/<mask> while refusing malformed spellings and preserving backend parity.
// PREVENTS: malformed tcp-flags mask strings passing YANG validation or mask
// alternations drifting out of sync with firewall.TCPFlagNames.
func TestTCPFlagsYANGMaskGrammar(t *testing.T) {
	body, ok := typedefBody(fwyang.ZeFirewallConf.SourceText(), "tcp-flags")
	if !ok {
		t.Fatal("ze-firewall-conf.yang no longer declares typedef tcp-flags")
	}

	pattern, ok := extractYANGPattern(body)
	if !ok {
		t.Fatalf("typedef tcp-flags no longer carries a pattern statement: %s", body)
	}

	groups := tcpFlagAlternationGroups(pattern)
	if len(groups) < 6 {
		t.Fatalf("typedef tcp-flags pattern %q carried %d flag alternations, want >= 6", pattern, len(groups))
	}
	declared := firewall.TCPFlagNames()
	for i, group := range groups {
		if !slices.Equal(group, declared) {
			t.Errorf("typedef tcp-flags alternation %d accepts %v, and firewall accepts %v", i, group, declared)
		}
	}

	re, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		t.Fatalf("compile typedef tcp-flags pattern %q: %v", pattern, err)
	}

	validCases := []string{
		"syn",
		"syn,ack",
		"fin,syn,rst,psh,ack,urg",
		"syn/syn,rst",
		"syn,ack/syn,ack,rst",
		"none/syn",
		"none/syn,rst",
		"none/fin,syn,rst,psh,ack,urg",
	}
	for _, input := range validCases {
		if !re.MatchString(input) {
			t.Errorf("typedef tcp-flags pattern refused valid input %q", input)
		}
	}

	invalidCases := []string{
		"",
		"none",
		"none/",
		"/syn",
		"syn/",
		"syn/none",
		"none/none",
		"syn/foo",
		"foo/syn",
		"syn,",
		",syn",
		"syn,,ack",
		"syn/syn/rst",
	}
	for _, input := range invalidCases {
		if re.MatchString(input) {
			t.Errorf("typedef tcp-flags pattern accepted invalid input %q", input)
		}
	}

	leafBody := tcpFlagsLeaf(t)
	if strings.Contains(leafBody, "ze:backend") {
		t.Errorf("leaf tcp-flags must not carry ze:backend because both kernel and vpp support MatchTCPFlags: %s", leafBody)
	}
}

// extractYANGPattern reads a YANG pattern statement whose argument may be a
// single-quoted string concatenated across lines with '+'.
func extractYANGPattern(body string) (string, bool) {
	_, afterPattern, found := strings.Cut(body, "pattern ")
	if !found {
		return "", false
	}
	stmt, _, closed := strings.Cut(afterPattern, ";")
	if !closed {
		return "", false
	}
	var out strings.Builder
	rest := stmt
	for {
		_, afterOpen, hasOpen := strings.Cut(rest, "'")
		if !hasOpen {
			break
		}
		seg, afterClose, hasClose := strings.Cut(afterOpen, "'")
		if !hasClose {
			return "", false
		}
		out.WriteString(seg)
		rest = afterClose
	}
	if out.Len() == 0 {
		return "", false
	}
	return out.String(), true
}

// tcpFlagAlternationGroups extracts every parenthesized flag alternation
// `(a|b|...)` (containing '|' and no nested '(' or ')') from pattern and
// returns each group's sorted flag names.
func tcpFlagAlternationGroups(pattern string) [][]string {
	var groups [][]string
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '(' {
			continue
		}
		closeIdx := strings.IndexByte(pattern[i+1:], ')')
		if closeIdx < 0 {
			break
		}
		inner := pattern[i+1 : i+1+closeIdx]
		if strings.ContainsAny(inner, "()") {
			continue
		}
		if !strings.Contains(inner, "|") {
			continue
		}
		names := strings.Split(inner, "|")
		slices.Sort(names)
		groups = append(groups, names)
		i += closeIdx + 1
	}
	return groups
}

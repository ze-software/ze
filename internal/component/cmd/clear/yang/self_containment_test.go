package yang

import (
	"strings"
	"testing"
)

func TestClearOwnerRemovalLeavesNoResidue(t *testing.T) {
	banned := map[string]string{
		`"ze-ike:clear-vpn-ipsec-sa"`:         "IPsec clear -> internal/component/ike/yang",
		`"ze-resolve:clear-dns-cache"`:        "DNS cache clear -> internal/plugins/resolve-cmd/yang",
		`"ze-iface:clear-interface-counters"`: "interface counters clear -> internal/component/iface/yang",
		`"ze-l2tp:`:                           "L2TP, PPPoE and subscriber commands -> internal/component/l2tp/{cmd,pppoe/cmd,subscriber/cmd}/yang",
		`"ze-l2tp-api:`:                       "L2TP rpc pointers -> internal/component/l2tp/yang",
		`"ze-isis:clear-adjacency"`:           "IS-IS adjacency clear -> internal/plugins/isis/yang",
		`"ze-isis:clear-counters"`:            "IS-IS counters clear -> internal/plugins/isis/yang",
		`"ze-ospf:clear-`:                     "OSPF clear -> internal/plugins/ospf/yang",
		`"ze-vrrp:clear-statistics"`:          "VRRP statistics clear -> internal/plugins/vrrp/yang",
	}
	for token, owner := range banned {
		if strings.Contains(ZeCliClearCmd.SourceText(), token) {
			t.Errorf("central clear schema contains owner token %q; owner removal would leave a dangling node (owner: %s)", token, owner)
		}
		if strings.Contains(ZeCliClearAPI.SourceText(), token) {
			t.Errorf("central clear API schema contains owner token %q; owner removal would leave a dangling RPC (owner: %s)", token, owner)
		}
	}
}

// TestClearSchemaNamesNoOwnerCommand derives the owner check rather than
// listing owners.
//
// VALIDATES: every ze:command in the central clear schemas carries the
// ze-cmd: prefix and every ze:rpc names this package's own API module, so a
// node an owner (OSPF, L2TP, BGP, ...) declares under its own prefix cannot
// sit here, whichever owner it is.
//
// PREVENTS: a clear command drifting back into the central schema under an
// owner prefix that the hand-listed tokens above do not name.
func TestClearSchemaNamesNoOwnerCommand(t *testing.T) {
	// The central clear schemas hold no command node and no rpc pointer: every
	// clear command lives with its owner. A count of zero is therefore the true
	// answer here, so this test asserts no minimum. foreignPrefixes instead
	// refuses an extension statement it could not read, which is the way a
	// zero would otherwise hide a node.
	for name, text := range map[string]string{"ze-cli-clear-cmd": ZeCliClearCmd.SourceText(), "ze-cli-clear-api": ZeCliClearAPI.SourceText()} {
		bad := foreignPrefixes(t, name, text, "ze:command", "ze-cmd")
		for _, value := range bad {
			t.Errorf("%s declares owner command %q; it belongs in the owner's schema (see ai/rules/plugins.md)", name, value)
		}
		bad = foreignPrefixes(t, name, text, "ze:rpc", "ze-cli-clear-api")
		for _, value := range bad {
			t.Errorf("%s points at owner rpc %q; it belongs in the owner's schema (see ai/rules/plugins.md)", name, value)
		}
	}
}

// foreignPrefixes returns each `<extension> "<prefix>:..."` argument whose
// prefix is not own. It fails the test when the text carries an extension
// statement it could not read, so a spelling the scan does not know cannot
// pass unjudged.
func foreignPrefixes(t *testing.T, name, text, extension, own string) []string {
	t.Helper()
	var foreign []string
	judged := 0
	for line := range strings.Lines(text) {
		_, arg, found := strings.Cut(line, extension+` "`)
		if !found {
			continue
		}
		judged++
		value, _, _ := strings.Cut(arg, `"`)
		prefix, _, _ := strings.Cut(value, ":")
		if prefix != own {
			foreign = append(foreign, value)
		}
	}
	if present := statementCount(text, extension); present != judged {
		t.Errorf("%s carries %d %s statements but the scan judged %d", name, present, extension, judged)
	}
	return foreign
}

// statementCount counts the keyword statements in text: each keyword followed
// by a YANG separator (RFC 7950 Section 14, sep = 1*(WSP / line-break)), so a
// statement whose argument follows a tab or a line break is counted as well
// as one whose argument follows a space.
func statementCount(text, keyword string) int {
	count := 0
	for rest := text; ; {
		at := strings.Index(rest, keyword)
		if at < 0 {
			return count
		}
		rest = rest[at+len(keyword):]
		if rest != "" && strings.ContainsRune(" \t\r\n", rune(rest[0])) {
			count++
		}
	}
}

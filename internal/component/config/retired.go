// Design: docs/architecture/config/syntax.md — config parsing and loading
// Related: parser.go — hierarchical parse, unknown-field refusal
// Related: setparser.go — set-format parse, unknown-field refusal

package config

import (
	"slices"

	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// retiredKeywords maps a config keyword ze no longer accepts to the spelling
// that replaces it. A retired keyword parses as an unknown field, and the field
// name alone does not tell an operator what to write instead.
//
// The parser accepts ONE spelling and this table is the MESSAGE, never a second
// grammar. Ze rewrites no file: the operator edits the keyword, which is why the
// replacement has to be in the refusal.
// enumeration: exempt (these are config keywords the parser refuses, each with the spelling that replaced it; no registry declares a keyword that no longer exists)
var retiredKeywords = map[string]string{
	"process":       "bus { endpoint <name> { ... } } and a participant's bus { send { ... } receive { ... } } block",
	"plugin":        "bus { endpoint <name> { internal <plugin>; } } or bus { endpoint <name> { external { run \"...\"; } } }",
	"attach":        "a participant's bus { send { to [ ... ]; } receive { from [ ... ]; } } block (or bus { participant <path> { ... } })",
	"exabgp":        "bus { endpoint <name> { external { run \"ze exabgp plugin ...\"; } } }",
	"bgp-epe":       "bgp { epe { ... } }",
	"bgp-ls-export": "bgp { ls-export { ... } }",
	// Administrative distance had two containers declaring the same numbers,
	// `bgp { admin-distance }` and `rib { admin-distance }`, and which one
	// decided depended on whether the rib block existed. One declaration
	// survives, under `rib`, and it is named for the quantity rather than for
	// its adjective. The YANG validator cannot deliver this message: walkTree
	// (yang/validator.go) iterates the SCHEMA's children and never the data, so
	// it emits nothing for a key it does not know.
	"admin-distance": "distance, inside rib { distance { ... } }, which now declares every protocol",
	// A pin names one certificate and dies with it. The client now names the
	// hub's certificate authority instead, so a reissued leaf still validates.
	"certificate-fingerprint": "ca <pki-ca-name>, naming the certificate authority root exported from the hub",
	// DNS-fed address lists moved from firewall domain-group to policy
	// address-group with a dns member source, referenced as @<name>.
	"domain-group":             "policy address-group <name> dns [ ... ] and source-address @<name> (or destination-address @<name>)",
	"source-domain-group":      "source-address @<name> with policy address-group <name> dns [ ... ]",
	"destination-domain-group": "destination-address @<name> with policy address-group <name> dns [ ... ]",
}

// validKeysShownMax bounds the keys validKeysHint lists. Most blocks hold fewer,
// and a longer line hides the refused key it follows.
const validKeysShownMax = 20

// UnknownKeywordHint returns the sentence a parse error carries for an unknown
// field: the retired-keyword sentence when name was once a keyword, else the
// closest key of block, the schema node name was written in, else the keys of
// block (validKeysHint), because no key is close enough to be the one the
// operator meant. block is nil at a position that holds no keys.
//
// The closest key can be a ze:hidden one: the parser accepts it, and an
// operator who nearly typed it knows it already.
func UnknownKeywordHint(name string, block ChildProvider) string {
	if hint := RetiredKeywordHint(name); hint != "" {
		return hint
	}
	if block == nil {
		return ""
	}
	closest := suggest.Command(name, block.Children())
	if closest == "" {
		return validKeysHint(block)
	}
	var b textbuf.Buffer
	return b.Str(" (did you mean ").Str(closest).Str("?)").String()
}

// validKeysHint lists the keys of block in alphabetical order, on the refusal's
// own line. More than validKeysShownMax keys are cut to the first ones, and the
// hint then gives the total, so a cut list is never read as the whole one. A
// ze:hidden key is in neither the list nor the total. A block with no key to
// list answers "".
func validKeysHint(block ChildProvider) string {
	var keys []string
	for _, key := range block.Children() {
		if !isHiddenNode(block.Get(key)) {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	slices.Sort(keys)
	var b textbuf.Buffer
	if len(keys) <= validKeysShownMax {
		return b.Str(" (valid keys: ").Join(keys, ", ").Str(")").String()
	}
	return b.Str(" (first ").Int(validKeysShownMax).Str(" of ").Int(int64(len(keys))).
		Str(" valid keys: ").Join(keys[:validKeysShownMax], ", ").Str(")").String()
}

// RetiredKeywordHint returns the sentence a parse error carries when an unknown
// field names a retired keyword, or "" when the name was never a keyword ze
// accepted.
func RetiredKeywordHint(name string) string {
	replacement, ok := retiredKeywords[name]
	// refuse-by-default: guards UnknownKeywordHint -- "" says the name was never a keyword, and the closest match or the valid keys answer next
	if !ok {
		return ""
	}
	var b textbuf.Buffer
	return b.Str(" (").Str(name).Str(" is retired: write ").Str(replacement).
		Str(" instead)").String()
}

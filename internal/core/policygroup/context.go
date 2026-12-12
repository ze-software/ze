// Design: docs/architecture/config/yang-config-design.md -- references on shared types
// Related: member.go -- the literal rule shared with firewall lists

package policygroup

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var groupName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

// ValidName checks the part after @ in an address group reference.
func ValidName(name string) bool {
	return groupName.MatchString(name)
}

// NameError explains how to make a definition reachable by name.
func NameError(name string) error {
	var tb textbuf.Buffer
	word := configtext.QuoteCommandWord(name)
	return opererr.New(
		tb.Str(groupPath).Str(word).Str(" has a name that @ cannot reference").String(),
		"Start with a letter or digit. Use only ASCII letters, digits, hyphens and underscores.",
		tb.Reset().Str("rename ").Str(groupPath).Str(word).Str(" to <new-name>").String(),
	)
}

// NoneKeyError removes the entire entry because a key must name a member.
func NoneKeyError(list string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(list).Str(" cannot use none as a key").String(),
		"Each entry needs an address, a prefix or an address group.",
		tb.Reset().Str("delete ").Str(list).Str(" none").String(),
	)
}

// CheckLiteral checks a value at a shared address leaf. For a key the
// caller supplies the list path, without the key or the key leaf name.
func CheckLiteral(leaf, value string, siblings []string, key bool) error {
	network, hostBits, err := Classify(leaf, value)
	if err != nil {
		return err
	}
	// refuse-by-default: guards HostBitsError -- Classify succeeded and the address already matches its network.
	if !hostBits {
		return nil
	}
	if key {
		var tb textbuf.Buffer
		fix := tb.Str("rename ").Str(leaf).Byte(' ').Str(value).Str(" to ").Prefix(network).String()
		return hostBitsError(leaf, value, network, fix)
	}
	// Only a bad prefix needs the coverage check. A group may change
	// later, so only a literal sibling can make the correction redundant.
	prefixes := []netip.Prefix{network}
	for _, other := range siblings {
		if other == value {
			continue
		}
		if other == none {
			continue
		}
		if strings.HasPrefix(other, "@") {
			continue
		}
		prefix, otherHostBits, otherErr := Classify(leaf, other)
		if otherErr != nil {
			continue
		}
		if otherHostBits {
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	return HostBitsError(leaf, value, network, Covered(prefixes, 0))
}

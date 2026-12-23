package cmd

import (
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the text form of a ruleset shows the
// match on the kind of the input device in words.
// PREVENTS: a rule that shows as an unknown match.
func TestInputKindMatchReaders(t *testing.T) {
	m := firewall.MatchInputInterfaceKind{Kind: "vrf"}
	if got, want := formatMatch(m), "input interface kind vrf"; got != want {
		t.Errorf("formatMatch = %q, want %q", got, want)
	}
	if got, want := matchTypeName(m), "firewall.MatchInputInterfaceKind"; got != want {
		t.Errorf("matchTypeName = %q, want %q", got, want)
	}
}

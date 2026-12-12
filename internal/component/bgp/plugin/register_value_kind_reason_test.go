// Detail: register_limit_value_kinds.go — the AS number kinds' reason for a number past 32 bits
// Detail: register_rib_value_kinds.go — the exact prefix and path pattern kinds' reasons

package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// reasonCase is one value a kind's check refuses, the words its reason must
// hold, and the words it must not, the value as typed among them.
type reasonCase struct {
	kind    string
	value   string
	holds   []string
	lacks   []string
	verdict command.ValueVerdict
}

// VALIDATES: the BGP kinds whose producer knows what is wrong with a value
// give it as the check's reason: an AS number past 32 bits, a prefix with host
// bits set (naming the network that holds it), an address typed as an exact
// prefix, an end anchor out of place and an element that is no AS number in a
// path pattern; a malformed value's reason never holds the value as typed.
// PREVENTS: a refusal whose why only restates the kind's form, or one that
// echoes a malformed value through its reason.
func TestValueKindChecksGiveTheProducerReason(t *testing.T) {
	cases := []reasonCase{
		{kind: ValueKindASNumber, value: "4294967296", verdict: command.ValueMalformed,
			holds: []string{"larger than 4294967295"}, lacks: []string{"4294967296"}},
		{kind: ValueKindNonzeroASNumber, value: "99999999999", verdict: command.ValueMalformed,
			holds: []string{"larger than 4294967295"}, lacks: []string{"99999999999"}},
		{kind: ValueKindExactPrefix, value: "10.0.0.1/8", verdict: command.ValueMalformed,
			holds: []string{"host bits set", "10.0.0.0/8", "longest-match"}, lacks: []string{"10.0.0.1/8"}},
		{kind: ValueKindExactPrefix, value: "10.0.0.1", verdict: command.ValueMalformed,
			holds: []string{"no prefix length", "longest-match"}, lacks: []string{"10.0.0.1"}},
		{kind: ValueKindRIBPathPattern, value: "65001$$", verdict: command.ValueMalformed,
			holds: []string{"end anchor"}, lacks: []string{"65001$$", "65001"}},
		{kind: ValueKindRIBPathPattern, value: "peer-x", verdict: command.ValueMalformed,
			holds: []string{"invalid ASN"}, lacks: []string{"peer-x"}},
	}
	for _, tc := range cases {
		kind, registered := command.LookupValueKind(tc.kind)
		if !registered {
			t.Fatalf("kind %s is not registered", tc.kind)
		}
		canonical, verdict, reason := kind.Check(tc.value)
		if verdict != tc.verdict || canonical != "" {
			t.Errorf("%s Check(%q) = %q, %v; want %v", tc.kind, tc.value, canonical, verdict, tc.verdict)
		}
		for _, want := range tc.holds {
			if !strings.Contains(reason, want) {
				t.Errorf("%s Check(%q) reason %q, want it to hold %q", tc.kind, tc.value, reason, want)
			}
		}
		for _, banned := range tc.lacks {
			if strings.Contains(reason, banned) {
				t.Errorf("%s Check(%q) reason %q echoes %q", tc.kind, tc.value, reason, banned)
			}
		}
	}
}

// VALIDATES: a value whose refusal the kind's own sentence explains gives no
// reason, so the refusal keeps that sentence: a word that is no AS number, a
// prefix with no length, AS 0 (whose reservation the form names).
// PREVENTS: a reason invented where the producer has nothing more to say.
func TestValueKindChecksGiveNoReasonTheFormCovers(t *testing.T) {
	cases := []struct{ kind, value string }{
		{ValueKindASNumber, "sixty"},
		{ValueKindNonzeroASNumber, "0"},
		{ValueKindIPPrefix, "192.0.2.1"},
		{ValueKindAddressFamily, "ipv4"},
	}
	for _, tc := range cases {
		kind, registered := command.LookupValueKind(tc.kind)
		if !registered {
			t.Fatalf("kind %s is not registered", tc.kind)
		}
		if _, verdict, reason := kind.Check(tc.value); verdict == command.ValueAccepted || reason != "" {
			t.Errorf("%s Check(%q) = %v, reason %q; want refused with no reason", tc.kind, tc.value, verdict, reason)
		}
	}
}

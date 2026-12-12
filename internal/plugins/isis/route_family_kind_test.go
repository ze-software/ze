// Design: docs/architecture/api/commands.md -- per-command declarations: the value kind of `show isis route | limit family`
// Related: route_family_kind.go -- the kind under test
// Related: register.go -- the default selector and key kind it is declared with

package isis

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestISISRouteFamilyKindAcceptsHandlerSet pins that the isis-route-family
// kind accepts exactly the values `show isis route | limit family` accepted in
// its handler before the dispatcher judged it (show_views.go,
// parseISISRouteFamilyFilter: ipv4, ipv4/unicast, ipv4-unicast and the three
// IPv6 spellings, without regard to case or surrounding space), and nothing
// else, never a BGP address family name it did not take.
//
// VALIDATES: spec-cli-command-rationalization-families AC-13 for show isis route.
// PREVENTS: the move of the judgment widening or narrowing the accepted set.
func TestISISRouteFamilyKindAcceptsHandlerSet(t *testing.T) {
	kind, found := command.LookupValueKind(valueKindRouteFamily)
	if !found {
		t.Fatalf("value kind %s is not registered", valueKindRouteFamily)
	}
	accepted := []struct{ value, want string }{
		{"ipv4", "ipv4"}, {"IPv4", "ipv4"}, {"ipv4/unicast", "ipv4/unicast"}, {"ipv4-unicast", "ipv4-unicast"},
		{"ipv6", "ipv6"}, {" ipv6 ", "ipv6"}, {"IPV6/UNICAST", "ipv6/unicast"}, {"ipv6-unicast", "ipv6-unicast"},
	}
	for _, tc := range accepted {
		got, verdict, _ := kind.Check(tc.value)
		if verdict != command.ValueAccepted {
			t.Errorf("Check(%q) verdict = %v, want accepted", tc.value, verdict)
			continue
		}
		if got != tc.want {
			t.Errorf("Check(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
	for _, value := range []string{"ipv99", "ipv4/multicast", "l2vpn/evpn", "any", "", strings.Repeat("x", 300)} {
		if _, verdict, _ := kind.Check(value); verdict == command.ValueAccepted {
			t.Errorf("Check(%q) accepted, want refused", value)
		}
	}
	names := kind.Enumerate()
	if len(names) != len(routeFamilySpellings) {
		t.Fatalf("Enumerate() = %v, want the %d spellings of routeFamilySpellings", names, len(routeFamilySpellings))
	}
	for _, name := range names {
		if _, verdict, _ := kind.Check(name); verdict != command.ValueAccepted {
			t.Errorf("enumerated %q is refused by the check", name)
		}
	}
}

// TestISISRouteFamilyJudgedByDispatcher drives the real declarations of
// `show isis route` (its default selector `family`, its key typed
// isis-route-family) through command.CanonicalLine, the judgment every
// consumer reads before the command runs.
//
// VALIDATES: AC-9 (one word after the command is the default key's value) and
// AC-11 (`show isis route | limit family ipv4/unicast` is accepted, never
// judged by the BGP address family) for show isis route.
// PREVENTS: a word after `show isis route` reaching the handler, or a bad
// family answered with no rows.
func TestISISRouteFamilyJudgedByDispatcher(t *testing.T) {
	registerISISPipesForTest(t)

	rewritten := map[string]string{
		"show isis route ipv6":                        "show isis route | limit family ipv6",
		"show isis route IPv4/Unicast":                "show isis route | limit family ipv4/unicast",
		"show isis route | limit family ipv4/unicast": "show isis route | limit family ipv4/unicast",
		"show isis route | limit family ipv6":         "show isis route | limit family ipv6",
		"show isis route | summary":                   "show isis route | summary",
	}
	for input, want := range rewritten {
		got, err := command.CanonicalLine(input)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", input, got, want)
		}
	}

	for _, input := range []string{
		"show isis route | limit family ipv99",
		"show isis route ipv99",
		"show isis route ipv4 ipv6",
	} {
		_, err := command.CanonicalLine(input)
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Errorf("CanonicalLine(%q) = %v, want an operator refusal", input, err)
			continue
		}
		if refusal.Problem() == "" || refusal.Why() == "" || refusal.Fix() == "" {
			t.Errorf("CanonicalLine(%q) refusal %q lacks a problem, why or fix", input, refusal.Error())
		}
		if !strings.HasPrefix(refusal.Fix(), cmdShowRoute) {
			t.Errorf("CanonicalLine(%q) fix = %q, want a %s line", input, refusal.Fix(), cmdShowRoute)
		}
	}

	_, err := command.CanonicalLine("show isis route | limit family ipv99")
	if refusal, isRefusal := errors.AsType[*opererr.Error](err); isRefusal {
		for _, name := range routeFamilyNames() {
			if !strings.Contains(refusal.Why(), name) {
				t.Errorf("refusal why %q does not list %q", refusal.Why(), name)
			}
		}
		if refusal.Fix() != cmdShowRoute+" | limit family "+familyIPv6 {
			t.Errorf("refusal fix = %q, want %q", refusal.Fix(), cmdShowRoute+" | limit family "+familyIPv6)
		}
	}
}

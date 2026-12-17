// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: value_kind.go — refusedValueFix and nearestAccepted, the fix value of a refused typed value

package command

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testNearestColorKind is testColorKind with a Nearest that maps two foreign
// color words to the colors they mean, one word to nothing and one word to a
// color the check refuses. A value holding a comma is malformed.
func testNearestColorKind() ValueKind {
	kind := testColorKind()
	enumerated := kind.Check
	kind.Check = func(value string) (string, ValueVerdict, string) {
		if strings.Contains(value, ",") {
			return "", ValueMalformed, ""
		}
		return enumerated(value)
	}
	kind.Nearest = func(value string) string {
		switch strings.ToLower(value) {
		case "rouge":
			return "RED"
		case "vert":
			return "green"
		case "violet":
			return "purple"
		}
		return ""
	}
	return kind
}

// replaceValueKindForTest puts kind in place of the kind registered under its
// name for one test, and puts the registered one back when the test ends.
func replaceValueKindForTest(t *testing.T, kind ValueKind) {
	t.Helper()
	valueKinds.mu.Lock()
	previous, held := valueKinds.byName[kind.Name]
	valueKinds.byName[kind.Name] = kind
	valueKinds.mu.Unlock()
	t.Cleanup(func() {
		valueKinds.mu.Lock()
		defer valueKinds.mu.Unlock()
		if held {
			valueKinds.byName[kind.Name] = previous
			return
		}
		delete(valueKinds.byName, kind.Name)
	})
}

// VALIDATES: the fix of a refused value carries the value the kind's Nearest
// names for it, in the check's canonical spelling, while the value itself
// stays refused; the fix falls back to the kind's example when Nearest names
// nothing, when it names a value the check refuses, and for a malformed value,
// which is never echoed, so no fix is derived from it.
// PREVENTS: `| limit family ipv6` fixed by `| limit family ipv4/unicast`, a
// fix naming a value other than the one the operator clearly meant.
func TestJudgeKeyValueFixCarriesTheNearestValue(t *testing.T) {
	registerValueKindForTest(t, testNearestColorKind())
	widgetFilters(t)
	for value, want := range map[string]struct{ problem, fix string }{
		"rouge":  {"unknown color rouge", "show widget | limit color red"},
		"VERT":   {"unknown color VERT", "show widget | limit color green"},
		"blue":   {"unknown color blue", "show widget | limit color red"},
		"violet": {"unknown color violet", "show widget | limit color red"},
		"vert,":  {"invalid color in | limit color", "show widget | limit color red"},
	} {
		_, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "color", value)
		require.Equal(t, KeyValueRefused, verdict, "%q stays refused", value)
		require.NotNil(t, refusal, value)
		assert.Equal(t, want.problem, refusal.Problem(), value)
		assert.Equal(t, want.fix, refusal.Fix(), value)
	}
}

// VALIDATES: on a line that selects a protocol provider, the nearest value is
// the fix only when that provider answers it; a value the provider does not
// answer leaves the kind's example as the fix, and with no provider selected
// the nearest value is the fix whatever family it names.
// PREVENTS: a fix the line then refuses, such as `show rib ospf | limit
// family l2vpn/evpn` offered for `l2vpn` when OSPF answers no EVPN routes.
func TestNearestFixIsOneTheSelectedProviderAnswers(t *testing.T) {
	setUpMergedProviders(t)
	family, registered := LookupValueKind("address-family")
	require.True(t, registered)
	family.Nearest = func(value string) string {
		switch value {
		case "ipv6":
			return "ipv6/unicast"
		case "l2vpn":
			return "l2vpn/evpn"
		}
		return ""
	}
	replaceValueKindForTest(t, family)

	for input, want := range map[string]string{
		"show rib ospf | limit family ipv6":  "| limit family ipv6/unicast",
		"show rib ospf | limit family l2vpn": "| limit family ipv4/unicast",
		"show rib | limit family l2vpn":      "| limit family l2vpn/evpn",
	} {
		line, err := ReadDispatchLineWith(input, providerResolver)
		if err == nil {
			err = line.ResidualRefusal()
		}
		require.Error(t, err, input)
		text := err.Error()
		assert.Contains(t, text, "unknown address family", input)
		assert.Equal(t, 1, strings.Count(text, "fix: "), "one fix line: %s", text)
		assert.True(t, strings.HasSuffix(text, want), "%q: fix ending %q in %s", input, want, text)
	}
}

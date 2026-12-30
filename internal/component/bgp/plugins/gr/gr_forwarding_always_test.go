// Design: docs/guide/graceful-restart.md -- forwarding-state-always
// Related: gr_forwarding_always.go -- forwardStateFlags, refuseUnofferedForwardingAlways
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Forwarding State bit
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit

package gr

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	bothPhases = "short-lived { restart-time 120; }\n" +
		"long-lived { family { ipv4/unicast { stale-time 3600; } ipv6/unicast { stale-time 3600; } } }\n"
	longLivedAlone = "long-lived { family { ipv4/unicast { stale-time 3600; } ipv6/unicast { stale-time 3600; } } }\n"
	alwaysIPv4     = "forwarding-state-always [ ipv4/unicast ];\n"
)

// configuredValues answers the code 64 and code 71 payload of each peer in text.
func configuredValues(t *testing.T, text string) (code64, code71 map[string]string) {
	t.Helper()
	section := deliverBGPSection(t, text)
	require.NoError(t, refuseUncarriedGRSections(bgpSection(section)), "the configuration under test is accepted")
	code64, code71 = map[string]string{}, map[string]string{}
	for _, declared := range extractGRCapabilities(section) {
		require.Len(t, declared.Peers, 1)
		code64[declared.Peers[0]] = declared.Payload
	}
	for _, declared := range extractLLGRCapabilities(section) {
		require.Len(t, declared.Peers, 1)
		code71[declared.Peers[0]] = declared.Payload
	}
	return code64, code71
}

// Goal: the operator orders the Forwarding State bit of a family, and of no other.
// Method: read the two values Ze declares from the configuration text, before any
// restart is known.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (a) to (c). RFC 4724
// Section 4.1: "Unless allowed via configuration, the "Forwarding State" bit for an
// address family in the capability can be set only if the forwarding state has
// indeed been preserved for that address family during the restart."
// PREVENTS: the bit in one capability and not in the other, a bit for a family the
// operator did not name, and a setting that changes what Ze offers.
func TestForwardingStateAlwaysSetsBothCapabilities(t *testing.T) {
	session := []string{"ipv4/unicast", "ipv6/unicast"}
	for _, tc := range []struct {
		name, body, code64, code71 string
	}{
		{"both phases", bothPhases + alwaysIPv4, "0078" + "00010180" + "00020100", "00010180000e10" + "00020100000e10"},
		{"without the setting", bothPhases, "0078" + "00010100" + "00020100", "00010100000e10" + "00020100000e10"},
		{"long-lived alone", longLivedAlone + alwaysIPv4, "0000", "00010180000e10" + "00020100000e10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code64, code71 := configuredValues(t, grConfig(session, tc.body))
			assert.Equal(t, tc.code64, code64["peer1"], "code 64")
			assert.Equal(t, tc.code71, code71["peer1"], "code 71")
		})
	}
}

// Goal: the block of a peer replaces the block of its group, the setting included.
// Method: one group with the setting, one member with its own block without it and
// one member with none.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33, "Group and peer".
// PREVENTS: a peer that keeps a claim its own block no longer makes.
func TestForwardingStateAlwaysOfTheGroupIsReplaced(t *testing.T) {
	code64, code71 := configuredValues(t, "bgp {\n\tgroup core {\n"+
		"session { family { ipv4/unicast { } ipv6/unicast { } }\ncapability { graceful-restart {\n"+bothPhases+alwaysIPv4+"} } }\n"+
		"peer inherits { }\n"+
		"peer replaces { session { capability { graceful-restart {\n"+bothPhases+"} } } }\n"+
		"\t}\n}\n")
	assert.Equal(t, "00780001018000020100", code64["inherits"])
	assert.Equal(t, "00010180000e1000020100000e10", code71["inherits"])
	assert.Equal(t, "00780001010000020100", code64["replaces"])
	assert.Equal(t, "00010100000e1000020100000e10", code71["replaces"])
}

// Goal: Ze refuses the setting where it would do nothing, and says how to end that.
// Method: the check that `ze config validate`, a commit and the start share, over a
// family the session lacks and one that neither capability lists.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (d).
// PREVENTS: an operator who believes that the neighbors keep the routes of a family
// Ze does not offer.
func TestForwardingStateAlwaysRefusesUnofferedFamily(t *testing.T) {
	const (
		uncarried = "forwarding-state-always names ipv6/unicast, and the session does not carry it"
		unlisted  = "forwarding-state-always names ipv6/unicast, and neither capability lists it"
		leaf      = " session capability graceful-restart forwarding-state-always ipv6/unicast"
	)
	both := []string{"ipv4/unicast", "ipv6/unicast"}
	alwaysBoth := "forwarding-state-always [ ipv4/unicast ipv6/unicast ];\n"
	shortIPv4 := "short-lived { family { ipv4/unicast { } } }\n"
	longIPv4 := "long-lived { family { ipv4/unicast { stale-time 3600; } } }\n"
	group := func(remote, families, member string) string {
		return "bgp {\n\tgroup ix {\n" + remote + "session { family { " + families + " }\ncapability { graceful-restart {\n" +
			shortIPv4 + alwaysBoth + "} } }\n" + member + "\t}\n}\n"
	}
	for _, tc := range []struct {
		name, text, who, problem, fix string
	}{
		{"not in the session", grConfig([]string{"ipv4/unicast"}, "short-lived { }\n"+alwaysBoth), "peer peer1", uncarried, "delete bgp peer peer1" + leaf},
		{"narrowed out of code 64", grConfig(both, shortIPv4+alwaysBoth), "peer peer1", unlisted, "delete bgp peer peer1" + leaf},
		{"not in code 71, and no code 64", grConfig(both, longIPv4+alwaysBoth), "peer peer1", unlisted, "delete bgp peer peer1" + leaf},
		{
			"block of the group", group("", "ipv4/unicast { } ipv6/unicast { }", "peer member { }\n"),
			"peer member", unlisted, "delete bgp group ix" + leaf,
		},
		{
			"listen range", group("connection { remote { ip dynamic; connect false; range 192.0.2.0/24; } local { ip 127.0.0.1; accept true; } }\n", "ipv4/unicast { }", ""),
			"group ix", uncarried, "delete bgp group ix" + leaf,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseUncarriedGRSections(bgpSection(deliverBGPSection(t, tc.text)))
			require.Error(t, err)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "an operator error")
			assert.Contains(t, refusal.Problem(), tc.who+": ")
			assert.Contains(t, refusal.Problem(), tc.problem)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}

	accepted := grConfig(both, shortIPv4+"long-lived { family { ipv6/unicast { stale-time 60; } } }\n"+alwaysBoth)
	require.NoError(t, refuseUncarriedGRSections(bgpSection(deliverBGPSection(t, accepted))),
		"each family is in one of the two capabilities")
}

// Goal: the refusal never tells an operator to write what is there already.
// Method: read the reason for a block with a family list under short-lived, and for
// one with no short-lived.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (d), the text of the refusal.
// PREVENTS: "write short-lived" as advice to an operator whose short-lived has the
// family list that leaves the family out.
func TestForwardingStateAlwaysRefusalSaysHowToOfferTheFamily(t *testing.T) {
	const (
		write = "write short-lived, or name it under long-lived"
		add   = "add it to the family list of short-lived, or name it under long-lived"
	)
	always := "forwarding-state-always [ ipv4/unicast ipv6/unicast ];\n"
	for _, tc := range []struct{ name, body, says, not string }{
		{"short-lived with a family list", "short-lived { family { ipv4/unicast { } } }\n", add, write},
		{"no short-lived", "long-lived { family { ipv4/unicast { stale-time 3600; } } }\n", write, add},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := grConfig([]string{"ipv4/unicast", "ipv6/unicast"}, tc.body+always)
			refusal, ok := errors.AsType[*opererr.Error](refuseUncarriedGRSections(bgpSection(deliverBGPSection(t, text))))
			require.True(t, ok, "an operator error")
			assert.Contains(t, refusal.Why(), tc.says)
			assert.NotContains(t, refusal.Why(), tc.not)
		})
	}
}

// Goal: a peer of a network instance is judged, and named, with its instance.
// Method: the section Ze delivers for `network instance blue bgp`.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (d) in a network instance.
// PREVENTS: a fix that deletes the setting of a peer in the default instance.
func TestForwardingStateAlwaysRefusalNamesTheInstance(t *testing.T) {
	err := refuseUncarriedGRSections(limitSection("blue", map[string]any{"peer": map[string]any{"edge": map[string]any{
		"session": map[string]any{
			"family": map[string]any{"ipv4/unicast": map[string]any{}},
			"capability": map[string]any{"graceful-restart": map[string]any{
				"short-lived": map[string]any{}, "forwarding-state-always": "ipv6/unicast",
			}},
		},
	}}}))
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "an operator error")
	assert.Contains(t, refusal.Problem(), "network instance blue: peer edge: ")
	assert.Equal(t, "delete network instance blue bgp peer edge session capability graceful-restart forwarding-state-always ipv6/unicast", refusal.Fix())
}

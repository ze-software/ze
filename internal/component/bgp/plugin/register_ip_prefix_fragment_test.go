// Detail: register_rib_value_kinds.go -- BGP's leftover-word redirect for show bgp rib

package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// show bgp rib's `| limit` keys and its default selector of IP forms,
	// beside which this package registers the redirect.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"

	// The value kinds show bgp rib's keys and default selector share with
	// show rib (address-family, exact-prefix, route-prefix-text,
	// ip-prefix-fragment, route-protocol), which the system RIB registers.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
)

// kindIPPrefixFragment names the kind show bgp rib's default selector judges a
// prefix-text word by; the system RIB registers it.
const kindIPPrefixFragment = "ip-prefix-fragment"

// ribResolver resolves show bgp rib as the dispatcher does, with no leaf, so
// every word after it is judged by its default selector and its redirect.
func ribResolver(words []string) (command.CommandResolution, error) {
	if len(words) < 3 {
		return command.CommandResolution{}, nil
	}
	if !strings.EqualFold(strings.Join(words[:3], " "), ribCommandShow) {
		return command.CommandResolution{}, nil
	}
	return command.CommandResolution{Path: ribCommandShow, Consumed: 3, Known: true, HoldsArgDefs: true}, nil
}

// TestRIBLeftoverRedirect proves a word after show bgp rib that no IP form
// took is refused with the `| limit` key BGP's registered leftover-word
// redirect takes it as, read as the tail judgment reads it, and a mistyped IP
// form with no key; that the redirect names the kinds its entries are, in
// BGP's order; and that the IP prefix fragment kind carries no Belongs.
//
// VALIDATES: spec-show-rib-1-command-providers AC-6: every word -> key case
// the leftover-word fix of show bgp rib answers, each named key with its
// sentence, in its order: AS number, family, community, mistyped IP form,
// peer; and the line reading of R6 (`show bgp rib 10` is the prefix text, no
// leftover word).
// PREVENTS: a refusal whose fix names a key that does not take the word, a
// mistyped IP form read as a peer, or a second source of the fix beside the
// redirect.
func TestRIBLeftoverRedirect(t *testing.T) {
	entries, found := command.LeftoverRedirectForCommand(ribCommandShow)
	require.True(t, found, "BGP registers the redirect of show bgp rib")
	assert.Equal(t, []command.RedirectEntry{
		{Key: ribKeyASN, Kind: ValueKindASNumber, Why: whyWordIsASN},
		{Key: ribKeyFamily, Kind: valueKindAddressFamily, Why: whyWordIsFamily},
		{Key: ribKeyCommunity, Kind: ValueKindCommunity, Why: whyWordIsCommunity},
		{Kind: ValueKindMistypedIPForm},
		{Key: ribKeyPeer, Kind: ValueKindPeerSelection, Why: whyWordIsPeer},
	}, entries)
	fragment, registered := command.LookupValueKind(kindIPPrefixFragment)
	require.True(t, registered)
	assert.Nil(t, fragment.Belongs, "the fix comes from the redirect, never from the fragment kind")

	for _, tc := range []struct{ value, key, why string }{
		{"65000", ribKeyASN, whyWordIsASN},
		{"2001", ribKeyASN, whyWordIsASN},
		{"ipv4/unicast", ribKeyFamily, whyWordIsFamily},
		{"65000:100", ribKeyCommunity, whyWordIsCommunity},
		{"member-a", ribKeyPeer, whyWordIsPeer},
		{"as65001", ribKeyPeer, whyWordIsPeer},
		{"192.0.2.*", ribKeyPeer, whyWordIsPeer},
		{"fe80", ribKeyPeer, whyWordIsPeer},
		{"256.", "", ""},
		{"10.0.0.1/8", "", ""},
	} {
		line := ribCommandShow + " " + tc.value
		_, err := command.ReadDispatchLineWith(line, ribResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
		if tc.key == "" {
			assert.True(t, strings.HasPrefix(refusal.Fix(), ribCommandShow+" | limit longest-match "),
				"%q: a mistyped IP form names no key, the fix shows the address form: %s", line, refusal.Fix())
			assert.NotContains(t, refusal.Fix(), tc.value, "%q: a word no key took is not copied into the fix", line)
			continue
		}
		assert.Equal(t, ribCommandShow+" | limit "+tc.key+" "+tc.value, refusal.Fix(), "%q", line)
		assert.Contains(t, refusal.Why(), tc.why, "%q: a named key carries its sentence", line)
	}

	prefix, err := command.ReadDispatchLineWith(ribCommandShow+" 10", ribResolver)
	require.NoError(t, err, "the prefix choice takes 10 before any redirect entry is read")
	assert.Equal(t, ribCommandShow+" | limit prefix 10", prefix.Text())
}

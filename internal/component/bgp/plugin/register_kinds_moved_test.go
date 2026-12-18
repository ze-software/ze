// Detail: register_rib_value_kinds.go -- the bgp provider's leftover-word redirect, which names the kinds the system RIB registers

package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// kindsRegisteredBySysrib are the value kinds show rib's keys and selector
// and the bgp provider's redirect share. The system RIB registers each of
// them, and this package registers none: were both to register one, this test
// binary, which links both packages (register_rib_provider_redirect_test.go
// imports the system RIB), would panic at init with "registered twice".
var kindsRegisteredBySysrib = []string{
	"address-family", "route-protocol", "exact-prefix", "route-prefix-text", "ip-prefix-fragment",
}

// TestShowRIBBGPLeftoverRedirectAfterKindMove proves the bgp provider's
// leftover-word redirect on show rib bgp answers as before once the kinds it
// and show rib's selector name are registered by the system RIB: a peer name
// is fixed with `| limit peer`, an AS number with `| limit asn`, a registered
// family with `| limit family` (the entry that reaches the moved
// address-family check by name), and a mistyped IP form names no key.
//
// VALIDATES: spec-show-rib-3-sysrib AC-13: the order comes from BGP's
// registered redirect, not from the kind, whoever registers the kinds.
// PREVENTS: the kind move losing a fix, or a BGP copy of a moved kind kept so
// the redirect still finds it.
func TestShowRIBBGPLeftoverRedirectAfterKindMove(t *testing.T) {
	for _, name := range kindsRegisteredBySysrib {
		_, registered := command.LookupValueKind(name)
		require.True(t, registered, "the system RIB registers the kind %s", name)
	}
	for _, tc := range []struct{ line, fix string }{
		{providerLineShowRIBBGP + " member-a", providerLineShowRIBBGP + " | limit peer member-a"},
		{providerLineShowRIBBGP + " 65000", providerLineShowRIBBGP + " | limit asn 65000"},
		{providerLineShowRIBBGP + " ipv4/unicast", providerLineShowRIBBGP + " | limit family ipv4/unicast"},
	} {
		_, err := command.ReadDispatchLineWith(tc.line, showRIBResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", tc.line, err)
		assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
	}
	line := providerLineShowRIBBGP + " 256."
	_, err := command.ReadDispatchLineWith(line, showRIBResolver)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
	assert.True(t, strings.HasPrefix(refusal.Fix(), providerLineShowRIBBGP+" | limit longest-match "),
		"%q: a mistyped IP form names no key, the fix shows the address form: %s", line, refusal.Fix())
	assert.NotContains(t, refusal.Fix(), "256.", "%q: a word no key took is not copied into the fix", line)
}

// TestBGPKeysJudgedByMovedKinds proves the keys of show rib bgp that name a
// kind the system RIB registers are judged by it as before: an exact prefix
// is accepted as written, read as the canonical show rib line with no
// residual refusal, and the family short form stays refused with the
// canonical family as its fix.
//
// VALIDATES: spec-show-rib-3-sysrib AC-11, the BGP half: `| limit exact
// 10.0.0.0/24` still answers and `| limit family ipv4` is still refused
// (spec-show-rib-4-bgp-commands AC-5, D-3: on show rib bgp).
// PREVENTS: a BGP key left naming a kind no package registers after the move,
// which the dispatcher would refuse as a value it cannot judge.
func TestBGPKeysJudgedByMovedKinds(t *testing.T) {
	exact := providerLineShowRIBBGP + " | limit exact 10.0.0.0/24"
	line, err := command.ReadDispatchLineWith(exact, showRIBResolver)
	require.NoError(t, err, "%q", exact)
	require.NoError(t, line.ResidualRefusal(), "%q", exact)
	assert.Equal(t, "show rib | limit protocol bgp | limit exact 10.0.0.0/24", line.Text())

	short := providerLineShowRIBBGP + " | limit family ipv4"
	_, err = command.ReadDispatchLineWith(short, showRIBResolver)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", short, err)
	assert.Equal(t, providerLineShowRIBBGP+" | limit family ipv4/unicast", refusal.Fix())
}

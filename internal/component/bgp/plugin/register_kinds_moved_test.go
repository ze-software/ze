// Detail: register_rib_value_kinds.go -- BGP's leftover-word redirect, which names the kinds the system RIB registers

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

// kindsRegisteredBySysrib are the value kinds show bgp rib's keys and default
// selector share with show rib. The system RIB registers each of them, and
// this package registers none: were both to register one, this test binary,
// which links both packages (register_ip_prefix_fragment_test.go imports the
// system RIB), would panic at init with "registered twice".
var kindsRegisteredBySysrib = []string{
	"address-family", "route-protocol", "exact-prefix", "route-prefix-text", "ip-prefix-fragment",
}

// TestShowBGPRibLeftoverRedirectAfterKindMove proves BGP's leftover-word
// redirect for show bgp rib answers as before once the kinds it and the
// command's default selector name are registered by the system RIB: a peer
// name is fixed with `| limit peer`, an AS number with `| limit asn`, a
// registered family with `| limit family` (the entry that reaches the moved
// address-family check by name), and a mistyped IP form names no key.
//
// VALIDATES: spec-show-rib-3-sysrib AC-13: the order comes from BGP's
// registered redirect, not from the kind, whoever registers the kinds.
// PREVENTS: the kind move losing a fix, or a BGP copy of a moved kind kept so
// the redirect still finds it.
func TestShowBGPRibLeftoverRedirectAfterKindMove(t *testing.T) {
	for _, name := range kindsRegisteredBySysrib {
		_, registered := command.LookupValueKind(name)
		require.True(t, registered, "the system RIB registers the kind %s", name)
	}
	for _, tc := range []struct{ line, fix string }{
		{ribCommandShow + " member-a", ribCommandShow + " | limit peer member-a"},
		{ribCommandShow + " 65000", ribCommandShow + " | limit asn 65000"},
		{ribCommandShow + " ipv4/unicast", ribCommandShow + " | limit family ipv4/unicast"},
	} {
		_, err := command.ReadDispatchLineWith(tc.line, ribResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", tc.line, err)
		assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
	}
	line := ribCommandShow + " 256."
	_, err := command.ReadDispatchLineWith(line, ribResolver)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
	assert.True(t, strings.HasPrefix(refusal.Fix(), ribCommandShow+" | limit longest-match "),
		"%q: a mistyped IP form names no key, the fix shows the address form: %s", line, refusal.Fix())
	assert.NotContains(t, refusal.Fix(), "256.", "%q: a word no key took is not copied into the fix", line)
}

// TestBGPKeysJudgedByMovedKinds proves show bgp rib's keys that name a kind
// the system RIB registers are judged by it as before: an exact prefix is
// accepted as written, and the family short form stays refused with the
// canonical family as its fix.
//
// VALIDATES: spec-show-rib-3-sysrib AC-11, the BGP half: `| limit exact
// 10.0.0.0/24` still answers and `| limit family ipv4` is still refused.
// PREVENTS: a BGP key left naming a kind no package registers after the move,
// which the dispatcher would refuse as a value it cannot judge.
func TestBGPKeysJudgedByMovedKinds(t *testing.T) {
	exact := ribCommandShow + " | limit exact 10.0.0.0/24"
	line, err := command.ReadDispatchLineWith(exact, ribResolver)
	require.NoError(t, err, "%q", exact)
	assert.Equal(t, exact, line.Text())

	short := ribCommandShow + " | limit family ipv4"
	_, err = command.ReadDispatchLineWith(short, ribResolver)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", short, err)
	assert.Equal(t, ribCommandShow+" | limit family ipv4/unicast", refusal.Fix())
}

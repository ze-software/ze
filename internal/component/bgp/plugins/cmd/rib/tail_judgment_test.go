// Detail: show_rib_provider.go -- the typed | limit keys of the bgp provider of show rib

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit` keys of show rib bgp name.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	// The redistribution protocol bgp, the protocol the bgp provider of show
	// rib answers for (ribProviderProtocol). show rib's selector and its
	// `| limit protocol` key take only a name the redistribution registry
	// holds (the route-protocol kind), and BGP registers bgp there from this
	// package, never from the provider's: without it every show rib bgp line
	// of this binary is refused as a protocol nothing registered.
	_ "github.com/ze-software/ze/internal/component/bgp/redistribute"
	"github.com/ze-software/ze/internal/component/command"

	// The value kinds the keys and default selector of show rib bgp share
	// with show rib (address-family, exact-prefix, route-prefix-text,
	// ip-prefix-fragment, route-protocol), which the system RIB registers.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// tailTestProtocol is a redistribution protocol this test binary registers, so
// the route-protocol kind holds a name whatever else is linked.
const tailTestProtocol = "cmdribtailtest"

var _ = redistevents.RegisterProtocol(tailTestProtocol, redistevents.NoDrain("cmd/rib tail judgment test fixture"))

// canonicalRefusal judges line and answers the operator refusal it must get.
func canonicalRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	_, err := command.CanonicalLine(line)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "%q: want an operator refusal, got %v", line, err)
	return refusal
}

// TestShowRIBBGPLimitValuesAreTyped proves every `| limit` key of the line
// that selects BGP on show rib names a value kind the dispatcher judges with,
// so an unregistered family or protocol and a malformed exact prefix are
// refused before the line is forwarded, never answered with no rows (AC-11,
// AC-13).
//
// VALIDATES: the family, protocol and exact keys are judged by their kinds,
// with the problem, why and fix those kinds word, and an accepted value
// reaches the line in its canonical spelling, `show rib | limit protocol bgp`
// for the shorthand `show rib bgp`; a malformed peer selector is refused, and
// the prefix key takes partial text.
// PREVENTS: `show rib bgp | limit family ipv4` answering no rows, and the RIB
// judging a value a second time.
func TestShowRIBBGPLimitValuesAreTyped(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(ribProviderCommand))

	refusal := canonicalRefusal(t, "show rib bgp | limit family ipv4")
	assert.Equal(t, "unknown address family ipv4", refusal.Problem())
	assert.Equal(t, "show rib bgp | limit family ipv4/unicast", refusal.Fix())

	refusal = canonicalRefusal(t, "show rib | limit protocol foo")
	assert.Equal(t, "unknown RIB protocol foo", refusal.Problem())
	assert.Contains(t, refusal.Why(), tailTestProtocol, "the why lists the registered protocols")

	refusal = canonicalRefusal(t, "show rib bgp | limit exact 10.0.0.1/8")
	assert.Equal(t, "invalid exact prefix in | limit exact", refusal.Problem())
	assert.Equal(t, "show rib bgp | limit exact 192.0.2.0/24", refusal.Fix())

	for _, tc := range []struct{ line, canonical string }{
		{"show rib bgp | limit family IPv4/Unicast", "show rib | limit protocol bgp | limit family ipv4/unicast"},
		{"show rib | limit protocol " + tailTestProtocol, "show rib | limit protocol " + tailTestProtocol},
		{"show rib bgp | limit covering 192.0.2.1", "show rib | limit protocol bgp | limit covering 192.0.2.1"},
		{"show rib bgp | limit longest-match 192.0.2.1", "show rib | limit protocol bgp | limit longest-match 192.0.2.1"},
		{"show rib bgp | limit path ^64501,64502$", "show rib | limit protocol bgp | limit path ^64501,64502$"},
		{"show rib bgp | limit community 65000:100", "show rib | limit protocol bgp | limit community 65000:100"},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
	}

	_, err := command.CanonicalLine("show rib bgp | limit covering fe80::1%eth0")
	require.Error(t, err, "covering takes an address with no zone")

	// The RIB read `| limit peer` with selector.ParseDefault, which took a
	// selector selector.Parse refuses as a peer name no peer carries, so it
	// answered no rows. The peer-selection kind refuses it (AC-13 exception).
	for _, line := range []string{
		"show rib bgp | limit peer !*",
		"show rib bgp | limit peer 192.0.2.1,,192.0.2.2",
		"show rib bgp | limit peer !192.0.2.1,192.0.2.2",
	} {
		canonicalRefusal(t, line) //nolint:errcheck // the helper requires the operator refusal itself
	}
	for _, tc := range []struct{ line, canonical string }{
		{"show rib bgp | limit peer edge1", "show rib | limit protocol bgp | limit peer edge1"},
		{"show rib bgp | limit peer as64501", "show rib | limit protocol bgp | limit peer as64501"},
		{"show rib bgp | limit peer 192.0.2.*", "show rib | limit protocol bgp | limit peer 192.0.2.*"},
		{"show rib bgp | limit peer !192.0.2.1", "show rib | limit protocol bgp | limit peer !192.0.2.1"},
		{"show rib bgp | limit prefix 10.0.", "show rib | limit protocol bgp | limit prefix 10.0."},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
	}
}

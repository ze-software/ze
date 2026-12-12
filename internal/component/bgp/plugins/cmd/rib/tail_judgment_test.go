// Detail: rib.go -- registerTailJudgment and the typed `| limit` keys of show bgp rib

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit` keys of show bgp rib name.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// tailTestProtocol is a redistribution protocol this test binary registers, so
// the route-protocol kind holds a name whatever else is linked.
const tailTestProtocol = "cmdribtailtest"

var _ = redistevents.RegisterProtocol(tailTestProtocol, redistevents.NoDrain("cmd/rib tail judgment test fixture"))

// recordRibPaths records show bgp rib and its child as the dispatcher does
// when it registers them, so command.CanonicalLine knows both.
func recordRibPaths(t *testing.T) {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(cmdRibShow))
	require.NoError(t, command.RegisterCommandPath(cmdRibRPF))
}

// canonicalRefusal judges line and answers the operator refusal it must get.
func canonicalRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	_, err := command.CanonicalLine(line)
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "%q: want an operator refusal, got %v", line, err)
	return refusal
}

// TestShowBGPRIBTailIsJudgedByTheDispatcher proves the words typed after
// show bgp rib are judged by the declarations registerTailJudgment and
// registerPipeFilters make, before any handler runs: a lone view word runs as
// its view, one word that is an IP form is an address (`| limit longest-match`), a
// prefix (`| limit exact`) or the start of one (`| limit prefix`), any other
// word is refused with the `| limit` key it was meant for, each retired
// spelling is refused with the fix forwardRibRoutes gave before, the old scope
// words `in` and `out` are refused with the views that replaced them, and two
// words get the generic refusal. The handler no longer reads a word (AC-9,
// AC-11).
//
// VALIDATES: the IP-only default selector (commands.md, the 2026-12-12 row),
// its refusal and fix, the view words, the retired spellings with their typed
// `protocol <protocol>` placeholder, the `in` and `out` spellings winning over
// the default selector, and the generic refusal.
// PREVENTS: a word after show bgp rib reaching forwardRibRoutes, a peer name
// read as prefix text that answers no rows, a typed word no check accepted
// being copied into a fix, or `show bgp rib in` answering no rows.
func TestShowBGPRIBTailIsJudgedByTheDispatcher(t *testing.T) {
	recordRibPaths(t)

	t.Run("a lone view word runs as its view", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp rib status", "show bgp rib | status"},
			{"show bgp rib best", "show bgp rib | best"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("one word is an IP form: address, prefix or the start of one", func(t *testing.T) {
		// commands.md, the 2026-12-12 row: an address runs as its longest
		// match, a prefix as that prefix exactly, and the start of a
		// prefix as the prefix text, in that order.
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp rib 10.1.1.1", "show bgp rib | limit longest-match 10.1.1.1"},
			{"show bgp rib 2001:db8::1", "show bgp rib | limit longest-match 2001:db8::1"},
			{"show bgp rib 10.0.0.0/8", "show bgp rib | limit exact 10.0.0.0/8"},
			{"show bgp rib 192.0.2.0/24", "show bgp rib | limit exact 192.0.2.0/24"},
			{"show bgp rib 2001:db8::/32", "show bgp rib | limit exact 2001:db8::/32"},
			{"show bgp rib 10.0.", "show bgp rib | limit prefix 10.0."},
			{"show bgp rib 10.0", "show bgp rib | limit prefix 10.0"},
			{"show bgp rib 10", "show bgp rib | limit prefix 10"},
			{"show bgp rib 10.0.0.0/2", "show bgp rib | limit prefix 10.0.0.0/2"},
			{"show bgp rib 2001:db8:", "show bgp rib | limit prefix 2001:db8:"},
			{"show bgp rib FE80:", "show bgp rib | limit prefix fe80:"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("any other word is refused with the key it was meant for", func(t *testing.T) {
		for _, tc := range []struct{ line, fix, why string }{
			{"show bgp rib member-a", "show bgp rib | limit peer member-a", "| limit peer selects"},
			{"show bgp rib 192.0.2.*", "show bgp rib | limit peer 192.0.2.*", "| limit peer selects"},
			{"show bgp rib as65001", "show bgp rib | limit peer as65001", "| limit peer selects"},
			{"show bgp rib fe80", "show bgp rib | limit peer fe80", "with at least one colon"},
			{"show bgp rib 65000", "show bgp rib | limit asn 65000", "| limit asn selects"},
			{"show bgp rib 2001", "show bgp rib | limit asn 2001", "| limit asn selects"},
			{"show bgp rib ipv4/unicast", "show bgp rib | limit family ipv4/unicast", "| limit family"},
			{"show bgp rib 65000:100", "show bgp rib | limit community 65000:100", "| limit community"},
			// A mistyped IP form names no other key: the fix shows the
			// address form, and the why the IP forms.
			{"show bgp rib 256.", "show bgp rib | limit longest-match", "IPv4 octets from 0 to 255"},
			{"show bgp rib 10.0.0.1/8", "show bgp rib | limit longest-match", "a mask only after a whole address"},
		} {
			refusal := canonicalRefusal(t, tc.line)
			assert.Contains(t, refusal.Problem(), tc.line, "%q: the problem quotes the line", tc.line)
			assert.Contains(t, refusal.Fix(), tc.fix, "%q", tc.line)
			assert.Contains(t, refusal.Why(), tc.why, "%q", tc.line)
		}
		assert.NotContains(t, canonicalRefusal(t, "show bgp rib 256.").Fix(), "256.",
			"a word no key's type accepted is not copied into the fix")
	})

	t.Run("the explicit pipe form keeps every key", func(t *testing.T) {
		// The default word takes only IP forms; `| limit prefix` typed in
		// full stays the text filter, and the refused words reach their keys.
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp rib | limit prefix foo", "show bgp rib | limit prefix foo"},
			{"show bgp rib | limit peer member-a", "show bgp rib | limit peer member-a"},
			{"show bgp rib | limit asn 65000", "show bgp rib | limit asn 65000"},
			{"show bgp rib | limit asn 1.10", "show bgp rib | limit asn 65546"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
		refusal := canonicalRefusal(t, "show bgp rib | limit asn as65000")
		assert.Contains(t, refusal.Problem(), "| limit asn", "an AS number is typed without as")
	})

	t.Run("the child command wins its word", func(t *testing.T) {
		canonical, err := command.CanonicalLine("show bgp rib rpf")
		require.NoError(t, err)
		assert.Equal(t, "show bgp rib rpf", canonical)
	})

	t.Run("retired spellings keep their fix", func(t *testing.T) {
		// A word the typed `protocol <proto>` pattern's kind refused meets the
		// any-word pattern, whose why is followed by what that kind expected
		// (commands.md, the Arguments step of the dispatcher).
		protocolKind, registered := command.LookupValueKind(valueKindRouteProtocol)
		require.True(t, registered, "the route-protocol kind is registered")
		whyRefusedProtocol := whyRetiredProtocol + "; " + command.KindWhy(protocolKind)
		require.Contains(t, whyRefusedProtocol, tailTestProtocol, "the kind's why names the registered protocols")
		for _, tc := range []struct{ line, why, fix string }{
			{"show bgp rib best status", whyRetiredBestStatus, "show bgp rib | best | status"},
			{"show bgp rib protocol", whyRetiredProtocol, "show bgp rib | limit protocol <proto>"},
			{"show bgp rib protocol " + tailTestProtocol, whyRetiredProtocol, "show bgp rib | limit protocol " + tailTestProtocol},
			{"show bgp rib protocol foo", whyRefusedProtocol, "show bgp rib | limit protocol <proto>"},
			{"show bgp rib commands", whyRetiredHelp, `show command help "show bgp rib"`},
			{"show bgp rib events", whyRetiredHelp, `show command help "show bgp rib"`},
			{"show bgp rib help", whyRetiredHelp, `show command help "show bgp rib"`},
			// The old scope words: the retired spelling wins over the default
			// selector, which would refuse them as words that are not IP
			// forms, and names the view that replaced it.
			{"show bgp rib in", whyRetiredIn, "show bgp rib | received"},
			{"show bgp rib IN", whyRetiredIn, "show bgp rib | received"},
			{"show bgp rib in | count", whyRetiredIn, "show bgp rib | received"},
			{"show bgp rib out", whyRetiredOut, "show bgp rib | advertised"},
			{"show bgp rib out | count", whyRetiredOut, "show bgp rib | advertised"},
		} {
			refusal := canonicalRefusal(t, tc.line)
			assert.Equal(t, tc.why, refusal.Why(), "%q", tc.line)
			assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
		}
		assert.Equal(t, `"show bgp rib in" is a retired spelling`, canonicalRefusal(t, "show bgp rib in").Problem())
		assert.Equal(t, `"show bgp rib out" is a retired spelling`, canonicalRefusal(t, "show bgp rib out").Problem())
		assert.NotContains(t, canonicalRefusal(t, "show bgp rib protocol foo").Fix(), "foo",
			"a protocol the route-protocol kind refuses is not copied into the fix")
	})

	t.Run("two words get the generic refusal", func(t *testing.T) {
		refusal := canonicalRefusal(t, "show bgp rib foo bar")
		assert.NotContains(t, refusal.Problem(), "is retired")
		assert.Contains(t, refusal.Fix(), "| limit", "the fix names the pipe form")
	})
}

// TestShowBGPRIBLimitValuesAreTyped proves every `| limit` key of show bgp
// rib names a value kind the dispatcher judges with, so an unregistered family
// or protocol and a malformed exact prefix are refused before the line is
// forwarded, never answered with no rows (AC-11, AC-13).
//
// VALIDATES: the family, protocol and exact keys are judged by their kinds,
// with the problem, why and fix those kinds word, and an accepted value
// reaches the line in its canonical spelling; a malformed peer selector is
// refused, and the prefix key takes partial text.
// PREVENTS: `show bgp rib | limit family ipv4` answering no rows, and the RIB
// judging a value a second time.
func TestShowBGPRIBLimitValuesAreTyped(t *testing.T) {
	recordRibPaths(t)

	refusal := canonicalRefusal(t, "show bgp rib | limit family ipv4")
	assert.Equal(t, "unknown BGP family ipv4", refusal.Problem())
	assert.Equal(t, "show bgp rib | limit family ipv4/unicast", refusal.Fix())

	refusal = canonicalRefusal(t, "show bgp rib | limit protocol foo")
	assert.Equal(t, "unknown RIB protocol foo", refusal.Problem())
	assert.Contains(t, refusal.Why(), tailTestProtocol, "the why lists the registered protocols")

	refusal = canonicalRefusal(t, "show bgp rib | limit exact 10.0.0.1/8")
	assert.Equal(t, "invalid exact prefix in | limit exact", refusal.Problem())
	assert.Equal(t, "show bgp rib | limit exact 192.0.2.0/24", refusal.Fix())

	for _, tc := range []struct{ line, canonical string }{
		{"show bgp rib | limit family IPv4/Unicast", "show bgp rib | limit family ipv4/unicast"},
		{"show bgp rib | limit protocol " + tailTestProtocol, "show bgp rib | limit protocol " + tailTestProtocol},
		{"show bgp rib | limit covering 192.0.2.1", "show bgp rib | limit covering 192.0.2.1"},
		{"show bgp rib | limit longest-match 192.0.2.1", "show bgp rib | limit longest-match 192.0.2.1"},
		{"show bgp rib | limit path ^64501,64502$", "show bgp rib | limit path ^64501,64502$"},
		{"show bgp rib | limit community 65000:100", "show bgp rib | limit community 65000:100"},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
	}

	_, err := command.CanonicalLine("show bgp rib | limit covering fe80::1%eth0")
	require.Error(t, err, "covering takes an address with no zone")

	// The RIB read `| limit peer` with selector.ParseDefault, which took a
	// selector selector.Parse refuses as a peer name no peer carries, so it
	// answered no rows. The peer-selection kind refuses it (AC-13 exception).
	for _, line := range []string{
		"show bgp rib | limit peer !*",
		"show bgp rib | limit peer 192.0.2.1,,192.0.2.2",
		"show bgp rib | limit peer !192.0.2.1,192.0.2.2",
	} {
		canonicalRefusal(t, line) //nolint:errcheck // the helper requires the operator refusal itself; its text is not what this case judges
	}
	for _, tc := range []struct{ line, canonical string }{
		{"show bgp rib | limit peer edge1", "show bgp rib | limit peer edge1"},
		{"show bgp rib | limit peer as64501", "show bgp rib | limit peer as64501"},
		{"show bgp rib | limit peer 192.0.2.*", "show bgp rib | limit peer 192.0.2.*"},
		{"show bgp rib | limit peer !192.0.2.1", "show bgp rib | limit peer !192.0.2.1"},
		{"show bgp rib | limit prefix 10.0.", "show bgp rib | limit prefix 10.0."},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
	}
}

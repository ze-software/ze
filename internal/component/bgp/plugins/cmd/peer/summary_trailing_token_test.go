// Detail: selector_refusal.go -- the refusal of a peer selector that selects no peer
// Detail: summary.go -- handleBgpOverview, which reads pipes only

package peer

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// showBgpDispatcher answers `show bgp` the way the daemon does: Dispatch reads
// the line through command.ReadDispatchLine, which judges the words typed after
// the command (command.CanonicalLine) before the handler runs. Registering the
// command records its path, so the judgment knows `show bgp`.
func showBgpDispatcher(t *testing.T) (*pluginserver.Dispatcher, *pluginserver.CommandContext) {
	t.Helper()

	reactor := &mockReactor{
		peers: []plugin.PeerInfo{{
			Address:            netip.MustParseAddr("192.0.2.1"),
			PeerAS:             rpc.RemoteASOf(65001),
			State:              plugin.PeerStateEstablished,
			NegotiatedFamilies: []family.Family{family.IPv4Unicast},
		}},
		stats: plugin.ReactorStats{PeerCount: 1},
	}
	d := pluginserver.NewDispatcher()
	if err := d.Register("show bgp", handleBgpOverview, "BGP overview"); err != nil {
		t.Fatal(err)
	}
	return d, newTestContext(reactor)
}

// dispatchRefused dispatches line and answers the operator refusal it must
// get, with no answer data.
func dispatchRefused(t *testing.T, d *pluginserver.Dispatcher, ctx *pluginserver.CommandContext, line string) *opererr.Error {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
	require.NotNil(t, resp, "%q", line)
	assert.Equal(t, plugin.StatusError, resp.Status, "%q", line)
	assert.Nil(t, resp.Data, "%q: a refused line answers no data", line)
	return refusal
}

// leftoverFix is the fix of the leftover-word refusal of `show bgp`: the
// `| limit peer` form with the peer-selection kind's example value
// (command.writeLimitUsage).
const leftoverFix = "show bgp | limit peer 192.0.2.1"

// assertUnmatchedPeer fails the test unless err is the refusal `show bgp`
// gives a peer selector that selects no peer the caller may see
// (unmatchedSelectorResponse), for word, with fix as its fix. One word typed
// after `show bgp`, a former spelling included, is the value of the default
// key `peer` and gets the refusal its pipe form `| limit peer <word>` gets.
func assertUnmatchedPeer(t *testing.T, err error, word, fix string) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", word, err)
	assert.Equal(t, "no BGP peer matches "+strconv.Quote(word), refusal.Problem())
	assert.Equal(t, fix, refusal.Fix(), "%q", word)
	assert.NotContains(t, refusal.Error(), "retired", "%q: a former spelling gets the ordinary refusal", word)
}

// assertLeftoverWords fails the test unless err is the leftover-word refusal
// of line: two or more words typed after `show bgp`, a former spelling
// included, are never the default selector's value, and the refusal names
// them (command.CanonicalLine).
func assertLeftoverWords(t *testing.T, err error, line string) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
	words := strings.TrimPrefix(line, cmdBgp+" ")
	assert.Equal(t, strconv.Quote(line)+" holds the words "+words+", which show bgp does not take", refusal.Problem())
	assert.Equal(t, leftoverFix, refusal.Fix(), "%q", line)
	assert.NotContains(t, refusal.Error(), "retired", "%q: a former spelling gets the ordinary refusal", line)
}

// overviewPeerCount dispatches line, which must answer, and counts its peer rows.
//
// The answer is read as the JSON document the caller receives: a line with a
// pipe stage, the rewritten pipe form of a shorthand included, answers the
// document its chain produced (plugin.RawJSON), and a bare line answers the
// handler's plugin.Map, so both are read through plugin.ResponseJSON. The
// document must be an object holding a `peers` list of objects.
func overviewPeerCount(t *testing.T, d *pluginserver.Dispatcher, ctx *pluginserver.CommandContext, line string) int {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	require.NoError(t, err, "%q", line)
	require.NotNil(t, resp, "%q", line)
	require.Equal(t, plugin.StatusDone, resp.Status, "%q", line)
	document, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err, "%q", line)
	var answer map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(document), &answer), "%q: answer %s is not an object", line, document)
	peersJSON, found := answer["peers"]
	require.True(t, found, "%q: answer %s has no peers", line, document)
	var peers []map[string]any
	require.NoError(t, json.Unmarshal(peersJSON, &peers), "%q: peers %s is not a list of objects", line, peersJSON)
	return len(peers)
}

// TestShowBgpTailIsJudgedByTheDispatcher drives the operator's own text
// through the dispatcher, which judges every word typed after `show bgp` now
// that the handler reads pipes only (AC-9, AC-10, AC-11).
//
// VALIDATES: a former spelling of `show bgp` gets the ordinary answer of the
// words it holds (no backwards compatibility,
// docs/architecture/api/commands.md, Design decisions, 2026-12-13): one word
// is the default `peer` key's value and is refused as its pipe form is when no
// visible peer holds it, and two or more words get the leftover-word refusal,
// with no `| limit family` fix made up; a word the default `peer` key's kind
// refuses gets the leftover-word refusal; a name no visible peer holds is
// refused, as its pipe form is; a lone view word runs as its view; and a
// `| limit family` value is judged by the address-family kind.
// PREVENTS: `show bgp ipv4 rubbish` answering the ipv4 summary (a different
// question's answer, plan/journal/silent-fall-through.md, 2026-08-21), a
// former spelling recognised and answered with the spelling that replaced it,
// and a short form accepted as a family.
func TestShowBgpTailIsJudgedByTheDispatcher(t *testing.T) {
	d, ctx := showBgpDispatcher(t)

	t.Run("a former spelling gets the ordinary answer", func(t *testing.T) {
		// One word is the default peer key's value: the line runs as its pipe
		// form and gets its refusal, so the error is the pipe form's, word for
		// word. The tail is judged before the pipe chain, so a view after it
		// changes nothing.
		for _, tc := range []struct{ line, word, piped string }{
			{"show bgp ipv4", "ipv4", "show bgp | limit peer ipv4"},
			{"show bgp IPv6", "IPv6", "show bgp | limit peer IPv6"},
			{"show bgp l2vpn", "l2vpn", "show bgp | limit peer l2vpn"},
			{"show bgp ipv4/unicast", "ipv4/unicast", "show bgp | limit peer ipv4/unicast"},
			{"show bgp family", "family", "show bgp | limit peer family"},
			{"show bgp peer", "peer", "show bgp | limit peer peer"},
			{"show bgp health", "health", "show bgp | limit peer health"},
			{"show bgp adj-rib-in", "adj-rib-in", "show bgp | limit peer adj-rib-in"},
			{"show bgp ipv4 | capabilities", "ipv4", "show bgp | limit peer ipv4 | capabilities"},
			{"show bgp ipv4 | summary", "ipv4", "show bgp | limit peer ipv4 | summary"},
		} {
			short := dispatchRefused(t, d, ctx, tc.line)
			assertUnmatchedPeer(t, short, tc.word, "show bgp | limit peer 192.0.2.1")
			piped := dispatchRefused(t, d, ctx, tc.piped)
			assert.Equal(t, piped.Error(), short.Error(), "%q is refused as its pipe form %q", tc.line, tc.piped)
		}
		// Two or more words are never the default selector's value.
		for _, line := range []string{
			"show bgp ipv4 unicast",
			"show bgp family ipv4",
			"show bgp family ipv6/unicast",
			"show bgp family ipv4 unicast",
			"show bgp family ipv4 foo",
			"show bgp family foo",
			"show bgp summary ipv4",
			"show bgp summary ipv6 unicast",
			"show bgp summary foo",
			"show bgp peer 192.0.2.1",
			"show bgp peer history",
			"show bgp peer 192.0.2.1 history",
			"show bgp peer 192.0.2.1 rib",
			"show bgp adj-rib-in status",
			"show bgp adj-rib-in pre-policy",
		} {
			assertLeftoverWords(t, dispatchRefused(t, d, ctx, line), line)
		}
	})

	t.Run("a word no spelling takes is refused", func(t *testing.T) {
		for _, line := range []string{
			"show bgp ipv4 rubbish",
			"show bgp health foo",
			"show bgp foo bar",
			"show bgp peer a b c",
			"show bgp adj-rib-in status foo",
		} {
			refusal := dispatchRefused(t, d, ctx, line)
			assert.Contains(t, refusal.Problem(), "does not take", "%q", line)
			assert.NotContains(t, refusal.Fix(), "| limit family", "%q: the generic fix names no family", line)
		}
		refusal := dispatchRefused(t, d, ctx, "show bgp ipv4 rubbish")
		assert.Contains(t, refusal.Problem(), "show bgp ipv4 rubbish", "the refusal names the path typed")
		assert.NotContains(t, refusal.Problem(), "invalid family", "the family was valid; the word after it was not")
	})

	t.Run("an oversized word is bounded in the message", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, "show bgp ipv4 "+strings.Repeat("z", 4096))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want an operator refusal, got %v", err)
		assert.Less(t, len(refusal.Problem()), 256, "operator input must not reach the problem unbounded")
		assert.NotContains(t, resp.Error, strings.Repeat("z", 65), "a word is echoed at most 64 runes")
	})

	t.Run("a word the peer selector refuses is refused with its form", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, "show bgp 192.0.2.1,foo")
		assert.Contains(t, refusal.Problem(), "does not take")
		assert.Contains(t, refusal.Why(), "A peer selector is")
	})

	t.Run("one word is the default peer key's value", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp edge1", "show bgp | limit peer edge1"},
			{"show bgp 192.0.2.1", "show bgp | limit peer 192.0.2.1"},
			{"show bgp nonsense", "show bgp | limit peer nonsense"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
		assert.Equal(t, overviewPeerCount(t, d, ctx, "show bgp | limit peer 192.0.2.1"), overviewPeerCount(t, d, ctx, "show bgp 192.0.2.1"),
			"a selected peer answers as its pipe form")
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp 192.0.2.1"))
		for _, word := range []string{"nonsense", "edge1"} {
			short := dispatchRefused(t, d, ctx, "show bgp "+word)
			piped := dispatchRefused(t, d, ctx, "show bgp | limit peer "+word)
			assert.Equal(t, piped.Error(), short.Error(), "%q is refused as its pipe form", word)
			assert.Equal(t, "no BGP peer matches "+strconv.Quote(word), short.Problem())
			assert.Contains(t, short.Why(), "The peers you may see are 192.0.2.1")
			assert.Equal(t, "show bgp | limit peer 192.0.2.1", short.Fix())
		}
	})

	t.Run("a lone view word runs as its view", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp summary", "show bgp | summary"},
			{"show bgp history", "show bgp | history"},
			{"show bgp peers", "show bgp | peers"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("a limit family value is judged by the address-family kind", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, "show bgp | limit family ipv4")
		assert.Equal(t, "unknown BGP family ipv4", refusal.Problem())
		assert.Contains(t, refusal.Why(), "Registered address families are ")
		assert.Contains(t, refusal.Why(), "ipv4/unicast")
		assert.Equal(t, "show bgp | limit family ipv4/unicast", refusal.Fix())

		refusal = dispatchRefused(t, d, ctx, "show bgp | limit family "+strings.Repeat("a", 40))
		assert.Equal(t, "invalid BGP family in | limit family", refusal.Problem())
		assert.Equal(t, "show bgp | limit family ipv4/unicast", refusal.Fix())

		canonical, err := command.CanonicalLine("show bgp | limit family IPv4/Unicast")
		require.NoError(t, err)
		assert.Equal(t, "show bgp | limit family ipv4/unicast", canonical, "the handler gets the registered name")
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp | limit family IPv4/Unicast"))
	})

	t.Run("the bare command still answers", func(t *testing.T) {
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp"))
	})
}

// Detail: selector_refusal.go -- the refusal of a peer selector that selects no peer
// Detail: summary.go -- handleBgpOverview, which reads pipes only

package peer

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// showBgpDispatcher answers `show bgp peer` the way the daemon does: Dispatch reads
// the line through command.ReadDispatchLine, which judges the words typed after
// the command (command.CanonicalLine) before the handler runs. Registering the
// command records its path, so the judgment knows `show bgp peer`.
func showBgpDispatcher(t *testing.T) (*plugindispatch.Dispatcher, *plugindispatch.CommandContext) {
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
	d := plugindispatch.NewDispatcher()
	if err := d.Register(cmdBgp, handleBgpOverview, "BGP data"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register(cmdBgpPeer, handleBgpPeers, "BGP peers"); err != nil {
		t.Fatal(err)
	}
	return d, newTestContext(reactor)
}

// dispatchRefused dispatches line and answers the operator refusal it must
// get, with no answer data.
func dispatchRefused(t *testing.T, d *plugindispatch.Dispatcher, ctx *plugindispatch.CommandContext, line string) *opererr.Error {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
	require.NotNil(t, resp, "%q", line)
	assert.Equal(t, plugin.StatusError, resp.Status, "%q", line)
	assert.Nil(t, resp.Data, "%q: a refused line answers no data", line)
	return refusal
}

// leftoverFix is the fix of the leftover-word refusal of `show bgp peer`: the
// `| limit name` form with the peer-name kind's example value
// (command.writeLimitUsage).
const leftoverFix = "show bgp peer | limit name edge1"

// assertUnmatchedPeer fails the test unless err is the refusal `show bgp peer`
// gives a peer selector that selects no peer the caller may see
// (unmatchedSelectorResponse), for word, with fix as its fix. One word typed
// after `show bgp peer`, a former spelling included, is the value of the default
// key `name` and gets the refusal its pipe form `| limit name <word>` gets.
func assertUnmatchedPeer(t *testing.T, err error, word, fix string) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", word, err)
	assert.Equal(t, "no BGP peer matches "+strconv.Quote(word), refusal.Problem())
	assert.Equal(t, fix, refusal.Fix(), "%q", word)
	assert.NotContains(t, refusal.Error(), "retired", "%q: a former spelling gets the ordinary refusal", word)
}

// assertLeftoverWords fails the test unless err is the leftover-word refusal
// of line: two or more words typed after `show bgp peer`, a former spelling
// included, are never the default selector's value, and the refusal names
// them (command.CanonicalLine).
func assertLeftoverWords(t *testing.T, err error, line string) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
	words := strings.TrimPrefix(line, cmdBgpPeer+" ")
	assert.Equal(t, strconv.Quote(line)+" holds the words "+words+", which "+cmdBgpPeer+" does not take", refusal.Problem())
	assert.Equal(t, leftoverFix, refusal.Fix(), "%q", line)
	assert.NotContains(t, refusal.Error(), "retired", "%q: a former spelling gets the ordinary refusal", line)
}

// overviewPeerCount dispatches line, which must answer, and counts its peer rows.
//
// The answer is read as the JSON document the caller receives: a line with a
// pipe stage, the rewritten pipe form of a shorthand included, answers the
// document its chain produced (plugin.RawJSON), and a bare line answers the
// handler's row list, so both are read through plugin.ResponseJSON. The
// document must be the list of peer row objects, bare or wrapped with its pipe
// metadata (pipeAnswerRows).
func overviewPeerCount(t *testing.T, d *plugindispatch.Dispatcher, ctx *plugindispatch.CommandContext, line string) int {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	require.NoError(t, err, "%q", line)
	require.NotNil(t, resp, "%q", line)
	require.Equal(t, plugin.StatusDone, resp.Status, "%q", line)
	document, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err, "%q", line)
	// `show bgp peer` answers the list of peer rows itself, under "data" beside
	// the pipe metadata when its chain records any.
	return len(pipeAnswerRows(t, []byte(document)))
}

// TestShowBgpTailIsJudgedByTheDispatcher drives the operator's own text
// through the dispatcher, which judges every word typed after `show bgp peer` now
// that the handler reads pipes only (AC-9, AC-10, AC-11).
//
// VALIDATES: a former spelling of `show bgp peer` gets the ordinary answer of the
// words it holds (no backwards compatibility,
// docs/architecture/api/commands.md, Design decisions, 2026-12-13): one word
// is the default `name` key's value and is refused as its pipe form is when no
// visible peer holds it, and two or more words get the leftover-word refusal,
// with no `| limit family` fix made up; a word the default `name` key's kind
// refuses gets the leftover-word refusal; a name no visible peer holds is
// refused, as its pipe form is; a lone view word runs as its view; and a
// `| limit family` value is judged by the address-family kind.
// PREVENTS: `show bgp ipv4 rubbish` answering the ipv4 summary (a different
// question's answer, plan/journal/silent-fall-through.md, 2026-08-21), a
// former spelling recognized and answered with the spelling that replaced it,
// and a short form accepted as a family.
func TestShowBgpTailIsJudgedByTheDispatcher(t *testing.T) {
	d, ctx := showBgpDispatcher(t)

	t.Run("a former spelling gets the ordinary answer", func(t *testing.T) {
		// One word is the default name key's value: the line runs as its pipe
		// form and gets its refusal, so the error is the pipe form's, word for
		// word. The tail is judged before the pipe chain, so a view after it
		// changes nothing.
		for _, tc := range []struct{ line, word, piped string }{
			{"show bgp peer ipv4", "ipv4", "show bgp peer | limit name ipv4"},
			{"show bgp peer IPv6", "IPv6", "show bgp peer | limit name IPv6"},
			{"show bgp peer l2vpn", "l2vpn", "show bgp peer | limit name l2vpn"},
			{"show bgp peer ipv4/unicast", "ipv4/unicast", "show bgp peer | limit name ipv4/unicast"},
			{"show bgp peer family", "family", "show bgp peer | limit name family"},
			{"show bgp peer peer", "peer", "show bgp peer | limit name peer"},
			{"show bgp peer health", "health", "show bgp peer | limit name health"},
			{"show bgp peer adj-rib-in", "adj-rib-in", "show bgp peer | limit name adj-rib-in"},
			{"show bgp peer ipv4 | capabilities", "ipv4", "show bgp peer | limit name ipv4 | capabilities"},
			{"show bgp peer ipv4 | summary", "ipv4", "show bgp peer | limit name ipv4 | summary"},
		} {
			short := dispatchRefused(t, d, ctx, tc.line)
			assertUnmatchedPeer(t, short, tc.word, "show bgp peer | limit ip 192.0.2.1")
			piped := dispatchRefused(t, d, ctx, tc.piped)
			assert.Equal(t, piped.Error(), short.Error(), "%q is refused as its pipe form %q", tc.line, tc.piped)
		}
		// Two or more words are never the default selector's value.
		for _, line := range []string{
			"show bgp peer ipv4 unicast",
			"show bgp peer family ipv4",
			"show bgp peer family ipv6/unicast",
			"show bgp peer family ipv4 unicast",
			"show bgp peer family ipv4 foo",
			"show bgp peer family foo",
			"show bgp peer summary ipv4",
			"show bgp peer summary ipv6 unicast",
			"show bgp peer summary foo",
			"show bgp peer peer 192.0.2.1",
			"show bgp peer peer history",
			"show bgp peer peer 192.0.2.1 history",
			"show bgp peer peer 192.0.2.1 rib",
			"show bgp peer adj-rib-in status",
			"show bgp peer adj-rib-in pre-policy",
		} {
			assertLeftoverWords(t, dispatchRefused(t, d, ctx, line), line)
		}
	})

	t.Run("a word no spelling takes is refused", func(t *testing.T) {
		for _, line := range []string{
			"show bgp peer ipv4 rubbish",
			"show bgp peer health foo",
			"show bgp peer foo bar",
			"show bgp peer peer a b c",
			"show bgp peer adj-rib-in status foo",
		} {
			refusal := dispatchRefused(t, d, ctx, line)
			assert.Contains(t, refusal.Problem(), "does not take", "%q", line)
			assert.NotContains(t, refusal.Fix(), "| limit family", "%q: the generic fix names no family", line)
		}
		refusal := dispatchRefused(t, d, ctx, "show bgp peer ipv4 rubbish")
		assert.Contains(t, refusal.Problem(), "show bgp peer ipv4 rubbish", "the refusal names the path typed")
		assert.NotContains(t, refusal.Problem(), "invalid family", "the family was valid; the word after it was not")
	})

	t.Run("an oversized word is bounded in the message", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, "show bgp peer ipv4 "+strings.Repeat("z", 4096))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want an operator refusal, got %v", err)
		assert.Less(t, len(refusal.Problem()), 256, "operator input must not reach the problem unbounded")
		assert.NotContains(t, resp.Error, strings.Repeat("z", 65), "a word is echoed at most 64 runes")
	})

	t.Run("a word the peer selector refuses is refused with its form", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, "show bgp peer 192.0.2.1,foo")
		assert.Contains(t, refusal.Problem(), "does not take")
		assert.Contains(t, refusal.Why(), "Use a configured name")
		assert.Contains(t, refusal.Why(), "Use a remote IP address, a comma-separated list of addresses")
		assert.Contains(t, refusal.Why(), "Use | limit asn 65001 for the remote AS.")
	})

	t.Run("one word selects a name or address", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show bgp peer edge1", "show bgp peer | limit name edge1"},
			{"show bgp peer 192.0.2.1", "show bgp peer | limit ip 192.0.2.1"},
			{"show bgp peer nonsense", "show bgp peer | limit name nonsense"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
		assert.Equal(t, overviewPeerCount(t, d, ctx, "show bgp peer | limit ip 192.0.2.1"), overviewPeerCount(t, d, ctx, "show bgp peer 192.0.2.1"),
			"a selected peer answers as its pipe form")
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer 192.0.2.1"))
		for _, word := range []string{"nonsense", "edge1"} {
			short := dispatchRefused(t, d, ctx, "show bgp peer "+word)
			piped := dispatchRefused(t, d, ctx, "show bgp peer | limit name "+word)
			assert.Equal(t, piped.Error(), short.Error(), "%q is refused as its pipe form", word)
			assert.Equal(t, "no BGP peer matches "+strconv.Quote(word), short.Problem())
			assert.Contains(t, short.Why(), "The peers you may see are 192.0.2.1")
			assert.Equal(t, "show bgp peer | limit ip 192.0.2.1", short.Fix())
		}
	})

	t.Run("a lone view word runs as its view", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			// `| summary` is declared on `show bgp`, not `show bgp peer`
			// (docs/architecture/api/commands.md, Design decisions, the
			// third 2026-12-14 row), so its word is the name key's value.
			{"show bgp peer summary", "show bgp peer | limit name summary"},
			{"show bgp peer history", "show bgp peer | history"},
			{"show bgp peer capabilities", "show bgp peer | capabilities"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("peers is no view of the peer subject", func(t *testing.T) {
		// The subject is the peer list, so `| peers` went with no former
		// spelling kept (docs/architecture/api/commands.md, Design decisions,
		// 2026-12-14): the lone word selects a name or address, as any
		// word that names no view is.
		canonical, err := command.CanonicalLine("show bgp peer peers")
		require.NoError(t, err)
		assert.Equal(t, "show bgp peer | limit name peers", canonical)
		short := dispatchRefused(t, d, ctx, "show bgp peer peers")
		assert.Equal(t, "no BGP peer matches "+strconv.Quote("peers"), short.Problem())
		resp, err := d.Dispatch(ctx, "show bgp peer | peers")
		require.Error(t, err, "`| peers` is an operator the command no longer declares")
		if resp != nil {
			assert.Nil(t, resp.Data, "a refused line answers no data")
		}
	})

	t.Run("a limit family value is judged by the address-family kind", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, "show bgp peer | limit family ipv4")
		assert.Equal(t, "unknown address family ipv4", refusal.Problem())
		assert.Contains(t, refusal.Why(), "Registered address families are ")
		assert.Contains(t, refusal.Why(), "ipv4/unicast")
		assert.Equal(t, "show bgp peer | limit family ipv4/unicast", refusal.Fix())

		refusal = dispatchRefused(t, d, ctx, "show bgp peer | limit family "+strings.Repeat("a", 40))
		assert.Equal(t, "invalid address family in | limit family", refusal.Problem())
		assert.Equal(t, "show bgp peer | limit family ipv4/unicast", refusal.Fix())

		canonical, err := command.CanonicalLine("show bgp peer | limit family IPv4/Unicast")
		require.NoError(t, err)
		assert.Equal(t, "show bgp peer | limit family ipv4/unicast", canonical, "the handler gets the registered name")
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer | limit family IPv4/Unicast"))
	})

	t.Run("the bare command still answers", func(t *testing.T) {
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer"))
	})
}

// TestShowBgpIsABranchAndShowBgpPeerTakesThePeer holds the 2026-12-14 shape
// of docs/architecture/api/commands.md, Design decisions: the peers are their
// own subject, `show bgp peer`, and `show bgp` is a branch whose words are only
// its child subjects.
//
// VALIDATES: one word after `show bgp peer` is the peer selector and answers
// as its pipe form; a word typed directly after `show bgp` is never read as a
// peer: it names no child subject and `show bgp` takes no word, so the
// dispatcher refuses it as the leftover word of a command, with no
// `| limit name` rewrite and no handler run; and `show bgp` typed alone answers the whole BGP data, every
// configured peer's row under `peers` (the second 2026-12-14 row: bare
// `show bgp` never refuses, nor lists its children in place of its data).
// PREVENTS: a peer selected by a word typed directly after `show bgp`, and a
// peer name competing with a child subject of `show bgp`.
func TestShowBgpIsABranchAndShowBgpPeerTakesThePeer(t *testing.T) {
	d, ctx := showBgpDispatcher(t)

	t.Run("show bgp peer edge1 selects the peer", func(t *testing.T) {
		canonical, err := command.CanonicalLine("show bgp peer edge1")
		require.NoError(t, err)
		assert.Equal(t, "show bgp peer | limit name edge1", canonical)
		assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer 192.0.2.1"))
		assert.Equal(t, overviewPeerCount(t, d, ctx, "show bgp peer | limit ip 192.0.2.1"),
			overviewPeerCount(t, d, ctx, "show bgp peer 192.0.2.1"), "the shorthand answers as its pipe form")
	})

	t.Run("show bgp edge1 is refused, never read as a peer", func(t *testing.T) {
		// The canonical reading refuses the word as the dispatcher does:
		// CanonicalLine answers a refused word with the operator error and no
		// line, so no default selector rewrites it into `| limit name`.
		canonical, err := command.CanonicalLine("show bgp edge1")
		canonRefusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "show bgp edge1: the canonical reading wants an operator refusal, got %v", err)
		assert.Empty(t, canonical, "a refused line answers no canonical line")
		assert.Equal(t, `"show bgp edge1" holds the word edge1, which show bgp does not take`, canonRefusal.Problem())
		assert.NotContains(t, canonRefusal.Error(), "limit ", "no default selector rewrites a word typed after show bgp")
		// Bare `show bgp` answers data, so the word is the ordinary leftover
		// word of a command, refused by the dispatcher before any handler runs,
		// and its fix never selects a peer.
		for _, word := range []string{"edge1", "192.0.2.1"} {
			line := cmdBgp + " " + word
			resp, err := d.Dispatch(ctx, line)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
			assert.Equal(t, strconv.Quote(line)+" holds the word "+word+", which "+cmdBgp+" does not take", refusal.Problem())
			assert.True(t, strings.HasPrefix(refusal.Fix(), cmdBgp+" | "), "%q: the fix is a pipe form of show bgp, got %q", line, refusal.Fix())
			assert.NotContains(t, refusal.Error(), "limit ", "%q: a word after show bgp is never read as a peer", line)
			if resp != nil {
				assert.Nil(t, resp.Data, "%q: a refused line answers no data", line)
			}
		}
	})

	t.Run("show bgp alone answers the whole BGP data", func(t *testing.T) {
		resp, err := d.Dispatch(ctx, cmdBgp)
		require.NoError(t, err, "show bgp alone answers data, never a refusal")
		require.Equal(t, plugin.StatusDone, resp.Status)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "show bgp alone answers the BGP data record, got %T", resp.Data)
		rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
		require.True(t, ok, "the BGP data record carries the peer rows under peers, got %T", data[fieldPeers])
		require.Len(t, rows, 1, "every configured peer's row")
		assert.Equal(t, "192.0.2.1", rows[0]["address"])
	})
}

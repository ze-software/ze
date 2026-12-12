// Detail: show_bgp_retired.go -- the retired spellings of `show bgp`, judged by the dispatcher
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

// assertRetiredSpelling fails the test unless err is the dispatcher's refusal
// of a declared retired spelling of `show bgp` (show_bgp_retired.go).
func assertRetiredSpelling(t *testing.T, err error) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want an operator refusal, got %v", err)
	assert.Contains(t, refusal.Problem(), "is a retired spelling")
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
// VALIDATES: each declared retired spelling answers its exact fix, a typed
// placeholder fills only a registered family and `*` copies no word; a word
// no pattern takes falls to the default `peer` key when its kind accepts it,
// else to the leftover-word refusal; a name no visible peer holds is refused,
// as its pipe form is; a lone view word runs as its view; and
// a `| limit family` value is judged by the address-family kind.
// PREVENTS: `show bgp ipv4 rubbish` answering the ipv4 summary (a different
// question's answer, plan/journal/silent-fall-through.md, 2026-08-21), a
// short form or a typo filled into a fix, and a short form accepted as a
// family.
func TestShowBgpTailIsJudgedByTheDispatcher(t *testing.T) {
	d, ctx := showBgpDispatcher(t)

	t.Run("a retired spelling answers its fix", func(t *testing.T) {
		cases := []struct{ line, fix string }{
			{"show bgp ipv4", "show bgp | limit family ipv4/unicast"},
			{"show bgp IPv6", "show bgp | limit family ipv6/unicast"},
			{"show bgp l2vpn", "show bgp | limit family l2vpn/evpn"},
			{"show bgp ipv4/unicast", "show bgp | limit family ipv4/unicast"},
			{"show bgp ipv4 unicast", "show bgp | limit family ipv4/unicast"},
			{"show bgp family", "show bgp | limit family <afi/safi>"},
			{"show bgp family ipv4", "show bgp | limit family ipv4/unicast"},
			{"show bgp family ipv6/unicast", "show bgp | limit family ipv6/unicast"},
			{"show bgp family ipv4 unicast", "show bgp | limit family ipv4/unicast"},
			{"show bgp family ipv4 foo", "show bgp | limit family <afi/safi>"},
			{"show bgp family foo", "show bgp | limit family <afi/safi>"},
			{"show bgp summary ipv4", "show bgp | limit family ipv4/unicast | summary"},
			{"show bgp summary ipv6 unicast", "show bgp | limit family ipv6/unicast | summary"},
			{"show bgp summary foo", "show bgp | summary"},
			{"show bgp peer", "show bgp"},
			{"show bgp peer 192.0.2.1", "show bgp"},
			{"show bgp peer history", "show bgp | history"},
			{"show bgp peer 192.0.2.1 history", "show bgp | history"},
			{"show bgp peer 192.0.2.1 rib", "show bgp rib | limit peer <sel>"},
			{"show bgp health", "show bgp | status"},
			{"show bgp adj-rib-in", "show bgp rib | adj-rib-in"},
			{"show bgp adj-rib-in status", "show bgp rib | adj-rib-in | status"},
			{"show bgp adj-rib-in pre-policy", "show bgp rib | pre-policy"},
			// The tail is judged before the pipe chain, so the retired spelling
			// is answered, not the pipe.
			{"show bgp ipv4 | capabilities", "show bgp | limit family ipv4/unicast"},
			{"show bgp ipv4 | summary", "show bgp | limit family ipv4/unicast"},
		}
		for _, tc := range cases {
			refusal := dispatchRefused(t, d, ctx, tc.line)
			assert.Contains(t, refusal.Problem(), "is a retired spelling", "%q", tc.line)
			assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
		}
		refusal := dispatchRefused(t, d, ctx, "show bgp health")
		assert.Equal(t, whyRetiredHealth, refusal.Why(), "the why is the declared sentence")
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

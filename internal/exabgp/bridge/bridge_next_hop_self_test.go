// Design: docs/architecture/exabgp-bridge.md -- IPv4 next-hop self on IPv6 neighbors.
// Related: bridge_command.go -- Translator.partitionIPv4NextHopSelf and route builders.
// Related: bridge_batch.go -- dispatchSelector, Net, BatchSelectors.
// Related: bridge_lines.go -- ScriptLines.Batch, setText, failSelectorLines.

package bridge

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	testPeerV4          = "192.0.2.1"
	testPeerV6A         = "2001:db8::1"
	testPeerV6B         = "2001:db8::2"
	testPeerV6C         = "2001:db8::3"
	testRIDA            = "192.0.2.99"
	testRIDB            = "192.0.2.100"
	testDoneLine        = "done\n"
	testAnnounceV4Self  = "announce route 10.0.0.0/24 next-hop self"
	testSendBGPPrefix   = "send bgp "
	testUpdateTextNHop  = " update text nhop "
	testNLRIAddV4Prefix = " nlri add 10.0.0.0/24"
	testNLRIDelV4Prefix = " nlri del 10.0.0.0/24"
	testNeighborPrefix  = "neighbor "
)

type nextHopSelfRunner struct {
	dispatched  []string
	flushed     []string
	dispatchErr map[string]error
	flushErr    map[string]error
}

func (r *nextHopSelfRunner) Dispatch(_ context.Context, command string) error {
	r.dispatched = append(r.dispatched, command)
	if err := r.dispatchErr[command]; err != nil {
		return err
	}
	return nil
}

func (r *nextHopSelfRunner) Flush(_ context.Context, selector string) error {
	r.flushed = append(r.flushed, selector)
	if err := r.flushErr[selector]; err != nil {
		return err
	}
	return nil
}

func (r *nextHopSelfRunner) Status(_ context.Context, _ bool) ([]byte, BatchAnswer) {
	return nil, BatchAnswer{}
}

func (r *nextHopSelfRunner) ShowNeighbor(_ context.Context, _ APIVersion, _ *ShowNeighborQuery) ([]byte, BatchAnswer) {
	return nil, BatchAnswer{}
}

func newNextHopSelfScriptLines(tr Translator) ScriptLines {
	var setting atomic.Uint32
	setting.Store(uint32(APIVersionAuto))
	ack := NewAckMode()
	var group Group
	return ScriptLines{
		Name:       "nhop-self-test",
		Log:        slogutil.DiscardLogger(),
		Translator: tr,
		API:        NewScriptVersion("nhop-self-test", slogutil.DiscardLogger(), EncoderText, &setting),
		Ack:        &ack,
		Group:      &group,
	}
}

// TestAnnounceSelfToIPv6NeighborSendsRouterID proves AC-12 across every route
// builder, mixed IPv4/IPv6 selectors, wildcard expansion, batch netting,
// per-partition flushing, single script answers, and the IPv6-route survivor.
//
// VALIDATES: IPv4 announcements with `next-hop self` rewrite `self` to each
// IPv6 peer's IPv4 router-id (keeping traditional `nlri add` for ipv4/unicast),
// partition mixed IPv4+IPv6 selectors with per-command selectors, flush every
// partition, emit exactly one answer per script line, net per partition, and
// leave IPv6 routes, withdrawals, and explicit next-hops untouched.
// PREVENTS: IPv4 `next-hop self` failing on IPv6 peers, duplicate script acks
// on split lines, missed per-partition flushes, or rewriting IPv6 routes.
func TestAnnounceSelfToIPv6NeighborSendsRouterID(t *testing.T) {
	ridA := netip.MustParseAddr(testRIDA)
	ridB := netip.MustParseAddr(testRIDB)
	peerV6A := netip.MustParseAddr(testPeerV6A)
	peerV6B := netip.MustParseAddr(testPeerV6B)
	peerV6C := netip.MustParseAddr(testPeerV6C)

	t.Run("a_single_ipv6_neighbor_traditional_nlri_add", func(t *testing.T) {
		tr := Translator{
			PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
		}
		got, err := tr.Line(testNeighborPrefix + testPeerV6A + " " + testAnnounceV4Self)
		require.NoError(t, err)
		require.Len(t, got.Commands, 1)
		assert.Equal(t,
			testSendBGPPrefix+testPeerV6A+testUpdateTextNHop+testRIDA+testNLRIAddV4Prefix,
			got.Commands[0].Text,
			"ipv4/unicast must stay on traditional nlri add, not mp ipv4/unicast")
		assert.Equal(t,
			testSendBGPPrefix+testPeerV6A+testUpdateTextNHop+testRIDA+testNLRIDelV4Prefix,
			got.Commands[0].Withdrawal)
		assert.Equal(t, testPeerV6A, got.Commands[0].Selector)
	})

	t.Run("b_mixed_ipv4_and_ipv6_v4_comma_and_v6_bracket_single_done", func(t *testing.T) {
		tr := Translator{
			PeerRouterIDs: map[netip.Addr]netip.Addr{
				peerV6A: ridA,
				peerV6B: ridA,
				peerV6C: ridB,
			},
		}
		cases := []struct {
			name         string
			line         string
			wantDispatch []string
			wantFlushed  []string
		}{
			{
				name: "v4 comma selector",
				line: testNeighborPrefix + testPeerV4 + ", " + testNeighborPrefix + testPeerV6A + " " + testAnnounceV4Self,
				wantDispatch: []string{
					testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix,
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix,
				},
				wantFlushed: []string{testPeerV4, testPeerV6A},
			},
			{
				name: "v6 bracket selector",
				line: "peer [" + testPeerV4 + ", " + testPeerV6A + "] " + testAnnounceV4Self,
				wantDispatch: []string{
					testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix,
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix,
				},
				wantFlushed: []string{testPeerV4, testPeerV6A},
			},
			{
				name: "shared and distinct router-ids grouped deterministically",
				line: "peer [" + testPeerV4 + ", " + testPeerV6A + ", " + testPeerV6C + ", " + testPeerV6B + "] " + testAnnounceV4Self,
				wantDispatch: []string{
					testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix,
					testSendBGPPrefix + testPeerV6A + "," + testPeerV6B + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix,
					testSendBGPPrefix + testPeerV6C + testUpdateTextNHop + testRIDB + testNLRIAddV4Prefix,
				},
				wantFlushed: []string{testPeerV4, testPeerV6A + "," + testPeerV6B, testPeerV6C},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				runner := &nextHopSelfRunner{}
				var out bytes.Buffer
				newNextHopSelfScriptLines(tr).Batch(context.Background(), runner, &out, []string{tc.line})
				assert.Equal(t, tc.wantDispatch, runner.dispatched)
				assert.Equal(t, tc.wantFlushed, runner.flushed)
				assert.Equal(t, testDoneLine, out.String(), "one script line must receive exactly one done")
			})
		}
	})

	t.Run("c_unscoped_with_peers_and_wildcard_peers", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			tr   Translator
		}{
			{
				name: "scoped Translator.Peers",
				tr: Translator{
					Peers:         []string{testPeerV4, testPeerV6A},
					PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
				},
			},
			{
				name: "unscoped Translator.WildcardPeers",
				tr: Translator{
					WildcardPeers: []string{testPeerV4, testPeerV6A},
					PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				runner := &nextHopSelfRunner{}
				var out bytes.Buffer
				newNextHopSelfScriptLines(tc.tr).Batch(context.Background(), runner, &out,
					[]string{testAnnounceV4Self})
				assert.Equal(t, []string{
					testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix,
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix,
				}, runner.dispatched)
				assert.Equal(t, []string{testPeerV4, testPeerV6A}, runner.flushed)
				assert.Equal(t, testDoneLine, out.String())
			})
		}

		// When WildcardPeers holds only IPv4 peers, the wildcard selector stays `*`.
		v4Only := Translator{
			WildcardPeers: []string{testPeerV4},
			PeerRouterIDs: map[netip.Addr]netip.Addr{netip.MustParseAddr(testPeerV4): ridA},
		}
		got, err := v4Only.Line(testAnnounceV4Self)
		require.NoError(t, err)
		require.Len(t, got.Commands, 1)
		assert.Equal(t, testSendBGPPrefix+bridgeEveryPeer+testUpdateTextNHop+nextHopSelfWord+testNLRIAddV4Prefix, got.Commands[0].Text)
		assert.Empty(t, got.Commands[0].Selector)
	})

	t.Run("d_other_ipv4_route_forms_and_untouched_withdraw_and_explicit_nhop", func(t *testing.T) {
		tr := Translator{
			PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
		}

		cases := []struct {
			name string
			line string
			want []string
		}{
			{
				name: "announce attributes ipv4",
				line: testNeighborPrefix + testPeerV4 + ", " + testNeighborPrefix + testPeerV6A + " announce attributes next-hop self nlri 10.0.0.0/24 10.0.1.0/24",
				want: []string{
					testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix + " 10.0.1.0/24",
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix + " 10.0.1.0/24",
				},
			},
			{
				name: "announce ipv4 multicast",
				line: testNeighborPrefix + testPeerV6A + " announce ipv4 multicast 239.1.1.0/24 next-hop self",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + " mp ipv4/multicast add 239.1.1.0/24",
				},
			},
			{
				name: "announce ipv4 mpls-vpn",
				line: testNeighborPrefix + testPeerV6A + " announce ipv4 mpls-vpn 10.0.0.0/24 next-hop self rd 65001:1 label 100",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + " rd 65001:1 label 100 mp ipv4/mpls-vpn add 10.0.0.0/24",
				},
			},
			{
				name: "announce braced flow route ipv4",
				line: testNeighborPrefix + testPeerV6A + " announce flow route { match { source 10.0.0.0/24; } then { next-hop self; redirect-to-nexthop-simpson; } }",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + " extended-community [redirect-to-nexthop-draft] mp ipv4/flow add source-ipv4 10.0.0.0/24",
				},
			},
			{
				name: "announce ipv4 flow flat",
				line: testNeighborPrefix + testPeerV6A + " announce ipv4 flow destination 10.0.0.0/24 next-hop self",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + " mp ipv4/flow add destination-ipv4 10.0.0.0/24",
				},
			},
			{
				name: "announce ipv4 sr-policy",
				line: testNeighborPrefix + testPeerV6A + " announce ipv4 sr-policy distinguisher 0 color 100 endpoint 10.0.0.1 next-hop self",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + " mp ipv4/sr-policy add distinguisher 0 color 100 endpoint 10.0.0.1",
				},
			},
			{
				name: "withdraw is not rewritten",
				line: testNeighborPrefix + testPeerV4 + ", " + testNeighborPrefix + testPeerV6A + " withdraw route 10.0.0.0/24 next-hop self",
				want: []string{
					testSendBGPPrefix + testPeerV4 + "," + testPeerV6A + testUpdateTextNHop + nextHopSelfWord + testNLRIDelV4Prefix,
				},
			},
			{
				name: "explicit next-hop is not rewritten",
				line: testNeighborPrefix + testPeerV6A + " announce route 10.0.0.0/24 next-hop 10.9.9.9",
				want: []string{
					testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + "10.9.9.9" + testNLRIAddV4Prefix,
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := tr.Line(tc.line)
				require.NoError(t, err)
				texts := make([]string, 0, len(got.Commands))
				for _, cmd := range got.Commands {
					texts = append(texts, cmd.Text)
				}
				assert.Equal(t, tc.want, texts)
			})
		}
	})

	t.Run("e_failure_on_split_command_or_partition_flush_emits_single_error", func(t *testing.T) {
		tr := Translator{
			PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
		}
		line := testNeighborPrefix + testPeerV4 + ", " + testNeighborPrefix + testPeerV6A + " " + testAnnounceV4Self

		// Failure on one split command yields exactly one WriteError answer (reason + error marker).
		cmdRunner := &nextHopSelfRunner{
			dispatchErr: map[string]error{
				testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix: errors.New("ipv6 peer down"),
			},
		}
		var cmdOut bytes.Buffer
		newNextHopSelfScriptLines(tr).Batch(context.Background(), cmdRunner, &cmdOut, []string{line})
		assert.Equal(t, "error: ipv6 peer down\nerror\n", cmdOut.String(),
			"split command failure must emit exactly one ExaBGP error answer")

		// Failure on both split commands still yields exactly one WriteError answer keeping the first error.
		bothRunner := &nextHopSelfRunner{
			dispatchErr: map[string]error{
				testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix: errors.New("ipv4 peer down"),
				testSendBGPPrefix + testPeerV6A + testUpdateTextNHop + testRIDA + testNLRIAddV4Prefix:       errors.New("ipv6 peer down"),
			},
		}
		var bothOut bytes.Buffer
		newNextHopSelfScriptLines(tr).Batch(context.Background(), bothRunner, &bothOut, []string{line})
		assert.Equal(t, "error: ipv4 peer down\nerror\n", bothOut.String(),
			"failures on both partitions must still emit exactly one ExaBGP error answer")

		// Failure on one partition flush yields exactly one WriteError answer.
		flushRunner := &nextHopSelfRunner{
			flushErr: map[string]error{
				testPeerV6A: errors.New("flush failed on ipv6 peer"),
			},
		}
		var flushOut bytes.Buffer
		newNextHopSelfScriptLines(tr).Batch(context.Background(), flushRunner, &flushOut, []string{line})
		assert.Equal(t, "error: flush failed on ipv6 peer\nerror\n", flushOut.String(),
			"partition flush failure must emit exactly one ExaBGP error answer")
	})

	t.Run("f_permitted_survivor_ipv6_route_never_rewritten", func(t *testing.T) {
		tr := Translator{
			PeerRouterIDs: map[netip.Addr]netip.Addr{
				netip.MustParseAddr(testPeerV4): ridA,
				peerV6A:                         ridA,
			},
		}
		for _, peer := range []string{testPeerV4, testPeerV6A} {
			got, err := tr.Line(testNeighborPrefix + peer + " announce route 2001:db8:1::/48 next-hop self")
			require.NoError(t, err)
			require.Len(t, got.Commands, 1)
			assert.Equal(t,
				testSendBGPPrefix+peer+testUpdateTextNHop+nextHopSelfWord+" mp ipv6/unicast add 2001:db8:1::/48",
				got.Commands[0].Text)
		}
	})

	t.Run("g_net_cancels_split_ipv6_announce_and_watchdog_split_uses_partition_selector", func(t *testing.T) {
		tr := Translator{
			WildcardPeers: []string{testPeerV4, testPeerV6A},
			PeerRouterIDs: map[netip.Addr]netip.Addr{peerV6A: ridA},
		}

		// Announce to both (split), then withdraw on the IPv6 peer alone.
		t1, err := tr.Line(testAnnounceV4Self)
		require.NoError(t, err)
		withdrawV6 := testNeighborPrefix + testPeerV6A + " withdraw route 10.0.0.0/24"
		t2, err := tr.Line(withdrawV6)
		require.NoError(t, err)

		batch := []BatchLine{
			{Text: testAnnounceV4Self, Translation: t1},
			{Text: withdrawV6, Translation: t2},
		}
		netted := Net(batch)
		assert.Equal(t, []string{
			testSendBGPPrefix + testPeerV6A + " update text" + testNLRIDelV4Prefix,
			testSendBGPPrefix + testPeerV4 + testUpdateTextNHop + nextHopSelfWord + testNLRIAddV4Prefix,
		}, dispatchedText(netted))
		assert.Equal(t, []string{testPeerV6A, testPeerV4}, BatchSelectors(batch, netted))

		// Watchdog route split across IPv4 and IPv6 builds one give command per partition.
		runner := &nextHopSelfRunner{}
		var out bytes.Buffer
		newNextHopSelfScriptLines(tr).Batch(context.Background(), runner, &out, []string{
			testAnnounceV4Self + " watchdog wd1",
		})
		require.Len(t, runner.dispatched, 2)
		assert.Contains(t, runner.dispatched[0], "selector "+testPeerV4+" ")
		assert.Contains(t, runner.dispatched[0], "nhop self")
		assert.Contains(t, runner.dispatched[1], "selector "+testPeerV6A+" ")
		assert.Contains(t, runner.dispatched[1], "nhop "+testRIDA)
		assert.Equal(t, testDoneLine, out.String())
	})
}

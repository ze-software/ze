package rib

import (
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestRIBDetailAddressShowsEveryPathOfLongestPrefix(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	fam := family.IPv4Unicast
	attrs := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)
	first := netip.MustParseAddr("192.0.2.1")
	second := netip.MustParseAddr("192.0.2.2")

	type peerFixture struct {
		owner   uint64
		connID  uint64
		msgID   uint64
		addr    netip.Addr
		peerASN uint32
		isIBGP  bool
		link    string
	}
	fixtures := []peerFixture{
		{owner: 1, connID: 7, msgID: 101, addr: first, peerASN: 65001, isIBGP: false, link: "external"},
		{owner: 2, connID: 8, msgID: 201, addr: second, peerASN: 65000, isIBGP: true, link: "internal"},
	}
	for _, f := range fixtures {
		in := storage.NewPeerRIB(f.addr.String())
		srcRef := storage.NewSourceReference(f.owner, f.connID, nil)
		r.insertPoolNLRIs(in, fam, []byte{16, 203, 0}, attrs, false, f.msgID, 0, f.owner, false, srcRef)
		r.insertPoolNLRIs(in, fam, []byte{24, 203, 0, 113}, attrs, false, f.msgID+1, 0, f.owner, false, srcRef)
		r.bgpPeers[f.owner] = in
		r.peerMeta[f.owner] = &peerMetadata{
			Address:        f.addr,
			ConnectionID:   f.connID,
			PeerASN:        f.peerASN,
			LocalASN:       65000,
			IsIBGP:         f.isIBGP,
			RemoteRouterID: binary.BigEndian.Uint32(f.addr.AsSlice()),
		}
	}

	pfx24 := netip.MustParsePrefix("203.0.113.0/24")
	// Advertise peer 1's path to peer 2 and peer 2's path to peer 1 so every
	// path of the longest covering prefix carries exact source-matched
	// advertised-peers provenance.
	r.ribOut.Set(2, fam, ribOutKey{Prefix: pfx24}, ribOutEntry{
		SourceOwner: 1, SourceConnectionID: 7, SourceMessageID: 102,
	})
	r.noteSentPathIDLocked(2, fam, 0)
	r.ribOut.Set(1, fam, ribOutKey{Prefix: pfx24}, ribOutEntry{
		SourceOwner: 2, SourceConnectionID: 8, SourceMessageID: 202,
	})
	r.noteSentPathIDLocked(1, fam, 0)
	r.reconcileBestPath(fam, []byte{24, 203, 0, 113})

	for _, tc := range []struct {
		name  string
		pipes []sdk.PipeOperation
	}{
		{
			name: "covering_recursive",
			pipes: []sdk.PipeOperation{
				{Name: filterLimit, Args: []string{rowKeyFamily, fam.String()}},
				{Name: filterLimit, Args: []string{filterCovering, "203.0.113.20"}},
				{Name: pipeOpRecursive},
			},
		},
		{
			name: "covering_depth_2",
			pipes: []sdk.PipeOperation{
				{Name: filterLimit, Args: []string{rowKeyFamily, fam.String()}},
				{Name: filterLimit, Args: []string{filterCovering, "203.0.113.20"}},
				{Name: pipeOpDepth, Args: []string{"2"}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := r.showPipeline("*", tc.pipes)
			var result struct {
				Routes []map[string]any `json:"routes"`
			}
			require.NoError(t, json.Unmarshal([]byte(anyToJSONStr(t, answer)), &result))

			// The path's own facts and its provenance sit under the row's
			// attributes (C-2 of spec-show-rib-5-bgp-rib).
			longestPaths := make(map[string]map[string]any)
			for _, row := range result.Routes {
				if row[rowKeyPrefix] == pfx24.String() {
					attributes, _ := row[rowKeyAttributes].(map[string]any)
					peer, _ := attributes[rowKeyPeer].(string)
					longestPaths[peer] = attributes
				}
			}
			require.Len(t, longestPaths, 2, "must include every path of longest covering prefix %s", pfx24)

			wantAdvTarget := map[string]string{
				first.String():  second.String(),
				second.String(): first.String(),
			}
			for _, f := range fixtures {
				row := longestPaths[f.addr.String()]
				require.NotNil(t, row, "missing path from peer %s", f.addr)
				assert.NotEmpty(t, row["attributes-changed-at"])
				assert.Equal(t, float64(f.owner), row["source-peer-owner"])
				assert.Equal(t, float64(f.connID), row["source-connection-id"])
				assert.Equal(t, f.addr.String(), row["source-router-id"])
				assert.Equal(t, f.link, row["peer-type"])

				advPeers, ok := row["advertised-peers"].([]any)
				require.True(t, ok, "expected advertised-peers for %s", f.addr)
				require.Len(t, advPeers, 1)
				advEntry, ok := advPeers[0].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, wantAdvTarget[f.addr.String()], advEntry["peer"])

				learned, ok := row["learned-best-path"].(map[string]any)
				require.True(t, ok, "expected learned-best-path for %s", f.addr)
				assert.Equal(t, pfx24.String(), learned["prefix"])
				cands, ok := learned["candidates"].([]any)
				require.True(t, ok)
				assert.Len(t, cands, 2)
			}
		})
	}
}

func TestRIBDetailAdvertisementsKeepReceivedPathIdentity(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	prefix := netip.MustParsePrefix("203.0.113.0/24")
	address := netip.MustParseAddr("192.0.2.10")
	r.peerMeta[3] = &peerMetadata{Address: address}
	sent := ribOutEntry{
		SourceOwner: 1, SourceConnectionID: 2, SourceMessageID: 4, SourcePolicyEpoch: 6,
		SourceAddPath: true, SourcePath: 0,
	}
	r.ribOut.Set(3, fam, ribOutKey{Prefix: prefix, PathID: 7}, sent)
	r.ribOut.Set(3, fam, ribOutKey{Prefix: prefix, PathID: 8}, sent)
	r.noteSentPathIDLocked(3, fam, 7)

	peers, paths := r.detailAdvertisements(fam, prefix)
	require.Equal(t, []detailAdvertisedPeer{{Peer: address.String(), Owner: 3}}, peers)
	require.Equal(t, map[detailSourcePath][]detailAdvertisedPeer{
		{owner: 1, connection: 2, message: 4, policyEpoch: 6, addPath: true, pathID: 0}: peers,
	}, paths)
}

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

func TestRIBDetailAddressShowsEveryPathOfLongestPrefix(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	attrs := concatBytes(testWireOriginIGP, testWireNextHop)
	first := netip.MustParseAddr("192.0.2.1")
	second := netip.MustParseAddr("192.0.2.2")
	for owner, address := range map[uint64]netip.Addr{1: first, 2: second} {
		in := storage.NewPeerRIB(address.String())
		in.Insert(fam, attrs, []byte{16, 203, 0})
		in.Insert(fam, attrs, []byte{24, 203, 0, 113})
		r.bgpPeers[owner] = in
		r.peerMeta[owner] = &peerMetadata{Address: address}
	}
	r.ribOut[2] = map[family.Family]map[ribOutKey]ribOutEntry{
		fam: {{Prefix: netip.MustParsePrefix("203.0.113.0/24")}: {}},
	}
	r.noteSentPathIDLocked(2, fam, 0)

	var result struct {
		Matches []struct {
			Prefix  string `json:"prefix"`
			Paths   int    `json:"path-count"`
			Targets []struct {
				Peer string `json:"peer"`
			} `json:"advertised-peers"`
		} `json:"matches"`
	}
	answer := r.showPipeline("*", ribPipe("family", fam.String(), "detail", "203.0.113.20"))
	require.NoError(t, json.Unmarshal([]byte(anyToJSONStr(t, answer)), &result))
	require.Len(t, result.Matches, 1)
	match := result.Matches[0]
	require.Equal(t, "203.0.113.0/24", match.Prefix)
	require.Equal(t, 2, match.Paths)
	require.Len(t, match.Targets, 1)
	require.Equal(t, second.String(), match.Targets[0].Peer)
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
	r.ribOut[3] = map[family.Family]map[ribOutKey]ribOutEntry{
		fam: {
			{Prefix: prefix, PathID: 7}: sent,
			{Prefix: prefix, PathID: 8}: sent,
		},
	}
	r.noteSentPathIDLocked(3, fam, 7)

	peers, paths := r.detailAdvertisements(fam, prefix)
	require.Equal(t, []detailAdvertisedPeer{{Peer: address.String(), Owner: 3}}, peers)
	require.Equal(t, map[detailSourcePath][]detailAdvertisedPeer{
		{owner: 1, connection: 2, message: 4, policyEpoch: 6, addPath: true, pathID: 0}: peers,
	}, paths)
}

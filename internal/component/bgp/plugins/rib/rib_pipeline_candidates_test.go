package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestCandidateRouteViewShowsAcceptedAndLocalPaths(t *testing.T) {
	r := newTestRIBManager(t)
	addr := netip.MustParseAddr("192.0.2.1")
	fam := family.IPv4Unicast
	nlri := []byte{24, 203, 0, 113}
	prefix := netip.MustParsePrefix("203.0.113.0/24")
	r.peerMeta[1] = &peerMetadata{Address: addr}
	r.peerNames[1] = "first"
	r.peerMeta[2] = &peerMetadata{Address: addr}
	r.peerNames[2] = "second"
	in := storage.NewPeerRIB(addr.String())
	in.Insert(fam, testWireOriginIGP, nlri)
	r.bgpPeers[1] = in
	origin := func(owner uint64) *originContribution {
		return &originContribution{input: rpc.OriginIntakeInput{
			Destination:   addr.String(),
			PeerOwner:     owner,
			OriginReceipt: owner,
			Route: rpc.OriginBuild{
				Family: fam.String(), KeyNLRI: nlri, Attributes: testWireOriginIGP,
			},
		}}
	}
	r.selectedDispatch = &selectedDispatch{
		origins: map[advertiseKey]map[originIdentity]map[originScope]*originContribution{
			{family: fam, prefix: prefix}: {
				{}: {
					{peer: addr, owner: 1}: origin(1),
					{peer: addr, owner: 2}: origin(2),
				},
			},
		},
	}

	var result struct {
		Routes []struct {
			Prefix     string `json:"prefix"`
			Attributes struct {
				Direction string `json:"direction"`
				Owner     uint64 `json:"origin-peer-owner"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	answer := r.showPipeline("first", ribPipe("candidates", "limit", "exact", prefix.String()))
	require.NoError(t, json.Unmarshal([]byte(anyToJSONStr(t, answer)), &result))
	require.Len(t, result.Routes, 2)
	require.Equal(t, "local", result.Routes[0].Attributes.Direction)
	require.Equal(t, uint64(1), result.Routes[0].Attributes.Owner)
	require.Equal(t, prefix.String(), result.Routes[0].Prefix)
	require.Equal(t, "received", result.Routes[1].Attributes.Direction)
}

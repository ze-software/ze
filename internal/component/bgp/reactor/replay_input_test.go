// Design: docs/architecture/core-design.md -- Policy Filter Chain: a replay runs export policy over the input it first read
package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// The route 10.0.0.0/24 as an eBGP peer of AS 65000 was first sent it: the
// originate gate read replayInputAttrs and a prepend member produced
// replaySentAttrs. Four-octet AS_PATH, NEXT_HOP 10.0.0.1.
var (
	replayInputPath  = []byte{0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe9}
	replaySentPath   = []byte{0x02, 0x03, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe9}
	replayInputAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe9,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	replaySentAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x0e, 0x02, 0x03, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe9,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
)

// replayBatch is a replay of one held IPv4 unicast route whose command
// restates the sent view, as bgp-rib's `update hex` does.
func replayBatch(t *testing.T) bgptypes.NLRIBatch {
	t.Helper()
	route, err := nlri.NewWireNLRI(family.IPv4Unicast, tenSlash24NLRI, false)
	if err != nil {
		t.Fatal(err)
	}
	return bgptypes.NLRIBatch{
		Family:           family.IPv4Unicast,
		NLRIs:            []nlri.NLRI{route},
		NextHop:          bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.1")),
		Wire:             attribute.NewAttributesWire(replaySentAttrs, bgpctx.APIContextID),
		Replay:           true,
		SentOwnerMessage: 7,
	}
}

// builtASPath builds batch toward an eBGP peer of local AS 65000 and answers
// the AS_PATH value of the UPDATE the originate gate would be handed.
func builtASPath(t *testing.T, batch bgptypes.NLRIBatch, asn4 bool) []byte {
	t.Helper()
	a := &reactorAPIAdapter{r: &Reactor{}}
	facts := announceFacts{nextHop: netip.MustParseAddr("10.0.0.1"), prepend: localASPrepend{primary: 65000}, asn4: asn4}
	update, err := a.buildBatchAnnounceUpdate(make([]byte, 4096), make([]byte, 4096), batch, facts)
	if err != nil {
		t.Fatal(err)
	}
	_, _, path, found := attribute.AttrFind(update.PathAttributes, attribute.AttrASPath)
	if !found {
		t.Fatalf("built UPDATE carries no AS_PATH: % x", update.PathAttributes)
	}
	return path
}

// TestAnnounceReplayBuildsFromExportInput proves which attribute block the
// announce rail hands the originate gate on a replay.
//
// VALIDATES: AC-1, AC-2 -- a replay whose input was recorded by the announce
// rail is built over that input, so export policy judges what it first read.
// PREVENTS: the gate judging the sent view, which doubles a prepend on every
// refresh; and the input displacing the sent view where the sent view is owed
// (a stale level, a forward-rail input, no recorded input).
//
// The forward-rail row is the builder's answer for the two forward-rail
// batches that still reach it, a stale level and a peer-up replay: a refresh
// of a received route leaves announceNLRIBatch for the forwarding
// transformation before any build (replaysForwardInput,
// TestRefreshForwardedRouteKeepsRailOrder).
func TestAnnounceReplayBuildsFromExportInput(t *testing.T) {
	announce := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: replayInputAttrs}
	forward := announce
	forward.Rail = wireu.PrePolicyRailForward
	for _, tc := range []struct {
		name  string
		input wireu.PrePolicyInput
		stale uint8
		want  []byte
	}{
		{name: "announce input is the base", input: announce, want: replayInputPath},
		{name: "stale level keeps the sent view", input: announce, stale: 1, want: replaySentPath},
		{name: "forward input that reaches this builder keeps the sent view", input: forward, want: replaySentPath},
		{name: "no recorded input keeps the sent view", want: replaySentPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := replayBatch(t)
			batch.PrePolicy = tc.input
			batch.Stale = tc.stale
			if got := builtASPath(t, batch, true); !bytes.Equal(got, tc.want) {
				t.Fatalf("AS_PATH % x, want % x", got, tc.want)
			}
		})
	}
}

// TestAnnounceReplayReadsInputAtItsRecordedWidth proves the input's AS_PATH is
// read in the width it was recorded in, not in the API default.
//
// The input is the two-octet AS_PATH [65001], which does not lead with the
// local AS, toward a two-octet eBGP peer. RFC 4271 Section 5.1.2 owes the
// prepend, and the rail can only apply it to a path it decoded.
//
// VALIDATES: AC-4 (mixed ASN widths) -- pre-policy-asn4 false labels the input
// two-octet, so the rail decodes it and prepends the local AS.
// PREVENTS: the four-octet label `update hex` gives every block, under which
// this two-octet path does not decode and leaves unprepended.
func TestAnnounceReplayReadsInputAtItsRecordedWidth(t *testing.T) {
	batch := replayBatch(t)
	batch.PrePolicy = wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: false, AttributesDistinct: true,
		Attributes: []byte{
			0x40, 0x01, 0x01, 0x00,
			0x40, 0x02, 0x04, 0x02, 0x01, 0xfd, 0xe9,
			0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
		}}
	if ctx := bgpctx.Registry.Get(replayInputWire(&batch).SourceContext()); ctx == nil || ctx.ASN4() {
		t.Fatalf("input labeled with context %v, want a registered two-octet one", ctx)
	}
	want := []byte{0x02, 0x02, 0xfd, 0xe8, 0xfd, 0xe9}
	if got := builtASPath(t, batch, false); !bytes.Equal(got, want) {
		t.Fatalf("AS_PATH % x, want the two-octet [65000 65001] % x", got, want)
	}
}

// builtPathAttributes builds batch toward an eBGP peer of local AS 65000 and
// answers the path attribute section the originate gate would be handed.
func builtPathAttributes(t *testing.T, batch bgptypes.NLRIBatch, asn4 bool) []byte {
	t.Helper()
	a := &reactorAPIAdapter{r: &Reactor{}}
	facts := announceFacts{nextHop: netip.MustParseAddr("10.0.0.1"), prepend: localASPrepend{primary: 65000}, asn4: asn4}
	update, err := a.buildBatchAnnounceUpdate(make([]byte, 4096), make([]byte, 4096), batch, facts)
	if err != nil {
		t.Fatal(err)
	}
	return update.PathAttributes
}

// TestAnnounceReplayEncodesForDestinationWidth proves a replay of an export
// input is sent in the AS number width the destination session negotiated,
// whatever width the input was recorded in.
//
// Every input leads with the local AS 65000, as the finished body of a first
// send does, so RFC 4271 Section 5.1.2 owes no prepend and nothing but the
// width can make the rail decode the path. That is the peer-up replay toward a
// session that negotiated the other width than the one the route was first
// sent on.
//
// VALIDATES: AC-4 (mixed ASN widths) -- RFC 6793 Section 4.2.2, the AS_PATH
// toward an OLD speaker is two-octet with AS4_PATH beside AS_TRANS; Section
// 4.1, a NEW speaker is sent neither AS_TRANS in place of the path nor an
// AS4_PATH.
// PREVENTS: the recorded width reaching a peer that reads the other one, so a
// two-octet peer parses a four-octet AS_PATH and a four-octet peer a two-octet
// one.
func TestAnnounceReplayEncodesForDestinationWidth(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	nextHop := []byte{0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01}
	block := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	// AS 4200000001 is 0xfa56ea01 and does not fit two octets: AS_TRANS 23456
	// (0x5ba0) stands for it in a two-octet AS_PATH.
	fourOctetPath := []byte{0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe9}
	twoOctetPath := []byte{0x02, 0x02, 0xfd, 0xe8, 0xfd, 0xe9}
	fourOctetLargePath := []byte{0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0xfa, 0x56, 0xea, 0x01}
	twoOctetTransPath := []byte{0x02, 0x02, 0xfd, 0xe8, 0x5b, 0xa0}
	asPathAttr := func(value []byte) []byte { return append([]byte{0x40, 0x02, byte(len(value))}, value...) }
	as4PathAttr := append([]byte{0xc0, 0x11, byte(len(fourOctetLargePath))}, fourOctetLargePath...)
	for _, tc := range []struct {
		name        string
		recordedIn4 bool
		input       []byte
		sentIn4     bool
		wantPath    []byte
		wantAS4Path []byte
	}{
		{name: "four-octet input to a two-octet session", recordedIn4: true,
			input: block(origin, asPathAttr(fourOctetPath), nextHop), wantPath: twoOctetPath},
		{name: "two-octet input to a four-octet session",
			input: block(origin, asPathAttr(twoOctetPath), nextHop), sentIn4: true, wantPath: fourOctetPath},
		{name: "non-mappable AS to a two-octet session", recordedIn4: true,
			input:    block(origin, asPathAttr(fourOctetLargePath), nextHop),
			wantPath: twoOctetTransPath, wantAS4Path: fourOctetLargePath},
		{name: "AS_TRANS and AS4_PATH to a four-octet session",
			input:   block(origin, asPathAttr(twoOctetTransPath), nextHop, as4PathAttr),
			sentIn4: true, wantPath: fourOctetLargePath},
		{name: "two-octet input to a two-octet session is copied",
			input:    block(origin, asPathAttr(twoOctetTransPath), nextHop, as4PathAttr),
			wantPath: twoOctetTransPath, wantAS4Path: fourOctetLargePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := replayBatch(t)
			batch.PrePolicy = wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: tc.recordedIn4,
				AttributesDistinct: true, Attributes: tc.input}
			attrs := builtPathAttributes(t, batch, tc.sentIn4)
			_, _, path, found := attribute.AttrFind(attrs, attribute.AttrASPath)
			if !found {
				t.Fatalf("built UPDATE carries no AS_PATH: % x", attrs)
			}
			if !bytes.Equal(path, tc.wantPath) {
				t.Fatalf("AS_PATH % x, want % x", path, tc.wantPath)
			}
			_, _, as4Path, as4Found := attribute.AttrFind(attrs, attribute.AttrAS4Path)
			if as4Found != (tc.wantAS4Path != nil) {
				t.Fatalf("AS4_PATH present %v, want %v: % x", as4Found, tc.wantAS4Path != nil, attrs)
			}
			if !bytes.Equal(as4Path, tc.wantAS4Path) {
				t.Fatalf("AS4_PATH % x, want % x", as4Path, tc.wantAS4Path)
			}
		})
	}
}

// TestAnnounceReplayRestatesInputNextHop proves a legacy IPv4 unicast replay
// resolves the NEXT_HOP its export input carries, and that every other replay
// keeps the next hop its command named.
//
// VALIDATES: AC-4 -- the local gate is handed the originator's next hop, not
// the one export policy left on the sent view.
// PREVENTS: an export next-hop edit surviving a policy change through refresh.
func TestAnnounceReplayRestatesInputNextHop(t *testing.T) {
	command := netip.MustParseAddr("10.0.0.1")
	original := netip.MustParseAddr("10.0.0.9")
	withHop := append(bytes.Clone(replayInputAttrs[:len(replayInputAttrs)-1]), 0x09)
	announce := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: withHop}
	noHop := announce
	noHop.Attributes = replayInputAttrs[:len(replayInputAttrs)-7]
	mp := announce
	mp.MPNextHop = []byte{0x00, 0x01, 0x01, 0x04, 0x0a, 0x00, 0x00, 0x09}
	forward := announce
	forward.Rail = wireu.PrePolicyRailForward
	for _, tc := range []struct {
		name   string
		input  wireu.PrePolicyInput
		family family.Family
		stale  uint8
		want   netip.Addr
	}{
		{name: "legacy input next hop", input: announce, family: family.IPv4Unicast, want: original},
		{name: "stale level", input: announce, family: family.IPv4Unicast, stale: 1, want: command},
		{name: "forward input", input: forward, family: family.IPv4Unicast, want: command},
		{name: "no recorded input", family: family.IPv4Unicast, want: command},
		{name: "input without NEXT_HOP", input: noHop, family: family.IPv4Unicast, want: command},
		{name: "input with an MP next hop", input: mp, family: family.IPv4Unicast, want: command},
		{name: "MP family", input: announce, family: family.IPv6Unicast, want: command},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := replayBatch(t)
			batch.Family = tc.family
			batch.PrePolicy = tc.input
			batch.Stale = tc.stale
			got := replayInputNextHop(&batch)
			if !got.IsExplicit() || got.Addr != tc.want {
				t.Fatalf("next hop %v, want explicit %v", got, tc.want)
			}
		})
	}
}

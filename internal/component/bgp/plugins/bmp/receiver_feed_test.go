// Design: docs/guide/bmp.md -- Route Lifecycle: the RIB key of each stream
// Related: bmp.go -- processRouteMonitoring, fourOctetUpdate, bmpFeedKey

package bmp

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// engineAsks collects what the plugin asks the engine until want requests
// arrived, answering each OK: the RIB injections and the withdraw commands.
func engineAsks(t *testing.T, engine *reloadEngine, want int) ([]rpc.InjectWireRouteInput, []string) {
	t.Helper()
	var injected []rpc.InjectWireRouteInput
	var withdrawn []string
	for len(injected)+len(withdrawn) < want {
		select {
		case request := <-engine.mux.Requests():
			switch request.Method {
			case rpc.MethodInjectWireRoute:
				var in rpc.InjectWireRouteInput
				if err := json.Unmarshal(request.Params, &in); err != nil {
					t.Fatal(err)
				}
				injected = append(injected, in)
			case rpc.MethodDispatchCommandArgs:
				var in rpc.DispatchCommandArgsInput
				if err := json.Unmarshal(request.Params, &in); err != nil {
					t.Fatal(err)
				}
				withdrawn = append(withdrawn, in.Command+" "+in.Args[len(in.Args)-1])
			}
			if err := engine.mux.SendOK(engine.ctx, request.ID); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("plugin stopped asking: injected %d, withdrawn %q", len(injected), withdrawn)
		}
	}
	return injected, withdrawn
}

// bgpUpdateFromBody prefixes a BGP UPDATE body with its 19-octet header.
func bgpUpdateFromBody(body []byte) []byte {
	out := bytes.Repeat([]byte{0xff}, 16)
	length := bgpHeaderSize + len(body)
	out = append(out, byte(length>>8), byte(length), 2)
	return append(out, body...)
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	out, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// twoOctetBody is an UPDATE an OLD BGP speaker sends for 10.0.1.0/24:
//
//	0000                      withdrawn routes length 0
//	0014                      path attribute length 20
//	40 01 01 00               ORIGIN IGP
//	40 02 06 02 02 fdea fdeb  AS_PATH, AS_SEQUENCE of 2: 65002 65003 (two octets each)
//	40 03 04 0a000064         NEXT_HOP 10.0.0.100
//	18 0a0001                 NLRI 10.0.1.0/24
const twoOctetBody = "0000" + "0014" + "40010100" + "4002060202fdeafdeb" + "4003040a000064" + "180a0001"

// fourOctetBody is twoOctetBody after the RFC 6793 receive reconciliation:
// the AS_PATH carries the same two AS numbers at four octets each, so its
// length grows from 6 to 10 and the attribute section from 20 to 24.
const fourOctetBody = "0000" + "0018" + "40010100" + "40020a02020000fdea0000fdeb" + "4003040a000064" + "180a0001"

// TestRouteMonitoringTwoOctetASPathIsWidened proves the A flag decides how the
// receiver reads the AS_PATH of a Route Monitoring UPDATE.
//
// VALIDATES: RFC 7854 Section 4.2, "The A flag, if set to 1, indicates that
// the message is formatted using the legacy 2-byte AS_PATH format." A Global
// peer with A=1 reaches the RIB with its AS_PATH 65002 65003 widened to four
// octets each. The same bytes with A=0 reach it unchanged, and so do they from
// a Loc-RIB Instance Peer whose bit 5 is set, because RFC 9069 Section 4.2
// leaves that bit reserved and ignored on receipt.
// PREVENTS: a two-octet AS_PATH injected as if it were four-octet, where the
// RIB's RFC 7606 check sees a segment of two four-octet AS numbers in four
// octets and drops the route.
// Method: drive processRouteMonitoring and read the body the plugin injects.
func TestRouteMonitoringTwoOctetASPathIsWidened(t *testing.T) {
	const router = "192.0.2.8:12345"
	legacy := bmpEventPeerHeader(1)
	legacy.Flags = PeerFlagA
	modern := bmpEventPeerHeader(1)
	locRIB := PeerHeader{PeerType: PeerTypeLocRIB, Flags: PeerFlagA, PeerAS: 65000, PeerBGPID: 0xc0000201}

	tests := []struct {
		name string
		peer PeerHeader
		want string
	}{
		{"A=1 is widened", legacy, fourOctetBody},
		{"A=0 is kept", modern, twoOctetBody},
		{"Loc-RIB ignores bit 5", locRIB, twoOctetBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bp := &bmpPlugin{stopCh: make(chan struct{}), state: newBMPState()}
			engine := startReloadEngine(t, bp, "")
			update := bgpUpdateFromBody(mustHex(t, twoOctetBody))
			done := make(chan struct{})
			go func() {
				defer close(done)
				bp.processRouteMonitoring(router, &RouteMonitoring{Peer: tt.peer, BGPUpdate: update})
			}()
			injected, _ := engineAsks(t, engine, 1)
			<-done
			if got := hex.EncodeToString(injected[0].UpdateBody); got != tt.want {
				t.Errorf("injected body\n got %s\nwant %s", got, tt.want)
			}
		})
	}
}

// malformedAS4PathBody is twoOctetBody with an AS4_PATH appended that cannot be
// read: one AS_SEQUENCE segment claiming two AS numbers and carrying one.
//
//	c0 11 06 02 02 00000001  AS4_PATH, optional transitive, 6 octets
const malformedAS4PathBody = "0000" + "001d" + "40010100" + "4002060202fdeafdeb" + "4003040a000064" +
	"c01106020200000001" + "180a0001"

// TestRouteMonitoringDiscardedAS4AttributeIsReported proves an AS4 attribute
// the receive reconciliation discards reaches the operator, while the route
// is still kept.
//
// VALIDATES: RFC 6793 Section 6, "The error SHOULD be logged locally for
// analysis", for a two-octet AS peer monitored over BMP. A Global peer with
// A=1 whose UPDATE carries an unreadable AS4_PATH is answered without it, its
// AS_PATH widened, and the discard is raised and logged under
// doctor-bmp-malformed-message, saying the route was kept.
// PREVENTS: a discard logged with no doctor code and never raised, so neither
// `ze doctor` nor `show errors` sees it, and a report claiming the message was
// dropped when the route was stored.
// Method: call fourOctetUpdate and read the issue queue and the log.
func TestRouteMonitoringDiscardedAS4AttributeIsReported(t *testing.T) {
	const router = "192.0.2.9:12345"
	logs := captureBMPLogs(t)
	pub, q := startTestIssueQueue(t)
	bp := &bmpPlugin{issues: q, stopCh: make(chan struct{}), state: newBMPState()}
	peer := bmpEventPeerHeader(1)
	peer.Flags = PeerFlagA

	body, kept := bp.fourOctetUpdate(router, peer, mustHex(t, malformedAS4PathBody))
	if !kept {
		t.Fatal("RFC 6793 Section 6: the UPDATE is processed without the attribute, not dropped")
	}
	if got := hex.EncodeToString(body); got != fourOctetBody {
		t.Errorf("reconciled body\n got %s\nwant %s", got, fourOctetBody)
	}

	q.Flush()
	raises := snapshotIssues(pub)
	if len(raises) != 1 {
		t.Fatalf("raised %d issues, want 1: %+v", len(raises), raises)
	}
	issue := raises[0]
	if issue.Code != codeDoctorBMPMalformedMessage {
		t.Errorf("issue code %q, want %q", issue.Code, codeDoctorBMPMalformedMessage)
	}
	if issue.Subject != router {
		t.Errorf("issue subject %q, want %q", issue.Subject, router)
	}
	if issue.Fix != fixShowBMPSessions {
		t.Errorf("issue fix %q, want %q", issue.Fix, fixShowBMPSessions)
	}
	for _, want := range []string{"AS4_PATH", "the route was kept without that attribute"} {
		if !strings.Contains(issue.Message, want) {
			t.Errorf("issue message %q does not say %q", issue.Message, want)
		}
	}
	out := logs.String()
	for _, want := range []string{"code=" + codeDoctorBMPMalformedMessage, "the route was kept without that attribute"} {
		if !strings.Contains(out, want) {
			t.Errorf("log does not say %q:\n%s", want, out)
		}
	}
}

// TestRouteMonitoringStreamsKeepTheirOwnRoutes proves the pre-policy,
// post-policy and Adj-RIB-Out streams of one peer are stored apart.
//
// VALIDATES: RFC 7854 Section 5, "When an implementation chooses to send both
// pre- and post-policy routes, it is effectively multiplexing two update
// streams onto the BMP session.  The streams are distinguished by their L
// flags.", and RFC 8671 Section 4, "The O flag indicates Adj-RIB-In if set to
// 0 and Adj-RIB-Out if set to 1." The same prefix from one peer, sent with
// (L, O) = (0, 0), (1, 0), (0, 1) and (1, 1), is injected under four distinct
// RIB keys, `show bmp peers` lists each stream with its key, and a Peer Down
// withdraws all four.
// PREVENTS: one RIB key per peer, under which the post-policy or Adj-RIB-Out
// copy of a prefix replaces the pre-policy one.
// Method: drive processPeerUp, processRouteMonitoring and processPeerDown and
// read what the plugin asks the engine and what `show bmp peers` answers.
func TestRouteMonitoringStreamsKeepTheirOwnRoutes(t *testing.T) {
	const router = "192.0.2.8:12345"
	bp := &bmpPlugin{stopCh: make(chan struct{}), state: newBMPState()}
	engine := startReloadEngine(t, bp, "")

	peer := bmpEventPeerHeader(1)
	bp.state.peerUp(router, peer, nil, nil)
	update := bgpUpdateFromBody(mustHex(t, fourOctetBody))
	streams := []uint8{0, PeerFlagL, PeerFlagO, PeerFlagO | PeerFlagL}

	done := make(chan struct{})
	go func() {
		defer close(done)
		// Out of feed order, so the listing's order is the feed order.
		for _, flags := range slices.Backward(streams) {
			ph := peer
			ph.Flags = flags
			bp.processRouteMonitoring(router, &RouteMonitoring{Peer: ph, BGPUpdate: update})
		}
	}()
	injected, _ := engineAsks(t, engine, len(streams))
	<-done

	base := bmpPeerKey(router, peer)
	wantKeys := []string{
		base + ":adj-rib-out-post-policy",
		base + ":adj-rib-out-pre-policy",
		base + ":adj-rib-in-post-policy",
		base,
	}
	var keys []string
	for _, in := range injected {
		keys = append(keys, in.PeerKey)
		if got := hex.EncodeToString(in.UpdateBody); got != fourOctetBody {
			t.Errorf("stream %s injected %s, want %s", in.PeerKey, got, fourOctetBody)
		}
	}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("streams injected under %q, want %q", keys, wantKeys)
	}

	_, data, err := bp.handleCommand(cmdShowBMP, nil, bmpBranchPipe("peers"))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Peers []struct {
			RIBPeer  string `json:"rib-peer"`
			RIBFeeds []struct {
				Feed    string `json:"feed"`
				RIBPeer string `json:"rib-peer"`
			} `json:"rib-feeds"`
		} `json:"peers"`
	}
	if err := json.Unmarshal(marshalAny(data), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Peers) != 1 || result.Peers[0].RIBPeer != base {
		t.Fatalf("show bmp peers = %+v, want one peer with rib-peer %q", result.Peers, base)
	}
	var listed []string
	for _, feed := range result.Peers[0].RIBFeeds {
		listed = append(listed, feed.Feed+"="+feed.RIBPeer)
	}
	wantListed := []string{
		"adj-rib-in-pre-policy=" + base,
		"adj-rib-in-post-policy=" + base + ":adj-rib-in-post-policy",
		"adj-rib-out-pre-policy=" + base + ":adj-rib-out-pre-policy",
		"adj-rib-out-post-policy=" + base + ":adj-rib-out-post-policy",
	}
	if !slices.Equal(listed, wantListed) {
		t.Errorf("rib-feeds = %q, want %q", listed, wantListed)
	}

	// RFC 8671 Section 6.3: the receiver ignores the O flag of a Peer Down, so
	// one carrying O=1 L=1 still withdraws every stream.
	down := peer
	down.Flags = PeerFlagO | PeerFlagL
	done = make(chan struct{})
	go func() {
		defer close(done)
		bp.processPeerDown(router, &PeerDown{Peer: down, Reason: PeerDownLocalNoNotify})
	}()
	_, withdrawn := engineAsks(t, engine, len(adjRIBFeeds))
	<-done
	var wantWithdrawn []string
	for _, key := range slices.Backward(wantKeys) {
		wantWithdrawn = append(wantWithdrawn, "request bgp rib withdraw protocol "+key)
	}
	if !slices.Equal(withdrawn, wantWithdrawn) {
		t.Errorf("peer down asked %q, want %q", withdrawn, wantWithdrawn)
	}
}

// TestRIBFeedNamesRoundTrip proves every named feed reads back from its JSON
// name, and that a name no feed has is refused rather than read as a default.
//
// VALIDATES: ribFeed.MarshalText and UnmarshalText agree on ribFeedNames.
// PREVENTS: a `show bmp peers` answer that decodes to the wrong stream.
func TestRIBFeedNamesRoundTrip(t *testing.T) {
	for feed := ribFeedAdjRIBInPrePolicy; feed <= ribFeedLocRIB; feed++ {
		text, err := feed.MarshalText()
		if err != nil {
			t.Fatal(err)
		}
		var back ribFeed
		if err := back.UnmarshalText(text); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if back != feed {
			t.Errorf("%s read back as %d, want %d", text, back, feed)
		}
	}
	var feed ribFeed
	if err := feed.UnmarshalText([]byte("unspecified")); err == nil {
		t.Errorf("unspecified was accepted as %d", feed)
	}
}

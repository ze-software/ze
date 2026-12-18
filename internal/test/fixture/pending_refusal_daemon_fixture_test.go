package fixture

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestPendingRefusalReplyRequiresOpenAndEOF checks what the daemon fixture
// accepts from a collision loser, even when every socket read is fragmented.
// A valid OPEN must never hide the next message or stand in for TCP EOF.
func TestPendingRefusalReplyRequiresOpenAndEOF(t *testing.T) {
	open := &message.Open{
		Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 0x01010101,
		// IPv4 unicast and four-octet ASN capabilities in one parameter.
		OptionalParams: []byte{2, 12, 1, 4, 0, 1, 0, 1, 65, 4, 0, 0, 0xfd, 0xe9},
	}
	first := message.PackTo(open, nil)
	refusal := message.PackTo(&message.Notification{ErrorCode: 6, ErrorSubcode: 7}, nil)
	keepalive := message.PackTo(&message.Keepalive{}, nil)
	wrongPeer := *open
	wrongPeer.BGPIdentifier = 0x02020202
	for _, tc := range []struct {
		name     string
		wire     []byte
		filtered bool
		noEOF    bool
		wantOK   bool
	}{
		{name: "filtered", wire: first, filtered: true, wantOK: true},
		{name: "unfiltered", wire: slices.Concat(first, refusal), wantOK: true},
		{name: "missing OPEN", wire: refusal},
		{name: "truncated OPEN", wire: first[:22], filtered: true},
		{name: "wrong OPEN", wire: message.PackTo(&wrongPeer, nil), filtered: true},
		{name: "two OPENs", wire: slices.Concat(first, first), filtered: true},
		{name: "KEEPALIVE before refusal", wire: slices.Concat(first, keepalive, refusal)},
		{name: "failed write leaked a byte", wire: slices.Concat(first, refusal[:1]), filtered: true},
		{name: "successful write missing", wire: first},
		{name: "wrong Cease subcode", wire: slices.Concat(first, refusal[:20], []byte{5})},
		{name: "extra byte after refusal", wire: slices.Concat(first, refusal, []byte{0})},
		{name: "filtered read error", wire: first, filtered: true, noEOF: true},
		{name: "unfiltered read error", wire: slices.Concat(first, refusal), noEOF: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := io.Reader(bytes.NewReader(tc.wire))
			if tc.noEOF {
				wire = io.MultiReader(wire, iotest.ErrReader(io.ErrUnexpectedEOF))
			}
			err := pendingRefusalReply(iotest.OneByteReader(wire), tc.filtered)
			if (err == nil) != tc.wantOK {
				t.Fatalf("reply error = %v, want success = %t", err, tc.wantOK)
			}
		})
	}
}

// TestPendingRefusalReceivedRequiresOriginalRoute checks the SSH answer used
// to prove that the original socket still delivers UPDATEs after the collision.
func TestPendingRefusalReceivedRequiresOriginalRoute(t *testing.T) {
	const received = `{"op":"limit","arg":"protocol bgp"},{"op":"received"}`
	const row = `{
		"family":"ipv4/unicast",
		"hidden":true,
		"hidden-reason":"next-hop-unresolvable",
		"next-hop":"10.250.1.1",
		"prefix":"198.51.100.0/24",
		"attributes":{
			"direction":"received",
			"peer":"127.0.0.2"
		}
	}`
	envelope := func(operations, routes string) string {
		return `{"pipe":[` + operations + `],"routes":[` + routes + `]}`
	}
	for _, tc := range []struct {
		name   string
		answer string
		want   bool
	}{
		{name: "received with unresolved next hop", answer: envelope(received, row), want: true},
		{name: "bare rows", answer: `[` + row + `]`},
		{name: "missing pipe", answer: `{"routes":[` + row + `]}`},
		{name: "empty pipe", answer: envelope("", row)},
		{name: "missing protocol limit", answer: envelope(`{"op":"received"}`, row)},
		{name: "wrong protocol limit", answer: envelope(`{"op":"limit","arg":"protocol static"},{"op":"received"}`, row)},
		{name: "wrong operation", answer: envelope(`{"op":"limit","arg":"protocol bgp"},{"op":"best"}`, row)},
		{name: "unexpected argument", answer: envelope(`{"op":"limit","arg":"protocol bgp"},{"op":"received","arg":"other"}`, row)},
		{name: "extra operation", answer: envelope(received+`,{"op":"first","arg":"1"}`, row)},
		{name: "wrong row key", answer: `{"pipe":[` + received + `],"data":[` + row + `]}`},
		{name: "routes object", answer: `{"pipe":[` + received + `],"routes":` + row + `}`},
		{name: "no route", answer: envelope(received, "")},
		{name: "two routes", answer: envelope(received, row+","+row)},
		{name: "different peer", answer: envelope(received, strings.Replace(row, "127.0.0.2", "127.0.0.3", 1))},
		{name: "different prefix", answer: envelope(received, strings.Replace(row, "198.51.100.0/24", "192.0.2.0/24", 1))},
		{name: "different direction", answer: envelope(received, strings.Replace(row, "received", "sent", 1))},
		{name: "different family", answer: envelope(received, strings.Replace(row, "ipv4/unicast", "ipv4/multicast", 1))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pendingRefusalReceived([]byte(tc.answer)); got != tc.want {
				t.Fatalf("pendingRefusalReceived(%s) = %t, want %t", tc.answer, got, tc.want)
			}
		})
	}
}

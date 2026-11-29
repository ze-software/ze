package fixture

import (
	"bytes"
	"io"
	"slices"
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

// Design: docs/architecture/wire/nlri.md -- withdrawal framing of a labeled route
// RFC: standards/rfc/short/rfc8277.md -- RFC8277-2.4-1, the Compatibility field on receipt

package format

import (
	"net/netip"
	"strings"
	"testing"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
)

var labeledIPv4 = family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}

// labeledWithdrawEvent renders the JSON event for a received UPDATE whose only
// attribute is an MP_UNREACH_NLRI withdrawing 10.0.0.0/8 in ipv4/mpls-label,
// with compat in the Compatibility field and pathID in front when addPath.
func labeledWithdrawEvent(t *testing.T, compat [3]byte, addPath bool, pathID byte) string {
	t.Helper()

	// RFC 8277 Section 2.4: the withdrawn NLRI is [Length][Compatibility][Prefix],
	// so 10.0.0.0/8 has Length 24 + 8 = 32.
	var withdrawn []byte
	if addPath {
		withdrawn = append(withdrawn, 0, 0, 0, pathID)
	}
	withdrawn = append(withdrawn, 32, compat[0], compat[1], compat[2], 10)
	value := append([]byte{0, 1, 4}, withdrawn...) // AFI 1, SAFI 4
	attrs := append([]byte{0x80, 15, byte(len(value))}, value...)
	body := append([]byte{0, 0, 0, byte(len(attrs))}, attrs...)

	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{labeledIPv4: addPath})
	ctxID, err := bgpctx.Registry.Register(ctx)
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	wu := wireu.NewWireUpdate(body, ctxID)
	attrsWire, err := wu.Attrs()
	if err != nil {
		t.Fatalf("attributes: %v", err)
	}
	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   body,
		AttrsWire:  attrsWire,
		WireUpdate: wu,
	}
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001)}
	content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatParsed}
	return string(AppendMessage(nil, &peer, &msg, content))
}

// TestLabeledWithdrawalEventNamesThePrefix renders the JSON event a plugin
// receives for a labeled unicast withdrawal carrying the Compatibility value
// RFC 8277 Section 2.4 says a sender SHOULD use, with and without ADD-PATH.
//
// VALIDATES: the event's del operation for ipv4/mpls-label names 10.0.0.0/8,
// and under ADD-PATH it carries the path identifier with it.
// PREVENTS: MPUnreachWire.NLRIs framing the withdrawal with the announcement
// reader, which walks 0x800000 as a label stack entry whose S bit is clear,
// runs past the NLRI, and leaves the event with no withdrawal at all.
//
// RFC requirement: RFC8277-2.4-1 positive -- the JSON event for an ipv4/mpls-label withdrawal whose Compatibility field is 0x800000 names 10.0.0.0/8 in its del operation, with and without an ADD-PATH identifier.
func TestLabeledWithdrawalEventNamesThePrefix(t *testing.T) {
	t.Parallel()

	compat := [3]byte{0x80, 0x00, 0x00}
	plain := labeledWithdrawEvent(t, compat, false, 0)
	if want := `"ipv4/mpls-label":[{"action":"del","nlri":["10.0.0.0/8"]}]`; !strings.Contains(plain, want) {
		t.Fatalf("event lacks %s:\n%s", want, plain)
	}
	withPath := labeledWithdrawEvent(t, compat, true, 7)
	if want := `"ipv4/mpls-label":[{"action":"del","nlri":[{"prefix":"10.0.0.0/8","path-id":7}]}]`; !strings.Contains(withPath, want) {
		t.Fatalf("ADD-PATH event lacks %s:\n%s", want, withPath)
	}
}

// TestLabeledWithdrawalEventIgnoresOtherCompatibilityValues renders the same
// event for Compatibility values a sender SHOULD NOT use: zero, and 0x000641,
// which is label 100 with the S bit set and so reads as a whole label stack.
//
// VALIDATES: each event names 10.0.0.0/8 alone. The value is not rejected, and
// it is not read as a label, so it changes nothing in the event.
// PREVENTS: a withdrawal the announcement reader happens to frame, because its
// Compatibility field has the S bit set, being reported with that field as a
// label, and one it cannot frame being dropped.
//
// RFC requirement: RFC8277-2.4-1 negative -- withdrawals whose Compatibility field is 0x000000, or 0x000641 (label 100 with S set), produce the same del operation naming 10.0.0.0/8 and nothing else.
func TestLabeledWithdrawalEventIgnoresOtherCompatibilityValues(t *testing.T) {
	t.Parallel()

	want := `"ipv4/mpls-label":[{"action":"del","nlri":["10.0.0.0/8"]}]`
	for _, compat := range [][3]byte{{0x00, 0x00, 0x00}, {0x00, 0x06, 0x41}} {
		event := labeledWithdrawEvent(t, compat, false, 0)
		if !strings.Contains(event, want) {
			t.Fatalf("Compatibility %x: event lacks %s:\n%s", compat, want, event)
		}
	}
}

// labeledWithdrawEventFor renders the event, in encoding, for a received UPDATE
// whose only attribute is an MP_UNREACH_NLRI carrying withdrawn, the NLRI
// section of one ipv4/mpls-label withdrawal, with no ADD-PATH.
func labeledWithdrawEventFor(t *testing.T, encoding string, withdrawn []byte) string {
	t.Helper()

	value := append([]byte{0, 1, 4}, withdrawn...) // AFI 1, SAFI 4
	attrs := append([]byte{0x80, 15, byte(len(value))}, value...)
	body := append([]byte{0, 0, 0, byte(len(attrs))}, attrs...)

	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{labeledIPv4: false})
	ctxID, err := bgpctx.Registry.Register(ctx)
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	wu := wireu.NewWireUpdate(body, ctxID)
	attrsWire, err := wu.Attrs()
	if err != nil {
		t.Fatalf("attributes: %v", err)
	}
	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   body,
		AttrsWire:  attrsWire,
		WireUpdate: wu,
	}
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001)}
	content := bgptypes.ContentConfig{Encoding: encoding, Format: plugin.FormatParsed}
	return string(AppendMessage(nil, &peer, &msg, content))
}

// TestLabeledWithdrawalEventNeverReachesTheLabelDecoder renders the event for a
// labeled withdrawal of 10.1.3.0/24 with Compatibility 0x800000. Framed as a
// withdrawal, the route is an INET whose Bytes are the CIDR [24][10][1][3]. The
// last octet has its low bit set, so the family's label decoder, handed those
// bytes, reads 0x0a0103 as a label entry with the S bit set and answers a route
// rather than an error.
//
// VALIDATES: the event carries no label and its del operation names 10.1.3.0/24.
// The label is checked first, so a decoder that reads one fails on the label.
// PREVENTS: an INET handed to the plugin family decoder, which turns the
// prefix octets into a label stack and the event into a route nobody sent.
//
// RFC requirement: RFC8277-2.4-1 positive -- the JSON event for an ipv4/mpls-label withdrawal of 10.1.3.0/24 whose Compatibility field is 0x800000 names 10.1.3.0/24 in its del operation and carries no label.
func TestLabeledWithdrawalEventNeverReachesTheLabelDecoder(t *testing.T) {
	t.Parallel()

	// [Length 24+24][Compatibility 0x800000][10 1 3].
	event := labeledWithdrawEventFor(t, plugin.EncodingJSON, []byte{48, 0x80, 0x00, 0x00, 10, 1, 3})
	if strings.Contains(event, `"labels"`) {
		t.Fatalf("withdrawal event carries a label:\n%s", event)
	}
	if want := `"ipv4/mpls-label":[{"action":"del","nlri":["10.1.3.0/24"]}]`; !strings.Contains(event, want) {
		t.Fatalf("event lacks %s:\n%s", want, event)
	}
}

// TestLabeledWithdrawalTextEventIgnoresCompatibility renders the text event, the
// second encoding a plugin can ask for, for a labeled withdrawal of 10.1.3.0/24.
//
// VALIDATES: the line ends with the del operation naming 10.1.3.0/24, whatever
// the Compatibility field holds.
// PREVENTS: a text event that names another prefix, a label or a split error
// because the Compatibility field was read as a label stack.
//
// RFC requirement: RFC8277-2.4-1 negative -- the text event for an ipv4/mpls-label withdrawal of 10.1.3.0/24 whose Compatibility field is 0x000000, 0x000641 or 0x123450 ends with the same del operation naming 10.1.3.0/24 as with 0x800000.
func TestLabeledWithdrawalTextEventIgnoresCompatibility(t *testing.T) {
	t.Parallel()

	want := " nlri ipv4/mpls-label del 10.1.3.0/24\n"
	for _, compat := range [][3]byte{{0x80, 0x00, 0x00}, {0x00, 0x00, 0x00}, {0x00, 0x06, 0x41}, {0x12, 0x34, 0x50}} {
		event := labeledWithdrawEventFor(t, plugin.EncodingText, []byte{48, compat[0], compat[1], compat[2], 10, 1, 3})
		if !strings.HasSuffix(event, want) {
			t.Fatalf("Compatibility %x: event does not end with %q:\n%s", compat, want, event)
		}
	}
}

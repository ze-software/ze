package format

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// prePolicySentBody is an UPDATE body announcing 192.168.1.0/24 with ORIGIN,
// AS_PATH [65000 65000] and NEXT_HOP 10.0.0.1: the output of a prepend.
func prePolicySentBody() []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	body := []byte{0x00, 0x00, 0x00, byte(len(attrs))}
	body = append(body, attrs...)
	return append(body, 0x18, 0xc0, 0xa8, 0x01)
}

// TestFullJSONCarriesPrePolicyInput writes a sent event in format=full and
// reads it back through bgp.ParseEvent, the reader the RIB uses.
//
// VALIDATES: AC-3 -- raw.pre-policy-rail and raw.pre-policy-asn4 are written
// for every recorded input, false included; pre-policy-attributes only for a
// distinct input, as an empty string for an empty one; pre-policy-mp-next-hop
// only for an MP input, a zero-length next hop included; nothing for an
// unrecorded input. The reader answers the same input the writer held.
// PREVENTS: the JSON transport losing the presence the structured one keeps.
func TestFullJSONCarriesPrePolicyInput(t *testing.T) {
	inputAttrs := []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8}
	tests := []struct {
		name      string
		input     wireu.PrePolicyInput
		wantKeys  []string
		emptyKeys []string
	}{
		{name: "unrecorded input writes nothing",
			emptyKeys: []string{"pre-policy-rail", "pre-policy-asn4", "pre-policy-attributes", "pre-policy-mp-next-hop"}},
		{name: "shared input with a two-octet width",
			input:     wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: false},
			wantKeys:  []string{"pre-policy-rail", "pre-policy-asn4"},
			emptyKeys: []string{"pre-policy-attributes", "pre-policy-mp-next-hop"}},
		{name: "distinct input",
			input:     wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: inputAttrs},
			wantKeys:  []string{"pre-policy-rail", "pre-policy-asn4", "pre-policy-attributes"},
			emptyKeys: []string{"pre-policy-mp-next-hop"}},
		{name: "empty input",
			input:    wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: []byte{}},
			wantKeys: []string{"pre-policy-attributes"}},
		{name: "zero-length MP next hop",
			input:    wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, MPNextHop: []byte{0x00, 0x02, 0x01, 0x00}},
			wantKeys: []string{"pre-policy-mp-next-hop"}},
	}
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("10.0.0.2"), PeerAS: rpc.RemoteASOf(65001)}
	content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}
	// The sent body's AS_PATH is four-octet, so it is read under a registered
	// ASN4 context: an unregistered context makes the attributes unreadable and
	// the writer answers the empty UPDATE, which carries no input.
	ctxID := testEncodingContext()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := prePolicySentBody()
			wireUpdate := wireu.NewWireUpdate(body, ctxID)
			attrsWire, err := wireUpdate.Attrs()
			if err != nil {
				t.Fatal(err)
			}
			msg := bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: body, AttrsWire: attrsWire,
				WireUpdate: wireUpdate, Direction: rpc.DirectionSent, MessageID: 7, PrePolicy: tt.input}
			output := AppendSentMessage(nil, &peer, &msg, content)

			var envelope struct {
				BGP struct {
					Raw map[string]json.RawMessage `json:"raw"`
				} `json:"bgp"`
			}
			if err := json.Unmarshal(output, &envelope); err != nil {
				t.Fatalf("invalid JSON %v: %s", err, output)
			}
			for _, key := range tt.wantKeys {
				if _, ok := envelope.BGP.Raw[key]; !ok {
					t.Fatalf("raw.%s missing: %s", key, output)
				}
			}
			for _, key := range tt.emptyKeys {
				if _, ok := envelope.BGP.Raw[key]; ok {
					t.Fatalf("raw.%s written: %s", key, output)
				}
			}

			event, err := bgp.ParseEvent(bytes.TrimSpace(output))
			if err != nil {
				t.Fatalf("ParseEvent: %v", err)
			}
			got := event.PrePolicy
			want := tt.input
			if got.Rail != want.Rail || got.ASN4 != want.ASN4 || got.AttributesDistinct != want.AttributesDistinct {
				t.Fatalf("read %+v, want %+v", got, want)
			}
			if want.AttributesDistinct && (got.Attributes == nil || !bytes.Equal(got.Attributes, want.Attributes)) {
				t.Fatalf("attributes % x, want % x", got.Attributes, want.Attributes)
			}
			if !bytes.Equal(got.MPNextHop, want.MPNextHop) || (got.MPNextHop == nil) != (want.MPNextHop == nil) {
				t.Fatalf("mp next hop % x, want % x", got.MPNextHop, want.MPNextHop)
			}
			if !want.Recorded() && strings.Contains(string(output), "pre-policy") {
				t.Fatalf("an unrecorded input reached the event: %s", output)
			}
		})
	}
}

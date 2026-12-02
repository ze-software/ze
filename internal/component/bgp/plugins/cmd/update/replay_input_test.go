// Design: docs/architecture/api/process-protocol.md -- the export input a replay request carries
package update

import (
	"bytes"
	"encoding/json"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// replayInputMeta is a complete replay request's metadata: ORIGIN IGP and the
// two-octet AS_PATH [65001] as the input block, an IPv6 unicast MP next hop
// 2001:db8::1, and one policy metadata value.
func replayInputMeta() map[string]any {
	return map[string]any{
		"replay":                         true,
		bgptypes.SentOwnerMessageMeta:    "7",
		bgptypes.PrePolicyRailMeta:       "announce",
		bgptypes.PrePolicyASN4Meta:       false,
		bgptypes.PrePolicyAttributesMeta: "400101004002040201fde9",
		bgptypes.PrePolicyMPNextHopMeta:  "0002011020010db8000000000000000000000001",
		bgptypes.PrePolicyMetaMeta:       map[string]any{"src-role": "customer"},
	}
}

// jsonRoundTrip answers meta as a forked plugin's request delivers it.
func jsonRoundTrip(t *testing.T, meta map[string]any) map[string]any {
	t.Helper()
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

// TestReplayInputMetadataDecodesOnBothTransports reads one complete export
// input from the in-process map and from its JSON form.
//
// VALIDATES: the replay contract -- rail, width (false kept), the attribute
// block, the MP next-hop field and the policy metadata reach the batch the
// same on both transports; an empty block stays an input.
// PREVENTS: a transport that drops the false width or reads "" as no input.
func TestReplayInputMetadataDecodesOnBothTransports(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"in-process": replayInputMeta(),
		"json":       jsonRoundTrip(t, replayInputMeta()),
	} {
		t.Run(name, func(t *testing.T) {
			input, policyMeta, err := prePolicyFromMeta(meta, true, 7, bgptypes.ReplayActionNone)
			if err != nil {
				t.Fatal(err)
			}
			if input.Rail != wireu.PrePolicyRailAnnounce || input.ASN4 || !input.AttributesDistinct {
				t.Fatalf("rail %v asn4 %v distinct %v", input.Rail, input.ASN4, input.AttributesDistinct)
			}
			wantAttrs := []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x04, 0x02, 0x01, 0xfd, 0xe9}
			if !bytes.Equal(input.Attributes, wantAttrs) {
				t.Fatalf("attributes % x, want % x", input.Attributes, wantAttrs)
			}
			if len(input.MPNextHop) != 20 || input.MPNextHop[3] != 16 {
				t.Fatalf("MP next hop % x, want the 20-octet IPv6 field", input.MPNextHop)
			}
			if len(policyMeta) != 1 || policyMeta["src-role"] != "customer" {
				t.Fatalf("policy metadata %v", policyMeta)
			}

			meta[bgptypes.PrePolicyAttributesMeta] = ""
			delete(meta, bgptypes.PrePolicyMPNextHopMeta)
			delete(meta, bgptypes.PrePolicyMetaMeta)
			input, policyMeta, err = prePolicyFromMeta(meta, true, 7, bgptypes.ReplayActionNone)
			if err != nil {
				t.Fatal(err)
			}
			if !input.Recorded() || !input.AttributesDistinct || input.Attributes == nil || len(input.Attributes) != 0 {
				t.Fatalf("empty block decoded as %+v, want a recorded input with a present empty block", input)
			}
			if input.MPNextHop != nil || policyMeta != nil {
				t.Fatalf("absent members decoded as % x and %v", input.MPNextHop, policyMeta)
			}
		})
	}
}

// TestReplayInputMetadataAbsentIsNoInput keeps every request that carries no
// pre-policy member exactly as it was: no input and no error, replay or not.
//
// VALIDATES: an ordinary command and a replay of a route with no recorded
// input are not refused.
// PREVENTS: the input becoming a condition of every update-route request.
func TestReplayInputMetadataAbsentIsNoInput(t *testing.T) {
	for _, meta := range []map[string]any{nil, {}, {"replay": true, bgptypes.SentOwnerMessageMeta: "7"}} {
		replay, err := replayFromMeta(meta)
		if err != nil {
			t.Fatalf("meta %v replayFromMeta error: %v", meta, err)
		}
		input, policyMeta, err := prePolicyFromMeta(meta, replay.IsReplay(), 7, bgptypes.ReplayActionNone)
		if err != nil || input.Recorded() || policyMeta != nil {
			t.Fatalf("meta %v decoded as %+v, %v, %v", meta, input, policyMeta, err)
		}
	}
}

// TestReplayInputMetadataRefusesPartialOrMalformed refuses each defect of the
// member set and of its scope, on both transports.
//
// VALIDATES: the engine validates presence, types, field lengths and scope
// before the input reaches the reactor.
// PREVENTS: a guessed input (a default width, a truncated next hop) or an
// input riding a command that is not a replay under a sent receipt.
func TestReplayInputMetadataRefusesPartialOrMalformed(t *testing.T) {
	type defect struct {
		name   string
		edit   func(meta map[string]any)
		replay bool
		sent   uint64
	}
	defects := []defect{
		{name: "not a replay", edit: func(map[string]any) {}, replay: false, sent: 7},
		{name: "no sent receipt", edit: func(map[string]any) {}, replay: true, sent: 0},
		{name: "rail absent", edit: func(m map[string]any) { delete(m, bgptypes.PrePolicyRailMeta) }, replay: true, sent: 7},
		{name: "width absent", edit: func(m map[string]any) { delete(m, bgptypes.PrePolicyASN4Meta) }, replay: true, sent: 7},
		{name: "attributes absent", edit: func(m map[string]any) { delete(m, bgptypes.PrePolicyAttributesMeta) }, replay: true, sent: 7},
		{name: "only policy metadata", edit: func(m map[string]any) {
			delete(m, bgptypes.PrePolicyRailMeta)
			delete(m, bgptypes.PrePolicyASN4Meta)
			delete(m, bgptypes.PrePolicyAttributesMeta)
			delete(m, bgptypes.PrePolicyMPNextHopMeta)
		}, replay: true, sent: 7},
		{name: "unknown rail", edit: func(m map[string]any) { m[bgptypes.PrePolicyRailMeta] = "unspecified" }, replay: true, sent: 7},
		{name: "rail not a string", edit: func(m map[string]any) { m[bgptypes.PrePolicyRailMeta] = 1.0 }, replay: true, sent: 7},
		{name: "width not a boolean", edit: func(m map[string]any) { m[bgptypes.PrePolicyASN4Meta] = "false" }, replay: true, sent: 7},
		{name: "attributes not hex", edit: func(m map[string]any) { m[bgptypes.PrePolicyAttributesMeta] = "zz" }, replay: true, sent: 7},
		{name: "attributes not a string", edit: func(m map[string]any) { m[bgptypes.PrePolicyAttributesMeta] = true }, replay: true, sent: 7},
		{name: "attributes carry MP_REACH_NLRI", edit: func(m map[string]any) {
			m[bgptypes.PrePolicyAttributesMeta] = "40010100800e0400010100"
		}, replay: true, sent: 7},
		{name: "attributes carry MP_UNREACH_NLRI", edit: func(m map[string]any) {
			m[bgptypes.PrePolicyAttributesMeta] = "40010100800f03000101"
		}, replay: true, sent: 7},
		{name: "next hop truncated", edit: func(m map[string]any) {
			m[bgptypes.PrePolicyMPNextHopMeta] = "0002011020010db8"
		}, replay: true, sent: 7},
		{name: "next hop shorter than its header", edit: func(m map[string]any) { m[bgptypes.PrePolicyMPNextHopMeta] = "000201" }, replay: true, sent: 7},
		{name: "next hop not hex", edit: func(m map[string]any) { m[bgptypes.PrePolicyMPNextHopMeta] = "xyz" }, replay: true, sent: 7},
		{name: "policy metadata not an object", edit: func(m map[string]any) { m[bgptypes.PrePolicyMetaMeta] = "customer" }, replay: true, sent: 7},
		{name: "policy metadata empty", edit: func(m map[string]any) { m[bgptypes.PrePolicyMetaMeta] = map[string]any{} }, replay: true, sent: 7},
	}
	for _, tc := range defects {
		for _, transport := range []string{"in-process", "json"} {
			t.Run(tc.name+"/"+transport, func(t *testing.T) {
				meta := replayInputMeta()
				tc.edit(meta)
				if transport == "json" {
					meta = jsonRoundTrip(t, meta)
				}
				input, policyMeta, err := prePolicyFromMeta(meta, tc.replay, tc.sent, bgptypes.ReplayActionNone)
				if err == nil {
					t.Fatalf("accepted as %+v, %v", input, policyMeta)
				}
				if input.Recorded() || policyMeta != nil {
					t.Fatalf("a refused request still answered an input %+v, %v", input, policyMeta)
				}
			})
		}
	}
}

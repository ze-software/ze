// VALIDATES: parseEventMeta and decorator Union correlate UPDATE + RPKI strictly per (network-instance, peer, msg-id).
// PREVENTS: Cross-VRF correlation when default and named instances share identical peer IPs and message IDs.
package rpki_decorator

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseEventMeta(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantInst  string
		wantType  string
		wantPeer  string
		wantMsgID uint64
	}{
		{
			name:      "valid update event",
			input:     `{"type":"bgp","bgp":{"peer":{"remote":{"address":"10.0.0.1","as":65001}},"message":{"id":42,"direction":"received","type":"update"}}}`,
			wantInst:  "",
			wantType:  "update",
			wantPeer:  "10.0.0.1",
			wantMsgID: 42,
		},
		{
			name:      "valid rpki event",
			input:     `{"type":"bgp","bgp":{"peer":{"remote":{"address":"10.0.0.1","as":65001}},"message":{"id":42,"type":"rpki"},"rpki":{}}}`,
			wantInst:  "",
			wantType:  "rpki",
			wantPeer:  "10.0.0.1",
			wantMsgID: 42,
		},
		{
			name:      "named network instance update",
			input:     `{"type":"bgp","bgp":{"network-instance":"red","peer":{"remote":{"address":"192.0.2.2","as":65010}},"message":{"id":42,"direction":"received","type":"update"}}}`,
			wantInst:  "red",
			wantType:  "update",
			wantPeer:  "192.0.2.2",
			wantMsgID: 42,
		},
		{
			name:      "explicit default network instance normalizes to empty",
			input:     `{"type":"bgp","bgp":{"network-instance":"default","peer":{"remote":{"address":"192.0.2.2","as":65010}},"message":{"id":42,"type":"rpki"},"rpki":{}}}`,
			wantInst:  "",
			wantType:  "rpki",
			wantPeer:  "192.0.2.2",
			wantMsgID: 42,
		},
		{
			name:      "invalid JSON",
			input:     "not-json",
			wantInst:  "",
			wantType:  "",
			wantPeer:  "",
			wantMsgID: 0,
		},
		{
			name:      "empty string",
			input:     "",
			wantInst:  "",
			wantType:  "",
			wantPeer:  "",
			wantMsgID: 0,
		},
		{
			name:      "missing bgp key",
			input:     `{"type":"bgp"}`,
			wantInst:  "",
			wantType:  "",
			wantPeer:  "",
			wantMsgID: 0,
		},
		{
			name:      "missing peer address",
			input:     `{"type":"bgp","bgp":{"message":{"id":1,"type":"update"}}}`,
			wantInst:  "",
			wantType:  "update",
			wantPeer:  "",
			wantMsgID: 1,
		},
		{
			name:      "missing message type",
			input:     `{"type":"bgp","bgp":{"peer":{"remote":{"address":"10.0.0.1"}},"message":{"id":1}}}`,
			wantInst:  "",
			wantType:  "",
			wantPeer:  "10.0.0.1",
			wantMsgID: 1,
		},
		{
			name:      "missing message ID",
			input:     `{"type":"bgp","bgp":{"peer":{"remote":{"address":"10.0.0.1"}},"message":{"type":"update"}}}`,
			wantInst:  "",
			wantType:  "update",
			wantPeer:  "10.0.0.1",
			wantMsgID: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotInst, gotType, gotPeer, gotMsgID := parseEventMeta(tt.input)
			if gotInst != tt.wantInst {
				t.Errorf("networkInstance = %q, want %q", gotInst, tt.wantInst)
			}
			if gotType != tt.wantType {
				t.Errorf("eventType = %q, want %q", gotType, tt.wantType)
			}
			if gotPeer != tt.wantPeer {
				t.Errorf("peerAddr = %q, want %q", gotPeer, tt.wantPeer)
			}
			if gotMsgID != tt.wantMsgID {
				t.Errorf("msgID = %d, want %d", gotMsgID, tt.wantMsgID)
			}
		})
	}
}

// VALIDATES: Overlapping peer IP 192.0.2.2 and identical message ID 42 in
// default and red correlate strictly within their own network instance and
// preserve network-instance on emitted update-rpki events.
// PREVENTS: Cross-VRF RPKI verdict contamination in bgp-rpki-decorator.
func TestDecoratorIsolatesInstancesWithSamePeerAndMsgID(t *testing.T) {
	type emittedEvent struct {
		instance string
		peer     string
		merged   string
	}
	emittedCh := make(chan emittedEvent, 4)

	u := newDecoratorUnion(func(networkInstance, peerAddr, merged string) {
		emittedCh <- emittedEvent{instance: networkInstance, peer: peerAddr, merged: merged}
	})
	defer u.Stop()

	defaultUpdate := `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.0.2.2","as":65001}},"message":{"id":42,"direction":"received","type":"update"},"update":{"nlri":{"ipv4/unicast":["10.0.0.0/8"]}}}}`
	redUpdate := `{"type":"bgp","bgp":{"network-instance":"red","peer":{"remote":{"address":"192.0.2.2","as":65010}},"message":{"id":42,"direction":"received","type":"update"},"update":{"nlri":{"ipv4/unicast":["10.0.0.0/8"]}}}}`
	redRPKI := `{"type":"bgp","bgp":{"network-instance":"red","peer":{"remote":{"address":"192.0.2.2","as":65010}},"message":{"id":42,"type":"rpki"},"rpki":{"ipv4/unicast":{"10.0.0.0/8":"invalid"}}}}`
	defaultRPKI := `{"type":"bgp","bgp":{"peer":{"remote":{"address":"192.0.2.2","as":65001}},"message":{"id":42,"type":"rpki"},"rpki":{"ipv4/unicast":{"10.0.0.0/8":"valid"}}}}`

	// Feed both UPDATEs first, then red's RPKI secondary before default's.
	feedDecoratorEvent(u, defaultUpdate)
	feedDecoratorEvent(u, redUpdate)
	feedDecoratorEvent(u, redRPKI)

	var first emittedEvent
	select {
	case first = <-emittedCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for red update-rpki emission")
	}

	if first.instance != "red" {
		t.Fatalf("first emit networkInstance = %q, want %q", first.instance, "red")
	}
	if first.peer != "192.0.2.2" {
		t.Fatalf("first emit peer = %q, want %q", first.peer, "192.0.2.2")
	}
	assertMergedRPKIState(t, first.merged, "red", "invalid")

	// Default must still be waiting for its own secondary, not emitted yet.
	select {
	case extra := <-emittedCh:
		t.Fatalf("unexpected early emission before default RPKI arrived: %+v", extra)
	default:
	}

	// Now deliver default's RPKI secondary.
	feedDecoratorEvent(u, defaultRPKI)

	var second emittedEvent
	select {
	case second = <-emittedCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for default update-rpki emission")
	}

	if second.instance != "" {
		t.Fatalf("second emit networkInstance = %q, want empty", second.instance)
	}
	if second.peer != "192.0.2.2" {
		t.Fatalf("second emit peer = %q, want %q", second.peer, "192.0.2.2")
	}
	assertMergedRPKIState(t, second.merged, "", "valid")
}

func assertMergedRPKIState(t *testing.T, merged, wantInst, wantState string) {
	t.Helper()
	var doc struct {
		BGP struct {
			NetworkInstance string `json:"network-instance"`
			Message         struct {
				Type string `json:"type"`
			} `json:"message"`
			RPKI map[string]map[string]string `json:"rpki"`
		} `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(merged), &doc); err != nil {
		t.Fatalf("unmarshal merged event: %v", err)
	}
	if doc.BGP.Message.Type != eventTypeUpdateRPKI {
		t.Errorf("message.type = %q, want %q", doc.BGP.Message.Type, eventTypeUpdateRPKI)
	}
	if doc.BGP.NetworkInstance != wantInst {
		t.Errorf("bgp.network-instance = %q, want %q", doc.BGP.NetworkInstance, wantInst)
	}
	if got := doc.BGP.RPKI["ipv4/unicast"]["10.0.0.0/8"]; got != wantState {
		t.Errorf("rpki state = %q, want %q", got, wantState)
	}
}

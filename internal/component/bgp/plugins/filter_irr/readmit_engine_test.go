// Design: docs/architecture/bgp/filter-irr.md -- the worker reading the peer's session before a ROUTE-REFRESH
// Related: readmit_engine.go -- sessionFromPeerAnswer, the reader under test

package filter_irr

import (
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
)

// readmitPeer is the peer the answers below name.
var readmitPeer = netip.MustParseAddr("192.0.2.1")

// TestSessionFromPeerAnswerPipedEnvelope feeds the answer the worker's own line,
// `show bgp peer | limit peer <peer> | recursive`, comes back as: the list of
// rows wrapped with the pipe metadata `| limit peer` records
// (command.injectPipeMeta).
//
// VALIDATES: the worker reads the established peer and its negotiated Route
// Refresh from the piped envelope.
// PREVENTS: decoding the answer as {"peers": [...]}, a shape `show bgp peer`
// no longer answers, which read every pass as "the answer does not name the
// peer" and dropped every held prefix instead of re-admitting it.
func TestSessionFromPeerAnswerPipedEnvelope(t *testing.T) {
	answer := json.RawMessage(`{"data":[` +
		`{"address":"192.0.2.9","name":"other","state":"idle"},` +
		`{"address":"192.0.2.1","name":"edge","state":"established","capabilities":{"negotiation-complete":true,"route-refresh":true}}` +
		`],"pipe":[{"op":"limit","arg":"peer 192.0.2.1"}]}`)
	sess, err := sessionFromPeerAnswer(answer, readmitPeer)
	if err != nil {
		t.Fatalf("sessionFromPeerAnswer(piped envelope): %v", err)
	}
	if !sess.established {
		t.Errorf("established = false, want true")
	}
	if !sess.routeRefresh {
		t.Errorf("routeRefresh = false, want true")
	}
}

// TestSessionFromPeerAnswerStates covers the answers that are well formed:
// the peer down, Route Refresh not negotiated, and no row for the peer.
//
// VALIDATES: a peer that is not established reads as down whatever its row
// lacks, an established peer's capability is read, and only a well-formed
// answer with no row for the peer reads as absent.
// PREVENTS: a configured peer with no live session, whose row has no
// capabilities branch, refused as unreadable.
func TestSessionFromPeerAnswerStates(t *testing.T) {
	tests := []struct {
		name    string
		answer  string
		want    peerSession
		wantErr error
	}{
		{
			name:   "configured peer with no session",
			answer: `[{"address":"192.0.2.1","state":"idle"}]`,
			want:   peerSession{established: false},
		},
		{
			name:   "established without route refresh",
			answer: `{"data":[{"address":"192.0.2.1","state":"established","capabilities":{"route-refresh":false}}],"pipe":[{"op":"limit","arg":"peer 192.0.2.1"}]}`,
			want:   peerSession{established: true, routeRefresh: false},
		},
		{
			name:    "no row for the peer",
			answer:  `{"data":[],"pipe":[{"op":"limit","arg":"peer 192.0.2.1"}]}`,
			wantErr: errReadmitPeerAbsent,
		},
		{
			name:    "bare list with another peer only",
			answer:  `[{"address":"192.0.2.9","state":"established","capabilities":{"route-refresh":true}}]`,
			wantErr: errReadmitPeerAbsent,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess, err := sessionFromPeerAnswer(json.RawMessage(tt.answer), readmitPeer)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("sessionFromPeerAnswer: %v", err)
			}
			if sess != tt.want {
				t.Errorf("session = %+v, want %+v", sess, tt.want)
			}
		})
	}
}

// TestSessionFromPeerAnswerRefusesOtherShapes feeds answers the worker cannot
// read.
//
// VALIDATES: each is an error other than errReadmitPeerAbsent.
// PREVENTS: a read that failed being taken for a peer the engine no longer
// has, which drops what the peer holds (docs/architecture/bgp/filter-irr.md:
// "a read that fails drops nothing").
func TestSessionFromPeerAnswerRefusesOtherShapes(t *testing.T) {
	tests := []struct {
		name   string
		answer string
	}{
		{name: "the old peers object", answer: `{"peers":[{"address":"192.0.2.1","state":"established","capabilities":{"route-refresh":true}}]}`},
		{name: "envelope without pipe", answer: `{"data":[{"address":"192.0.2.1","state":"idle"}]}`},
		{name: "envelope with empty pipe", answer: `{"data":[{"address":"192.0.2.1","state":"idle"}],"pipe":[]}`},
		{name: "envelope with a third member", answer: `{"data":[],"pipe":[{"op":"limit"}],"peers":[]}`},
		{name: "envelope with null data", answer: `{"data":null,"pipe":[{"op":"limit"}]}`},
		{name: "null", answer: `null`},
		{name: "empty", answer: ``},
		{name: "a string", answer: `"192.0.2.1"`},
		{name: "row without address", answer: `[{"state":"established"}]`},
		{name: "row with a bad address", answer: `[{"address":"not-an-ip","state":"established"}]`},
		{name: "peer row without state", answer: `[{"address":"192.0.2.1"}]`},
		{name: "established row without capabilities", answer: `[{"address":"192.0.2.1","state":"established"}]`},
		{name: "established row without route-refresh", answer: `[{"address":"192.0.2.1","state":"established","capabilities":{}}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := sessionFromPeerAnswer(json.RawMessage(tt.answer), readmitPeer)
			if err == nil {
				t.Fatalf("sessionFromPeerAnswer(%s) = nil error, want a refusal", tt.answer)
			}
			if errors.Is(err, errReadmitPeerAbsent) {
				t.Fatalf("sessionFromPeerAnswer(%s) = errReadmitPeerAbsent, want a read failure", tt.answer)
			}
		})
	}
}

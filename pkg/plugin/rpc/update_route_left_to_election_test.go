// Design: docs/architecture/api/process-protocol.md -- left-to-election of a replay-result
// Related: update_route_result.go -- ReplayResult

package rpc

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestReplayLeftToElectionCrossesRPC encodes the offer of a resend that permits an
// election, and the answer that an election decides, as a plugin in its own process
// sends and reads them.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (h): both keep their names
// and values across JSON, and the answer is no refusal. Only a canceled transaction
// can say it.
// PREVENTS: a forked bgp-rib that stops its resend at a route an election decides.
func TestReplayLeftToElectionCrossesRPC(t *testing.T) {
	offer, err := json.Marshal(UpdateRouteInput{Command: "update text", Meta: map[string]any{"replay-leave-to-election": true}})
	if err != nil {
		t.Fatal(err)
	}
	var received UpdateRouteInput
	if err := json.Unmarshal(offer, &received); err != nil {
		t.Fatal(err)
	}
	if received.Meta["replay-leave-to-election"] != any(true) {
		t.Fatalf("the offer reads %v, want the boolean true", received.Meta)
	}

	typed := &UpdateRouteOutput{ReplayResult: &ReplayResult{Phase: ReplayPhaseCancelled, TxID: 7,
		Destination: "192.0.2.70", DestinationSession: 42, Cut: 3, Digest: "aa01", LeftToElection: true}}
	encoded, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"left-to-election":true`) {
		t.Fatalf("the answer has no left-to-election: %s", encoded)
	}
	framed := new(UpdateRouteOutput)
	if err := json.Unmarshal(encoded, framed); err != nil {
		t.Fatal(err)
	}
	for transport, output := range map[string]*UpdateRouteOutput{"direct": typed, "framed": framed} {
		if err := output.Err(); err != nil {
			t.Errorf("%s: the answer reads as a refusal: %v", transport, err)
		}
		if !output.ReplayResult.LeftToElection {
			t.Errorf("%s: the answer lost its outcome", transport)
		}
	}

	committed := *typed.ReplayResult
	committed.Phase, committed.FinalMessageID = ReplayPhaseCommitted, 9
	if err := committed.Validate(); err == nil {
		t.Error("a committed transaction said that an election decides its route")
	}
}

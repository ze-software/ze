package ribevents

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
)

// TestReplayBatchJSONTagsStable pins the external JSON contract for the replay
// marker on (bgp-rib, best-change): a full-table replay batch marshals
// `"replay":true`, and an incremental batch omits the key entirely. It is
// round-trip based (decode a fixed wire literal, re-encode) so it holds both
// before and after the Replay-bool -> token-derived-marker migration
// (spec-unify-replay, A-4/AC-7). External plugin processes decode this wire, so
// the tag must never move.
func TestReplayBatchJSONTagsStable(t *testing.T) {
	// Replay batch: "replay":true survives a decode/encode round-trip.
	const replayWire = `{"protocol":"bgp","family":"ipv4/unicast","replay":true,"changes":[]}`
	var rb BestChangeBatch
	if err := json.Unmarshal([]byte(replayWire), &rb); err != nil {
		t.Fatalf("unmarshal replay: %v", err)
	}
	out, err := json.Marshal(&rb)
	if err != nil {
		t.Fatalf("marshal replay: %v", err)
	}
	if !strings.Contains(string(out), `"replay":true`) {
		t.Errorf("replay batch must marshal \"replay\":true, got %s", out)
	}

	// Incremental batch: no "replay" key on the wire.
	const incWire = `{"protocol":"bgp","family":"ipv4/unicast","changes":[]}`
	var ib BestChangeBatch
	if err := json.Unmarshal([]byte(incWire), &ib); err != nil {
		t.Fatalf("unmarshal incremental: %v", err)
	}
	out2, err := json.Marshal(&ib)
	if err != nil {
		t.Fatalf("marshal incremental: %v", err)
	}
	if strings.Contains(string(out2), `"replay"`) {
		t.Errorf("incremental batch must omit \"replay\", got %s", out2)
	}
}

// VALIDATES: BestChangeBatch.MarshalJSON and UnmarshalJSON preserve targeted
// replay correlation tokens (including the last valid targeted token
// math.MaxUint64-1), replay.Broadcast, incremental token 0, and legacy payloads
// carrying only `"replay":true` without `"replay-id"`.
// PREVENTS: forked plugin transports losing the dump correlation token or
// breaking external writers that emit only the historical `"replay"` boolean.
func TestBestChangeBatchTokenSurvivesJSON(t *testing.T) {
	cases := []struct {
		name         string
		token        uint64
		wantIsReplay bool
		wantJSONKey  string
	}{
		{
			name:         "targeted",
			token:        42,
			wantIsReplay: true,
			wantJSONKey:  `"replay-id":42`,
		},
		{
			name:         "last-valid-targeted",
			token:        math.MaxUint64 - 1,
			wantIsReplay: true,
			wantJSONKey:  `"replay-id":18446744073709551614`,
		},
		{
			name:         "broadcast",
			token:        replay.Broadcast,
			wantIsReplay: true,
			wantJSONKey:  `"replay-id":18446744073709551615`,
		},
		{
			name:         "incremental",
			token:        0,
			wantIsReplay: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := BestChangeBatch{
				Protocol: "bgp",
				Family:   family.IPv4Unicast,
				ReplayID: tc.token,
				Changes:  []BestChangeEntry{},
			}
			wire, err := json.Marshal(&in)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if tc.wantIsReplay {
				if !strings.Contains(string(wire), `"replay":true`) {
					t.Errorf("expected \"replay\":true in %s", wire)
				}
				if !strings.Contains(string(wire), tc.wantJSONKey) {
					t.Errorf("expected %s in %s", tc.wantJSONKey, wire)
				}
			} else {
				if strings.Contains(string(wire), `"replay"`) {
					t.Errorf("expected no replay field in %s", wire)
				}
				if strings.Contains(string(wire), `"replay-id"`) {
					t.Errorf("expected no replay-id field in %s", wire)
				}
			}

			// Start with a non-zero ReplayID to prove UnmarshalJSON clears
			// stale tokens when decoding an incremental payload.
			got := BestChangeBatch{ReplayID: 999}
			if err := json.Unmarshal(wire, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got.ReplayID != tc.token {
				t.Errorf("ReplayID = %d, want %d (wire: %s)", got.ReplayID, tc.token, wire)
			}
			if got.IsReplay() != tc.wantIsReplay {
				t.Errorf("IsReplay() = %v, want %v", got.IsReplay(), tc.wantIsReplay)
			}
		})
	}

	t.Run("legacy-replay-bool-only", func(t *testing.T) {
		const legacyWire = `{"protocol":"bgp","family":"ipv4/unicast","replay":true,"changes":[]}`
		var got BestChangeBatch
		if err := json.Unmarshal([]byte(legacyWire), &got); err != nil {
			t.Fatalf("unmarshal legacy: %v", err)
		}
		if got.ReplayID != replay.Broadcast {
			t.Errorf("ReplayID = %d, want replay.Broadcast (%d)", got.ReplayID, replay.Broadcast)
		}
		if !got.IsReplay() {
			t.Error("IsReplay() = false, want true")
		}
	})
}

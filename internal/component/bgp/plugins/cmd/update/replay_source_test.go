// Design: docs/architecture/api/process-protocol.md -- the received revision a forward-rail replay request names
package update

import (
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// replaySourceMeta is the metadata of a replay of a received route: the
// source 10.0.0.9 under owner 3, connection 41, received message 77, and the
// source's own Path Identifier 5.
func replaySourceMeta() map[string]any {
	return map[string]any{
		bgptypes.ReplaySourcePeerMeta:    "10.0.0.9",
		bgptypes.SourceOwnerMeta:         "3",
		bgptypes.SourceConnectionMeta:    "41",
		bgptypes.ReplaySourceMessageMeta: "77",
		bgptypes.ReplaySourcePathMeta:    "5",
	}
}

var (
	replaySourceForward  = wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: []byte{}}
	replaySourceAnnounce = wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: []byte{}}
)

// TestReplaySourceMetadataDecodesOnBothTransports reads the received revision
// of a forward-rail replay from the in-process map and from its JSON form.
//
// VALIDATES: AC-4 -- the source peer, owner, connection, received message and
// Path Identifier reach the batch the same on both transports; a source
// without ADD-PATH names no identifier, and that is not identifier zero.
// PREVENTS: a 64-bit identity read through a JSON number, and an absent Path
// Identifier read as the identifier zero of an ADD-PATH source.
func TestReplaySourceMetadataDecodesOnBothTransports(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"in-process": replaySourceMeta(),
		"json":       jsonRoundTrip(t, replaySourceMeta()),
	} {
		t.Run(name, func(t *testing.T) {
			source, err := replaySourceFromMeta(meta, replaySourceForward)
			if err != nil {
				t.Fatal(err)
			}
			want := bgptypes.ReplaySource{Peer: "10.0.0.9", Owner: 3, ConnectionID: 41, Message: 77, Path: 5, AddPath: true}
			if source != want {
				t.Fatalf("source %+v, want %+v", source, want)
			}
			if !source.Named() {
				t.Fatal("a complete source does not read as named")
			}

			meta[bgptypes.ReplaySourcePathMeta] = "0"
			source, err = replaySourceFromMeta(meta, replaySourceForward)
			if err != nil || !source.AddPath || source.Path != 0 {
				t.Fatalf("identifier zero decoded as %+v, %v, want an ADD-PATH source with identifier 0", source, err)
			}

			delete(meta, bgptypes.ReplaySourcePathMeta)
			source, err = replaySourceFromMeta(meta, replaySourceForward)
			if err != nil || source.AddPath || source.Path != 0 || !source.Named() {
				t.Fatalf("absent identifier decoded as %+v, %v, want a named source without ADD-PATH", source, err)
			}
		})
	}
}

// TestReplaySourceMetadataRefusesMissingOrConflicting refuses each defect of
// the received revision and of its scope, on both transports.
//
// VALIDATES: AC-4 -- "A replay lacking a valid held/source fence writes
// nothing": a forward-rail replay that names no source, a partial one, a zero
// identity or a malformed member is refused before it reaches the reactor, and
// so is a source beside an input the forward rail did not record.
// PREVENTS: a received route reaching the reactor with a guessed source, and
// source members nothing verifies riding an originated route.
func TestReplaySourceMetadataRefusesMissingOrConflicting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		input  wireu.PrePolicyInput
		mutate func(map[string]any)
	}{
		{name: "no source at all", input: replaySourceForward, mutate: func(meta map[string]any) { clear(meta) }},
		{name: "no peer", input: replaySourceForward, mutate: func(meta map[string]any) { delete(meta, bgptypes.ReplaySourcePeerMeta) }},
		{name: "no owner", input: replaySourceForward, mutate: func(meta map[string]any) { delete(meta, bgptypes.SourceOwnerMeta) }},
		{name: "no connection", input: replaySourceForward, mutate: func(meta map[string]any) { delete(meta, bgptypes.SourceConnectionMeta) }},
		{name: "no message", input: replaySourceForward, mutate: func(meta map[string]any) { delete(meta, bgptypes.ReplaySourceMessageMeta) }},
		{name: "peer is no address", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.ReplaySourcePeerMeta] = "client-a" }},
		{name: "zero owner", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.SourceOwnerMeta] = "0" }},
		{name: "zero connection", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.SourceConnectionMeta] = "0" }},
		{name: "zero message", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.ReplaySourceMessageMeta] = "0" }},
		{name: "owner is a number", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.SourceOwnerMeta] = 3 }},
		{name: "message is not decimal", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.ReplaySourceMessageMeta] = "0x4d" }},
		{name: "identifier past four octets", input: replaySourceForward, mutate: func(meta map[string]any) { meta[bgptypes.ReplaySourcePathMeta] = "4294967296" }},
		{name: "source beside an announce-rail input", input: replaySourceAnnounce, mutate: func(map[string]any) {}},
		{name: "source beside no input", input: wireu.PrePolicyInput{}, mutate: func(map[string]any) {}},
		{name: "lone identifier beside an announce-rail input", input: replaySourceAnnounce, mutate: func(meta map[string]any) {
			clear(meta)
			meta[bgptypes.ReplaySourcePathMeta] = "5"
		}},
	} {
		for _, transport := range []string{"in-process", "json"} {
			t.Run(tc.name+"/"+transport, func(t *testing.T) {
				meta := replaySourceMeta()
				tc.mutate(meta)
				if transport == "json" {
					meta = jsonRoundTrip(t, meta)
				}
				source, err := replaySourceFromMeta(meta, tc.input)
				if err == nil {
					t.Fatalf("decoded %+v, want a refusal", source)
				}
				if source != (bgptypes.ReplaySource{}) {
					t.Fatalf("a refusal answered the source %+v", source)
				}
			})
		}
	}
}

// TestReplaySourceMetadataAbsentIsNoSource keeps every request that names no
// received revision and carries no forward-rail input exactly as it was.
//
// VALIDATES: an ordinary command and a replay of an originated route carry no
// source and are not refused.
// PREVENTS: the source becoming a condition of every update-route request.
func TestReplaySourceMetadataAbsentIsNoSource(t *testing.T) {
	for _, input := range []wireu.PrePolicyInput{{}, replaySourceAnnounce} {
		source, err := replaySourceFromMeta(map[string]any{"replay": true}, input)
		if err != nil || source.Named() {
			t.Fatalf("rail %v decoded as %+v, %v", input.Rail, source, err)
		}
	}
}

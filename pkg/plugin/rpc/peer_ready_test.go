package rpc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPeerReadyOutputCheck judges every answer a plugin can give.
//
// VALIDATES: ready and a complete wait are answers, needs-as is one only when
// the question left the AS number out.
// PREVENTS: a wait reaching the operator with no reason or no fix, text that
// drives the operator's terminal, and an endless needs-as.
func TestPeerReadyOutputCheck(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", PeerReadyTextLenMax)
	for _, tc := range []struct {
		name     string
		out      PeerReadyOutput
		remoteAS uint32
		want     string // empty when out is an answer
	}{
		{"ready", PeerReadyOutput{Answer: PeerReadyStart}, 65001, ""},
		{"wait", PeerReadyOutput{Answer: PeerReadyWait, Reason: "no list", Fix: "fetch it"}, 65001, ""},
		{"wait at the bound", PeerReadyOutput{Answer: PeerReadyWait, Reason: long, Fix: long}, 65001, ""},
		{"needs-as without an AS", PeerReadyOutput{Answer: PeerReadyNeedsAS}, 0, ""},
		{"needs-as with an AS", PeerReadyOutput{Answer: PeerReadyNeedsAS}, 65001, "the question gave AS 65001"},
		{"no answer", PeerReadyOutput{}, 65001, "the answer is missing"},
		{"unknown answer", PeerReadyOutput{Answer: 99}, 65001, "the answer is unknown"},
		{"wait without reason", PeerReadyOutput{Answer: PeerReadyWait, Fix: "fetch it"}, 65001, "its reason is missing"},
		{"wait without fix", PeerReadyOutput{Answer: PeerReadyWait, Reason: "no list"}, 65001, "its fix is missing"},
		{"reason above the bound", PeerReadyOutput{Answer: PeerReadyWait, Reason: long + "a", Fix: "fetch it"}, 65001, "above the bound of 512"},
		{"fix of two lines", PeerReadyOutput{Answer: PeerReadyWait, Reason: "no list", Fix: "a\nb"}, 65001, "a control character at byte 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.out.Check(&PeerReadyInput{RemoteAS: tc.remoteAS})
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestPeerReadyWireForm pins the words and keys of the question and the answer,
// which a plugin with no SDK writes itself.
//
// VALIDATES: each answer round-trips through its word, an unknown word and an
// unset answer are refused, and the unknown AS number is omitted.
// PREVENTS: a word the engine reads as the zero answer without an error.
func TestPeerReadyWireForm(t *testing.T) {
	t.Parallel()
	for word, answer := range map[string]PeerReadyAnswer{
		"ready": PeerReadyStart, "wait": PeerReadyWait, "needs-as": PeerReadyNeedsAS,
	} {
		wire, err := json.Marshal(PeerReadyOutput{Answer: answer})
		require.NoError(t, err)
		assert.JSONEq(t, `{"answer":"`+word+`"}`, string(wire))
		var out PeerReadyOutput
		require.NoError(t, json.Unmarshal(wire, &out))
		assert.Equal(t, answer, out.Answer)
	}

	var out PeerReadyOutput
	require.ErrorContains(t, json.Unmarshal([]byte(`{"answer":"yes"}`), &out), `unknown peer-ready answer "yes"`)
	_, err := json.Marshal(PeerReadyOutput{})
	require.Error(t, err)

	question, err := json.Marshal(PeerReadyInput{Peer: "p1", Address: "192.0.2.1", Filters: []string{"import"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"peer":"p1","address":"192.0.2.1","filters":["import"]}`, string(question))
}

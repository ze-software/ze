// Design: docs/architecture/ssh/README.md -- the two SSH global requests of commit monitored
// Related: heartbeat_wire.go -- the payloads these tests judge

package sshclient

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// heartbeatBounds is each edge of the range of both settings.
var heartbeatBounds = []struct {
	value uint8
	valid bool
}{{0, false}, {1, true}, {60, true}, {61, false}, {255, false}}

// TestHeartbeatValueBounds drives every way a value enters the codec with each
// edge of the range: the constructors of both ends and both decoders.
//
// VALIDATES: 1 and 60 are accepted, 0 and 61 are refused, and the refusal names
// the setting and the value.
// PREVENTS: a router that runs a monitored commit with a value a client sent out
// of range, and a client that shows one.
func TestHeartbeatValueBounds(t *testing.T) {
	judge := func(t *testing.T, setting string, value uint8, valid bool, err error) {
		t.Helper()
		if valid {
			require.NoError(t, err)
			return
		}
		var refused *HeartbeatRangeError
		require.ErrorAs(t, err, &refused)
		assert.Equal(t, HeartbeatRangeError{Setting: setting, Value: value}, *refused)
	}
	for _, tc := range heartbeatBounds {
		_, err := NewHeartbeatTiming(tc.value, 3)
		judge(t, "interval", tc.value, tc.valid, err)
		_, err = NewHeartbeatTiming(1, tc.value)
		judge(t, "loss-limit", tc.value, tc.valid, err)

		_, err = OperatorHeartbeat{}.WithInterval(tc.value)
		judge(t, "interval", tc.value, tc.valid, err)
		_, err = OperatorHeartbeat{}.WithLossLimit(tc.value)
		judge(t, "loss-limit", tc.value, tc.valid, err)

		_, err = ParseOperatorHeartbeat([]byte{1, tc.value, 0, 0})
		judge(t, "interval", tc.value, tc.valid, err)
		_, err = ParseOperatorHeartbeat([]byte{0, 0, 1, tc.value})
		judge(t, "loss-limit", tc.value, tc.valid, err)

		_, err = ParseHeartbeatMessage([]byte{tc.value, 3, 0, 0, 0, 0, 0, 0, 0, 1})
		judge(t, "interval", tc.value, tc.valid, err)
		_, err = ParseHeartbeatMessage([]byte{1, tc.value, 0, 0, 0, 0, 0, 0, 0, 1})
		judge(t, "loss-limit", tc.value, tc.valid, err)
	}
}

// TestHeartbeatPayloadLayout pins the octets of each payload and reads them back.
//
// VALIDATES: the layout in heartbeat_wire.go, a value that is not set is told
// apart from one that is, and the timing that the two ends derive.
// PREVENTS: two ends of different releases that read each other's fields at
// another offset.
func TestHeartbeatPayloadLayout(t *testing.T) {
	assert.Equal(t, []byte{0, 0, 0, 0}, OperatorHeartbeat{}.Payload())
	interval, err := OperatorHeartbeat{}.WithInterval(5)
	require.NoError(t, err)
	assert.Equal(t, []byte{1, 5, 0, 0}, interval.Payload())
	both, err := interval.WithLossLimit(10)
	require.NoError(t, err)
	assert.Equal(t, []byte{1, 5, 1, 10}, both.Payload())
	for _, want := range []OperatorHeartbeat{{}, interval, both} {
		got, err := ParseOperatorHeartbeat(want.Payload())
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, set := interval.LossLimit()
	assert.False(t, set)

	timing, err := NewHeartbeatTiming(5, 10)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, timing.Interval())
	assert.Equal(t, 50*time.Second, timing.LossTime())
	message, err := NewHeartbeatMessage(timing, 258)
	require.NoError(t, err)
	assert.Equal(t, []byte{5, 10, 0, 0, 0, 0, 0, 0, 1, 2}, message.Payload())
	gotMessage, err := ParseHeartbeatMessage(message.Payload())
	require.NoError(t, err)
	assert.Equal(t, message, gotMessage)

	answer := HeartbeatAnswer{Apply: 258, LoginWorked: true}
	assert.Equal(t, []byte{0, 0, 0, 0, 0, 0, 1, 2, 1}, answer.Payload())
	gotAnswer, err := ParseHeartbeatAnswer(answer.Payload())
	require.NoError(t, err)
	assert.Equal(t, answer, gotAnswer)
}

// VALIDATES: a payload of another length, and one that names apply 0, are
// refused.
// PREVENTS: a short payload read as zero values, and a long one read in part.
func TestHeartbeatPayloadRefused(t *testing.T) {
	parsers := map[string]struct {
		octets int
		parse  func([]byte) error
	}{
		"announcement": {4, func(b []byte) error { _, err := ParseOperatorHeartbeat(b); return err }},
		"heartbeat":    {10, func(b []byte) error { _, err := ParseHeartbeatMessage(b); return err }},
		"answer":       {9, func(b []byte) error { _, err := ParseHeartbeatAnswer(b); return err }},
	}
	for name, tc := range parsers {
		t.Run(name, func(t *testing.T) {
			payload := make([]byte, tc.octets+1)
			for i := range payload {
				payload[i] = 1
			}
			require.NoError(t, tc.parse(payload[:tc.octets]))
			require.Error(t, tc.parse(nil))
			require.Error(t, tc.parse(payload[:tc.octets-1]))
			require.Error(t, tc.parse(payload))
		})
	}

	_, err := ParseHeartbeatMessage([]byte{1, 3, 0, 0, 0, 0, 0, 0, 0, 0})
	require.ErrorIs(t, err, errHeartbeatApplyMissing)
	_, err = ParseHeartbeatAnswer([]byte{0, 0, 0, 0, 0, 0, 0, 0, 1})
	require.ErrorIs(t, err, errHeartbeatApplyMissing)
	_, err = NewHeartbeatMessage(HeartbeatTiming{}, 1)
	require.Error(t, err)
}

// FuzzHeartbeatPayload gives the three decoders octets that the other end chose.
//
// VALIDATES: no input panics a decoder, and whatever one accepts encodes and
// decodes to the same value.
func FuzzHeartbeatPayload(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{1, 5, 1, 10})
	f.Add([]byte{5, 10, 0, 0, 0, 0, 0, 0, 1, 2})
	f.Add([]byte{0, 0, 0, 0, 0, 0, 1, 2, 1})
	f.Fuzz(func(t *testing.T, payload []byte) {
		if heartbeat, err := ParseOperatorHeartbeat(payload); err == nil {
			again, err := ParseOperatorHeartbeat(heartbeat.Payload())
			require.NoError(t, err)
			require.Equal(t, heartbeat, again)
		}
		if message, err := ParseHeartbeatMessage(payload); err == nil {
			again, err := ParseHeartbeatMessage(message.Payload())
			require.NoError(t, err)
			require.Equal(t, message, again)
		}
		if answer, err := ParseHeartbeatAnswer(payload); err == nil {
			again, err := ParseHeartbeatAnswer(answer.Payload())
			require.NoError(t, err)
			require.Equal(t, answer, again)
		}
	})
}

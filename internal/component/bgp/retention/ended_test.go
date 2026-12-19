// Design: docs/guide/graceful-restart.md -- the end of a peer's retention.
package retention

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRetentionEndedCodec carries the event through its envelope.
//
// VALIDATES: the full-width owner and the address survive, and the event is
// registered, so the engine can emit it and a plugin can subscribe to it.
// PREVENTS: an owner above 2^53 rounded by a JSON reader; an event that names no
// peer read as one that ends some peer's retention; a cleanup or a verdict read
// as the end of a retention.
func TestRetentionEndedCodec(t *testing.T) {
	require.True(t, events.IsValidEvent(Namespace, EndedEventType))
	payload, err := EncodeEnded(math.MaxUint64, "2001:db8:0::1")
	require.NoError(t, err)
	require.JSONEq(t, `{"peer-owner":"18446744073709551615","peer-address":"2001:db8::1"}`, payload)

	encoded, err := json.Marshal(rpc.EventEnvelope{Namespace: Namespace, Event: EndedEventType, Payload: json.RawMessage(payload)})
	require.NoError(t, err)
	envelope, matched := AcceptsEnded(string(encoded))
	require.True(t, matched)
	ended, err := DecodeEnded(envelope)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ended.Owner())
	require.Equal(t, "2001:db8::1", ended.Address().String())

	for _, other := range []string{EventType, CleanupEventType} {
		encoded, err := json.Marshal(rpc.EventEnvelope{Namespace: Namespace, Event: other, Payload: json.RawMessage(payload)})
		require.NoError(t, err)
		_, matched := AcceptsEnded(string(encoded))
		require.False(t, matched, other)
	}
	_, matched = AcceptsEnded(`{"type":"bgp","bgp":{"message":{"type":"eor"}}}`)
	require.False(t, matched)

	_, err = EncodeEnded(0, "192.0.2.50")
	require.ErrorIs(t, err, errEndedNoOwner)
	_, err = EncodeEnded(1701, "")
	require.Error(t, err)
	for _, bad := range []string{
		`{"peer-owner":"0","peer-address":"192.0.2.50"}`,
		`{"peer-owner":"1701","peer-address":"bad"}`,
		`{"peer-owner":"1701"}`,
		`{"peer-address":"192.0.2.50"}`,
	} {
		_, err := DecodeEnded(rpc.EventEnvelope{Payload: json.RawMessage(bad)})
		require.Error(t, err, bad)
	}
}

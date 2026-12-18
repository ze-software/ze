// Design: docs/architecture/api/process-protocol.md -- early resource release keeps the joined completion.
package rpc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRequestReceiverReleaseKeepsIDAndCompletion releases request 7's resource
// while its reply is still to be written, then admits request 8 for it.
//
// VALIDATES: the release frees only the resource. ID 7 still refuses reuse,
// canceling 7 still waits for its Finish, and that Finish leaves request 8's
// claim in place.
// PREVENTS: an early release that acknowledges a cancellation before the
// writer joined, or a late Finish that lets a third request in beside 8.
func TestRequestReceiverReleaseKeepsIDAndCompletion(t *testing.T) {
	const method = "ze-plugin-engine:receiver-release-test"
	receiver := NewRequestReceiver(t.Context(), func(*Request) (RequestScope, error) {
		return NewRequestScope(method, uint64(3), time.Now().Add(time.Minute)), nil
	})
	defer receiver.CancelAll()
	first, err := receiver.Admit(&Request{ID: 7, Method: method})
	require.NoError(t, err)
	first.ReleaseResource()
	first.ReleaseResource()

	second, err := receiver.Admit(&Request{ID: 8, Method: method})
	require.NoError(t, err, "the released resource admits the next request")
	defer second.Finish()
	_, err = receiver.Admit(&Request{ID: 7, Method: method})
	var collision *RequestIDCollision
	require.ErrorAs(t, err, &collision, "the released request still owns its ID")

	joined := make(chan error, 1)
	go func() {
		_, err := receiver.CancelAndJoin(t.Context(), 7, method)
		joined <- err
	}()
	select {
	case <-first.Context.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the released request was not canceled")
	}
	select {
	case err := <-joined:
		t.Fatalf("cancellation settled before the reply attempt finished: %v", err)
	default:
	}
	first.Finish()
	require.NoError(t, <-joined)
	require.NoError(t, second.Context.Err())

	third, err := receiver.Admit(&Request{ID: 9, Method: method})
	require.Error(t, err, "the second request still holds the resource")
	third.Finish()
	active, resources := receiver.Counts()
	require.Equal(t, 1, active)
	require.Equal(t, 1, resources)
}

// Design: docs/architecture/exabgp-bridge.md -- one script cannot stall another, command acknowledgments, and shutdown line delivery
// Related: script.go, fleet.go

package bridgerun

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

// gatedWriter blocks its first Write until release is closed, letting a test
// fill the event queue deterministically before unblocking the writer loop.
type gatedWriter struct {
	firstStarted chan struct{}
	release      chan struct{}
	once         sync.Once
	mu           sync.Mutex
	buf          bytes.Buffer
	closed       bool
}

func (w *gatedWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		close(w.firstStarted)
		<-w.release
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *gatedWriter) Close() error {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	return nil
}

func (w *gatedWriter) output() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// TestScriptAckAndShutdownNotDroppedWhenEventQueueFull verifies that command
// replies and the shutdown line are delivered even when a burst of BGP events
// has filled the bounded event queue.
//
// VALIDATES: filling the event queue to queueDepth does not drop a `done`
// acknowledgment written through script.writer() or the shutdown line written
// by Fleet.Shutdown.
// PREVENTS: ExaBGP scripts deadlocking waiting for `done`/`error` during an
// UPDATE burst, or missing their ExaBGP shutdown notification when stopped
// under load.
func TestScriptAckAndShutdownNotDroppedWhenEventQueueFull(t *testing.T) {
	var setting atomic.Uint32
	s := newScript(slogutil.DiscardLogger(), bridge.Translator{}, &setting, Script{
		Name:    "burst",
		Encoder: bridge.EncoderText,
	})
	gw := &gatedWriter{
		firstStarted: make(chan struct{}),
		release:      make(chan struct{}),
	}
	drained := make(chan struct{})
	reaped := make(chan struct{})
	close(reaped)

	s.stdin = gw
	s.drained = drained
	s.reaped = reaped

	go s.writeLoop(drained)

	// Send one event to pin writeLoop inside gatedWriter.Write, then fill the
	// entire bounded event queue plus one extra event so the queue is saturated.
	s.send([]byte("event-0\n"))
	<-gw.firstStarted
	for range queueDepth + 1 {
		s.send([]byte("event-burst\n"))
	}

	// Write a command acknowledgment while the event queue is completely full.
	_, err := s.writer(context.Background()).Write([]byte("done\n"))
	require.NoError(t, err)

	// Run Fleet.Shutdown while the event queue is still completely full;
	// wait until closeWithShutdown has closed s.closing before unblocking the
	// writer so Shutdown is proven while s.queue is 100% saturated.
	fleet := &Fleet{log: slogutil.DiscardLogger(), scripts: []*script{s}}
	doneShutdown := make(chan struct{})
	go func() {
		defer close(doneShutdown)
		fleet.Shutdown()
	}()

	<-s.closing
	close(gw.release)
	<-doneShutdown
	<-drained

	wantShutdown, err := bridge.ShutdownLine(bridge.FormatV4Text)
	require.NoError(t, err)

	got := gw.output()
	assert.Contains(t, got, "done\n", "command ack must not be dropped when the event queue is full")
	assert.True(t, strings.HasSuffix(got, string(wantShutdown)),
		"shutdown line must be delivered at the end before stdin EOF, got tail %q",
		got[max(0, len(got)-80):])
}

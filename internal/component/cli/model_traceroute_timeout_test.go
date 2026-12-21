// Related: model_traceroute.go -- parseTracerouteMonitorArgs and the two traceroute views

package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTracerouteViewsPassTheTimeout opens both traceroute views and reads the
// wait their first round is started with.
//
// VALIDATES: the timeout of monitor traceroute is the wait of each round of
// the live views, 1s when absent.
// PREVENTS: a live view refusing the timeout the model declares, or running
// its rounds with another wait.
func TestTracerouteViewsPassTheTimeout(t *testing.T) {
	for _, tc := range []struct {
		line string
		want time.Duration
	}{
		{"monitor traceroute 192.0.2.1", time.Second},
		{"monitor traceroute 192.0.2.1 timeout 5s", 5 * time.Second},
		{"monitor traceroute timeout 30s 192.0.2.1 max-hops 4", 30 * time.Second},
		{"monitor traceroute 192.0.2.1 timeout 5s | log", 5 * time.Second},
	} {
		var waits []time.Duration
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		m.setTracerouteFactory(func(_ context.Context, target string, _ int, wait time.Duration) (<-chan map[string]any, context.CancelFunc, error) {
			assert.Equal(t, "192.0.2.1", target, tc.line)
			waits = append(waits, wait)
			return make(chan map[string]any), func() {}, nil
		})
		start := m.startTraceroute
		if isPipedTracerouteMonitorCommand(tc.line) {
			start = m.startTraceroutePiped
		}
		require.NotNil(t, start(tc.line), "%s: %s", tc.line, m.statusMessage)
		assert.Equal(t, []time.Duration{tc.want}, waits, tc.line)
	}
}

// TestTracerouteViewRefusesABadTimeout opens the view with a timeout no round
// can wait and proves no round starts.
//
// VALIDATES: a timeout outside 1s to 30s, or with no value, is refused with
// the range and an example.
// PREVENTS: a bad timeout replaced by the default.
func TestTracerouteViewRefusesABadTimeout(t *testing.T) {
	for _, words := range []string{"timeout", "timeout soon", "timeout 500ms", "timeout 31s"} {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		m.setTracerouteFactory(func(context.Context, string, int, time.Duration) (<-chan map[string]any, context.CancelFunc, error) {
			t.Errorf("%q started a round", words)
			return make(chan map[string]any), func() {}, nil
		})
		assert.Nil(t, m.startTraceroute("monitor traceroute 192.0.2.1 "+words), words)
		assert.Contains(t, m.statusMessage, "timeout must be 1s to 30s", words)
	}
}

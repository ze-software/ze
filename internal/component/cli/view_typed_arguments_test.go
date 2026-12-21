// Related: model_traceroute.go -- parseTracerouteMonitorArgs and the two traceroute views
// Related: model_ping.go -- parsePingMonitorArgs

package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// probedLine is what a live view's first round was started with.
type probedLine struct {
	target string
	hops   int
}

// typeProbeLine types line at the prompt of a model whose ping and traceroute
// factories record what they are started with, and answers the model and the
// rounds started.
func typeProbeLine(t *testing.T, line string) (Model, []probedLine) {
	t.Helper()
	var started []probedLine
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width, m.height = 120, 40
	m.SetViewFactory(ViewKeyTraceroute, TracerouteFactory(func(_ context.Context, target string, hops int, _ time.Duration) (<-chan map[string]any, context.CancelFunc, error) {
		started = append(started, probedLine{target: target, hops: hops})
		return make(chan map[string]any), func() {}, nil
	}))
	m.SetViewFactory(ViewKeyPing, PingFactory(func(_ context.Context, target string, _, _ time.Duration, _, _ int) (<-chan map[string]any, context.CancelFunc, error) {
		started = append(started, probedLine{target: target})
		return make(chan map[string]any), func() {}, nil
	}))
	typed, _ := typeViewLine(t, &m, line)
	return typed, started
}

// TestTypedProbeViewsTakeTheDestinationKeyword types both live probe commands
// with the target behind the keyword their models declare.
//
// VALIDATES: `monitor traceroute destination <host>` and `monitor ping
// destination <host>` open the view on that host, as the bare word does.
// PREVENTS: the view reading the keyword as the host and refusing the host as
// an unexpected argument.
func TestTypedProbeViewsTakeTheDestinationKeyword(t *testing.T) {
	for _, tc := range []struct {
		line string
		want probedLine
	}{
		{"monitor traceroute 192.0.2.1", probedLine{"192.0.2.1", 16}},
		{"monitor traceroute destination 192.0.2.1", probedLine{"192.0.2.1", 16}},
		{"monitor traceroute max-hops 4 destination 192.0.2.1 timeout 5s", probedLine{"192.0.2.1", 4}},
		{"monitor traceroute destination 192.0.2.1 | log", probedLine{"192.0.2.1", 16}},
		{"monitor ping destination 192.0.2.1", probedLine{target: "192.0.2.1"}},
		{"monitor ping count 3 destination 192.0.2.1 | log", probedLine{target: "192.0.2.1"}},
	} {
		t.Run(tc.line, func(t *testing.T) {
			m, started := typeProbeLine(t, tc.line)
			require.NotNil(t, m.activeView, m.statusMessage)
			assert.Equal(t, []probedLine{tc.want}, started)
		})
	}
}

// TestTypedProbeViewsRefuseABadDestination types lines that name no host, or
// two of them.
//
// VALIDATES: each line is refused with the word at fault, and starts no round.
// PREVENTS: a second host replacing the first one in silence.
func TestTypedProbeViewsRefuseABadDestination(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"monitor traceroute destination", "destination needs a host or an address"},
		{"monitor traceroute 192.0.2.1 destination 192.0.2.2", "unexpected argument: destination"},
		{"monitor traceroute destination 192.0.2.1 192.0.2.2", "unexpected argument: 192.0.2.2"},
		{"monitor traceroute 192.0.2.1 max-hops", "max-hops needs a value from 1 to 64"},
		{"monitor ping destination", "destination needs a host or an address"},
		{"monitor ping 192.0.2.1 destination 192.0.2.2", "unexpected argument: destination"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			m, started := typeProbeLine(t, tc.line)
			assert.Nil(t, m.activeView)
			assert.Empty(t, started)
			assert.Contains(t, m.statusMessage, tc.want)
		})
	}
}

// TestTracerouteViewsRefuseABadMaxHops types max-hops values around the range
// the model allows. The last bad one is 2^64 + 1, which wraps around to 1.
//
// VALIDATES: both traceroute views, and the log form, refuse a value outside 1
// to 64 with the value and the range, and start no round. Both ends of the range
// open the view with the hops typed.
// PREVENTS: a trace of 16 hops shown to an operator who typed 100.
func TestTracerouteViewsRefuseABadMaxHops(t *testing.T) {
	for _, chain := range []string{"", " | json", " | log"} {
		t.Run("view"+chain, func(t *testing.T) {
			for _, typed := range []string{"0", "65", "100", "-4", "many", "18446744073709551617"} {
				m, started := typeProbeLine(t, "monitor traceroute 192.0.2.1 max-hops "+typed+chain)
				assert.Nil(t, m.activeView, typed)
				assert.Empty(t, started, typed)
				assert.Contains(t, m.statusMessage, "max-hops must be 1 to 64, not "+typed+",")
			}
			for typed, hops := range map[string]int{"1": 1, "64": 64} {
				m, started := typeProbeLine(t, "monitor traceroute 192.0.2.1 max-hops "+typed+chain)
				require.Equal(t, []probedLine{{"192.0.2.1", hops}}, started, m.statusMessage)
				assert.NotNil(t, m.activeView, typed)
			}
		})
	}
}

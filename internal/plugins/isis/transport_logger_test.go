// Design: docs/architecture/isis/isis-4-component-config.md -- the registration's logger hook reaches the transport
// Related: register.go -- ConfigureEngineLogger, the hook under test
//
// VALIDATES: the IS-IS registration's ConfigureEngineLogger hook, the one the
// in-process runner calls when it starts the plugin, installs the daemon logger
// in the transport package as well as the component, so a transport warning
// ("the circuit stopped receiving") reaches the daemon log, and one runtime
// level change reaches the logger both use.
// PREVENTS: the transport keeping its default discard logger, which dropped
// every transport warning, a circuit whose receive path ended among them.
package isis

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
)

// receiveEndedWarning opens the line Transport.receiveEnded logs when a
// circuit's receive path ends while the circuit is open.
const receiveEndedWarning = "isis/transport: the circuit stopped receiving"

// endingBackend hands out fake circuits and keeps each one, so a test can end a
// circuit's receive path the way a socket reader that returned does: by
// closing its Recv channel while the circuit is still open.
type endingBackend struct {
	mu       sync.Mutex
	circuits map[string]*fakeCircuit
}

func (b *endingBackend) OpenCircuit(name string) (transport.CircuitHandle, error) {
	c := &fakeCircuit{name: name, recv: make(chan transport.RawFrame)}
	b.mu.Lock()
	b.circuits[name] = c
	b.mu.Unlock()
	return c, nil
}

func (b *endingBackend) circuit(name string) *fakeCircuit {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.circuits[name]
}

// ringHasWarning reports whether the daemon log ring holds a WARN line of
// component, logged at or after since, whose message starts with prefix.
func ringHasWarning(t *testing.T, component, prefix string, since time.Time) bool {
	t.Helper()
	entries, err := slogutil.GlobalLogRing().Snapshot(0, "warn", component)
	if err != nil {
		t.Fatalf("log ring snapshot: %v", err)
	}
	for _, e := range entries {
		if e.Timestamp.Before(since) {
			continue
		}
		if strings.HasPrefix(e.Message, prefix) {
			return true
		}
	}
	return false
}

func TestISISRegistrationLogsTransportWarnings(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(componentName)
	if !ok {
		t.Fatalf("%s is not registered", componentName)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", componentName)
	}
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		transport.SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(componentName)
	})

	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(componentName)

	ctx := context.Background()
	if err := slogutil.SetLevel(componentName, "info"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	if !logger().Enabled(ctx, slog.LevelInfo) {
		t.Fatal("request log level isis info did not reach the component's logger")
	}
	if err := slogutil.SetLevel(componentName, "warn"); err != nil {
		t.Fatalf("set level: %v", err)
	}

	be := &endingBackend{circuits: make(map[string]*fakeCircuit)}
	tr := transport.New(be)
	t.Cleanup(tr.Close)
	down := make(chan struct{})
	var downOnce sync.Once
	tr.OnCircuitDown(func(int, string, transport.CircuitID) {
		downOnce.Do(func() { close(down) })
	})
	const name = "isis-log0"
	tr.EnableInterface(name, transport.Level1)
	if err := tr.HandleLinkUp(name); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	c := be.circuit(name)
	if c == nil {
		t.Fatal("the transport opened no circuit")
	}

	since := time.Now()
	c.once.Do(func() { close(c.recv) })
	// receiveEnded logs its warning before it takes the circuit down, so the
	// down callback firing means the line was logged.
	select {
	case <-down:
	case <-time.After(5 * time.Second):
		t.Fatal("the circuit whose receive path ended was never taken down")
	}

	if !ringHasWarning(t, componentName, receiveEndedWarning, since) {
		t.Fatalf("the daemon log holds no %q line: the transport still logs to its discard default", receiveEndedWarning)
	}
}

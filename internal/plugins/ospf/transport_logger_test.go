// Design: docs/architecture/ospf/ospf-4-component-config.md -- the registration's logger hook reaches both transports
// Related: register.go -- ConfigureEngineLogger, the hook under test
//
// VALIDATES: the OSPF registration's ConfigureEngineLogger hook, the one the
// in-process runner calls when it starts the plugin, installs the daemon logger
// in the OSPFv3 transport package, so an OSPFv3 transport warning ("the
// interface stopped receiving") reaches the daemon log; and the component, the
// OSPFv2 transport and the OSPFv3 transport share one logger, so a runtime
// level change reaches the component's logger.
// PREVENTS: the OSPFv3 transport keeping its default discard logger, which
// dropped every OSPFv3 transport warning; and a second slogutil.Logger call for
// the same subsystem, which left the component's logger on a level that
// `request log level ospf` no longer reaches.
package ospf

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

// v3ReceiveEndedWarning opens the line the OSPFv3 Transport.receiveEnded logs
// when an interface's receive path ends while the interface is open.
const v3ReceiveEndedWarning = "ospfv3/transport: the interface stopped receiving"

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

func TestOSPFRegistrationLogsTransportWarnings(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(Namespace)
	if !ok {
		t.Fatalf("%s is not registered", Namespace)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", Namespace)
	}
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		transport.SetLogger(slogutil.DiscardLogger())
		ospfv3transport.SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(Namespace)
	})

	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(Namespace)

	ctx := context.Background()
	if err := slogutil.SetLevel(Namespace, "info"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	if !logger().Enabled(ctx, slog.LevelInfo) {
		t.Fatal("request log level ospf info did not reach the component's logger: the hook made more than one logger for the subsystem")
	}
	if err := slogutil.SetLevel(Namespace, "warn"); err != nil {
		t.Fatalf("set level: %v", err)
	}

	be := &fakeV6Backend{}
	tr := ospfv3transport.New(be)
	t.Cleanup(tr.Close)
	down := make(chan struct{})
	var downOnce sync.Once
	tr.OnInterfaceDown(func(int, string) {
		downOnce.Do(func() { close(down) })
	})
	const name = "ospf-log0"
	tr.EnableInterface(name, 0)
	if err := tr.HandleLinkUp(name); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	be.mu.Lock()
	h := be.handles[name]
	be.mu.Unlock()
	if h == nil {
		t.Fatal("the transport opened no interface")
	}

	since := time.Now()
	h.once.Do(func() { close(h.recv) })
	// receiveEnded logs its warning before it takes the interface down, so the
	// down callback firing means the line was logged.
	select {
	case <-down:
	case <-time.After(5 * time.Second):
		t.Fatal("the interface whose receive path ended was never taken down")
	}

	if !ringHasWarning(t, Namespace, v3ReceiveEndedWarning, since) {
		t.Fatalf("the daemon log holds no %q line: the OSPFv3 transport still logs to its discard default", v3ReceiveEndedWarning)
	}
}

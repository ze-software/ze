// Design: docs/architecture/api/process-protocol.md -- VPP lifecycle event bus subscription fixture
// Related: internal/core/vpp/events/events.go -- VPP namespace and lifecycle event names
// Related: fixture.go -- answerQuery, newObserver, and nsReceiveDecls helpers

package fixture

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppEventObserverFixture          = "vpp/vpp-event-sub-observer"
	vppLifecycleIfaceObserverFixture = "vpp/vpp-lifecycle-iface-observer"
)

type vppEventRecord struct {
	Namespace string          `json:"namespace"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

func init() {
	Register("vpp/vpp-event-subscription", vppEventSubscriptionDriver)
	Register(vppEventObserverFixture, vppEventSubObserver)
	Register(vppLifecycleIfaceObserverFixture, vppLifecycleIfaceObserver)
}

func vppAllEventNames() []string {
	return []string{
		vppevents.EventConnected,
		vppevents.EventDisconnected,
		vppevents.EventReconnected,
		vppevents.EventLost,
		vppevents.EventAdopted,
		vppevents.EventWithdrawn,
		vppevents.EventRecovered,
	}
}

// vppEventSubObserver runs as an external bus endpoint subscribing to all 7
// vpp lifecycle events, signaling readiness via args[1], and logging received
// vpp events as JSON lines to args[0].
func vppEventSubObserver(ctx context.Context, args []string) error {
	reg := &sdk.Registration{
		Receives: nsReceiveDecls(vppevents.Namespace, vppAllEventNames(), nil),
	}
	answered, err := answerQuery(reg)
	if err != nil {
		return err
	}
	if answered {
		return nil
	}
	if len(args) != 2 {
		return errors.New("vpp/vpp-event-sub-observer requires <event-log-path> <ready-file-path>")
	}
	if args[0] == "" {
		return errors.New("vpp/vpp-event-sub-observer event log path is empty")
	}
	if args[1] == "" {
		return errors.New("vpp/vpp-event-sub-observer ready file path is empty")
	}

	logFile, err := os.OpenFile(args[0], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // fixture scratch log inside temp dir
	if err != nil {
		return fmt.Errorf("open vpp event log %s: %w", args[0], err)
	}
	defer logFile.Close() //nolint:errcheck // observer shutdown cleanup

	plugin, err := newObserver("vpp-event-sub-observer")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // observer shutdown cleanup
	plugin.SetEnvelope(true)
	plugin.OnStarted(func(context.Context) error {
		return os.WriteFile(args[1], []byte("ready\n"), 0o600)
	})

	var writeMu sync.Mutex
	plugin.OnEvent(func(raw string) error {
		env, parseErr := rpc.ParseEventEnvelope(raw)
		if parseErr != nil {
			return parseErr
		}
		if env.Namespace != vppevents.Namespace {
			return nil
		}
		encoded, marshalErr := json.Marshal(vppEventRecord{
			Namespace: env.Namespace,
			Event:     env.Event,
			Payload:   env.Payload,
		})
		if marshalErr != nil {
			return marshalErr
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, writeErr := logFile.Write(append(encoded, '\n'))
		return writeErr
	})
	return plugin.Run(ctx, reg)
}

func ifaceLifecycleEventNames() []string {
	return []string{
		ifaceevents.EventUp,
		ifaceevents.EventDown,
		ifaceevents.EventAddrAdded,
		ifaceevents.EventAddrRemoved,
		ifaceevents.EventInstanceAddrAdded,
		ifaceevents.EventInstanceAddrRemoved,
	}
}

// vppLifecycleIfaceObserver subscribes to interface up/down and address lifecycle
// events and appends {namespace, event, payload} JSON lines to args[0].
func vppLifecycleIfaceObserver(ctx context.Context, args []string) error {
	reg := &sdk.Registration{
		Receives: nsReceiveDecls(ifaceevents.Namespace, ifaceLifecycleEventNames(), nil),
	}
	answered, err := answerQuery(reg)
	if err != nil {
		return err
	}
	if answered {
		return nil
	}
	if len(args) != 1 {
		return errors.New("vpp/vpp-lifecycle-iface-observer requires <event-log-path>")
	}
	if args[0] == "" {
		return errors.New("vpp/vpp-lifecycle-iface-observer event log path is empty")
	}

	logFile, err := os.OpenFile(args[0], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // fixture scratch log inside temp dir
	if err != nil {
		return fmt.Errorf("open interface lifecycle log %s: %w", args[0], err)
	}
	defer logFile.Close() //nolint:errcheck // observer shutdown cleanup

	plugin, err := newObserver("vpp-lifecycle-iface-observer")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // observer shutdown cleanup
	plugin.SetEnvelope(true)

	var writeMu sync.Mutex
	plugin.OnEvent(func(raw string) error {
		env, parseErr := rpc.ParseEventEnvelope(raw)
		if parseErr != nil {
			return parseErr
		}
		if env.Namespace != ifaceevents.Namespace {
			return nil
		}
		encoded, marshalErr := json.Marshal(vppEventRecord{
			Namespace: env.Namespace,
			Event:     env.Event,
			Payload:   env.Payload,
		})
		if marshalErr != nil {
			return marshalErr
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, writeErr := logFile.Write(append(encoded, '\n'))
		return writeErr
	})
	return plugin.Run(ctx, reg)
}

// vppEventSubscriptionDriver proves an external bus endpoint can subscribe to
// all 7 VPP lifecycle events, pass config declaration validation, and receive
// vpp:disconnected and vpp:reconnected across a VPP stub restart under exec.
func vppEventSubscriptionDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-event-subscription takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-event-sub-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch directory cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReadyPath := filepath.Join(dir, "observer.ready")
	var body textbuf.Buffer
	body.Str("environment {\n}\n").
		Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("bus { endpoint vpp-event-obs { external { run \"le test fixture ").
		Str(vppEventObserverFixture).Byte(' ').Str(eventLog).Byte(' ').Str(obsReadyPath).
		Str("\"; } encoding json; } }\n").
		Str("vpp { enabled true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n")

	ze, err := startVPPZe(ctx, body.String(), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir: dir,
		envReadyFile: readyFile,
		envLogVPP:    logLevelInfo,
		envLogBGP:    logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	const pollDelay = 100 * time.Millisecond
	if !Poll(ctx, WaitAttempts(45, pollDelay, 350), pollDelay, func() bool {
		if _, statErr := os.Stat(readyFile); statErr != nil {
			return false
		}
		if _, statErr := os.Stat(obsReadyPath); statErr != nil {
			return false
		}
		return strings.Contains(ze.output.String(), "vpp: GoVPP connected")
	}) {
		return fmt.Errorf("timed out waiting for daemon, observer subscription, and initial vpp connection (ze=%s)", ze.output.String())
	}

	// Stop the initial stub process only after the external observer finished
	// OnStarted (stage-5 subscription registered), so VPPManager emits
	// vpp:disconnected and vpp:reconnected to the live subscriber on restart.
	bundle.stopRunningStub(false)

	if !Poll(ctx, WaitAttempts(45, pollDelay, 350), pollDelay, func() bool {
		records, readErr := readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		var sawDisconnected, sawReconnected bool
		for _, rec := range records {
			if rec.Namespace != vppevents.Namespace {
				continue
			}
			switch rec.Event {
			case vppevents.EventDisconnected:
				sawDisconnected = true
			case vppevents.EventReconnected:
				sawReconnected = true
			}
		}
		return sawDisconnected && sawReconnected
	}) {
		records, _ := readVPPEventRecords(eventLog)
		return fmt.Errorf("timed out waiting for vpp:disconnected and vpp:reconnected events (saw=%v, ze=%s)", records, ze.output.String())
	}

	out := ze.output.String()
	if strings.Contains(out, "vpp: emit event failed") {
		return fmt.Errorf("vpp event emission failed during lifecycle transition (ze=%s)", out)
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	return importSay("subscribed to all 7 vpp events and observed vpp:disconnected and vpp:reconnected")
}

func readVPPEventRecords(path string) ([]vppEventRecord, error) {
	file, err := os.Open(path) //nolint:gosec // fixture scratch file inside temp dir
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open vpp event log %s: %w", path, err)
	}
	defer file.Close() //nolint:errcheck // read-only fixture log

	var out []vppEventRecord
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var record vppEventRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			break
		}
		out = append(out, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read vpp event log %s: %w", path, err)
	}
	return out, nil
}

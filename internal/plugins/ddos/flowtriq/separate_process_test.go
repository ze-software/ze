// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- separate-process lifecycle for ddos-flowtriq
// Related: register.go (runEngine, newReporterClient), reporter.go (incident state)

package flowtriq

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// forkedTestAPIBase is the api-base the test configures. Verify accepts it
// because it is https; no request goes there, because newReporterClient is
// replaced to post to the test's httptest server.
const forkedTestAPIBase = "https://flowtriq.test/api/v1"

// forkedEngine plays the daemon's half of a forked ddos-flowtriq connection: a
// bare net.Pipe, so the plugin finds no DirectBridge and no daemon Go value,
// as when it runs as its own process. It answers every request the plugin
// sends and records the Stage 1 declaration.
//
// Safe for concurrent use: serve runs on its own goroutine while the test
// reads the declaration.
type forkedEngine struct {
	t   *testing.T
	mux *rpc.MuxConn

	mu          sync.Mutex
	declaration rpc.DeclareRegistrationInput

	seen     chan string   // every request method, in arrival order
	done     chan struct{} // closed when runEngine returns
	exitCode int
}

// launchForkedReporter starts runEngine over a net.Pipe against a forkedEngine
// and returns before the plugin has declared anything.
func launchForkedReporter(ctx context.Context, t *testing.T) *forkedEngine {
	t.Helper()
	pluginEnd, engineEnd := net.Pipe()
	e := &forkedEngine{
		t:    t,
		mux:  rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		seen: make(chan string, 256),
		done: make(chan struct{}),
	}
	go e.run(pluginEnd)
	go e.serve(ctx)
	t.Cleanup(func() {
		_ = e.mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		select {
		case <-e.done:
		case <-time.After(5 * time.Second):
			t.Error("the forked ddos-flowtriq engine did not exit after its transport closed")
		}
	})
	return e
}

// run is the plugin's side: the production engine function over its end of the pipe.
func (e *forkedEngine) run(conn net.Conn) {
	e.exitCode = runEngine(conn)
	close(e.done)
}

// serve answers the plugin's requests until the connection closes.
func (e *forkedEngine) serve(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-e.mux.Requests():
			if !ok {
				return
			}
			e.answer(ctx, req)
		}
	}
}

// answer records req and sends the answer the daemon would send.
func (e *forkedEngine) answer(ctx context.Context, req *rpc.Request) {
	var err error
	if req.Method == rpc.MethodDeclareRegistration {
		var in rpc.DeclareRegistrationInput
		if jsonErr := json.Unmarshal(req.Params, &in); jsonErr != nil {
			e.t.Errorf("declare-registration params %s: %v", req.Params, jsonErr)
		}
		e.mu.Lock()
		e.declaration = in
		e.mu.Unlock()
		err = e.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
	} else {
		err = e.mux.SendOK(ctx, req.ID)
	}
	if err != nil {
		e.t.Errorf("answering %s: %v", req.Method, err)
	}
	// Only the startup waits on seen, and it sends a handful of requests, so a
	// full buffer means nobody waits any more and the method can be dropped.
	select {
	case e.seen <- req.Method:
	default:
	}
}

// waitRequest returns once the plugin has sent a request named method.
func (e *forkedEngine) waitRequest(ctx context.Context, method string) {
	e.t.Helper()
	for {
		select {
		case got := <-e.seen:
			if got == method {
				return
			}
		case <-ctx.Done():
			e.t.Fatalf("waiting for the plugin to send %s: %v", method, ctx.Err())
		}
	}
}

// callback sends one engine-to-plugin callback and fails the test on an error answer.
func (e *forkedEngine) callback(ctx context.Context, method string, input any) json.RawMessage {
	e.t.Helper()
	raw, err := e.mux.CallRPC(ctx, method, input)
	if err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
	return raw
}

// start drives the five startup stages with an enabled `ddos flowtriq` section
// at stage 2, and returns once the plugin's callback loop runs.
func (e *forkedEngine) start(ctx context.Context) {
	e.t.Helper()
	e.waitRequest(ctx, rpc.MethodDeclareRegistration)
	e.callback(ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: flowtriqConfig(forkedTestAPIBase)}},
	})
	e.waitRequest(ctx, "ze-plugin-engine:declare-capabilities")
	e.callback(ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	e.waitRequest(ctx, "ze-plugin-engine:ready")
	e.callback(ctx, rpc.MethodRuntimeReady, nil)
}

// configStatus sends a config-verify or config-apply callback and returns the
// status and error the plugin answered.
func (e *forkedEngine) configStatus(ctx context.Context, method string, input any) (status, reason string) {
	e.t.Helper()
	raw := e.callback(ctx, method, input)
	var out struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		e.t.Fatalf("%s answer %s: %v", method, raw, err)
	}
	return out.Status, out.Error
}

// deliverDetected sends one enveloped attack-detected over the plugin
// connection, as the daemon delivers a declared event to a forked plugin, and
// returns once the plugin answered it.
func (e *forkedEngine) deliverDetected(ctx context.Context) {
	e.t.Helper()
	body, err := json.Marshal(&ddosevent.AttackDetected{
		Interface: "xe0",
		Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix("192.0.2.9/32"), Proto: 17},
		Family:    ddosevent.FamilyUDPFlood,
		Severity:  ddosevent.SeverityCritical,
		PeakRxPps: 50000,
	})
	if err != nil {
		e.t.Fatalf("marshal attack-detected: %v", err)
	}
	envelope, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ddosevent.Namespace,
		Event:     ddosevent.Detected.EventType(),
		Payload:   body,
	})
	if err != nil {
		e.t.Fatalf("marshal envelope: %v", err)
	}
	e.callback(ctx, "ze-plugin-callback:deliver-event", map[string]string{"event": string(envelope)})
}

// bye sends the engine's `bye` and waits for runEngine to return 0.
func (e *forkedEngine) bye(ctx context.Context) {
	e.t.Helper()
	e.callback(ctx, "ze-plugin-callback:bye", map[string]string{"reason": "removed"})
	select {
	case <-e.done:
	case <-ctx.Done():
		e.t.Fatalf("the ddos-flowtriq engine did not stop after bye: %v", ctx.Err())
	}
	if e.exitCode != 0 {
		e.t.Fatalf("runEngine returned %d after an answered bye, want 0", e.exitCode)
	}
}

// incidentServer is the Flowtriq API as the test sees it: it records the path
// of every POST and opens every incident as inc-1.
type incidentServer struct {
	mu    sync.Mutex
	paths []string
}

func (s *incidentServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.paths = append(s.paths, r.Method+" "+r.URL.Path)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"uuid": "inc-1"})
}

func (s *incidentServer) posted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// postToIncidentServer replaces newReporterClient so every client the plugin
// builds posts to an httptest server, and returns what the server records.
func postToIncidentServer(t *testing.T) *incidentServer {
	t.Helper()
	server := &incidentServer{}
	srv := httptest.NewServer(server)
	t.Cleanup(srv.Close)
	previous := newReporterClient
	newReporterClient = func(_, apiKey, nodeUUID string, src network.SourceAddress) (*client, error) {
		return newClient(srv.URL+"/api/v1", apiKey, nodeUUID, src)
	}
	t.Cleanup(func() { newReporterClient = previous })
	return server
}

// assertReceivesDetectorEvents fails the test unless receives names each of
// the detector's four events.
func assertReceivesDetectorEvents(t *testing.T, where string, receives []rpc.MessageReceiveDecl) {
	t.Helper()
	for _, event := range []string{
		ddosevent.Detected.EventType(),
		ddosevent.Characterized.EventType(),
		ddosevent.Ongoing.EventType(),
		ddosevent.Cleared.EventType(),
	} {
		message := ddosevent.Namespace + ":" + event
		if !slices.ContainsFunc(receives, func(decl rpc.MessageReceiveDecl) bool { return decl.Message == message }) {
			t.Errorf("%s receives %+v omit %s", where, receives, message)
		}
	}
}

// TestRegistrationRunsSeparatelyAndReceivesTheDetectorEvents proves the
// registration may run as its own process and declares the detector's four
// events as receptions, the only way the daemon delivers them to a forked
// plugin.
//
// VALIDATES: ddosevent.DetectorReceives on the registry registration, and no
// RunsInProcessOnly.
// PREVENTS: a ddos-flowtriq the daemon never delivers an attack to.
func TestRegistrationRunsSeparatelyAndReceivesTheDetectorEvents(t *testing.T) {
	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("registry.Lookup(%q) = nil, want registered plugin", Name)
	}
	if reg.RunsInProcessOnly {
		t.Fatalf("registration %q sets RunsInProcessOnly, want false for process separate", Name)
	}
	if reg.CLIHandler == nil {
		t.Fatalf("registration %q has nil CLIHandler", Name)
	}
	assertReceivesDetectorEvents(t, "registration", reg.Receives)
}

// TestForkedReporterOpensAnIncidentForADeliveredAttack proves that
// ddos-flowtriq run as its own process accepts an enabled configuration at
// startup and reports an attack the daemon delivers to it: one attack-detected,
// delivered over the plugin connection, reaches the Flowtriq API as one
// incident open.
//
// VALIDATES: runEngine's configure on a connection that carries no daemon Go
// value, the Stage 1 Receives, and the OnEvent delivery into the reporter.
// PREVENTS: `deliverConfigRPC failed ... ddos-flowtriq: event bus not
// configured`, the configure refusal of a forked reporter that subscribed on
// the daemon's EventBus, which only an in-daemon plugin is handed.
// MUTATION: with the bus read back from a daemon-installed seam, configure
// fails; without the OnEvent registration or the Stage 1 Receives, no incident
// is opened.
func TestForkedReporterOpensAnIncidentForADeliveredAttack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server := postToIncidentServer(t)
	e := launchForkedReporter(ctx, t)
	e.start(ctx)

	e.mu.Lock()
	declared := e.declaration.Receives
	e.mu.Unlock()
	assertReceivesDetectorEvents(t, "Stage 1 declaration", declared)

	e.deliverDetected(ctx)
	if got := server.posted(); !slices.Equal(got, []string{"POST /api/v1/agent/incidents"}) {
		t.Fatalf("Flowtriq API requests for a delivered attack = %v, want one incident open", got)
	}

	e.bye(ctx)
}

// TestForkedReporterReportsADeliveredAttackAfterReload proves that the
// reporter a config-apply re-subscribes hears the daemon's deliveries: after
// a verify and an apply, one attack-detected delivered over the plugin
// connection reaches the Flowtriq API as one incident open.
//
// VALIDATES: runEngine keeps one dispatch for its whole run. OnEvent re-emits
// on it, and OnConfigApply subscribes the reporter on that same one.
// PREVENTS: a reload that subscribes the reporter where the delivered events
// are not re-emitted, so the plugin stops reporting after the first commit.
func TestForkedReporterReportsADeliveredAttackAfterReload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server := postToIncidentServer(t)
	e := launchForkedReporter(ctx, t)
	e.start(ctx)

	updated := `{"ddos":{"flowtriq":{"enabled":"true","api-key":"rotated-key",` +
		`"node-uuid":"abc-123","api-base":"` + forkedTestAPIBase + `","source-address":"auto"}}}`
	status, reason := e.configStatus(ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: updated}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("config-verify answered %q: %s, want %q", status, reason, rpc.StatusOK)
	}
	status, reason = e.configStatus(ctx, "ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("config-apply answered %q: %s, want %q", status, reason, rpc.StatusOK)
	}

	e.deliverDetected(ctx)
	if got := server.posted(); !slices.Equal(got, []string{"POST /api/v1/agent/incidents"}) {
		t.Fatalf("Flowtriq API requests for an attack delivered after a reload = %v, want one incident open", got)
	}

	e.bye(ctx)
}

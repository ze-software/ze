// Design: docs/architecture/api/process-protocol.md -- the bytes of Stage 1, a commit, update-route and the end of a process
// Related: ../../bgp/server/default_instance_bytes_test.go -- the same record for a peer event

package server

import (
	"bytes"
	"context"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// recordedPlugin is the plugin whose exchanges with ze the test records.
const recordedPlugin = "guard"

// The three values that differ in each run: the number of a request, the
// number of a transaction, which is a time, and a deadline.
var (
	recordedRequestID = regexp.MustCompile(`^#\d+ `)
	recordedTx        = regexp.MustCompile(`"tx-\d+"`)
	recordedDeadline  = regexp.MustCompile(`"deadline-ms":\d+`)
)

// steady replaces the three values that differ in each run. Every other byte
// stays as it was written.
func steady(line string) string {
	line = recordedRequestID.ReplaceAllString(line, "#N ")
	line = recordedTx.ReplaceAllString(line, `"tx-N"`)
	return recordedDeadline.ReplaceAllString(line, `"deadline-ms":N`)
}

// wireTap keeps every byte that a plugin reads and writes. It hides the direct
// bridge of the connection, so the SDK writes the frames that an external
// plugin writes. Safe for concurrent use.
type wireTap struct {
	net.Conn

	mu      sync.Mutex
	read    bytes.Buffer
	written bytes.Buffer
}

func (t *wireTap) Read(p []byte) (int, error) {
	n, err := t.Conn.Read(p)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.read.Write(p[:n])
	return n, err
}

// Write records first. Ze can act on the last byte before Conn.Write returns.
func (t *wireTap) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.written.Write(p)
	t.mu.Unlock()
	return t.Conn.Write(p)
}

// exchange answers the one request for method and its answer, without the
// values that differ in each run. fromPlugin says which side sent the request.
func (t *wireTap) exchange(tb testing.TB, method string, fromPlugin bool) (request, answer string) {
	tb.Helper()
	t.mu.Lock()
	toEngine, toPlugin := t.written.String(), t.read.String()
	t.mu.Unlock()
	requests, answers := toPlugin, toEngine
	if fromPlugin {
		requests, answers = toEngine, toPlugin
	}
	for line := range strings.Lines(requests) {
		id, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		name, _, _ := strings.Cut(rest, " ")
		if name != method {
			continue
		}
		require.Empty(tb, request, "ze and the plugin exchanged %s twice", method)
		request = steady(strings.TrimSuffix(line, "\n"))
		for reply := range strings.Lines(answers) {
			reply = strings.TrimSuffix(reply, "\n")
			if reply == id+" ok" || strings.HasPrefix(reply, id+" ok ") || strings.HasPrefix(reply, id+" error") {
				answer = steady(reply)
			}
		}
	}
	require.NotEmpty(tb, request, "no request %s in:\n%s", method, requests)
	require.NotEmpty(tb, answer, "no answer to %s in:\n%s", method, answers)
	return request, answer
}

// VALIDATES: on a router with the default instance only, ze and a plugin write
// the bytes of 2026-12-24: the Stage 1 request and its answer, update-route and
// its answer, the events of a commit with the answers to them, the calls that
// these events cause, and the event that a process ended. A plugin that exists
// today keeps its bytes (spec-vrf-4e-1-plugin-by-instance AC-20). The peer event
// is in internal/component/bgp/server.
// PREVENTS: a field for the network instance that a plugin of the default
// instance gets too, where the field must be absent.
// MUTATION: in declaredDiffSections (reload_tx.go), set NetworkInstance to
// "default" in place of entry.NetworkInstance, or do the same in
// config.BuildReloadSections, and the subtest of the commit is red. Add
// `"network-instance":"default"` to the Stage 1 answer
// (rpc.DeclareRegistrationOutput), to transaction.VerifyAck, to
// rpc.UpdateRouteOutput, to events.ParticipantExitEvent, or to the string that
// deliverEvent hands to a process, and the subtest of that exchange is red.
//
// Not parallel: it replaces the plugin registry of the process.
func TestDefaultInstanceKeepsItsBytes(t *testing.T) {
	t.Run("stage 1 and a commit", recordStage1AndCommit)
	t.Run("update-route", recordUpdateRoute)
	t.Run("a process ended", recordProcessEnd)
}

// recordStage1AndCommit starts the plugin and commits one change of its block
// through ReloadConfig. The test gives the running tree and the new tree. Ze
// makes the sections, the diffs, the events and the calls from them.
func recordStage1AndCommit(t *testing.T) {
	withoutOperations(t)
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	taps := make(chan *wireTap, 1)
	registerLifecyclePlugin(t, recordedPlugin, nil, func(conn net.Conn) int {
		tap := &wireTap{Conn: conn}
		taps <- tap
		p := sdk.NewWithConn(recordedPlugin, tap)
		p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
		p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
		if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{recordedPlugin}}); err != nil {
			return 1
		}
		return 0
	})
	s, _ := newLifecycleStartupServer(t)
	s.reactor = &mockReloadReactor{tree: map[string]any{recordedPlugin: map[string]any{"word": "one"}}}
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{{Name: recordedPlugin, Internal: true, Encoder: plugin.EncodingJSON}}))
	tap := <-taps

	request, answer := tap.exchange(t, "ze-plugin-engine:declare-registration", true)
	require.Equal(t, `#N ze-plugin-engine:declare-registration {"protocol-version":1,"wants-config":["guard"]}`, request)
	require.Equal(t, `#N ok {"protocol-version":1,"plugin-name":"guard","replay-result-version":1}`, answer)

	// The reload registers the two events that carry the name of the plugin. A
	// subscription looks its event up at once, so the test registers them first.
	for _, eventType := range []string{transaction.EventVerifyFor(recordedPlugin), transaction.EventApplyFor(recordedPlugin)} {
		require.NoError(t, events.RegisterEventType(txevents.Namespace, eventType))
	}
	gateway := newConfigEventGateway(s)
	var mu sync.Mutex
	emitted := make(map[string][]string)
	for _, eventType := range []string{
		transaction.EventVerifyFor(recordedPlugin), transaction.EventVerifyOK,
		transaction.EventApplyFor(recordedPlugin), transaction.EventApplyOK,
		transaction.EventCommitted, transaction.EventApplied,
	} {
		t.Cleanup(gateway.SubscribeConfigEvent(eventType, func(payload []byte) {
			mu.Lock()
			defer mu.Unlock()
			emitted[eventType] = append(emitted[eventType], steady(string(payload)))
		}))
	}

	require.NoError(t, s.ReloadConfig(t.Context(), map[string]any{recordedPlugin: map[string]any{"word": "two"}}))

	const diff = `{"root":"guard","changed":"{\"guard/word\":{\"old\":\"one\",\"new\":\"two\"}}"}`
	const phase = `{"transaction-id":"tx-N","diffs":[` + diff + `],"deadline-ms":N}`
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[string][]string{
		transaction.EventVerifyFor(recordedPlugin): {phase},
		transaction.EventVerifyOK:                  {`{"transaction-id":"tx-N","plugin":"guard","status":"ok"}`},
		transaction.EventApplyFor(recordedPlugin):  {phase},
		transaction.EventApplyOK:                   {`{"transaction-id":"tx-N","plugin":"guard","status":"ok"}`},
		transaction.EventCommitted:                 {`{"transaction-id":"tx-N"}`},
		transaction.EventApplied:                   {`{"transaction-id":"tx-N"}`},
	}, emitted)

	for _, call := range []struct{ method, params, answer string }{
		{"config-verify", `{"sections":[{"root":"guard","data":"{\"guard\":{\"word\":\"two\"}}"}]}`, `#N ok {"status":"ok"}`},
		{"config-apply", `{"sections":[` + diff + `]}`, `#N ok {"status":"ok"}`},
		{"config-committed", `{"transaction-id":"tx-N"}`, `#N ok`},
	} {
		method := "ze-plugin-callback:" + call.method
		request, answer = tap.exchange(t, method, false)
		require.Equal(t, "#N "+method+" "+call.params, request)
		require.Equal(t, call.answer, answer)
	}
}

// recordUpdateRoute records the request that the SDK writes and the answer that
// ze makes from a plugin.RouteResult. The handler of `send bgp` is in BGP,
// which the plugin server does not import, so the test hands in the
// RouteResult. The test does not see what BGP puts in it: a field that BGP
// fills for the default instance is not red here.
func recordUpdateRoute(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(authz.StoreAuthorizer{Store: authz.NewStore()})
	require.NoError(t, d.RegisterWithOptions("send bgp", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: &plugin.RouteResult{Announced: 1}}, nil
	}, "send bgp", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
	s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(s.cancel)
	proc := process.NewProcess(plugin.PluginConfig{Name: recordedPlugin})
	proc.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: busMsgBGPUpdate}}})

	client, engine := net.Pipe()
	tap := &wireTap{Conn: client}
	p := sdk.NewWithConn(recordedPlugin, tap)
	conn := plugipc.NewPluginConn(engine, engine)
	served := make(chan error, 1)
	go func() {
		request, err := conn.ReadRequest(s.ctx)
		if err == nil {
			s.dispatchPluginRPC(proc, conn, request)
		}
		served <- err
	}()
	t.Cleanup(func() {
		_ = p.Close()      // Teardown: the exchange is over.
		_ = engine.Close() // Teardown: the exchange is over.
		require.NoError(t, <-served)
	})

	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	announced, withdrawn, err := p.UpdateRoute(ctx, "p1", "update text nlri add 10.0.0.0/24")
	require.NoError(t, err)
	require.Equal(t, []uint32{1, 0}, []uint32{announced, withdrawn})

	request, answer := tap.exchange(t, "ze-plugin-engine:update-route", true)
	require.Equal(t, `#N ze-plugin-engine:update-route {"deadline-ms":N,"peer-selector":"p1","command":"update text nlri add 10.0.0.0/24","source-policy-epoch":0}`, request)
	require.Equal(t, `#N ok {"announced":1,"withdrawn":0}`, answer)
}

// recordProcessEnd ends a process and records the string that a subscribed
// process is delivered, in the two forms that a subscriber can ask for: the
// event alone, and the event in an envelope.
func recordProcessEnd(t *testing.T) {
	s := newSubscriptionServer()
	s.dispatcher = dispatch.NewDispatcher()
	watch := func(name string, ready *rpc.ReadyInput) <-chan []string {
		watcher, batches := newDeliveryProbe(t, name)
		watcher.SetRegistration(&plugin.PluginRegistration{
			Name:     name,
			Receives: []rpc.MessageReceiveDecl{{Message: events.MessageParticipantExit}},
		})
		sink := &engineStartupSink{s: s, proc: watcher}
		require.NoError(t, sink.onReady(ready))
		return batches
	}
	alone := watch("exit-watcher", &rpc.ReadyInput{})
	enveloped := watch("exit-watcher-envelope", &rpc.ReadyInput{Envelope: true})

	s.cleanupProcess(process.NewProcess(plugin.PluginConfig{Name: recordedPlugin}))

	const ended = `{"type":"bus:participant-exit","endpoint":"guard","participant":"/bus/endpoint/guard"}`
	require.Equal(t, []string{ended}, waitBatch(t, alone))
	require.Equal(t, []string{`{"namespace":"bus","event":"participant-exit","payload":` + ended + `}`}, waitBatch(t, enveloped))
}

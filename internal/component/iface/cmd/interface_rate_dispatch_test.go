// Design: docs/features/interfaces.md -- interface rate show + monitor handlers
// Related: interface_rate.go -- forwardRates, the handlers and the stream under test

package cmd_test

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	// Trigger every module and RPC registration, so the server under test
	// holds the handlers, the pipe filters and the schema the daemon holds.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// rateRequests holds each execute-command request the stand-in iface plugin
// read off its connection. Safe for concurrent use.
type rateRequests struct {
	mu     sync.Mutex
	inputs []rpc.ExecuteCommandInput
}

func (r *rateRequests) add(input rpc.ExecuteCommandInput) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inputs = append(r.inputs, input)
}

func (r *rateRequests) all() []rpc.ExecuteCommandInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]rpc.ExecuteCommandInput(nil), r.inputs...)
}

// ratePluginProcess registers on server's dispatcher a process serving
// iface.RateCommand over a real connection, wired the way a running plugin is
// (process.Process with a MuxConn), and answers each request from the plugin
// side of the connection as the iface plugin answers it. Every request is
// recorded as decoded off the wire, the only thing that crosses the process
// boundary.
func ratePluginProcess(t *testing.T, server *pluginserver.Server) *rateRequests {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = engineMux.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "interface"})
	proc.SetConn(ipc.NewMuxPluginConn(engineMux))
	proc.SetRunning(true)
	for _, result := range server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: iface.RateCommand}}) {
		require.True(t, result.OK, result.Error)
	}

	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginSide, pluginSide))
	t.Cleanup(func() { _ = pluginMux.Close() })
	requests := &rateRequests{}
	// One test-helper worker per test: it serves until the connection closes
	// at cleanup.
	go serveRates(pluginMux, requests)
	return requests
}

// serveRates answers every execute-command request on mux until it closes.
func serveRates(mux *rpc.MuxConn, requests *rateRequests) {
	for {
		select {
		case req, ok := <-mux.Requests():
			if !ok {
				return
			}
			var head rpc.AnswerTail
			var document json.RawMessage
			var input rpc.ExecuteCommandInput
			if err := json.Unmarshal(req.Params, &input); err != nil {
				head.Message = err.Error()
			} else {
				requests.add(input)
				document, head.Message = rateDocument(input)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = rpc.WriteDocumentAnswer(mux.AnswerWriter(ctx), req.ID, head, document)
			cancel()
		case <-mux.Done():
			return
		}
	}
}

// rateDocument is the iface plugin's answer to input: one rate for
// `| limit name <name>`, every rate for no operation, and a refusal for a word
// sent as an argument or any other list, as rate_command.go answers.
func rateDocument(input rpc.ExecuteCommandInput) (json.RawMessage, string) {
	if len(input.Args) > 0 {
		return nil, "the plugin was sent words: " + strings.Join(input.Args, " ")
	}
	var answer any = []iface.InterfaceRate{{Name: "eth0", RxBps: 800}, {Name: "eth1", TxPps: 3}}
	switch {
	case len(input.Pipe) == 0:
	case len(input.Pipe) == 1 && input.Pipe[0].Name == "limit" && len(input.Pipe[0].Args) == 2 && input.Pipe[0].Args[0] == "name":
		answer = iface.InterfaceRate{Name: input.Pipe[0].Args[1], RxBps: 800}
	default:
		return nil, "the plugin cannot narrow by this pipe"
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return nil, err.Error()
	}
	return encoded, ""
}

// answeredRateNames answers the interface names of a `{"rates": [...]}`
// answer.
func answeredRateNames(t *testing.T, data any) []string {
	t.Helper()
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	var answer struct {
		Rates []iface.InterfaceRate `json:"rates"`
	}
	require.NoError(t, json.Unmarshal(encoded, &answer), "answer %s", encoded)
	names := make([]string, 0, len(answer.Rates))
	for _, rate := range answer.Rates {
		names = append(names, rate.Name)
	}
	return names
}

// TestInterfaceRateNarrowingReachesThePlugin dispatches each spelling of a
// narrowed rate through the daemon's dispatcher, with the builtin handlers
// the daemon holds and a process serving the iface plugin's RateCommand.
//
// VALIDATES: `show interface rate eth0`, its pipe form and `monitor interface
// rate eth0` each reach the plugin with no argument and the one operation
// `limit name eth0`, and answer eth0 alone; `show interface rate` reaches it
// with no operation and answers every interface.
// PREVENTS: the narrowing being dropped between the dispatcher and the plugin
// (R9 sent the judged tokens alone, so the word it turned into `| limit name`
// never arrived), which answered every interface to a call that named one,
// and the daemon refused that answer as a rate that does not decode.
func TestInterfaceRateNarrowingReachesThePlugin(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	requests := ratePluginProcess(t, server)

	narrowed := []string{
		"show interface rate eth0",
		"show interface rate | limit name eth0",
		"monitor interface rate eth0",
	}
	for _, line := range narrowed {
		resp, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		require.NoError(t, err, line)
		require.Equal(t, plugin.StatusDone, resp.Status, "%s: %s", line, resp.Error)
		assert.Equal(t, []string{"eth0"}, answeredRateNames(t, resp.Data), line)
	}
	resp, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, "show interface rate")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	assert.Equal(t, []string{"eth0", "eth1"}, answeredRateNames(t, resp.Data))

	inputs := requests.all()
	require.Len(t, inputs, len(narrowed)+1)
	for i, line := range narrowed {
		assert.Equal(t, iface.RateCommand, inputs[i].Command, line)
		assert.Empty(t, inputs[i].Args, "%s: the plugin command takes no word", line)
		assert.Equal(t, []rpc.PipeOperation{{Name: "limit", Args: []string{"name", "eth0"}}}, inputs[i].Pipe, line)
	}
	assert.Empty(t, inputs[len(narrowed)].Args)
	assert.Empty(t, inputs[len(narrowed)].Pipe, "an unnarrowed call carries no operation")
}

// cancelOnWrite cancels a stream once its first event is written.
type cancelOnWrite struct {
	mu      sync.Mutex
	written strings.Builder
	cancel  context.CancelFunc
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.written.Write(p)
	w.cancel()
	return len(p), nil
}

func (w *cancelOnWrite) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.written.String()
}

// TestMonitorInterfaceRateStreamNarrowsAtThePlugin runs `monitor interface
// rate eth0` on the stream route as a stream caller does (the dispatcher's
// ReadStreamLine, then the one handler lookup) until its first sample.
//
// VALIDATES: each sample reaches the plugin as `limit name eth0` with no
// argument, and the stream prints eth0's rate.
// PREVENTS: a stream whose sample context holds no dispatched line forwarding
// the name as a word that is then dropped, so the plugin answered every
// interface and the stream printed nothing, every second.
func TestMonitorInterfaceRateStreamNarrowsAtThePlugin(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	requests := ratePluginProcess(t, server)

	line, err := server.Dispatcher().ReadStreamLine("monitor interface rate eth0", command.StreamRenderingEngine)
	require.NoError(t, err)
	handler, args, err := plugindispatch.GetStreamingHandlerRendered(&line)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w := &cancelOnWrite{cancel: cancel}
	require.NoError(t, handler(ctx, server, w, "", args))
	require.Contains(t, w.text(), "eth0", "the stream printed no sample of eth0")

	inputs := requests.all()
	require.NotEmpty(t, inputs)
	assert.Empty(t, inputs[0].Args, "the plugin command takes no word")
	assert.Equal(t, []rpc.PipeOperation{{Name: "limit", Args: []string{"name", "eth0"}}}, inputs[0].Pipe)
}

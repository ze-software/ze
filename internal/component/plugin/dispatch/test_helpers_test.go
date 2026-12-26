// Design: docs/architecture/api/commands.md -- test helpers for package dispatch.
// Related: command.go -- Dispatcher, CommandRegistry, and Runtime.

package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/config/yang/coreyang" // Registers ze-extensions for hidden-projection schema tests.
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	_ "github.com/ze-software/ze/internal/component/plugin/yang" // Registers ze-plugin-show-cmd (request plugin conformance) for handler tests.
	_ "github.com/ze-software/ze/internal/core/ipc/yang"         // Registers ze-system-cmd for restartLineDispatcher tests.
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	fixtureTextLeaf = "words"
	modelPath       = "request plugin conformance"
)

var nameAtBound = strings.Repeat("m", 128)

// muxPluginConn wires the engine's end of a plugin connection through a MuxConn,
// matching production Process.attachConn.
func muxPluginConn(t *testing.T, engineSide net.Conn) *ipc.PluginConn {
	t.Helper()

	mux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = mux.Close() })
	return ipc.NewMuxPluginConn(mux)
}

func markProcessRunning(t *testing.T, proc *process.Process) {
	t.Helper()

	field := reflect.ValueOf(proc).Elem().FieldByName("running")
	require.True(t, field.IsValid(), "process.running field must exist")
	require.True(t, field.CanAddr(), "process.running field must be addressable")

	running := (*atomic.Bool)(unsafe.Pointer(field.UnsafeAddr()))
	running.Store(true)
}

type commandNodeFixture struct {
	path        string
	summary     string
	explanation string
	hidden      bool
	argument    string
}

func bindCommandNodes(r *CommandRegistry, fixtures ...commandNodeFixture) {
	root := &command.Node{Children: map[string]*command.Node{}}
	for _, fixture := range fixtures {
		node := root
		for word := range strings.FieldsSeq(fixture.path) {
			child, ok := node.Children[word]
			if !ok {
				child = &command.Node{Name: word, Children: map[string]*command.Node{}}
				node.Children[word] = child
			}
			node = child
		}
		node.ShortHelp = fixture.summary
		node.Description = fixture.explanation
		node.Hidden = fixture.hidden
		node.WireMethod = "fixture:" + node.Name
		if fixture.argument != "" {
			node.ArgDefs = []command.ArgDef{
				commandtest.Must(command.NewStringArg(fixture.argument, nil, nil, command.ArgOptions{Mandatory: true})),
			}
		}
	}
	r.SetCommandTree(root)
}

func commandListRows(t *testing.T, d *Dispatcher) map[string]Completion {
	t.Helper()
	rows := make(map[string]Completion)
	for row := range d.DiscoveredCommands() {
		row.Source = ""
		rows[row.Value] = row
	}
	return rows
}

func restartLineDispatcher(t *testing.T) *Dispatcher {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	noop := func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	regs := append(AllBuiltinRPCs(),
		RPCRegistration{WireMethod: "ze-plugin:system-plugin-restart", Handler: noop},
		RPCRegistration{WireMethod: "ze-plugin:system-daemon-restart", Handler: noop},
	)
	d := NewDispatcher()
	require.NoError(t, LoadBuiltinsWithAliases(d, regs, yang.WireMethodToPaths(loader), yang.PathToDescription(loader),
		yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	return d
}

func freeTextArgs() []command.ArgDef {
	return []command.ArgDef{commandtest.Must(command.NewStringArg(fixtureTextLeaf, nil, nil, command.ArgOptions{Rest: true}))}
}

func withModelFreeText(t *testing.T, paths ...string) {
	t.Helper()
	withModelArgDefs(t, freeTextArgs(), paths...)
}

func withModelArgDefs(t *testing.T, defs []command.ArgDef, paths ...string) {
	t.Helper()
	var replaced command.ArgDefSource
	replaced = command.ReplaceArgDefSourceForTest(func(path string) ([]command.ArgDef, error) {
		if slices.Contains(paths, path) {
			return defs, nil
		}
		if replaced == nil {
			return nil, nil
		}
		return replaced(path)
	})
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })
}

func withModelCommandNodes(t *testing.T, paths ...string) {
	t.Helper()
	var replaced command.DeclaredCommandSource
	replaced = command.ReplaceDeclaredCommandSourceForTest(func(path string) (bool, error) {
		if slices.Contains(paths, path) {
			return true, nil
		}
		if replaced == nil {
			return false, nil
		}
		return replaced(path)
	})
	t.Cleanup(func() { command.ReplaceDeclaredCommandSourceForTest(replaced) })
}

func resetPipeOperationRegistries(t *testing.T) {
	t.Helper()
	restoreAliases := command.EmptyAliasesForTest()
	restorePipeFilters := command.EmptyPipeFiltersForTest()
	t.Cleanup(func() {
		restorePipeFilters()
		restoreAliases()
	})
}

func dataOf(t *testing.T, resp *plugin.Response) string {
	t.Helper()
	output, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err)
	return output
}

func chainCountOf(t *testing.T, resp *plugin.Response) float64 {
	t.Helper()
	var answer map[string]any
	require.NoError(t, json.Unmarshal([]byte(dataOf(t, resp)), &answer))
	count, ok := answer["count"].(float64)
	require.True(t, ok, "the answer is a count document, got %s", dataOf(t, resp))
	return count
}

func handlerMarking(ran *bool) Handler {
	return func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		*ran = true
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	}
}

func assertRecords(t *testing.T, kind string, got []string, want, content string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%s records = %q, want one", kind, got)
	}
	if got[0] != want {
		t.Errorf("%s record = %q, want %q", kind, got[0], want)
	}
	if strings.Contains(got[0], content) {
		t.Errorf("%s record carries the content: %q", kind, got[0])
	}
}

func serverEventOf(code string) *report.Issue {
	issues := report.Errors(0)
	for i := range issues {
		if issues[i].Source == dispatchEventSource && issues[i].Code == code {
			issue := issues[i]
			return &issue
		}
	}
	return nil
}

type fakeAccountant struct {
	starts       []string
	stops        []string
	startUsers   []string
	startRemotes []string
	stopUsers    []string
	stopRemotes  []string
}

func (f *fakeAccountant) CommandStart(username, remoteAddr, command string) string {
	f.starts = append(f.starts, command)
	f.startUsers = append(f.startUsers, username)
	f.startRemotes = append(f.startRemotes, remoteAddr)
	return "task-1"
}

func (f *fakeAccountant) CommandStop(_, username, remoteAddr, command string) {
	f.stops = append(f.stops, command)
	f.stopUsers = append(f.stopUsers, username)
	f.stopRemotes = append(f.stopRemotes, remoteAddr)
}

type captureCommandArgsAuthorizer struct {
	allow            bool
	username         string
	remoteAddr       string
	command          string
	args             []string
	peer             string
	readOnly         bool
	structuredCalled bool
	legacyCalled     bool
}

func (a *captureCommandArgsAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	a.legacyCalled = true
	a.username = username
	a.remoteAddr = remoteAddr
	a.command = command
	a.readOnly = isReadOnly
	return a.allow
}

func (a *captureCommandArgsAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	a.structuredCalled = true
	a.username = username
	a.remoteAddr = remoteAddr
	a.command = command
	a.args = slices.Clone(args)
	a.peer = peer
	a.readOnly = isReadOnly
	return a.allow
}

func registerExecuteCommandTarget(
	t *testing.T,
	d *Dispatcher,
	command string,
	calls int,
	handle func(int, *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error),
) <-chan error {
	t.Helper()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })

	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = engineMux.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "target-plugin"})
	proc.SetConn(ipc.NewMuxPluginConn(engineMux))
	proc.SetRunning(true)

	results := d.Registry().Register(proc, []CommandDef{{Name: command}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginSide, pluginSide))
	t.Cleanup(func() { _ = pluginMux.Close() })

	done := make(chan error, 1)
	go func() {
		for i := range calls {
			readCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			req, err := readMuxRequest(readCtx, pluginMux)
			cancel()
			if err != nil {
				done <- err
				return
			}
			if req.Method != "ze-plugin-callback:execute-command" {
				done <- fmt.Errorf("unexpected method: %s", req.Method)
				return
			}

			var input rpc.ExecuteCommandInput
			if err := json.Unmarshal(req.Params, &input); err != nil {
				done <- err
				return
			}

			out, err := handle(i, &input)
			if err != nil {
				done <- err
				return
			}
			if out == nil {
				out = &rpc.ExecuteCommandOutput{Status: plugin.StatusDone}
			}

			writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			head, payload := rpc.AnswerTail{}, out.Data
			if out.Status == plugin.StatusError {
				head.Message, payload = string(out.Data), nil
			}
			err = rpc.WriteDocumentAnswer(pluginMux.AnswerWriter(writeCtx), req.ID, head, payload)
			cancel()
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	return done
}

func readMuxRequest(ctx context.Context, mux *rpc.MuxConn) (*rpc.Request, error) {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-mux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

type fakeInteractiveHandle struct {
	limits InteractiveLimits
	ioSink InteractiveSessionIO

	mu          sync.Mutex
	inputs      [][]byte
	inputClosed bool
	resizes     [][2]int
	signals     []InteractiveSignal
	closeReason InteractiveEndReason
	closeCount  int
	closed      chan struct{}
	closeOnce   sync.Once
	exit        InteractiveExit
	waitHook    func()
	onClose     func(reason InteractiveEndReason)
}

func newFakeInteractiveHandle(limits InteractiveLimits, ioSink InteractiveSessionIO) *fakeInteractiveHandle {
	return &fakeInteractiveHandle{
		limits: limits,
		ioSink: ioSink,
		closed: make(chan struct{}),
		exit:   InteractiveExit{ExitStatus: 0, Reason: InteractiveEndExited},
	}
}

func (h *fakeInteractiveHandle) Limits() InteractiveLimits { return h.limits }

func (h *fakeInteractiveHandle) WriteInput(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	copied := append([]byte(nil), data...)
	h.inputs = append(h.inputs, copied)
	return nil
}

func (h *fakeInteractiveHandle) CloseInput() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inputClosed = true
	return nil
}

func (h *fakeInteractiveHandle) Resize(cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resizes = append(h.resizes, [2]int{cols, rows})
	return nil
}

func (h *fakeInteractiveHandle) Signal(sig InteractiveSignal) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.signals = append(h.signals, sig)
	return nil
}

func (h *fakeInteractiveHandle) Close(reason InteractiveEndReason) error {
	var fn func(InteractiveEndReason)
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closeReason = reason
		h.closeCount++
		fn = h.onClose
		h.mu.Unlock()
		close(h.closed)
	})
	if fn != nil {
		fn(reason)
	}
	return nil
}

func (h *fakeInteractiveHandle) Wait() InteractiveExit {
	if h.waitHook != nil {
		h.waitHook()
	} else {
		<-h.closed
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit
}

func (h *fakeInteractiveHandle) closedWith() (InteractiveEndReason, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeReason, h.closeCount
}

// stubRuntime is a minimal Runtime implementation for unit tests inside package
// dispatch that need a Dispatcher or ProcessManager without importing plugin/server.
type stubRuntime struct {
	ctx        context.Context
	dispatcher *Dispatcher
	pm         *process.ProcessManager
	graph      *busgraph.DeliveryGraph
	reactor    plugin.ReactorLifecycle
	configPath string
	admitErr   error
	starting   bool
}

func (s *stubRuntime) Context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func (s *stubRuntime) Dispatcher() *Dispatcher                 { return s.dispatcher }
func (s *stubRuntime) ProcessManager() *process.ProcessManager { return s.pm }
func (s *stubRuntime) DeliveryGraph() *busgraph.DeliveryGraph {
	if s.graph != nil {
		return s.graph
	}
	return busgraph.EmptyDeliveryGraph()
}
func (s *stubRuntime) Reactor() plugin.ReactorLifecycle { return s.reactor }
func (s *stubRuntime) ReactorFor(string) any            { return nil }
func (s *stubRuntime) CommitManager() any               { return nil }
func (s *stubRuntime) ConfigPath() string               { return s.configPath }
func (s *stubRuntime) CheckAdmission() error            { return s.admitErr }
func (s *stubRuntime) OnStop(func() error) (func(), error) {
	return func() {}, nil
}
func (s *stubRuntime) EmitEngineEventContext(context.Context, string, string, any) (int, error) {
	return 0, nil
}
func (s *stubRuntime) Sessions() *SessionManager {
	if s.dispatcher != nil {
		return s.dispatcher.Sessions()
	}
	return nil
}
func (s *stubRuntime) SubsystemsStarting() bool { return s.starting }

// Design: docs/architecture/container/runtime.md -- forked command dispatch for show container list and show container log

package container

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const callbackExecuteCommandMethod = "ze-plugin-callback:execute-command"

// TestContainerListAnswersWhenForked proves `show container list` and
// `show container log` pass daemon dispatch judgment toward a forked plugin
// process and answer over the plugin RPC protocol carrying pipe operations.
//
// VALIDATES: spec-container-4-operator-surface wiring row (show container list forked).
// PREVENTS: dropping pipe operations or failing daemon judgment on forked dispatch.
func TestContainerListAnswersWhenForked(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	decls := commandDecls()
	defs := make([]plugindispatch.CommandDef, 0, len(decls))
	for i := range decls {
		defs = append(defs, plugindispatch.CommandDef{Name: decls[i].Name})
	}
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
	for _, result := range server.Dispatcher().Registry().Register(proc, defs) {
		if !result.OK {
			t.Fatalf("register %s: %s", result.Name, result.Error)
		}
	}
	for _, line := range []string{
		"show container list",
		"show container list | limit name web",
		"show container list | extensive",
		"show container log | limit name web",
		"show container log lines 5 | limit name web",
	} {
		_, dispatchErr := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		if !errors.Is(dispatchErr, plugindispatch.ErrPluginProcessNotRunning) {
			t.Errorf("%q: want forward to pass judgment and report no running process, got %v", line, dispatchErr)
		}
	}

	// Verify full net.Pipe RPC framing delivers pipe operations to runContainerEngine.
	origLib := buildRuntimeLibrary
	buildRuntimeLibrary = func(_ *slog.Logger) runtimeLibrary { return &fakeLibrary{events: &eventLog{}} }
	t.Cleanup(func() { buildRuntimeLibrary = origLib })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	clientConn, hostConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})

	var wg sync.WaitGroup
	wg.Go(func() {
		runContainerEngine(rpc.NewBridgedConn(clientConn, bridge))
	})
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
		_ = hostConn.Close()   //nolint:errcheck // best-effort test cleanup
		_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
		wg.Wait()
	})

	nextReq := func(want string) *rpc.Request {
		t.Helper()
		select {
		case req := <-mux.Requests():
			if req == nil {
				t.Fatalf("connection closed waiting for %s", want)
			}
			if req.Method != want {
				t.Fatalf("method = %q, want %q", req.Method, want)
			}
			return req
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s: %v", want, ctx.Err())
			return nil
		}
	}

	regReq := nextReq(rpc.MethodDeclareRegistration)
	if err := mux.SendResult(ctx, regReq.ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      pluginName,
	}); err != nil {
		t.Fatalf("send stage 1 result: %v", err)
	}

	cfgJSON := `{"container":{"instance":{"web":{"image":"redis","enabled":false}}}}`
	if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, &rpc.ConfigureInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: cfgJSON}},
	}); err != nil {
		t.Fatalf("stage 2 configure: %v", err)
	}

	capReq := nextReq(inertnessDeclareCapMethod)
	if err := mux.SendOK(ctx, capReq.ID); err != nil {
		t.Fatalf("send stage 3 ok: %v", err)
	}
	if _, err := mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{}); err != nil {
		t.Fatalf("stage 4 share-registry: %v", err)
	}
	readyReq := nextReq(inertnessReadyMethod)
	if err := mux.SendOK(ctx, readyReq.ID); err != nil {
		t.Fatalf("send stage 5 ok: %v", err)
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		t.Fatalf("runtime-ready: %v", err)
	}

	execRaw, marshalErr := json.Marshal(&rpc.ExecuteCommandInput{
		Command: cmdShowList,
		Pipe: []rpc.PipeOperation{
			{Name: pipeOpLimit, Args: []string{leafName, "web"}},
			{Name: pipeOpExtensive},
		},
	})
	if marshalErr != nil {
		t.Fatalf("marshal ExecuteCommandInput: %v", marshalErr)
	}
	outRaw, callErr := bridge.SendCallback(ctx, callbackExecuteCommandMethod, execRaw)
	if callErr != nil {
		t.Fatalf("execute-command failed: %v", callErr)
	}
	var out rpc.ExecuteCommandOutput
	if err := json.Unmarshal(outRaw, &out); err != nil {
		t.Fatalf("unmarshal ExecuteCommandOutput: %v", err)
	}
	if out.Status != rpc.StatusDone {
		t.Fatalf("execute-command status = %q, data = %s", out.Status, out.Data)
	}
	var payload struct {
		Containers []map[string]any `json:"containers"`
	}
	if err := json.Unmarshal(out.Data, &payload); err != nil {
		t.Fatalf("unmarshal list payload: %v", err)
	}
	if len(payload.Containers) != 1 || payload.Containers[0][keyName] != "web" {
		t.Fatalf("unexpected forked list payload: %s", out.Data)
	}
	if _, hasLimits := payload.Containers[0][keyLimits]; !hasLimits {
		t.Fatalf("forked | extensive payload missing limits: %s", out.Data)
	}
}

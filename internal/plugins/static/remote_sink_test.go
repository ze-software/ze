// Design: docs/architecture/forked-route-install.md -- forked static Sink stops with plugin run context
// Related: register.go -- runStaticPluginWithContext binds routeinstall.New to the plugin run context
//
// VALIDATES: ending the static plugin's run context unblocks an in-flight
// forked route-install Flush and lets runStaticPluginWithContext exit promptly
// (AC-18).
// PREVENTS: a forked static plugin hanging on stop while its routeinstall.Sink
// waits on context.Background() for an unanswered engine RPC.
package static

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestStaticRemoteSinkStopsWithPluginContext(t *testing.T) {
	runCtx, cancelRun := context.WithCancel(context.Background())
	engineCtx, cancelEngine := context.WithTimeout(context.Background(), 5*time.Second)

	pluginEnd, engineEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))

	declared := make(chan struct{})
	capabilities := make(chan struct{})
	ready := make(chan struct{})
	installSeen := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for {
			select {
			case <-engineCtx.Done():
				return
			case req, ok := <-mux.Requests():
				if !ok {
					return
				}
				switch req.Method {
				case rpc.MethodDeclareRegistration:
					if mux.SendResult(engineCtx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}) != nil {
						return
					}
					close(declared)
				case "ze-plugin-engine:declare-capabilities":
					if mux.SendOK(engineCtx, req.ID) != nil {
						return
					}
					close(capabilities)
				case "ze-plugin-engine:ready":
					if mux.SendOK(engineCtx, req.ID) != nil {
						return
					}
					close(ready)
				case rpc.MethodRouteInstall:
					// Leave the RPC unanswered so Sink.Flush blocks until runCtx ends.
					close(installSeen)
					return
				default:
					if mux.SendOK(engineCtx, req.ID) != nil {
						return
					}
				}
			}
		}
	}()

	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)
		runStaticPluginWithContext(runCtx, pluginEnd, nil)
	}()

	postDone := make(chan struct{})
	postStarted := false
	t.Cleanup(func() {
		cancelRun()
		cancelEngine()
		_ = mux.Close()
		_ = pluginEnd.Close()
		<-serverDone
		if postStarted {
			<-postDone
		}
		select {
		case <-pluginDone:
		case <-time.After(2 * time.Second):
			t.Error("static plugin did not exit during cleanup")
		}
	})

	waitStage := func(ch <-chan struct{}, stage string) {
		t.Helper()
		select {
		case <-ch:
		case <-engineCtx.Done():
			t.Fatalf("static plugin did not reach %s: %v", stage, engineCtx.Err())
		}
	}

	waitStage(declared, "declare-registration")
	cfgInput := rpc.ConfigureInput{Sections: []sdk.ConfigSection{{
		Root: pluginName,
		Data: `{"static":{"table":{"default":{"route":{"192.0.2.0/24":{"blackhole":{}}}}}}}`,
	}}}
	if _, err := mux.CallRPC(engineCtx, "ze-plugin-callback:configure", cfgInput); err != nil {
		t.Fatalf("configure callback: %v", err)
	}
	waitStage(capabilities, "declare-capabilities")
	if _, err := mux.CallRPC(engineCtx, "ze-plugin-callback:share-registry", nil); err != nil {
		t.Fatalf("share-registry callback: %v", err)
	}
	waitStage(ready, "ready")

	// Trigger initial route install from OnAllPluginsReady asynchronously so
	// the test can observe the unanswered route-install RPC and cancel runCtx.
	postStarted = true
	go func() {
		defer close(postDone)
		_, _ = mux.CallRPC(engineCtx, "ze-plugin-callback:post-startup", nil)
	}()

	select {
	case <-installSeen:
	case <-engineCtx.Done():
		t.Fatal("forked static plugin never sent route-install RPC")
	}

	cancelRun()

	select {
	case <-pluginDone:
	case <-time.After(2 * time.Second):
		t.Fatal("forked static plugin did not exit after its run context was canceled")
	}
}

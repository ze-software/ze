// Design: docs/architecture/forked-route-install.md -- forked connected Sink stops with plugin run context
// Related: connected.go -- runConnectedPluginWithContext binds routeinstall.New to the plugin run context
//
// VALIDATES: ending the connected plugin's run context unblocks an in-flight
// forked route-install Flush and lets runConnectedPluginWithContext exit
// promptly (AC-18).
// PREVENTS: a forked connected plugin hanging on stop while its
// routeinstall.Sink waits on context.Background() for an unanswered engine RPC.
package connected

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestConnectedRemoteSinkStopsWithPluginContext(t *testing.T) {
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
				case rpc.MethodEmitEvent:
					if mux.SendResult(engineCtx, req.ID, rpc.EmitEventOutput{}) != nil {
						return
					}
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
		runConnectedPluginWithContext(runCtx, pluginEnd, nil)
	}()

	deliverDone := make(chan struct{})
	deliverStarted := false
	t.Cleanup(func() {
		cancelRun()
		cancelEngine()
		_ = mux.Close()
		_ = pluginEnd.Close()
		<-serverDone
		if deliverStarted {
			<-deliverDone
		}
		select {
		case <-pluginDone:
		case <-time.After(2 * time.Second):
			t.Error("connected plugin did not exit during cleanup")
		}
	})

	waitStage := func(ch <-chan struct{}, stage string) {
		t.Helper()
		select {
		case <-ch:
		case <-engineCtx.Done():
			t.Fatalf("connected plugin did not reach %s: %v", stage, engineCtx.Err())
		}
	}

	waitStage(declared, "declare-registration")
	if _, err := mux.CallRPC(engineCtx, "ze-plugin-callback:configure", rpc.ConfigureInput{}); err != nil {
		t.Fatalf("configure callback: %v", err)
	}
	waitStage(capabilities, "declare-capabilities")
	if _, err := mux.CallRPC(engineCtx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{}); err != nil {
		t.Fatalf("share-registry callback: %v", err)
	}
	waitStage(ready, "ready")
	if _, err := mux.CallRPC(engineCtx, "ze-plugin-callback:post-startup", struct{}{}); err != nil {
		t.Fatalf("post-startup callback: %v", err)
	}

	envelope, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ifaceevents.Namespace,
		Event:     ifaceevents.EventAddrAdded,
		Payload:   json.RawMessage(`{"name":"eth0","unit":0,"index":2,"address":"192.0.2.1","prefix-length":24,"family":"ipv4","managed":true}`),
	})
	if err != nil {
		t.Fatalf("marshal addr-added envelope: %v", err)
	}

	// Deliver the address event asynchronously so the test can observe the
	// unanswered route-install RPC and cancel runCtx.
	deliverStarted = true
	go func() {
		defer close(deliverDone)
		_, _ = mux.CallRPC(engineCtx, "ze-plugin-callback:deliver-event", rpc.DeliverEventInput{Event: string(envelope)})
	}()

	select {
	case <-installSeen:
	case <-engineCtx.Done():
		t.Fatal("forked connected plugin never sent route-install RPC")
	}

	cancelRun()

	select {
	case <-pluginDone:
	case <-time.After(2 * time.Second):
		t.Fatal("forked connected plugin did not exit after its run context was canceled")
	}
}

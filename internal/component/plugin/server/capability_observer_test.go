// Design: docs/architecture/api/process-protocol.md -- accept capability changes after commit.
package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The listener initially sees no declaration. Stage 3 immediately installs
// an endpoint's GR capability. A new timeout in a staged transaction must
// not leak through an unrelated startup notification before the commit event.
func TestAcceptedCapabilitiesObserveBootAndCommit(t *testing.T) {
	s := &Server{capInjector: plugin.NewCapabilityInjector(), engineSubscribers: newEngineEventSubscribers()}
	var observed [][]byte
	s.setCapabilityRestartPreparation(func(caps []plugin.InjectedCapability) {
		var gr []byte
		for _, c := range caps {
			if c.Code == 64 {
				gr = c.Value
			}
		}
		observed = append(observed, gr)
	}, func(context.Context, []plugin.InjectedCapability, string) error { return nil })
	require.Equal(t, [][]byte{nil}, observed)
	proc, _ := newDeliveryProbe(t, "speaker")
	sink := &engineStartupSink{s: s, proc: proc}
	require.NoError(t, sink.onCapabilities(&rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078"}}}))
	require.Equal(t, []byte{0, 120}, observed[1])
	bridge := &configTxBridge{server: s, capabilities: capabilityStage{staged: map[string]*plugin.PluginCapabilities{
		"speaker": {PluginName: "speaker", Capabilities: []plugin.PluginCapability{{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "003c"}}},
	}}}
	bridge.subscribeCommitted(t.Context())
	t.Cleanup(bridge.Close)
	require.NoError(t, bridge.installStagedCapabilities())
	require.Len(t, observed, 2)
	other, _ := newDeliveryProbe(t, "other")
	require.NoError(t, (&engineStartupSink{s: s, proc: other}).onCapabilities(&rpc.DeclareCapabilitiesInput{}))
	require.Equal(t, []byte{0, 120}, observed[2])
	_, err := s.EmitEngineEvent(txevents.Namespace, txevents.EventCommitted, `{"transaction-id":"accepted"}`)
	require.NoError(t, err)
	require.Len(t, observed, 4)
	require.Equal(t, []byte{0, 60}, observed[3])
}

// A restart racing the first GR declaration must wait for the reservation and
// use that declaration's preparation even when reservation failed.
func TestGRCapabilityReservationOrdersRestart(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, &mockReactor{})
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	server.SetRestartFunc(func() { t.Error("a refused restart stopped the daemon") })
	dispatch := restartLineDispatcher(t)
	proc, _ := newDeliveryProbe(t, "speaker")
	sink := &engineStartupSink{s: server, proc: proc}
	started := make(chan struct{})
	release := make(chan struct{})
	blockedAdmission := make(chan bool, 1)
	failure := errors.New("reserved marker could not be prepared")
	server.setCapabilityRestartPreparation(func(caps []plugin.InjectedCapability) {
		if len(caps) == 0 {
			return
		}
		// Probe exactly while the first reservation is in flight.
		acquired := server.lifecycleMu.TryLock()
		if acquired {
			server.lifecycleMu.Unlock()
		}
		blockedAdmission <- !acquired
		close(started)
		<-release
	}, func(_ context.Context, caps []plugin.InjectedCapability, _ string) error {
		if len(caps) == 0 {
			return nil
		}
		return failure
	})
	published := make(chan error, 1)
	go func() {
		published <- sink.onCapabilities(&rpc.DeclareCapabilitiesInput{
			Capabilities: []rpc.CapabilityDecl{{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078"}},
		})
	}()
	<-started
	requested := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(requested)
		_, requestErr := dispatch.Dispatch(&plugindispatch.CommandContext{Server: server}, "request restart")
		result <- requestErr
	}()
	<-requested
	close(release)
	require.NoError(t, <-published)
	require.True(t, <-blockedAdmission, "terminal admission opened during GR reservation")
	require.ErrorContains(t, <-result, failure.Error())
	require.Nil(t, server.acceptedStop.complete)
}

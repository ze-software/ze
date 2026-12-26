// Design: docs/architecture/api/process-protocol.md -- BGP server event formatting with omitInstance and StructuredEvent.NetworkInstance
// Related: events.go -- fmtCache keyed on (encoding, format, omitInstance) and getStructured*Event
// Related: default_instance_bytes_test.go -- default-instance byte preservation

package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func newTestFramedProcForInstance(t *testing.T, name, pinnedInstance, encoding string, outCh chan<- string) *process.Process {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	proc := process.NewProcess(plugin.PluginConfig{
		Name:            name,
		NetworkInstance: pinnedInstance,
	})
	proc.SetEncoding(encoding)
	engineConn := plugipc.NewPluginConn(engineSide, engineSide)
	proc.SetConn(engineConn)
	proc.StartDelivery(t.Context())

	pluginConn := plugipc.NewPluginConn(pluginSide, pluginSide)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			req, err := pluginConn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			batch, err := rpc.ParseBatchEvents(req.Params)
			if err != nil {
				t.Errorf("decode batch for %s: %v", name, err)
				return
			}
			for _, raw := range batch {
				var line string
				if err := json.Unmarshal(raw, &line); err != nil {
					t.Errorf("decode event for %s: %v", name, err)
					return
				}
				outCh <- line
			}
			if err := pluginConn.SendResult(t.Context(), req.ID, nil); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		proc.Stop()
		_ = pluginSide.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("reader for %s did not stop", name)
		}
	})
	return proc
}

// VALIDATES: AC-1 & AC-5 — bgp/server threads PeerInfo.NetworkInstance into
// StructuredEvent (zeroed for default), emits "network-instance":"red" /
// "network-instance red" for VRF-aware plugins, and omits it (omitInstance=true)
// for VRF-pinned external endpoints in the same delivery pass via fmtCache.
// PREVENTS: fmtCache aliasing VRF-aware and VRF-pinned formatted events or
// leaking "network-instance" into VRF-pinned ExaBGP/external endpoints.
func TestEventFormatNetworkInstanceAndOmitInstance(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	s := newTestServer(t)

	awareJSONCh := make(chan string, 2)
	pinnedJSONCh := make(chan string, 2)
	awareTextCh := make(chan string, 2)
	pinnedTextCh := make(chan string, 2)
	structuredCh := make(chan string, 2)

	awareJSON := newTestFramedProcForInstance(t, "aware-json", "", plugin.EncodingJSON, awareJSONCh)
	pinnedJSON := newTestFramedProcForInstance(t, "exabgp-red-json", "red", plugin.EncodingJSON, pinnedJSONCh)
	awareText := newTestFramedProcForInstance(t, "aware-text", "", plugin.EncodingText, awareTextCh)
	pinnedText := newTestFramedProcForInstance(t, "exabgp-red-text", "red", plugin.EncodingText, pinnedTextCh)

	typedProc := selectedStateBridgeProcess(t, "aware-typed", make(chan selectedStateObservation, 1))
	typedProc.Bridge().SetDeliverStructured(func(values []any) error {
		for _, value := range values {
			ev, ok := value.(*rpc.StructuredEvent)
			if !ok {
				return fmt.Errorf("unexpected event type %T", value)
			}
			structuredCh <- ev.NetworkInstance
		}
		return nil
	})

	redPeer := plugin.PeerInfo{
		NetworkInstance:    "red",
		Name:               "p1",
		GroupName:          "g1",
		Address:            netip.MustParseAddr("192.0.2.2"),
		LocalAddress:       netip.MustParseAddr("192.0.2.1"),
		LocalAS:            65001,
		PeerAS:             rpc.RemoteASOf(65002),
		RouterID:           0xC0000201,
		RemoteRouterID:     0xC0000202,
		PeerOwner:          7,
		ConnectionID:       8,
		DestinationSession: 9,
		SessionGeneration:  10,
	}

	onPeerStateChangeTo(s, &redPeer, rpc.SessionStateUp, "", []*process.Process{
		awareJSON, pinnedJSON, awareText, pinnedText, typedProc,
	}, nil)

	const (
		wantStandardJSON = `{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}` + "\n"
		wantRedJSON      = `{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"network-instance":"red","peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}` + "\n"
		wantStandardText = "peer 192.0.2.2 remote as 65002 state up peer-owner 7 connection-id 8 destination-session 9 session-generation 10\n"
		wantRedText      = "peer 192.0.2.2 remote as 65002 state up network-instance red peer-owner 7 connection-id 8 destination-session 9 session-generation 10\n"
	)

	await := func(ch <-chan string, label string) string {
		select {
		case v := <-ch:
			return v
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
			return ""
		}
	}

	assert.Equal(t, wantRedJSON, await(awareJSONCh, "awareJSON"))
	assert.Equal(t, wantStandardJSON, await(pinnedJSONCh, "pinnedJSON"), "VRF-pinned endpoint must get omitInstance=true standard bytes")
	assert.Equal(t, wantRedText, await(awareTextCh, "awareText"))
	assert.Equal(t, wantStandardText, await(pinnedTextCh, "pinnedText"), "VRF-pinned text endpoint must get omitInstance=true standard bytes")
	assert.Equal(t, "red", await(structuredCh, "structured red"))

	// Explicit "default" on PeerInfo must normalize to "" on StructuredEvent.
	defaultPeer := redPeer
	defaultPeer.NetworkInstance = "default"
	onPeerStateChangeTo(s, &defaultPeer, rpc.SessionStateUp, "", []*process.Process{typedProc}, nil)
	assert.Empty(t, await(structuredCh, "structured default"))
}

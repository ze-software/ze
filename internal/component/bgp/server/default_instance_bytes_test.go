// Design: docs/architecture/api/process-protocol.md -- the bytes of the event that a peer came up
// Related: update_send_denied_test.go -- the processes that receive the event
// Related: ../../plugin/server/default_instance_bytes_test.go -- the same record for the other exchanges

package server

import (
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// structuredFields writes each field of the event that has a value, in the
// order of the declaration. A new field that the default instance fills is a
// new line.
func structuredFields(event *rpc.StructuredEvent) string {
	var fields strings.Builder
	value := reflect.ValueOf(event).Elem()
	for i := range value.NumField() {
		if value.Field(i).IsZero() {
			continue
		}
		fmt.Fprintf(&fields, "%s=%v\n", value.Type().Field(i).Name, value.Field(i).Interface())
	}
	return fields.String()
}

// VALIDATES: on a router with the default instance only, a plugin gets the
// event that a peer came up with the bytes of 2026-12-24, as JSON and as text.
// A plugin in the same process gets the same fields with the same values
// (spec-vrf-4e-1-plugin-by-instance AC-20). The other exchanges are in
// internal/component/plugin/server.
// PREVENTS: a field for the network instance that a plugin of the default
// instance gets too, where the field must be absent.
// MUTATION: in appendStateChangeJSON or in appendStateChangeText
// (internal/component/bgp/format), append `network-instance default`, or set
// a new field of rpc.StructuredEvent to "default" in getStructuredStateEvent.
// The subtest of that form is red.
//
// The test makes the plugin.PeerInfo, with fixed addresses and numbers, so no
// value differs between runs. In production the BGP reactor makes it, and the
// reactor imports this package. The test proves what onPeerStateChangeTo writes
// from a PeerInfo. A value for the network instance that the reactor puts in
// the PeerInfo of a default-instance peer is not red here.
func TestDefaultInstanceKeepsItsBytes(t *testing.T) {
	const typed = "typed"
	recorded := map[string]string{
		plugin.EncodingJSON: `{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"group":"g1","local":{"address":"192.0.2.1","as":65001},"name":"p1","router-id":"192.0.2.1","remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"peer-owner":7,"connection-id":"8","state":"up","destination-session":"9","session-generation":"10"}}` + "\n",
		plugin.EncodingText: "peer 192.0.2.2 remote as 65002 state up peer-owner 7 connection-id 8 destination-session 9 session-generation 10\n",
		typed: "PeerAddress=192.0.2.2\nPeerName=p1\nPeerGroup=g1\nPeerAS=65002\nLocalAS=65001\n" +
			"RouterID=3221225985\nRemoteRouterID=3221225986\nLocalAddress=192.0.2.1\nEventType=state\nState=up\n" +
			"DestinationSession=9\nSessionGeneration=10\nPeerOwner=7\nConnectionID=8\n",
	}
	for form, want := range recorded {
		t.Run(form, func(t *testing.T) {
			snapshot := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(snapshot) })
			s := newTestServer(t)

			observations := make(chan updateSendObservation, 1)
			proc := updateSendProcess(t, "guard", form, false, observations)
			if form == typed {
				// The event goes back to its pool after the handler, so the
				// handler writes its fields down.
				proc.Bridge().SetDeliverStructured(func(values []any) error {
					for _, value := range values {
						event, ok := value.(*rpc.StructuredEvent)
						if !ok {
							return fmt.Errorf("the delivery has %T and no structured event", value)
						}
						observations <- updateSendObservation{raw: structuredFields(event)}
					}
					return nil
				})
			}

			peer := plugin.PeerInfo{
				Name: "p1", GroupName: "g1",
				Address: netip.MustParseAddr("192.0.2.2"), LocalAddress: netip.MustParseAddr("192.0.2.1"),
				LocalAS: 65001, PeerAS: rpc.RemoteASOf(65002),
				RouterID: 0xC0000201, RemoteRouterID: 0xC0000202,
				PeerOwner: 7, ConnectionID: 8, DestinationSession: 9, SessionGeneration: 10,
			}
			onPeerStateChangeTo(s, &peer, rpc.SessionStateUp, "", []*process.Process{proc}, nil)

			select {
			case got := <-observations:
				require.Equal(t, want, got.raw)
			case <-time.After(5 * time.Second):
				t.Fatal("the plugin got no event")
			}
		})
	}
}

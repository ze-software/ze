// Design: docs/architecture/api/process-protocol.md -- the network instance of an event the daemon emits
// Related: dispatch.go -- deliverEventCapturedInInstance
// Related: vrf_pinned_endpoint_confinement_test.go -- pinnedExternal

package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	instanceEventNS   = "test-instance-ns"
	instanceEventType = "routes-changed"
)

// instancePayload states its instance, as the events of the BGP RIB do.
type instancePayload struct {
	Instance string `json:"instance"`
	Mixed    bool   `json:"mixed"`
}

func (p *instancePayload) EventNetworkInstance() (string, bool) {
	return p.Instance, !p.Mixed
}

// VALIDATES: an event that the daemon emits reaches the endpoints pinned to the
// instance its payload states, and those with no pin. A payload that mixes
// instances reaches no pinned endpoint. The subscribers inside the engine get
// every event.
// PREVENTS: an endpoint pinned to `default` that is sent the best paths of red,
// and one pinned to red that is sent none.
//
// MUTATION: in deliverEventCapturedInInstance, remove the use of the stated
// instance: the rows of red. Ignore confined in filterProcsForInstance: the
// mixed row.
func TestEngineEventReachesTheInstanceItsPayloadStates(t *testing.T) {
	events.Register[*instancePayload](instanceEventNS, instanceEventType)
	for _, tc := range []struct {
		name    string
		payload any
		want    map[string]int
	}{
		{"default", &instancePayload{}, map[string]int{networkinstance.DefaultName: 1, testVRFRed: 0, "": 1}},
		{"default by name", &instancePayload{Instance: networkinstance.DefaultName}, map[string]int{networkinstance.DefaultName: 1, testVRFRed: 0, "": 1}},
		{"red", &instancePayload{Instance: testVRFRed}, map[string]int{networkinstance.DefaultName: 0, testVRFRed: 1, "": 1}},
		{"red as text", `{"instance":"` + testVRFRed + `"}`, map[string]int{networkinstance.DefaultName: 0, testVRFRed: 1, "": 1}},
		{"mixed", &instancePayload{Mixed: true}, map[string]int{networkinstance.DefaultName: 0, testVRFRed: 0, "": 1}},
	} {
		for pin, want := range tc.want {
			t.Run(tc.name+" to pin "+pin, func(t *testing.T) {
				s := newSubscriptionServer()
				proc := pinnedExternal("script", pin)
				proc.StartDelivery(t.Context())
				s.subscriptions.Add(proc, &Subscription{
					Namespace: events.LookupNamespaceID(instanceEventNS),
					EventType: events.LookupEventTypeID(instanceEventType),
					Direction: events.DirBoth,
				})
				engine := 0
				defer s.SubscribeEngineEvent(instanceEventNS, instanceEventType, func(any) { engine++ })()

				delivered, err := s.EmitEngineEvent(instanceEventNS, instanceEventType, tc.payload)
				require.NoError(t, err)
				assert.Equal(t, want, delivered)
				delivered, err = s.EmitEngineEventContext(t.Context(), instanceEventNS, instanceEventType, tc.payload)
				require.NoError(t, err)
				assert.Equal(t, want, delivered)
				assert.Equal(t, 2, engine, "the engine's own subscriber gets every event")
			})
		}
	}
}

// VALIDATES: an applied event waits only for the endpoints of its instance.
// PREVENTS: a commit that waits on a script pinned to another instance.
//
// MUTATION: in deliverEventCapturedInInstance, remove the use of the stated
// instance: the script, which has no connection, then refuses the event.
func TestEngineEventAppliedStaysInItsInstance(t *testing.T) {
	events.Register[*instancePayload](instanceEventNS, instanceEventType)
	s := newSubscriptionServer()
	proc := pinnedExternal("script", networkinstance.DefaultName)
	proc.StartDelivery(t.Context())
	s.subscriptions.Add(proc, &Subscription{
		Namespace: events.LookupNamespaceID(instanceEventNS),
		EventType: events.LookupEventTypeID(instanceEventType),
		Direction: events.DirBoth,
	})
	emit := func(instance string) error {
		return s.EmitEngineEventApplied(context.Background(), instanceEventNS, instanceEventType, &instancePayload{Instance: instance})
	}
	require.NoError(t, emit(testVRFRed))
	require.Error(t, emit(""), "the script is asked for an event of its own instance")
}

// Design: docs/architecture/traffic/cos-dynamic.md -- CoS on the subscriber namespace
// Related: handler.go -- the subscriber session handlers these tests drive

//go:build ze_l2tp

package cos

import (
	"encoding/json"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	coreCos "github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// subscriberCoSFixture is one CoS handler subscribed to a test bus, with the
// reports it raised.
type subscriberCoSFixture struct {
	h       *cosHandler
	bus     *testBus
	backend *mockBackend
	mu      sync.Mutex
	reports []rpc.ReportIssueInput
}

func newSubscriberCoSFixture(t *testing.T) *subscriberCoSFixture {
	t.Helper()
	resetCoSReportsForTest(t)
	coreCos.Replace(map[string]coreCos.Profile{
		"residential": {IngressMap: map[uint32]uint32{0: 0, 1: 1}, EgressMap: map[uint32]uint32{0: 0, 1: 2, 5: 3}},
		"business":    {IngressMap: map[uint32]uint32{0: 0}, EgressMap: map[uint32]uint32{0: 1, 1: 3}},
	})
	t.Cleanup(func() { coreCos.Replace(nil) })
	f := &subscriberCoSFixture{bus: newTestBus(), backend: &mockBackend{}}
	f.h = newCosHandler(f.bus, f.backend.updateVLANQoSMap, func(input rpc.ReportIssueInput) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.reports = append(f.reports, input)
		return nil
	})
	f.h.readLink = f.backend.readLink
	t.Cleanup(func() {
		f.h.stop()
		sessionStore.Range(func(key, _ any) bool {
			sessionStore.Delete(key)
			return true
		})
	})
	return f
}

// pppoeCoSSession is a PPPoE session on access ifindex 5 as the PPPoE
// subsystem publishes it: canonical ID, no tunnel and no L2TP labels.
func pppoeCoSSession(t *testing.T, sid uint16, access, profile string) subscriber.Session {
	t.Helper()
	sess := subscriber.Session{
		ID:         subscriber.SessionID(subscriber.AccessPPPoE, 5, sid),
		AccessType: subscriber.AccessPPPoE, State: subscriber.StateActive,
		PPPoESID: sid, AccessIfIndex: 5, AccessInterface: access, PppInterface: "ppp-cos",
	}
	if profile != "" {
		l2tp.StoreSessionMetadata(sess.ID, &l2tp.AuthMetadata{CoSProfile: profile})
		t.Cleanup(func() { l2tp.ClearSessionMetadata(sess.ID) })
	}
	return sess
}

func (f *subscriberCoSFixture) transaction(t *testing.T, request sessionTransactionRequest) string {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	status, answer, err := f.h.executeSessionTransaction([]string{"transaction", string(data)}, "192.0.2.1")
	if err != nil {
		t.Fatalf("%s: %v", request.Operation, err)
	}
	result, ok := answer.(sessionTransactionResult)
	if status != rpc.StatusDone || !ok {
		t.Fatalf("%s answered %q %T, want done with a token", request.Operation, status, answer)
	}
	return result.Token
}

func (f *subscriberCoSFixture) maps(name string) coreCos.Profile {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	return f.backend.links[name]
}

func sameCoSMaps(got, want coreCos.Profile) bool {
	return maps.Equal(got.IngressMap, want.IngressMap) && maps.Equal(got.EgressMap, want.EgressMap)
}

// VALIDATES: AC-3, AC-18 (D-3, D-4) -- a PPPoE session's dynamic CoS profile
// is applied from subscriber session-up, a CoA transaction naming its
// canonical subscriber ID installs a new profile, and the final departure on
// subscriber session-down restores the baseline maps captured at admission.
// PREVENTS: PPPoE sessions ignored by CoS (L2TP-only events), refused by the
// CoA transaction (L2TP Birth and session-id required), and left with the
// subscriber's maps after teardown.
func TestCoSPPPoELifecycleAndRestore(t *testing.T) {
	f := newSubscriberCoSFixture(t)
	baseline := coreCos.Profile{IngressMap: map[uint32]uint32{0: 0}, EgressMap: map[uint32]uint32{0: 4}}
	f.backend.links = map[string]coreCos.Profile{"eth0.50": baseline}
	sess := pppoeCoSSession(t, 50, "eth0.50", "residential")

	if _, err := subevents.SessionUp.Emit(f.bus, &subevents.SessionUpPayload{Session: sess}); err != nil {
		t.Fatal(err)
	}
	if !sameCoSMaps(f.maps("eth0.50"), coreCos.All()["residential"]) {
		t.Fatalf("PPPoE session-up installed %+v on eth0.50, want the residential profile", f.maps("eth0.50"))
	}

	token := f.transaction(t, sessionTransactionRequest{Operation: "prepare", SubscriberID: sess.ID,
		Interface: "eth0.50", Profile: "business"})
	for _, operation := range []string{"apply", "commit"} {
		f.transaction(t, sessionTransactionRequest{Operation: operation, Token: token})
	}
	if !sameCoSMaps(f.maps("eth0.50"), coreCos.All()["business"]) {
		t.Fatalf("CoA by canonical subscriber ID installed %+v, want the business profile", f.maps("eth0.50"))
	}
	writes := f.backend.callCount()
	if _, err := subevents.SessionCoSChange.Emit(f.bus, &subevents.SessionCoSChangePayload{
		SessionID: sess.ID, AccessInterface: "eth0.50", ProfileName: "business",
	}); err != nil {
		t.Fatal(err)
	}
	if got := f.backend.callCount(); got != writes {
		t.Fatalf("the post-commit notification wrote %d more times, want its receipt consumed", got-writes)
	}

	if _, err := subevents.SessionDown.Emit(f.bus, &subevents.SessionDownPayload{Session: sess, Reason: "padt"}); err != nil {
		t.Fatal(err)
	}
	if !sameCoSMaps(f.maps("eth0.50"), baseline) {
		t.Fatalf("final departure left %+v on eth0.50, want the captured baseline %+v", f.maps("eth0.50"), baseline)
	}
	if _, kept := sessionStore.Load(sessionKey{id: sess.ID}); kept {
		t.Fatal("departure left the PPPoE session's CoS state")
	}
}

// VALIDATES: AC-3, AC-18 -- subevents.SessionCoSChange names the session by
// its canonical ID: it applies the profile for a session recorded at
// session-up and for one with no CoS profile at login, a payload on another
// access interface is not consumed as the session's command receipt, and a
// policy refusal report names the canonical ID.
// PREVENTS: CoS changes keyed by L2TP Birth and labels a PPPoE session lacks.
func TestCoSChangeFromSubEventsNamesSubscriber(t *testing.T) {
	f := newSubscriberCoSFixture(t)
	emitChange := func(id, access, profile string) {
		t.Helper()
		if _, err := subevents.SessionCoSChange.Emit(f.bus, &subevents.SessionCoSChangePayload{
			SessionID: id, AccessInterface: access, ProfileName: profile,
		}); err != nil {
			t.Fatal(err)
		}
	}

	recorded := pppoeCoSSession(t, 60, "eth0.60", "residential")
	if _, err := subevents.SessionUp.Emit(f.bus, &subevents.SessionUpPayload{Session: recorded}); err != nil {
		t.Fatal(err)
	}
	emitChange(recorded.ID, "eth0.60", "business")
	if !sameCoSMaps(f.maps("eth0.60"), coreCos.All()["business"]) {
		t.Fatalf("CoS change for a recorded session installed %+v, want business", f.maps("eth0.60"))
	}

	unrecorded := pppoeCoSSession(t, 61, "eth0.61", "")
	if _, err := subevents.SessionUp.Emit(f.bus, &subevents.SessionUpPayload{Session: unrecorded}); err != nil {
		t.Fatal(err)
	}
	emitChange(unrecorded.ID, "eth0.61", "business")
	if !sameCoSMaps(f.maps("eth0.61"), coreCos.All()["business"]) {
		t.Fatalf("CoS change for a session with no login profile installed %+v, want business", f.maps("eth0.61"))
	}

	committed := pppoeCoSSession(t, 62, "eth0.62", "")
	token := f.transaction(t, sessionTransactionRequest{Operation: "prepare", SubscriberID: committed.ID,
		Interface: "eth0.62", Profile: "business"})
	for _, operation := range []string{"apply", "commit"} {
		f.transaction(t, sessionTransactionRequest{Operation: operation, Token: token})
	}
	emitChange(committed.ID, "eth0.63", "business")
	value, loaded := sessionStore.Load(sessionKey{id: committed.ID})
	state, valid := value.(sessionCoSState)
	if !loaded || !valid || state.commandToken == "" {
		t.Fatalf("a notification on another access interface consumed the receipt: %#v", value)
	}

	emitChange(recorded.ID, "eth0.60", "no-such-profile")
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, report := range f.reports {
		if report.Code == codeCoSPolicyRefused && strings.Contains(report.Subject, recorded.ID) {
			return
		}
	}
	t.Fatalf("no policy refusal report names %s: %+v", recorded.ID, f.reports)
}

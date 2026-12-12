package fixture

import (
	"encoding/json"
	"testing"
)

// sourceUpdate decodes the update object of a parsed UPDATE event the way the
// filter-wire observer receives it, and reads its routes.
func sourceUpdate(t *testing.T, text string) updateRoutes {
	t.Helper()
	var update map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &update); err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	return filterWireSourceRoutes(update)
}

// TestFilterWireAdmittedCountsOnlyAcceptedIRRInput
// VALIDATES: the events filter-wire-irr-two-transports delivers from its
// source, in order, are counted as the five UPDATEs the import chain accepted:
// 10.0.0.0/24, 10.0.1.0/24, the source's withdrawal of 10.0.0.0/24,
// 2001:db8::/32 and the source's withdrawal of it. The withdrawals of
// 192.168.0.0/24, 192.168.1.0/24 and 2001:db9::/32, which the IRR denials
// deliver, are not.
// PREVENTS: the observer forwarding and counting an ingress denial's
// withdrawal (reactor enqueueFilteredIngress) as an accepted UPDATE, which made
// its input fence count denials toward the accepted total.
func TestFilterWireAdmittedCountsOnlyAcceptedIRRInput(t *testing.T) {
	events := []struct {
		update string
		want   bool
	}{
		{`{"nlri":{"ipv4/unicast":[{"action":"add","nlri":["10.0.0.0/24"]}]}}`, true},
		{`{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["192.168.0.0/24"]}]}}`, false},
		{`{"nlri":{"ipv4/unicast":[{"action":"add","nlri":["10.0.1.0/24"]}]}}`, true},
		{`{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["192.168.1.0/24"]}]}}`, false},
		{`{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24"]}]}}`, true},
		{`{"nlri":{"ipv6/unicast":[{"action":"add","next-hop":"2001:db8::6","nlri":["2001:db8::/32"]}]}}`, true},
		{`{"nlri":{"ipv6/unicast":[{"action":"del","nlri":["2001:db9::/32"]}]}}`, false},
		{`{"nlri":{"ipv6/unicast":[{"action":"del","nlri":["2001:db8::/32"]}]}}`, true},
	}
	admitted := &filterWireAdmitted{routes: make(map[string]struct{})}
	counted := 0
	for i, event := range events {
		accepted, err := admitted.admit(sourceUpdate(t, event.update))
		if err != nil {
			t.Fatalf("event %d %s: %v", i, event.update, err)
		}
		if accepted != event.want {
			t.Fatalf("event %d %s: accepted=%t, want %t", i, event.update, accepted, event.want)
		}
		if accepted {
			counted++
		}
	}
	if counted != 5 {
		t.Fatalf("counted %d accepted UPDATEs, want 5", counted)
	}
}

// TestFilterWireAdmittedAcceptsAnAnnouncementBesideWithdrawals
// VALIDATES: an UPDATE that announces a route is accepted whatever else it
// withdraws, and its withdrawals leave the routes held.
// PREVENTS: an accepted mixed UPDATE read as a denial because it also names a
// route never accepted.
func TestFilterWireAdmittedAcceptsAnAnnouncementBesideWithdrawals(t *testing.T) {
	admitted := &filterWireAdmitted{routes: make(map[string]struct{})}
	mixed := `{"nlri":{"ipv4/unicast":[{"action":"add","nlri":["10.0.0.0/24"]},{"action":"del","nlri":["10.9.0.0/24"]}]}}`
	accepted, err := admitted.admit(sourceUpdate(t, mixed))
	if err != nil {
		t.Fatalf("mixed UPDATE: %v", err)
	}
	if !accepted {
		t.Fatal("an UPDATE announcing 10.0.0.0/24 was not accepted")
	}
	withdrawal := `{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24"]}]}}`
	accepted, err = admitted.admit(sourceUpdate(t, withdrawal))
	if err != nil {
		t.Fatalf("withdrawal of the accepted route: %v", err)
	}
	if !accepted {
		t.Fatal("the source's withdrawal of accepted 10.0.0.0/24 was read as a denial's")
	}
	accepted, err = admitted.admit(sourceUpdate(t, withdrawal))
	if err != nil {
		t.Fatalf("second withdrawal: %v", err)
	}
	if accepted {
		t.Fatal("a withdrawal of 10.0.0.0/24, already withdrawn, was read as the source's own")
	}
}

// TestFilterWireAdmittedRefusesWhatItCannotTell
// VALIDATES: a withdrawal naming an accepted route beside a route never
// accepted, an UPDATE naming no route, and an entry with an unknown action
// are each a defect the observer reports.
// PREVENTS: an event the observer cannot classify being skipped or counted,
// so a denial passes as an acceptance or an acceptance as nothing.
func TestFilterWireAdmittedRefusesWhatItCannotTell(t *testing.T) {
	admitted := &filterWireAdmitted{routes: make(map[string]struct{})}
	if _, err := admitted.admit(sourceUpdate(t, `{"nlri":{"ipv4/unicast":[{"action":"add","nlri":["10.0.0.0/24"]}]}}`)); err != nil {
		t.Fatalf("announcement: %v", err)
	}
	refused := []string{
		`{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24","192.168.0.0/24"]}]}}`,
		`{"attribute":{"origin":"igp"}}`,
		`{"nlri":{"ipv4/unicast":[{"action":"replace","nlri":["10.0.0.0/24"]}]}}`,
	}
	for _, update := range refused {
		if accepted, err := admitted.admit(sourceUpdate(t, update)); err == nil {
			t.Fatalf("%s: accepted=%t with no defect", update, accepted)
		}
	}
	// The refused mixed withdrawal must not have removed the accepted route.
	accepted, err := admitted.admit(sourceUpdate(t, `{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24"]}]}}`))
	if err != nil {
		t.Fatalf("withdrawal after the refusals: %v", err)
	}
	if !accepted {
		t.Fatal("a refused event removed accepted 10.0.0.0/24")
	}
}

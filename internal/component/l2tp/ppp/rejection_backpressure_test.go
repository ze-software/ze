package ppp

import (
	"testing"
	"time"
)

// VALIDATES: the driver takes every StartSession while nobody reads its events,
// and still reports each refusal, in order. PREVENTS: the L2TP reactor, which
// writes sessionsIn and reads eventsOut on one goroutine, and the dispatch
// goroutine waiting for each other for ever when a tunnel closes while its
// sessions connect.
func TestRefusalsDoNotStopTheDriverTakingSessions(t *testing.T) {
	driver := NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	total := 2 * (cap(driver.eventsOut) + cap(driver.sessionsIn))
	deadline := time.After(10 * time.Second)
	for id := range total {
		// No data plane: the driver refuses it.
		select {
		case driver.SessionsIn() <- StartSession{TunnelID: 1, SessionID: uint16(id)}: //nolint:gosec // small test range
		case <-deadline:
			t.Fatalf("the driver stopped taking sessions after %d of %d", id, total)
		}
	}
	for id := range total {
		select {
		case event := <-driver.EventsOut():
			refused, ok := event.(EventSessionRejected)
			if !ok {
				t.Fatalf("event %d = %T, want EventSessionRejected", id, event)
			}
			if int(refused.SessionID) != id {
				t.Fatalf("refusal %d names session %d", id, refused.SessionID)
			}
		case <-deadline:
			t.Fatalf("only %d of %d refusals were reported", id, total)
		}
	}
}

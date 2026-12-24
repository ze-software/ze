package observe

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/ddosevent"
)

// VALIDATES: an incident holds the network instance of its victim, and the characterized
// event, whose direction is authoritative, replaces it together with the direction.
// PREVENTS: an incident with the direction of one event and the instance of the other.
//
// MUTATION: take Instance out of store.open or out of store.characterize.
func TestStoreIncidentInstance(t *testing.T) {
	target := ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix("192.0.2.2/32")}
	s := newStore(10, time.Hour)
	s.open(&ddosevent.AttackDetected{Target: target, Direction: ddosevent.DirectionLocal, Instance: "red"})
	if got := s.list()[0].Instance; got != "red" {
		t.Errorf("instance after the detected event = %q, want red", got)
	}
	s.characterize(&ddosevent.AttackCharacterized{Target: target, Direction: ddosevent.DirectionLocal, Instance: "blue"})
	if got := s.list()[0].Instance; got != "blue" {
		t.Errorf("instance after the characterized event = %q, want blue", got)
	}
	s.characterize(&ddosevent.AttackCharacterized{Target: target, Direction: ddosevent.DirectionRemote})
	if got := s.list()[0]; got.Instance != "" || got.Direction != ddosevent.DirectionRemote {
		t.Errorf("a remote victim = %s in %q, want no instance", got.Direction, got.Instance)
	}
}

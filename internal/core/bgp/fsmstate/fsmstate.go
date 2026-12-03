// Design: docs/architecture/behavior/fsm.md -- BGP session states.
// RFC: standards/rfc/short/rfc4271.md -- section 8.2.2, BGP FSM.
// RFC: RFC 4273 Section 4 -- BGP4-MIB bgpPeerState codes.

// Package fsmstate owns the state vocabulary shared by the BGP engine and
// consumers that still build when the engine is compiled out with ze_bgp.
package fsmstate

import (
	"strconv"
	"strings"
)

// State is one BGP session state. Its zero value denotes an unknown state.
// The internal bit value is independent of the RFC 4273 bgpPeerState code.
type State int

// BGP finite state machine states from RFC 4271 Section 8.2.2.
const (
	Idle        State = 0x01
	Active      State = 0x02
	Connect     State = 0x04
	OpenSent    State = 0x08
	OpenConfirm State = 0x10
	Established State = 0x20
)

type stateSpec struct {
	display string
	lower   string
	upper   string
	number  uint8
}

// stateSpecs binds the display names and RFC 4273 bgpPeerState codes to the
// internal state. The command and history spellings derive from these names.
var stateSpecs = map[State]stateSpec{
	Idle:        namedState("Idle", 1),
	Connect:     namedState("Connect", 2),
	Active:      namedState("Active", 3),
	OpenSent:    namedState("OpenSent", 4),
	OpenConfirm: namedState("OpenConfirm", 5),
	Established: namedState("Established", 6),
}

func namedState(display string, number uint8) stateSpec {
	return stateSpec{
		display: display,
		lower:   strings.ToLower(display),
		upper:   strings.ToUpper(display),
		number:  number,
	}
}

// DisplayName returns the session state as presented to an operator, or an
// empty string for an unknown state.
func (s State) DisplayName() string {
	return stateSpecs[s].display
}

// String returns the uppercase state name used in events and history.
func (s State) String() string {
	if spec, ok := stateSpecs[s]; ok {
		return spec.upper
	}
	return "UNKNOWN(" + strconv.Itoa(int(s)) + ")"
}

// LowerString returns the command spelling, or an empty string for an
// unknown state.
func (s State) LowerString() string {
	return stateSpecs[s].lower
}

// Number returns the RFC 4273 bgpPeerState code and whether it is defined.
func (s State) Number() (uint8, bool) {
	spec, ok := stateSpecs[s]
	return spec.number, ok
}

// FromText returns the state named by an exact lowercase command spelling.
func FromText(name string) (State, bool) {
	for state, spec := range stateSpecs {
		if name == spec.lower {
			return state, true
		}
	}
	return 0, false
}

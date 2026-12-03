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
	lower  string
	upper  string
	number uint8
}

// stateSpecs binds the command spellings and RFC 4273 bgpPeerState codes
// to the internal state. Build the history spellings once from those names.
var stateSpecs = map[State]stateSpec{
	Idle:        namedState("idle", 1),
	Connect:     namedState("connect", 2),
	Active:      namedState("active", 3),
	OpenSent:    namedState("opensent", 4),
	OpenConfirm: namedState("openconfirm", 5),
	Established: namedState("established", 6),
}

func namedState(lower string, number uint8) stateSpec {
	return stateSpec{lower: lower, upper: strings.ToUpper(lower), number: number}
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

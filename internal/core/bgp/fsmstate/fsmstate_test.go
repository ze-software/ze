// Design: docs/architecture/behavior/fsm.md -- the BGP session state vocabulary.

package fsmstate

import "testing"

// VALIDATES: the six names round-trip and keep their RFC 4273 codes and engine bit values.
func TestStateVocabulary(t *testing.T) {
	cases := []struct {
		state State
		bits  int
		upper string
		lower string
		code  uint8
	}{
		{Idle, 0x01, "IDLE", "idle", 1},
		{Connect, 0x04, "CONNECT", "connect", 2},
		{Active, 0x02, "ACTIVE", "active", 3},
		{OpenSent, 0x08, "OPENSENT", "opensent", 4},
		{OpenConfirm, 0x10, "OPENCONFIRM", "openconfirm", 5},
		{Established, 0x20, "ESTABLISHED", "established", 6},
	}
	for _, tc := range cases {
		t.Run(tc.lower, func(t *testing.T) {
			if int(tc.state) != tc.bits {
				t.Errorf("%s bit value = %#x, want %#x", tc.lower, int(tc.state), tc.bits)
			}
			if upper := tc.state.String(); upper != tc.upper {
				t.Errorf("String() = %q, want %q", upper, tc.upper)
			}
			if lower := tc.state.LowerString(); lower != tc.lower {
				t.Errorf("LowerString() = %q, want %q", lower, tc.lower)
			}
			if code, ok := tc.state.Number(); !ok || code != tc.code {
				t.Errorf("Number() = %d, %t, want %d, true", code, ok, tc.code)
			}
			if state, ok := FromText(tc.lower); !ok || state != tc.state {
				t.Errorf("FromText(%q) = %v, %t, want %v, true", tc.lower, state, ok, tc.state)
			}
		})
	}
}

// VALIDATES: empty names, lifecycle names and invalid bit values have no FSM code.
func TestUnknownState(t *testing.T) {
	for _, name := range []string{"", "idle-hold", "IDLE", "passive"} {
		if state, ok := FromText(name); ok {
			t.Errorf("FromText(%q) accepted %v", name, state)
		}
	}
	for _, state := range []State{0, -1, Idle | Connect, 0x40} {
		if lower := state.LowerString(); lower != "" {
			t.Errorf("LowerString() for %v = %q, want empty", state, lower)
		}
		if code, ok := state.Number(); ok {
			t.Errorf("Number() for %v accepted %d", state, code)
		}
	}
	if got := State(-1).String(); got != "UNKNOWN(-1)" {
		t.Errorf("String() = %q, want UNKNOWN(-1)", got)
	}
}

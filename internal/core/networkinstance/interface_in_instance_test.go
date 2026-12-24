// Design: docs/architecture/cli/command-namespacing.md -- features that name an interface of a named instance

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-24 -- a feature in instance red is accepted on a member of red, by its name
// or its device, and refused on any other interface, also when red has no member. A name
// that no interface has passes only while red has a member whose device no config knows.
// The name of an instance, blue or red itself, never passes.
// PREVENTS: a feature of a named instance on an interface its sockets cannot reach, and a
// refusal of the kernel name of a `mac match` member. Also a feature of red that sends its
// packets into blue, or back into red, through a VRF device.
// MUTATION: compare nothing in outside (refusals); move the InInstance loop below the
// len(members.names) return (red with no member); drop the last loop of outside (MAC);
// drop the namesInstance check of the InInstance loop (the three "device of" rows of an
// instance).
func TestValidateInterfaceInInstance(t *testing.T) {
	root := map[string]any{"interface": map[string]any{"ethernet": map[string]any{
		"eth0": map[string]any{},
		"eth1": map[string]any{},
		"wan":  map[string]any{"os-name": "enp1s0"},
		"byte": map[string]any{"mac": map[string]any{"match": "02:00:00:00:00:01"}},
	}}}
	for name, tc := range map[string]struct {
		members []string
		value   string
		problem string
		// why and fix are set for a VRF device. The other rows have those of an
		// interface outside red.
		why, fix string
	}{
		"member":                       {members: []string{"eth0"}, value: "eth0"},
		"device of a member":           {members: []string{"wan"}, value: "enp1s0"},
		"unknown name with MAC member": {members: []string{"byte"}, value: "enp9s0"},
		"interface of no instance": {members: []string{"eth0"}, value: "eth1",
			problem: `probe: interface "eth1" is not in network instance red`},
		"configured name with MAC member": {members: []string{"byte"}, value: "eth1",
			problem: `probe: interface "eth1" is not in network instance red`},
		"unknown name": {members: []string{"eth0"}, value: "enp9s0",
			problem: `probe: interface "enp9s0" is not in network instance red`},
		"red with no member": {value: "eth1", problem: `probe: interface "eth1" is not in network instance red`},
		"device of blue": {members: []string{"eth0"}, value: "blue",
			problem: `probe: "blue" is a network instance, not an interface`,
			why:     "this one would send packets into network instance blue", fix: "fix: delete probe"},
		"device of blue with MAC member": {members: []string{"byte"}, value: "blue",
			problem: `probe: "blue" is a network instance, not an interface`,
			why:     "this one would send packets into network instance blue", fix: "fix: delete probe"},
		"device of red with MAC member": {members: []string{"byte"}, value: "red",
			problem: `probe: "red" is a network instance, not an interface`,
			why:     "its own device sends a packet back to the routes it came from", fix: "fix: delete probe"},
	} {
		t.Run(name, func(t *testing.T) {
			registry, err := NewRegistry([]Instance{
				{Name: "red", TableID: 1001, Interfaces: tc.members},
				{Name: "blue", TableID: 1002},
			})
			require.NoError(t, err)
			use := probeUse(InterfaceUseName, "unused")
			use.Values = func(map[string]any) []InterfaceUseValue { return nil }
			use.InInstance = func(map[string]any) []InstanceInterfaceValue {
				return []InstanceInterfaceValue{{Instance: "red", Value: tc.value, Path: "probe"}}
			}
			err = ValidateInterfaceUses(registry, root, []string{"ethernet"}, use)
			if tc.problem == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.problem)
			assert.Contains(t, err.Error(), "network instance red sends and receives only on its own interfaces")
			assert.Contains(t, err.Error(), tc.why)
			fix := tc.fix
			if fix == "" {
				fix = "fix: set network instance red interface " + tc.value
			}
			assert.Contains(t, err.Error(), fix)
		})
	}
}

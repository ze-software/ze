// Design: docs/architecture/iface/management.md -- a unit does not say which network instance it is in
// Related: register_unit_vrf.go -- the refusals this file judges

package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-1: the setting `vrf` of a unit is refused, and the refusal names the command
// that puts the interface in its instance, a VLAN by its own name.
// PREVENTS: a unit that an operator believes to be isolated, and that is not.
//
// MUTATION: drop the call of unitVRFRefusal from parseUnits, and every case but the last is
// accepted. Drop the vlan-id from it, and the VLAN case names eth0.
func TestUnitVRFLeafRefusedInTree(t *testing.T) {
	const why = "a network instance lists its interfaces, and a unit does not name its instance"
	for _, tc := range []struct{ name, section, problem, why, fix string }{
		{
			"interface", `{"ethernet":{"eth0":{"unit":{"0":{"vrf":"red"}}}}}`,
			"interface ethernet eth0 unit 0: a unit has no setting vrf", why,
			"set network instance red interface eth0",
		},
		{
			"VLAN", `{"dummy":{"dum0":{"unit":{"20":{"vlan-id":"20","vrf":"red"}}}}}`,
			"interface dummy dum0 unit 20: a unit has no setting vrf", why,
			"set network instance red interface dum0.20",
		},
		{
			"no name", `{"ethernet":{"eth0":{"unit":{"0":{"vrf":""}}}}}`,
			"interface ethernet eth0 unit 0: a unit has no setting vrf", why,
			"set network instance <name> interface eth0",
		},
		{
			"loopback", `{"loopback":{"unit":{"0":{"vrf":"red"}}}}`,
			"interface loopback unit 0: a unit has no setting vrf", "the loopback is in the default network instance only",
			"remove vrf from interface loopback unit 0",
		},
		{"none", `{"ethernet":{"eth0":{"unit":{"0":{}}}}}`, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseIfaceConfig(`{"interface":` + tc.section + `}`)
			if tc.problem == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.Equal(t, tc.why, refusal.Why())
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}

// registerKernelBackend makes kernel a backend of this test binary, which links none. A
// loaded config has to name one that the build registers, and kernel is the default.
func registerKernelBackend(t *testing.T) {
	t.Helper()
	backendsMu.Lock()
	defer backendsMu.Unlock()
	if _, there := backends[kernelBackendName]; there {
		return
	}
	backends[kernelBackendName] = func() (Backend, error) { return &fakeBackend{}, nil }
	t.Cleanup(func() {
		backendsMu.Lock()
		defer backendsMu.Unlock()
		delete(backends, kernelBackendName)
	})
}

// VALIDATES: a config file that writes `vrf` in a unit does not load, and the message says what
// to write. The same file without the word loads.
// PREVENTS: a word that is skipped, because no code reads it.
//
// MUTATION: put the leaf back in ze-iface-conf.yang, and the parser accepts the word. Drop the
// init of register_unit_vrf.go, and the message lists the keys of a unit.
func TestUnitVRFWordRefusedInText(t *testing.T) {
	registerKernelBackend(t)
	for _, kind := range []string{"ethernet eth0", "dummy dum0"} {
		_, err := config.LoadConfig("interface { backend kernel; "+kind+" { unit 0 { vrf red; } } }", "test.conf", nil)
		require.Error(t, err, kind)
		assert.Contains(t, err.Error(), "unknown field in unit: vrf", kind)
		assert.Contains(t, err.Error(), "write network instance <name> interface <interface> instead", kind)

		_, err = config.LoadConfig("interface { backend kernel; "+kind+" { unit 0 { } } }", "test.conf", nil)
		require.NoError(t, err, kind)
	}
}

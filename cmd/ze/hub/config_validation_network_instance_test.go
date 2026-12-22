// Design: docs/architecture/cli/command-namespacing.md -- a named network instance at the API commit
// Related: api.go -- configValidationHook, the commit check of the REST and gRPC sessions

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConfigValidationHookRefusesNetworkInstance commits a named network
// instance through the hook every REST and gRPC config session commit runs.
//
// VALIDATES: spec-vrf-1-config-delivery AC-1 and AC-2 at the API commit: an
// instance with a reserved name is refused for the name, a correct one is
// refused as unsupported, and each refusal carries its reason and its fix.
// PREVENTS: an API client committing an instance the daemon refuses at its next
// start.
//
// Method: one candidate for each refusal, after a control candidate that
// differs from them only by the instance.
func TestConfigValidationHookRefusesNetworkInstance(t *testing.T) {
	hook := configValidationHook("test.conf")
	const good = `interface { backend kernel; ethernet eth0 { } } network { }`
	require.NoError(t, hook(good, good), "the control candidate is accepted")

	for _, tc := range []struct {
		name, instance, problem, why, fix string
	}{
		{
			"correct instance", "red",
			"network instance red: named network instances are not supported in this version of Ze",
			"this version of Ze supports only the default network instance",
			"fix: delete network instance red",
		},
		{
			"reserved name", "all",
			`network instance "all": the name is reserved`,
			"all stands for every network instance in a command",
			"fix: delete network instance all",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := `interface { backend kernel; ethernet eth0 { } } network { instance ` + tc.instance + ` { table 1001; } }`
			err := hook(good, candidate)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.problem)
			assert.ErrorContains(t, err, tc.why)
			assert.ErrorContains(t, err, tc.fix)
		})
	}
}

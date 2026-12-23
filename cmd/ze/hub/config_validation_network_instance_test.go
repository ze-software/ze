// Design: docs/architecture/cli/command-namespacing.md -- a named network instance at the API commit
// Related: api.go -- configValidationHook, the commit check of the REST and gRPC sessions

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestConfigValidationHookJudgesNetworkInstance commits a named network
// instance through the hook every REST and gRPC config session commit runs.
//
// VALIDATES: spec-vrf-1-config-delivery AC-1 and spec-vrf-3-linux-instances
// AC-10 at the API commit: a correct instance is accepted on Linux and refused
// on another system for the system, one with a reserved name is refused for the
// name on Linux, and each refusal carries its reason and its fix.
// PREVENTS: an API client that cannot commit an instance the daemon runs, or
// that commits one the daemon refuses at its next start.
// MUTATION: return an error at the end of validateNetworkInstanceTree
// (internal/plugins/networkinstance), and the accepted case is refused. Remove
// its systemRefusal call, and the darwin case is accepted.
//
// Method: one candidate for each case, after a control candidate that differs
// from them only by the instance. A case with no problem is accepted.
func TestConfigValidationHookJudgesNetworkInstance(t *testing.T) {
	// The hook also asks the kernel, and a build host can have no VRF.
	judgeAsLinuxRouter(t)
	hook := configValidationHook("test.conf")
	const good = `interface { backend kernel; ethernet eth0 { } } network { }`
	require.NoError(t, hook(good, good), "the control candidate is accepted")

	for _, tc := range []struct {
		name, system, instance, problem, why, fix string
	}{
		{"correct instance", "linux", "red", "", "", ""},
		{
			"correct instance on another system", "darwin", "red",
			"network instance red: network instances need Linux",
			"this host runs on darwin",
			"fix: run ze config validate on the Linux router this config is for, or delete network instance red",
		},
		{
			"reserved name", "linux", "all",
			`network instance "all": the name is reserved`,
			"all stands for every network instance in a command",
			"fix: delete network instance all",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(config.SetSchemaOSForTest(tc.system))
			candidate := `interface { backend kernel; ethernet eth0 { } } network { instance ` + tc.instance + ` { table 1001; } }`
			if tc.problem == "" {
				require.NoError(t, hook(good, candidate))
				return
			}
			err := hook(good, candidate)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.problem)
			assert.ErrorContains(t, err, tc.why)
			assert.ErrorContains(t, err, tc.fix)
		})
	}
}

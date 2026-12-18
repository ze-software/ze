package policyroute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: policy-routes declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin policy-routes` with the reason and the fix.
// PREVENTS: a configuration that gives policy-routes a process of its own being
// accepted, and that process ignoring `firewall { flush-on-shutdown false; }`.
func TestPolicyRoutesRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup("policy-routes")
	require.NotNil(t, reg, "policy-routes must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "policy-routes must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "policy-routes must leave the refusal of `ze plugin policy-routes` to cli.Run")
}

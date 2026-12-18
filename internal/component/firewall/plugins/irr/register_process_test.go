package irr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: firewall-irr declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin firewall-irr` with the reason and the fix.
// PREVENTS: a configuration that gives firewall-irr a process of its own being
// accepted, and that process replacing the operator's table with one that holds
// the prefix sets and no rule.
func TestFirewallIRRRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "firewall-irr must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "firewall-irr must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "firewall-irr must leave the refusal of `ze plugin firewall-irr` to cli.Run")
}

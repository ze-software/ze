package vrrp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: vrrp declares that it runs inside the daemon only, which is the
// field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin vrrp` with the reason and the fix.
// PREVENTS: a configuration that gives vrrp a process of its own being
// accepted, and the daemon then stopping at start because that process ends.
func TestVRRPRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "vrrp must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "vrrp must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "vrrp must leave the refusal of `ze plugin vrrp` to cli.Run")
}

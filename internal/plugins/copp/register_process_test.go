package copp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: copp declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin copp` with the reason and the fix.
// PREVENTS: a configuration that gives copp a process of its own being
// accepted, and that process writing ze_copp beside the daemon, which then
// never removes it at a clean stop.
func TestCoppRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup("copp")
	require.NotNil(t, reg, "copp must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "copp must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "copp must leave the refusal of `ze plugin copp` to cli.Run")
}

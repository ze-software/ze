// Design: docs/architecture/fib/README.md -- both writers run inside the daemon only
// Related: register.go -- the registration of fib-vpp

package fibvpp

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: fib-vpp declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start and
// `ze doctor` read. It registers no CLI handler, so cli.Run refuses
// `ze plugin fib-vpp` with the reason and the fix.
// PREVENTS: an `external` endpoint that runs `ze plugin fib-vpp` starting a
// writer that has no connection to VPP.
func TestFibVPPRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup("fib-vpp")
	require.NotNil(t, reg, "fib-vpp must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "fib-vpp must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "fib-vpp must leave the refusal of `ze plugin fib-vpp` to cli.Run")
}

// VALIDATES: config validation refuses `process separate` for fib-vpp, and the
// refusal names the plugin, the reason and the endpoint to write. The same
// endpoint inside the daemon is accepted.
// PREVENTS: a configuration that gives fib-vpp a process of its own being
// accepted, and the router then running with no route in VPP.
func TestConfigRefusesFibVPPInAProcessOfItsOwn(t *testing.T) {
	endpoint := config.NewTree()
	endpoint.Set("internal", "fib-vpp")
	endpoint.Set("process", "separate")
	bus := config.NewTree()
	bus.AddListEntry("endpoint", "vpp-writer", endpoint)
	tree := config.NewTree()
	tree.SetContainer("bus", bus)

	err := config.ValidateBusConfig(tree)
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want an operator error, got %T: %v", err, err)
	assert.Contains(t, refusal.Problem(), `process separate is not supported for "fib-vpp"`)
	assert.Contains(t, refusal.Why(), "it can run only inside the daemon")
	assert.Equal(t, "bus { endpoint vpp-writer { internal fib-vpp; process in-daemon; } }", refusal.Fix())

	endpoint.Set("process", "in-daemon")
	require.NoError(t, config.ValidateBusConfig(tree))
}

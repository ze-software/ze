package l2tpshaper

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: l2tp-shaper declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin l2tp-shaper` with the reason and the fix.
// PREVENTS: a configuration that gives l2tp-shaper a process of its own being
// accepted, and no subscriber session then being shaped.
func TestL2TPShaperRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(Name)
	require.NotNil(t, reg, "l2tp-shaper must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "l2tp-shaper must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "l2tp-shaper must leave the refusal of `ze plugin l2tp-shaper` to cli.Run")
}

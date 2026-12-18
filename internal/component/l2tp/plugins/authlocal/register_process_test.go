package l2tpauthlocal

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: l2tp-auth-local declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start, `ze doctor`
// and the smoke suite read. It registers no CLI handler, so cli.Run refuses
// `ze plugin l2tp-auth-local` with the reason and the fix.
// PREVENTS: a configuration that gives l2tp-auth-local a process of its own being
// accepted, and the daemon then refusing every configured user with "no users
// configured".
func TestL2TPAuthLocalRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(Name)
	require.NotNil(t, reg, "l2tp-auth-local must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "l2tp-auth-local must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "l2tp-auth-local must leave the refusal of `ze plugin l2tp-auth-local` to cli.Run")
}

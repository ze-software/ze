// Design: docs/architecture/cli/output-and-pipes.md -- show sysctl subjects narrowed with | limit
// Related: show_command.go -- sysctlLimitValue, refuseSysctlPositional, pipeDecls

package sysctl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: `| limit key <key>` and `| limit profile <name>` select one entry,
// and no limit leaves the catalog whole.
func TestSysctlLimitValueSelects(t *testing.T) {
	value, narrowed, err := sysctlLimitValue([]sdk.PipeOperation{{Name: "limit", Args: []string{"key", "net.ipv4.ip_forward"}}}, limitKeyKey, fixShowSysctlKey)
	require.NoError(t, err)
	assert.True(t, narrowed)
	assert.Equal(t, "net.ipv4.ip_forward", value)

	value, narrowed, err = sysctlLimitValue([]sdk.PipeOperation{{Name: "LIMIT", Args: []string{"Profile", "dsr"}}}, limitKeyProfile, fixShowSysctlProfile)
	require.NoError(t, err)
	assert.True(t, narrowed)
	assert.Equal(t, "dsr", value)

	_, narrowed, err = sysctlLimitValue(nil, limitKeyKey, fixShowSysctlKey)
	require.NoError(t, err)
	assert.False(t, narrowed, "no limit answers the whole catalog")
}

// VALIDATES: a wrong key, an empty value and a second value are refused with
// the pipe form that works.
// PREVENTS: an undeclared limit key silently answering the whole catalog.
func TestSysctlLimitValueRefuses(t *testing.T) {
	for name, pipes := range map[string][]sdk.PipeOperation{
		"wrong key":    {{Name: "limit", Args: []string{"profile", "dsr"}}},
		"one argument": {{Name: "limit", Args: []string{"key"}}},
		"empty value":  {{Name: "limit", Args: []string{"key", ""}}},
		"two values": {
			{Name: "limit", Args: []string{"key", "a"}},
			{Name: "limit", Args: []string{"key", "b"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := sysctlLimitValue(pipes, limitKeyKey, fixShowSysctlKey)
			require.Error(t, err)
			assert.Contains(t, err.Error(), fixShowSysctlKey)
		})
	}
}

// VALIDATES: the retired `show sysctl key <key>` and `show sysctl profile
// <name>` are refused naming the pipe that replaced each, and a positional
// word on a catalog is refused naming its limit.
func TestSysctlRetiredPositionalPathsAreRefused(t *testing.T) {
	err := refuseSysctlPositional(cmdShowSysctl, []string{"key", "net.ipv4.ip_forward"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"show sysctl key" is retired`)
	assert.Contains(t, err.Error(), fixShowSysctlKey)

	err = refuseSysctlPositional(cmdShowSysctl, []string{"profile", "dsr"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"show sysctl profile" is retired`)
	assert.Contains(t, err.Error(), fixShowSysctlProfile)

	err = refuseSysctlPositional(cmdShowSysctlKeys, []string{"net.ipv4.ip_forward"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixShowSysctlKey)
}

// VALIDATES: the registry carries the same pipes the runner declares, each on
// a command the plugin declares, and the retired detail commands are gone.
func TestSysctlPipeDeclarationsMatchRegistry(t *testing.T) {
	reg := registry.Lookup("sysctl")
	require.NotNil(t, reg, "sysctl must be registered")
	assert.Equal(t, pipeDecls(), reg.Pipes)

	declared := make(map[string]bool)
	for _, decl := range commandDecls() {
		declared[decl.Name] = true
	}
	for _, pipe := range pipeDecls() {
		assert.True(t, declared[pipe.Command], "pipe on undeclared command %s", pipe.Command)
	}
	assert.False(t, declared["show sysctl key"], "show sysctl key is retired onto | limit key")
	assert.False(t, declared["show sysctl profile"], "show sysctl profile is retired onto | limit profile")
}

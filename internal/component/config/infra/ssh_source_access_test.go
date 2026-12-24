// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: ssh.go -- ExtractSSHConfig reads SSH source access lists

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
)

// VALIDATES: ExtractSSHSettings extracts allow-from and deny-from from
// environment/ssh regardless of enabled and distinguishes absent lists (nil)
// from empty lists ([]string{}), while ExtractSSHConfig gates HasConfig on
// enabled=true.
// PREVENTS: SSH startup dropping configured source-access restrictions,
// treating a written empty list as unrestricted, or starting when enabled is
// absent.

func TestExtractSSHConfigReadsSourceAccessLists(t *testing.T) {
	tree := config.NewTree()
	sshContainer := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	sshContainer.SetSlice("allow-from", []string{"@ssh-ops", "192.0.2.0/24"})
	sshContainer.SetSlice("deny-from", []string{"192.0.2.50/32"})

	cfg, ok := infra.ExtractSSHSettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"@ssh-ops", "192.0.2.0/24"}, cfg.AllowFrom)
	assert.Equal(t, []string{"192.0.2.50/32"}, cfg.DenyFrom)
	assert.False(t, infra.ExtractSSHConfig(tree).HasConfig, "absent enabled leaf defaults to false")

	sshContainer.Set("enabled", "true")
	enabledCfg := infra.ExtractSSHConfig(tree)
	require.True(t, enabledCfg.HasConfig)
	assert.Equal(t, []string{"@ssh-ops", "192.0.2.0/24"}, enabledCfg.AllowFrom)
	assert.Equal(t, []string{"192.0.2.50/32"}, enabledCfg.DenyFrom)

	emptyTree := config.NewTree()
	emptySSH := emptyTree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	emptySSH.KeepEmptyList("allow-from")

	emptyCfg, ok := infra.ExtractSSHSettings(emptyTree)
	require.True(t, ok)
	require.NotNil(t, emptyCfg.AllowFrom, "written empty allow-from must stay non-nil")
	assert.Empty(t, emptyCfg.AllowFrom)
	assert.Nil(t, emptyCfg.DenyFrom)
	assert.False(t, infra.ExtractSSHConfig(emptyTree).HasConfig, "absent enabled leaf defaults to false")

	emptySSH.Set("enabled", "true")
	emptyEnabledCfg := infra.ExtractSSHConfig(emptyTree)
	require.True(t, emptyEnabledCfg.HasConfig)
	require.NotNil(t, emptyEnabledCfg.AllowFrom, "written empty allow-from must stay non-nil")
	assert.Empty(t, emptyEnabledCfg.AllowFrom)
	assert.Nil(t, emptyEnabledCfg.DenyFrom)
}

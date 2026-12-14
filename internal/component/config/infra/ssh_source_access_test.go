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

// VALIDATES: ExtractSSHConfig extracts allow-from and deny-from from
// environment/ssh and distinguishes absent lists (nil) from empty lists ([]string{}).
// PREVENTS: SSH startup dropping configured source-access restrictions or
// treating a written empty list as unrestricted.

func TestExtractSSHConfigReadsSourceAccessLists(t *testing.T) {
	tree := config.NewTree()
	sshContainer := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	sshContainer.SetSlice("allow-from", []string{"@ssh-ops", "192.0.2.0/24"})
	sshContainer.SetSlice("deny-from", []string{"192.0.2.50/32"})

	cfg := infra.ExtractSSHConfig(tree)
	require.True(t, cfg.HasConfig)
	assert.Equal(t, []string{"@ssh-ops", "192.0.2.0/24"}, cfg.AllowFrom)
	assert.Equal(t, []string{"192.0.2.50/32"}, cfg.DenyFrom)

	emptyTree := config.NewTree()
	emptySSH := emptyTree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	emptySSH.KeepEmptyList("allow-from")

	emptyCfg := infra.ExtractSSHConfig(emptyTree)
	require.True(t, emptyCfg.HasConfig)
	require.NotNil(t, emptyCfg.AllowFrom, "written empty allow-from must stay non-nil")
	assert.Empty(t, emptyCfg.AllowFrom)
	assert.Nil(t, emptyCfg.DenyFrom)
}

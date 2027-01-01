package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
)

// mcpWrittenTree builds an enabled MCP block with a secret and one server on
// 0.0.0.0. edit changes the block before the tree is returned.
func mcpWrittenTree(edit func(mcp *zeconfig.Tree)) *zeconfig.Tree {
	tree := mcpSettingsTree("secret")
	mcp := tree.GetContainer("environment").GetContainer("mcp")
	mcp.Set("secret", "config-secret")
	mcp.Set("enabled", "true")
	mcp.Set("bind-remote", "true")
	server := zeconfig.NewTree()
	server.Set("ip", "0.0.0.0")
	server.Set("port", "18088")
	mcp.AddListEntry("server", "main", server)
	if edit != nil {
		edit(mcp)
	}
	return tree
}

// VALIDATES: a reload refuses an MCP block that names a non-loopback address
// without TLS although ze.mcp.listen keeps the running listener on loopback, and
// accepts the blocks that expose nothing and the return to an earlier config.
// PREVENTS: a reload that reports success over an address Ze never opens, for a
// text a commit refuses.
func TestMCPReloadRefusesWrittenExposureBehindListenVariable(t *testing.T) {
	cases := []struct {
		name    string
		edit    func(mcp *zeconfig.Tree)
		cause   transaction.ReloadCause
		refused bool
	}{
		{name: "clear text off loopback", refused: true},
		{name: "certificate without key", edit: func(mcp *zeconfig.Tree) {
			mcp.GetOrCreateContainer("tls").Set("cert", "/etc/ze/mcp.pem")
		}, refused: true},
		{name: "tls", edit: func(mcp *zeconfig.Tree) {
			tls := mcp.GetOrCreateContainer("tls")
			tls.Set("cert", "/etc/ze/mcp.pem")
			tls.Set("key", "/etc/ze/mcp.key")
		}},
		{name: "clamped to loopback", edit: func(mcp *zeconfig.Tree) { mcp.Set("bind-remote", "false") }},
		{name: "not enabled", edit: func(mcp *zeconfig.Tree) { mcp.Set("enabled", "false") }},
		{name: "revert", cause: transaction.ReloadReverts},
		{name: "return after a rejected reload", cause: transaction.ReloadRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			setTestEnv(t, "ze.mcp.listen", "127.0.0.1:18088")
			tree := mcpWrittenTree(tc.edit)
			boot, ok := zeconfig.ExtractMCPSettings(tree)
			require.True(t, ok)
			live := &recordingReconfigurable{addrs: []string{"127.0.0.1:18088"}}
			migrator := newListenerMigrator()
			migrator.mcp = live
			migrator.markAuthenticated(svcMCP)
			registerMgmtAuthReloaders(migrator, &mgmtAuthInputs{mcpConfigBase: boot})
			ctx := transaction.WithReloadOrigin(t.Context(), transaction.ReloadOrigin{Cause: tc.cause})

			_, err := migrator.reloadListeners(ctx, tree)
			assert.Empty(t, live.calls, "ze.mcp.listen keeps the listener where it is")
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, `refusing to start MCP on non-loopback listener "0.0.0.0:18088" without TLS`)
			require.ErrorContains(t, err, zeconfig.MCPTLSFix)
		})
	}
}

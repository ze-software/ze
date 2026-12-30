//go:build ze_ssh && ze_mcp

// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts
// Related: listener_resolve.go -- defaultListenerConflictProblem, the report these tests read
//
// The report finds the listeners through the YANG schema of each service, so
// these tests need the services linked.

package hub

import (
	"io"
	"log/slog"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// sshDefaultBesideMCP builds a config whose SSH server has an empty server
// list, so it binds 127.0.0.1:2222, beside one MCP entry on ip and port 2222.
func sshDefaultBesideMCP(ip string) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	environment := tree.GetOrCreateContainer("environment")
	environment.GetOrCreateContainer("ssh").Set("enabled", "true")
	mcp := environment.GetOrCreateContainer("mcp")
	mcp.Set("enabled", "true")
	mcp.Set("bind-remote", "true") // without it MCP serves 127.0.0.1, whatever ip says
	clash := zeconfig.NewTree()
	clash.Set("ip", ip)
	clash.Set("port", "2222")
	mcp.AddListEntry("server", "clash", clash)
	return tree
}

// startBindFailureMessage reports a refused SSH bind under tree and answers the
// message of the one doctor finding it leaves.
func startBindFailureMessage(t *testing.T, tree *zeconfig.Tree) string {
	t.Helper()
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reportStartBindFailure(log, io.Discard, serviceNameSSH, sourcePathSSH, tree, syscall.EADDRINUSE)
	diags := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	return diags[0].Message
}

// VALIDATES: the report of a default listener that could not bind names the
// block with the empty server list and the entry that holds the address, each
// as an operator types it.
// PREVENTS: a message with an empty place in it, "(, from an empty server
// list)", which reads as a defect and names no block.
func TestStartConflictReportNamesTheEmptyBlock(t *testing.T) {
	message := startBindFailureMessage(t, sshDefaultBesideMCP("127.0.0.1"))
	require.Contains(t, message, "SSH server default listener 127.0.0.1:2222 (environment ssh, from an empty server list)")
	require.Contains(t, message, "conflicts with environment mcp server clash ip (127.0.0.1:2222)")
}

// VALIDATES: a `::` listener is found as the holder of an IPv4 default address,
// because one `::` socket accepts IPv4 clients and owns the IPv4 port, and an
// IPv6 address that is not `::` is not.
// PREVENTS: a start that blames "another process" for a conflict that
// validation names, and one that blames a listener which cannot hold the port.
func TestStartConflictReportFindsDualStackListener(t *testing.T) {
	message := startBindFailureMessage(t, sshDefaultBesideMCP("::"))
	require.Contains(t, message, "conflicts with environment mcp server clash ip ([::]:2222)")

	message = startBindFailureMessage(t, sshDefaultBesideMCP("::1"))
	require.NotContains(t, message, "conflicts with")
	require.Contains(t, message, "could not open its listening socket")
}

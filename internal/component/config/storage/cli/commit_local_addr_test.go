// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package cli

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/aaa"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a data command over HTTP whose transport
// attached no origin, as MCP does, still carries the address of this router it reached.
// PREVENTS: a config restore over MCP that is judged by the route alone.
// MUTATION: drop WithLocalAddr from commandCommitOrigin.
func TestCommandCommitOriginCarriesLocalAddr(t *testing.T) {
	ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 443})
	origin := commandCommitOrigin(&plugindispatch.CommandContext{
		RequestContext: ctx, Username: "alice", Surface: audit.MCP, RemoteAddr: "198.51.100.7:50000",
	})
	assert.Equal(t, "alice", origin.Account)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), origin.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), origin.LocalAddr)

	sharedOrigin := commandCommitOrigin(&plugindispatch.CommandContext{
		RequestContext: ctx, Username: aaa.ReservedSharedAPIUsername, Surface: audit.MCP, RemoteAddr: "198.51.100.7:50000",
	})
	assert.Empty(t, sharedOrigin.Account)
}

// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package api

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a command that the API engine runs carries
// both addresses of its caller's connection, so a command that commits is judged by them.
// PREVENTS: a config restore over REST or gRPC that is judged by the route alone.
// MUTATION: drop WithLocalAddr from Execute.
func TestExecuteCarriesLocalAddr(t *testing.T) {
	var got sourceaccess.CommitOrigin
	executor := func(ctx context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		got, _ = sourceaccess.CommitOriginFromContext(ctx)
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	}
	commands := func() ([]CommandMeta, error) {
		return []CommandMeta{{Name: "show version", ShortHelp: "Show version", ReadOnly: true}}, nil
	}
	_, err := NewAPIEngine(executor, commands, nil, nil).Execute(t.Context(), &ExecuteRequest{
		Caller: CallerIdentity{
			Username: "admin", Surface: audit.REST, RemoteAddr: "198.51.100.7:50000", LocalAddr: "10.255.0.1:443",
		},
		Command: "show version",
	})
	require.NoError(t, err)
	assert.Equal(t, "admin", got.Account)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)

	_, err = NewAPIEngine(executor, commands, nil, nil).Execute(t.Context(), &ExecuteRequest{
		Caller: CallerIdentity{
			Username: aaa.ReservedSharedAPIUsername, Surface: audit.REST, RemoteAddr: "198.51.100.7:50000", LocalAddr: "10.255.0.1:443",
		},
		Command: "show version",
	})
	require.NoError(t, err)
	assert.Empty(t, got.Account)
}

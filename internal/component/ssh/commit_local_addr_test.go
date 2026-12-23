// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package ssh

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	charmssh "charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- each way into the SSH server gives the
// commits of its session the address of this router that the session reached.
// PREVENTS: a commit over SSH that moves that address and cuts the session.
// MUTATION: drop WithLocalAddr from sshCommitOrigin (all three), or build the origin with
// RemoteCommitOrigin at one of its callers (that one).
func TestSSHCommitOriginCarriesLocalAddr(t *testing.T) {
	errSeen := errors.New("the context was read")
	newSession := func(command ...string) *historySession {
		session := &historySession{ctx: &historySessionContext{Context: t.Context()}, command: command}
		session.ctx.SetValue(charmssh.ContextKeyConn, io.NopCloser(nil))
		return session
	}
	for name, drive := range map[string]func(*Server, *context.Context){
		"exec": func(server *Server, got *context.Context) {
			server.SetExecutorFactory(func(ctx context.Context, _, _ string, _ plugin.Authorizer) CommandExecutor {
				*got = ctx
				return func(string) (*plugin.RenderedResponse, error) { return &plugin.RenderedResponse{}, errSeen }
			})
			server.execMiddleware()(func(charmssh.Session) {})(newSession("show version"))
		},
		"plugin protocol": func(server *Server, got *context.Context) {
			server.SetExecutorFactory(func(ctx context.Context, _, _ string, _ plugin.Authorizer) CommandExecutor {
				*got = ctx
				return func(string) (*plugin.RenderedResponse, error) { return &plugin.RenderedResponse{}, errSeen }
			})
			server.execMiddleware()(func(charmssh.Session) {})(newSession("plugin", "protocol"))
		},
		"interactive": func(server *Server, got *context.Context) {
			server.SetSessionModelFactory(func(ctx context.Context, _, _ string, _ plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
				*got = ctx
				return nil, errSeen
			})
			server.teaHandler(&modelSession{Session: newSession()})
		},
		"subsystem": func(server *Server, got *context.Context) {
			server.serveSubsystem(newSession(), func(ctx context.Context, _ io.ReadWriteCloser, _ plugin.CallerIdentity) error {
				*got = ctx
				return errSeen
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			server, err := NewServer(Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
			require.NoError(t, err)
			var ctx context.Context
			drive(server, &ctx)
			require.NotNil(t, ctx, "the handler was not called")
			origin, known := sourceaccess.CommitOriginFromContext(ctx)
			require.True(t, known)
			assert.Equal(t, sourceaccess.SurfaceSSH, origin.Surface)
			assert.Equal(t, netip.MustParseAddr("127.0.0.1"), origin.LocalAddr)
		})
	}
}

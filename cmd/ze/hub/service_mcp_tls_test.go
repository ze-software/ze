//go:build ze_mcp

// Design: docs/architecture/mcp/overview.md -- the MCP listener serves HTTPS or nothing
// Related: service_mcp.go -- startMCPServer and loadMCPTLSConfig, the refusal driven here

package hub

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	zemcp "github.com/ze-software/ze/internal/component/mcp"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: an MCP listener handed only one of its two TLS files starts
// nothing, and the refusal is an operator error naming the file it has and
// the setting it lacks.
// PREVENTS: the plain-HTTP fallback. startMCPServer served TLS only when both
// paths were set and trusted config verify to refuse a half pair, so a half
// pair that reached it served plain HTTP over a config that named TLS.
func TestStartMCPServerRefusesHalfTLSPair(t *testing.T) {
	certFile, keyFile := writeMCPTLSPair(t, t.TempDir())

	tests := []struct {
		name        string
		cert        string
		key         string
		wantFile    string
		wantSetting string
	}{
		{"certificate without key", certFile, "", certFile, "environment mcp tls key"},
		{"key without certificate", "", keyFile, keyFile, "environment mcp tls cert"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadMCPTLSConfig(tt.cert, tt.key)
			var refusal *opererr.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("loadMCPTLSConfig error = %v (%T), want an operator error", err, err)
			}
			if !strings.Contains(refusal.Problem(), tt.wantFile) {
				t.Errorf("problem %q does not name the file %s", refusal.Problem(), tt.wantFile)
			}
			if !strings.Contains(refusal.Fix(), tt.wantSetting) {
				t.Errorf("fix %q does not name the setting %q", refusal.Fix(), tt.wantSetting)
			}

			handle := startMCPServer([]string{"127.0.0.1:0"}, mockMCPDispatch(), mockMCPCommands(),
				zemcp.StreamableConfig{Secret: testMCPSecret}, tt.cert, tt.key)
			if handle != nil {
				handle.Shutdown(t.Context()) //nolint:errcheck // test cleanup after the failed assertion
				t.Fatal("startMCPServer started over a half TLS pair")
			}
		})
	}
}

// TestStartMCPServerRejectsRemoteBearerWithoutTLS exercises the boot guard
// and the service factory with the same resolved configuration and addresses.
// VALIDATES: bearer listeners start on loopback without TLS and off loopback
// with TLS, including when the token supplies the authentication mode.
// PREVENTS: plaintext non-loopback bearer / bearer-list listeners.
func TestStartMCPServerRejectsRemoteBearerWithoutTLS(t *testing.T) {
	certFile, keyFile := writeMCPTLSPair(t, t.TempDir())

	modes := []struct {
		name string
		cfg  zeconfig.MCPListenConfig
	}{
		{name: "secret", cfg: zeconfig.MCPListenConfig{AuthMode: "secret", Secret: "s3cret"}},
		{name: "inferred secret from secret leaf", cfg: zeconfig.MCPListenConfig{Secret: "s3cret"}},
		{name: "secret-list", cfg: zeconfig.MCPListenConfig{
			AuthMode:   "secret-list",
			Identities: []zeconfig.MCPIdentity{{Name: "alice", Secret: "alice-secret"}},
		}},
	}
	listeners := []struct {
		name    string
		addr    string
		tls     zeconfig.MCPTLSConfig
		refused bool
	}{
		{name: "remote without TLS rejected", addr: "0.0.0.0:0", refused: true},
		{name: "loopback without TLS allowed", addr: "127.0.0.1:0"},
		{name: "remote with TLS allowed", addr: "0.0.0.0:0", tls: zeconfig.MCPTLSConfig{Cert: certFile, Key: keyFile}},
	}

	for _, mode := range modes {
		for _, listener := range listeners {
			t.Run(mode.name+"/"+listener.name, func(t *testing.T) {
				cfg := mode.cfg
				cfg.TLS = listener.tls
				addrs := []string{listener.addr}
				allowed, down := filterMgmtListener(mcpMgmtListener(addrs, true, cfg, cfg.Secret))
				if listener.refused {
					require.Empty(t, allowed)
					require.Len(t, down, 1)
					require.Equal(t, zeconfig.MCPTLSFix, down[0].problem.Fix())
				} else {
					require.Empty(t, down)
					require.Equal(t, addrs, allowed)
				}

				svc, err := buildMCPService(&serviceDeps{MCP: &mcpServiceDeps{
					Addrs: allowed, ConfigOK: true, Config: cfg, Secret: cfg.Secret,
					Dispatch: mockMCPDispatch(), Commands: func() ([]commandMeta, error) { return nil, nil },
				}})
				require.NoError(t, err)
				if svc != nil {
					t.Cleanup(func() { _ = svc.Shutdown(t.Context()) })
				}
				if listener.refused {
					require.Nil(t, svc, "refused address started a listener")
					return
				}
				require.NotNil(t, svc, "allowed address must start a listener")
			})
		}
	}
}

// TestMCPServerReconfigureRejectsRemoteBearerWithoutTLS verifies that
// Reconfigure refuses to migrate a plaintext bearer or bearer-list MCP server
// off loopback, keeps its existing listener intact, still permits loopback
// rebinds, and allows non-loopback migration when TLS is enabled.
//
// VALIDATES: S2 reload/reconfigure guard prevents a config reload from moving
// a loopback plaintext bearer/bearer-list listener onto a non-loopback address.
// PREVENTS: bypassing the startup/validation TLS requirement via SIGHUP or
// commit reload.
func TestMCPServerReconfigureRejectsRemoteBearerWithoutTLS(t *testing.T) {
	certFile, keyFile := writeMCPTLSPair(t, t.TempDir())

	modes := []struct {
		name string
		cfg  zemcp.StreamableConfig
	}{
		{
			name: "secret",
			cfg:  zemcp.StreamableConfig{AuthMode: zemcp.AuthSecret, Secret: "s3cret"},
		},
		{
			name: "secret-list",
			cfg: zemcp.StreamableConfig{
				AuthMode:   zemcp.AuthSecretList,
				SecretList: []zemcp.SecretListEntry{{Name: "alice", Secret: "alice-secret"}},
			},
		},
	}

	for _, tc := range modes {
		t.Run(tc.name+"/plaintext refuses remote rebind", func(t *testing.T) {
			handle := startMCPServer([]string{"127.0.0.1:0"}, mockMCPDispatch(), mockMCPCommands(), tc.cfg, "", "")
			require.NotNil(t, handle)
			t.Cleanup(func() { handle.Shutdown(t.Context()) }) //nolint:errcheck // test cleanup

			initial := handle.Addresses()
			err := handle.Reconfigure(t.Context(), []string{"0.0.0.0:0"})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "without TLS")
			var opErr *opererr.Error
			require.True(t, errors.As(err, &opErr), "reconfigure refusal %v (%T) is not an operator error", err, err)
			assert.Equal(t, zeconfig.MCPTLSFix, opErr.Fix(), "the refusal names the MCP TLS fix")
			assert.Equal(t, initial, handle.Addresses(), "refused reconfigure must keep prior bound addresses")

			// Rebinding onto another loopback address remains allowed.
			require.NoError(t, handle.Reconfigure(t.Context(), []string{"127.0.0.1:0"}))
		})

		t.Run(tc.name+"/TLS allows remote rebind", func(t *testing.T) {
			handle := startMCPServer([]string{"127.0.0.1:0"}, mockMCPDispatch(), mockMCPCommands(), tc.cfg, certFile, keyFile)
			require.NotNil(t, handle)
			t.Cleanup(func() { handle.Shutdown(t.Context()) }) //nolint:errcheck // test cleanup

			require.NoError(t, handle.Reconfigure(t.Context(), []string{"0.0.0.0:0"}))
			require.Len(t, handle.Addresses(), 1)
		})
	}
}

//go:build ze_grpc && ze_lg && ze_mcp && ze_rest && ze_ssh && ze_web

package hub

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	apigrpc "github.com/ze-software/ze/internal/component/api/grpc"
	"github.com/ze-software/ze/internal/component/api/rest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/selfcert"
)

// TestServersRefuseANamedInstanceListener asks each of the six running servers
// for a listener in the instance mgmt, beside the one it serves. The SSH server
// here has no Follower, so it cannot know the VRF device of an instance. With one
// it opens that listener (internal/component/ssh/listener_instance_test.go).
//
// VALIDATES: the server refuses the list with an error that names the address
// and the instance, keeps its listener, and leaves the address free.
// PREVENTS: a server that drops the instance and serves the address in the
// default one, where the operator did not want it.
// MUTATION: remove the IsDefault condition of network.DefaultInstanceAddresses. For
// SSH, open the address with no device when the server has no Follower.
func TestServersRefuseANamedInstanceListener(t *testing.T) {
	const loopback = "127.0.0.1:0"
	authentication := func() api.Authentication { return buildAPIAuthentication(nil, "fixture-token", nil) }

	for name, start := range map[string]func(t *testing.T) Reconfigurable{
		svcSSH: func(t *testing.T) Reconfigurable {
			server, err := zessh.NewServer(zessh.Config{
				Listen:      loopback,
				HostKeyPath: filepath.Join(t.TempDir(), "host-key"),
			})
			require.NoError(t, err)
			require.NoError(t, server.Start(t.Context(), nil, nil))
			t.Cleanup(func() { assert.NoError(t, server.Stop(context.Background())) })
			return server
		},
		svcWeb: func(t *testing.T) Reconfigurable {
			cert, key, err := selfcert.GenerateWebCertWithAddr("")
			require.NoError(t, err)
			server, err := zeweb.NewWebServer(zeweb.WebConfig{ListenAddrs: []string{loopback}, CertPEM: cert, KeyPEM: key})
			require.NoError(t, err)
			served := make(chan error, 1)
			go func() { served <- server.ListenAndServe(context.Background()) }()
			t.Cleanup(func() {
				assert.NoError(t, server.Shutdown(context.Background()))
				assert.NoError(t, <-served)
			})
			require.NoError(t, server.WaitReady(t.Context()))
			return server
		},
		svcLG: func(t *testing.T) Reconfigurable {
			service, err := buildLGService(&serviceDeps{
				Dispatch:    lgTestDispatch(),
				LGAuthMode:  zeconfig.LGAuthModeOpen,
				LGListeners: lgTestListeners(zeconfig.LGServerTLSOff),
			})
			require.NoError(t, err)
			require.NotNil(t, service)
			t.Cleanup(func() { assert.NoError(t, service.Shutdown(context.Background())) })
			return service
		},
		svcMCP: func(t *testing.T) Reconfigurable {
			service, err := buildMCPService(&serviceDeps{MCP: &mcpServiceDeps{
				Addrs:    []string{loopback},
				Secret:   testMCPSecret,
				Dispatch: mockMCPDispatch(),
				Commands: func() ([]commandMeta, error) { return nil, nil },
			}})
			require.NoError(t, err)
			require.NotNil(t, service)
			t.Cleanup(func() { assert.NoError(t, service.Shutdown(context.Background())) })
			return service
		},
		svcREST: func(t *testing.T) Reconfigurable {
			server, err := rest.NewRESTServer(rest.RESTConfig{ListenAddrs: []string{loopback}, Authentication: authentication},
				api.NewAPIEngine(nil, nil, nil, nil), nil, nil)
			require.NoError(t, err)
			_, err = server.Start(t.Context())
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, server.Shutdown(context.Background())) })
			return server
		},
		svcGRPC: func(t *testing.T) Reconfigurable {
			server, err := apigrpc.NewGRPCServer(apigrpc.GRPCConfig{ListenAddrs: []string{loopback}, Authentication: authentication},
				api.NewAPIEngine(nil, nil, nil, nil), nil)
			require.NoError(t, err)
			t.Cleanup(server.Stop)
			_, err = server.Start(t.Context())
			require.NoError(t, err)
			return server
		},
	} {
		t.Run(name, func(t *testing.T) {
			server := start(t)
			before := server.Addresses()
			require.Len(t, before, 1)
			address := lgFreeAddr(t)

			err := server.Reconfigure(t.Context(), endpointList{before[0], namedEndpoint(t, "mgmt", address)})
			require.Error(t, err)
			assert.Contains(t, err.Error(), address+" in network instance mgmt")
			assert.Equal(t, before, server.Addresses())

			listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", address)
			require.NoError(t, err, "the refused address must stay free")
			assert.NoError(t, listener.Close())
		})
	}
}

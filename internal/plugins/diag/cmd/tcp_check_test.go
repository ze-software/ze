// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- TCP port connectivity check tests
// Related: tcp_check.go -- HandleTCPCheck using network.RealDialer

package cmd

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/network"
	_ "github.com/ze-software/ze/internal/plugins/diag/yang"
)

// TestHandleTCPCheckResolvesHostnameViaSharedLookup proves show tcp-check
// resolves hostnames through network.RealDialer / network.RegisterDNSClient,
// enforces source-address family filtering, and fails closed without a DNS
// client.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- tcp-check dials
// through network.RealDialer and never /etc/resolv.conf.
// PREVENTS: raw net.Dialer resolving target hostnames via Go's default resolver.
func TestHandleTCPCheckResolvesHostnameViaSharedLookup(t *testing.T) {
	const targetHost = "peer.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	model, err := configyang.DefaultLoader()
	require.NoError(t, err)
	defs := configyang.PathToArgDefs(model)["show tcp-check"]
	require.NotEmpty(t, defs)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			assert.Equal(t, targetHost, name)
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		validated, valErr := command.ValidateArgs([]string{targetHost, port, "source", "127.0.0.1", "timeout", "2s"}, defs, nil)
		require.NoError(t, valErr)

		resp, callErr := HandleTCPCheck(nil, validated)
		require.NoError(t, callErr)
		require.Equal(t, plugin.StatusDone, resp.Status)

		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "tcp-check returned %T", resp.Data)
		assert.Equal(t, tcpCheckResultConnected, data["result"])
		assert.Equal(t, "127.0.0.1", data["source"])
		assert.Positive(t, queried.Load())
	})

	t.Run("fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		validated, valErr := command.ValidateArgs([]string{targetHost, port, "timeout", "2s"}, defs, nil)
		require.NoError(t, valErr)

		resp, callErr := HandleTCPCheck(nil, validated)
		require.NoError(t, callErr)
		require.Equal(t, plugin.StatusDone, resp.Status)

		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "tcp-check returned %T", resp.Data)
		assert.Equal(t, tcpCheckResultRefused, data["result"])
		errText, _ := data["error"].(string)
		assert.Contains(t, errText, "no DNS server")
	})
}

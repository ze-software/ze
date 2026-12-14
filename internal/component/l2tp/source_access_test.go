// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: listener.go -- UDPListener.readLoop enforces the policy per datagram
// Related: subsystem_reload.go -- Reload atomically swaps listener source access

package l2tp

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func sendLoopbackDatagram(t *testing.T, fromIP net.IP, dst netip.AddrPort, payload []byte) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: fromIP, Port: 0})
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	_, err = conn.WriteToUDP(payload, &net.UDPAddr{IP: dst.Addr().AsSlice(), Port: int(dst.Port())})
	require.NoError(t, err)
}

func waitCounter(t *testing.T, read func() uint64, want uint64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if read() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("counter = %d, want >= %d", read(), want)
}

// TestUDPListenerSourceAccessAdmitRefuseAndReload checks that UDPListener
// admits datagrams matching the configured policy, silently discards refused
// datagrams while counting by reason, and atomically applies a reloaded policy
// without rebinding the socket.
//
// VALIDATES: AC-17, AC-18, AC-24 for L2TP UDPListener.
// PREVENTS: refused sources reaching SCCRQ processing or reload rebinding the socket.
func TestUDPListenerSourceAccessAdmitRefuseAndReload(t *testing.T) {
	ln := newUDPListener(netip.MustParseAddrPort("127.0.0.1:0"), slogutil.DiscardLogger())
	initial, err := sourceaccess.Build("environment l2tp", []string{"127.0.0.1"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	ln.setSourceAccess(initial)

	require.NoError(t, ln.Start(context.Background()))
	t.Cleanup(func() { _ = ln.Stop() })

	boundAddr := ln.Addr()
	require.True(t, boundAddr.IsValid())

	// Refused source (127.0.0.2): silently discarded and counted as not-allowed.
	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 2), boundAddr, []byte("refused-1"))
	waitCounter(t, ln.counters.NotAllowed, 1)

	// Admitted source (127.0.0.1): delivered to RX.
	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 1), boundAddr, []byte("admitted-1"))
	select {
	case pkt := <-ln.RX():
		require.Equal(t, netip.MustParseAddr("127.0.0.1"), pkt.from.Addr())
		require.Equal(t, []byte("admitted-1"), pkt.bytes)
		pkt.release()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for admitted datagram from 127.0.0.1")
	}

	// Atomically swap policy to deny 127.0.0.1 and allow 127.0.0.2 without rebinding.
	swapped, err := sourceaccess.Build("environment l2tp", nil, []string{"127.0.0.1"}, policygroup.Lookup{})
	require.NoError(t, err)
	ln.setSourceAccess(swapped)
	require.Equal(t, boundAddr, ln.Addr())

	// 127.0.0.1 is now denied and counted under Denied.
	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 1), boundAddr, []byte("denied-2"))
	waitCounter(t, ln.counters.Denied, 1)

	// 127.0.0.2 is now admitted on the same socket.
	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 2), boundAddr, []byte("admitted-2"))
	select {
	case pkt := <-ln.RX():
		require.Equal(t, netip.MustParseAddr("127.0.0.2"), pkt.from.Addr())
		require.Equal(t, []byte("admitted-2"), pkt.bytes)
		pkt.release()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for admitted datagram from 127.0.0.2 after reload swap")
	}
}

// TestL2TPExtractAndReloadSourceAccessWithAddressGroup verifies that
// ExtractParameters builds the source access policy from environment/l2tp and
// policy/address-group, and Subsystem.Reload atomically updates bound listeners
// when the referenced address group changes.
//
// VALIDATES: AC-5, AC-17, AC-18 for L2TP config extraction and reload.
// PREVENTS: address-group edits failing to reach running L2TP listeners.
func TestL2TPExtractAndReloadSourceAccessWithAddressGroup(t *testing.T) {
	tree := config.NewTree()
	tree.GetOrCreateContainer("l2tp").Set("enabled", "true")
	l2tpEnv := tree.GetOrCreateContainer("environment").GetOrCreateContainer("l2tp")
	srv := config.NewTree()
	srv.Set("ip", "127.0.0.1")
	srv.Set("port", "1701")
	l2tpEnv.AddListEntry("server", "main", srv)
	l2tpEnv.SetSlice("allow-from", []string{"@noc"})

	noc := config.NewTree()
	noc.SetSlice("cidr", []string{"127.0.0.1/32"})
	tree.GetOrCreateContainer(policy.RootName).AddListEntry("address-group", "noc", noc)

	params, err := ExtractParameters(tree)
	require.NoError(t, err)
	require.NotNil(t, params.SourceAccess)
	require.True(t, params.SourceAccess.Allows(netip.MustParseAddr("127.0.0.1")))
	require.False(t, params.SourceAccess.Allows(netip.MustParseAddr("127.0.0.2")))

	ln := newUDPListener(netip.MustParseAddrPort("127.0.0.1:0"), slogutil.DiscardLogger())
	ln.setSourceAccess(params.SourceAccess)
	require.NoError(t, ln.Start(context.Background()))
	t.Cleanup(func() { _ = ln.Stop() })
	boundAddr := ln.Addr()

	sub := newStartedSubsystem(t, &params)
	sub.listeners = []*UDPListener{ln}

	// Reload changes only the policy address-group membership.
	cfg := &fakeConfigProvider{trees: map[string]map[string]any{
		"l2tp": {"enabled": "true"},
		"environment": {
			"l2tp": map[string]any{
				"allow-from": []any{"@noc"},
				"server": map[string]any{
					"main": map[string]any{"ip": "127.0.0.1", "port": "1701"},
				},
			},
		},
		policy.RootName: {
			"address-group": map[string]any{
				"noc": map[string]any{
					"cidr": []any{"127.0.0.2/32"},
				},
			},
		},
	}}
	require.NoError(t, sub.Reload(context.Background(), cfg))
	require.Equal(t, boundAddr, ln.Addr())

	// 127.0.0.1 is now refused; 127.0.0.2 is now admitted.
	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 1), boundAddr, []byte("old-noc"))
	waitCounter(t, ln.counters.NotAllowed, 1)

	sendLoopbackDatagram(t, net.IPv4(127, 0, 0, 2), boundAddr, []byte("new-noc"))
	select {
	case pkt := <-ln.RX():
		require.Equal(t, netip.MustParseAddr("127.0.0.2"), pkt.from.Addr())
		require.Equal(t, []byte("new-noc"), pkt.bytes)
		pkt.release()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for datagram from updated @noc member 127.0.0.2")
	}
}

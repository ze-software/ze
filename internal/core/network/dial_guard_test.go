package network_test

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-24 -- RealDialer and DialUDPContext constrain resolved host
// addresses to a concrete source address's IP family, try IPv4 then IPv6 for
// TCP under auto, send UDP to the first address (IPv4) under auto, refuse
// mismatched name/source families naming both the source address and its
// family, and refuse unstated/listener sources before any DNS lookup.
// PREVENTS: Dialing an IPv6 candidate from an IPv4 source (or vice versa),
// dialing IPv6 ahead of IPv4 on dual-stack UDP, or running DNS lookups for
// invalid unstated sources.
func TestDialKeepsTheSourcesFamily(t *testing.T) {
	missingHosts := filepath.Join(t.TempDir(), "no-hosts")
	t.Cleanup(network.SetHostsFilePath(missingHosts))

	t.Run("tcp_ipv4_source_tries_only_ipv4", func(t *testing.T) {
		ln, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = ln.Close() })

		go acceptAndClose(ln)

		_, port, err := net.SplitHostPort(ln.Addr().String())
		require.NoError(t, err)

		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name != "dual.example.net" {
				return nil, 0, "NXDOMAIN", nil
			}
			switch qtype {
			case network.DNSTypeA:
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			case network.DNSTypeAAAA:
				return []string{"2001:db8::1"}, 60, "NOERROR", nil
			default:
				return nil, 0, "NOERROR", nil
			}
		})))

		srcV4, err := network.ParseSourceAddress("127.0.0.1")
		require.NoError(t, err)

		var tried []netip.Addr
		d := &network.RealDialer{
			Timeout: 2 * time.Second,
			CheckAddr: func(addr netip.Addr) error {
				tried = append(tried, addr)
				return nil
			},
		}
		require.NoError(t, d.SetSourceAddress(srcV4))

		conn, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("dual.example.net", port))
		require.NoError(t, err)
		_ = conn.Close()
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, tried)

		// Even when the IPv4 candidate fails CheckAddr/connect, IPv6 is never tried.
		tried = nil
		d.CheckAddr = func(addr netip.Addr) error {
			tried = append(tried, addr)
			return errors.New("reject v4")
		}
		_, err = d.DialContext(t.Context(), "tcp", net.JoinHostPort("dual.example.net", port))
		require.Error(t, err)
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, tried)
	})

	t.Run("tcp_auto_tries_ipv4_first_then_ipv6", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name != "dual-auto.example.net" {
				return nil, 0, "NXDOMAIN", nil
			}
			switch qtype {
			case network.DNSTypeA:
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			case network.DNSTypeAAAA:
				return []string{"2001:db8::2"}, 60, "NOERROR", nil
			default:
				return nil, 0, "NOERROR", nil
			}
		})))

		// Record the exact candidate order under auto by rejecting each candidate
		// in CheckAddr without needing IPv6 routing on the host.
		var tried []netip.Addr
		d := &network.RealDialer{
			Timeout: 2 * time.Second,
			CheckAddr: func(addr netip.Addr) error {
				tried = append(tried, addr)
				return errors.New("probe order")
			},
		}
		require.NoError(t, d.SetSourceAddress(network.SourceAddressAuto()))

		_, err := d.DialContext(t.Context(), "tcp", "dual-auto.example.net:443")
		require.Error(t, err)
		assert.Equal(t, []netip.Addr{
			netip.MustParseAddr("127.0.0.1"),
			netip.MustParseAddr("2001:db8::2"),
		}, tried)
	})

	t.Run("udp_auto_and_ipv4_source_send_to_ipv4_first", func(t *testing.T) {
		udpServer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		require.NoError(t, err)
		t.Cleanup(func() { _ = udpServer.Close() })

		udpAddr, ok := udpServer.LocalAddr().(*net.UDPAddr)
		require.True(t, ok)
		port := strconv.Itoa(udpAddr.Port)
		target := net.JoinHostPort("dual-udp.example.net", port)

		dnsCalls := 0
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			dnsCalls++
			if name != "dual-udp.example.net" {
				return nil, 0, "NXDOMAIN", nil
			}
			switch qtype {
			case network.DNSTypeA:
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			case network.DNSTypeAAAA:
				return []string{"::1"}, 60, "NOERROR", nil
			default:
				return nil, 0, "NOERROR", nil
			}
		})))

		// Unstated and listener sources must be refused before any DNS lookup.
		_, err = network.DialUDPContext(t.Context(), "udp", network.SourceAddress{}, target)
		require.ErrorIs(t, err, network.ErrUnstatedSource)
		_, err = network.DialUDPContext(t.Context(), "udp", network.SourceAddressListener(), target)
		require.ErrorIs(t, err, network.ErrListenerSourceUnresolved)
		assert.Zero(t, dnsCalls)

		// DialUDPContext with auto dials the first address (IPv4) and delivers data.
		conn, err := network.DialUDPContext(t.Context(), "udp", network.SourceAddressAuto(), target)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })

		remoteUDP, ok := conn.RemoteAddr().(*net.UDPAddr)
		require.True(t, ok)
		assert.True(t, remoteUDP.IP.Equal(net.IPv4(127, 0, 0, 1)))

		_, err = conn.Write([]byte("ping-auto"))
		require.NoError(t, err)
		require.NoError(t, udpServer.SetReadDeadline(time.Now().Add(2*time.Second)))
		buf := make([]byte, 64)
		n, _, err := udpServer.ReadFromUDP(buf)
		require.NoError(t, err)
		assert.Equal(t, "ping-auto", string(buf[:n]))

		// RealDialer with udp + auto also picks IPv4 first.
		d := &network.RealDialer{Timeout: 2 * time.Second}
		dConn, err := d.DialContext(t.Context(), "udp", target)
		require.NoError(t, err)
		t.Cleanup(func() { _ = dConn.Close() })

		_, err = dConn.Write([]byte("ping-dialer"))
		require.NoError(t, err)
		require.NoError(t, udpServer.SetReadDeadline(time.Now().Add(2*time.Second)))
		n, _, err = udpServer.ReadFromUDP(buf)
		require.NoError(t, err)
		assert.Equal(t, "ping-dialer", string(buf[:n]))
	})

	t.Run("mismatched_source_family_refused_naming_source_and_family", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			switch {
			case name == "v6only.example.net" && qtype == network.DNSTypeAAAA:
				return []string{"2001:db8::53"}, 60, "NOERROR", nil
			case name == "v4only.example.net" && qtype == network.DNSTypeA:
				return []string{"192.0.2.53"}, 60, "NOERROR", nil
			default:
				return nil, 0, "NOERROR", nil
			}
		})))

		srcV4, err := network.ParseSourceAddress("127.0.0.1")
		require.NoError(t, err)
		srcV6, err := network.ParseSourceAddress("2001:db8::1")
		require.NoError(t, err)

		// IPv6-only name with IPv4 source: RealDialer + DialUDPContext.
		dV4 := &network.RealDialer{Timeout: 2 * time.Second}
		require.NoError(t, dV4.SetSourceAddress(srcV4))
		_, err = dV4.DialContext(t.Context(), "tcp", "v6only.example.net:443")
		require.ErrorIs(t, err, network.ErrSourceFamilyMismatch)
		assert.Contains(t, err.Error(), "127.0.0.1")
		assert.Contains(t, err.Error(), "IPv4")

		_, err = network.DialUDPContext(t.Context(), "udp", srcV4, "v6only.example.net:53")
		require.ErrorIs(t, err, network.ErrSourceFamilyMismatch)
		assert.Contains(t, err.Error(), "127.0.0.1")
		assert.Contains(t, err.Error(), "IPv4")

		// IPv4-only name with IPv6 source: RealDialer + DialUDPContext.
		dV6 := &network.RealDialer{Timeout: 2 * time.Second}
		require.NoError(t, dV6.SetSourceAddress(srcV6))
		_, err = dV6.DialContext(t.Context(), "tcp", "v4only.example.net:443")
		require.ErrorIs(t, err, network.ErrSourceFamilyMismatch)
		assert.Contains(t, err.Error(), "2001:db8::1")
		assert.Contains(t, err.Error(), "IPv6")

		_, err = network.DialUDPContext(t.Context(), "udp", srcV6, "v4only.example.net:53")
		require.ErrorIs(t, err, network.ErrSourceFamilyMismatch)
		assert.Contains(t, err.Error(), "2001:db8::1")
		assert.Contains(t, err.Error(), "IPv6")
	})
}

// VALIDATES: AC-22 -- RealDialer tries each resolved TCP candidate in order
// within the caller's deadline, splits the deadline so an unresponsive first
// address does not starve the second live listener, invokes CheckAddr with each
// numeric address before connecting, and preserves Control hooks.
// PREVENTS: A dead first address exhausting the whole connect timeout, or
// CheckAddr / Control missing the numeric IP before the socket connects.
func TestDialTriesEachAddress(t *testing.T) {
	missingHosts := filepath.Join(t.TempDir(), "no-hosts")
	t.Cleanup(network.SetHostsFilePath(missingHosts))

	ln, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go acceptAndClose(ln)

	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	t.Run("connects_to_second_address_within_deadline_and_runs_hooks", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name == "multi.example.net" && qtype == network.DNSTypeA {
				// 192.0.2.1 is RFC 5737 TEST-NET-1 (dead/blackholed); 127.0.0.1 is live.
				return []string{"192.0.2.1", "127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 0, "NOERROR", nil
		})))

		var mu sync.Mutex
		var checked []netip.Addr
		var controlAddrs []string

		d := &network.RealDialer{
			Timeout: 800 * time.Millisecond,
			CheckAddr: func(addr netip.Addr) error {
				mu.Lock()
				checked = append(checked, addr)
				mu.Unlock()
				return nil
			},
			Control: func(_, addr string, _ syscall.RawConn) error {
				mu.Lock()
				controlAddrs = append(controlAddrs, addr)
				mu.Unlock()
				return nil
			},
		}

		conn, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("multi.example.net", port))
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()

		assert.Equal(t, ln.Addr().String(), conn.RemoteAddr().String())
		assert.Equal(t, []netip.Addr{
			netip.MustParseAddr("192.0.2.1"),
			netip.MustParseAddr("127.0.0.1"),
		}, checked)
		assert.Contains(t, controlAddrs, net.JoinHostPort("127.0.0.1", port))
	})

	t.Run("check_addr_refuses_denied_candidate_before_connect", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name == "ssrf.example.net" && qtype == network.DNSTypeA {
				return []string{"169.254.169.254", "127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 0, "NOERROR", nil
		})))

		deniedErr := errors.New("denied address")
		var checked []netip.Addr
		var controlled []string

		d := &network.RealDialer{
			Timeout: 2 * time.Second,
			CheckAddr: func(addr netip.Addr) error {
				checked = append(checked, addr)
				if addr == netip.MustParseAddr("169.254.169.254") {
					return deniedErr
				}
				return nil
			},
			Control: func(_, addr string, _ syscall.RawConn) error {
				controlled = append(controlled, addr)
				return nil
			},
		}

		conn, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("ssrf.example.net", port))
		require.NoError(t, err)
		_ = conn.Close()

		assert.Equal(t, []netip.Addr{
			netip.MustParseAddr("169.254.169.254"),
			netip.MustParseAddr("127.0.0.1"),
		}, checked)
		assert.Equal(t, []string{net.JoinHostPort("127.0.0.1", port)}, controlled,
			"denied candidate must never open a socket")

		// When every candidate is denied, no socket opens and the CheckAddr error returns.
		controlled = nil
		d.CheckAddr = func(_ netip.Addr) error { return deniedErr }
		_, err = d.DialContext(t.Context(), "tcp", net.JoinHostPort("ssrf.example.net", port))
		require.ErrorIs(t, err, deniedErr)
		assert.Empty(t, controlled)
	})
}

// VALIDATES: A slow registered DNS client blocked past the caller's deadline
// returns promptly with context.DeadlineExceeded from both LookupHost and
// RealDialer.DialContext (respecting both ctx deadlines and RealDialer.Timeout).
// PREVENTS: A hanging DNS exchange from stalling callers past their timeout.
func TestLookupEndsWithTheCallersDeadline(t *testing.T) {
	missingHosts := filepath.Join(t.TempDir(), "no-hosts")
	t.Cleanup(network.SetHostsFilePath(missingHosts))

	t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		select {
		case <-ctx.Done():
			return nil, 0, "", ctx.Err()
		case <-time.After(10 * time.Second):
			return []string{"192.0.2.1"}, 60, "NOERROR", nil
		}
	})))

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := network.LookupHost(ctx, "slow.example.net")
	elapsed := time.Since(start)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, elapsed, time.Second, "LookupHost did not stop promptly at caller deadline")

	d := &network.RealDialer{Timeout: 50 * time.Millisecond}
	start = time.Now()
	_, err = d.DialContext(t.Context(), "tcp", "slow.example.net:443")
	elapsed = time.Since(start)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, elapsed, time.Second, "RealDialer did not bound lookup by Timeout")
}

// VALIDATES: AC-33 -- Shared listener (network.Listen and RealListenerFactory)
// accepts IP literals, empty hosts (":0"), and "localhost" (rewritten to
// 127.0.0.1 without invoking Go's resolver), and refuses any other hostname
// before opening any socket with a structured *opererr.Error naming the host
// and showing an address example with the operator's port.
// PREVENTS: Listeners consulting /etc/resolv.conf through net.ListenConfig or
// binding sockets for hostnames.
func TestListenerTakesAddressOnly(t *testing.T) {
	// Activate the Go resolver guard so any accidental DNS lookup inside
	// net.ListenConfig fails immediately.
	t.Cleanup(network.EnforceNoResolvConf())

	t.Run("accepts_ip_empty_host_and_localhost", func(t *testing.T) {
		lnIP, err := network.Listen(t.Context(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)
		_ = lnIP.Close()

		lnEmpty, err := network.Listen(t.Context(), "tcp", ":0")
		require.NoError(t, err)
		_ = lnEmpty.Close()

		for _, addr := range []string{"localhost:0", "LOCALHOST:0", "localhost.:0"} {
			lnLocal, err := network.Listen(t.Context(), "tcp", addr)
			require.NoError(t, err, "listen %q", addr)
			tcpAddr, ok := lnLocal.Addr().(*net.TCPAddr)
			require.True(t, ok)
			assert.True(t, tcpAddr.IP.Equal(net.IPv4(127, 0, 0, 1)),
				"localhost on tcp must bind 127.0.0.1, got %s", tcpAddr.IP)
			_ = lnLocal.Close()
		}
	})

	t.Run("refuses_hostname_before_opening_socket", func(t *testing.T) {
		ln, err := network.Listen(t.Context(), "tcp", "router1.example.net:8080")
		require.Nil(t, ln)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
		assert.Contains(t, opErr.Problem(), "router1.example.net")
		assert.Equal(t, "a listener opens an address of this machine, and Ze looks up no name for it", opErr.Why())
		assert.Contains(t, opErr.Fix(), "192.0.2.1:8080")

		surfaced := network.RefuseListenName("update serve", "router1", "8080")
		assert.Equal(t, `update serve cannot listen on the name "router1"`, surfaced.Problem())
		assert.Equal(t, "a listener opens an address of this machine, and Ze looks up no name for it", surfaced.Why())
		assert.Contains(t, surfaced.Fix(), "192.0.2.1:8080")
	})
}

// VALIDATES: AC-21 -- EnforceNoResolvConf disables Go's net.DefaultResolver on
// both macOS and Linux (PreferGo + StrictErrors), returns an error naming
// network.LookupHost, routes http.DefaultClient and cloned/constructed HTTP
// transports through RealDialer/LookupHost while preserving certpath TLS policy
// and HTTP/2, restores cleanly on cleanup, and EnableHostResolverForTooling
// restores the host resolver for developer tooling.
// PREVENTS: Unconverted code or vendored libraries silently falling through to
// macOS's system resolver or /etc/resolv.conf, or tests leaving global resolver
// state poisoned.
func TestGuardRefusesGoResolver(t *testing.T) {
	missingHosts := filepath.Join(t.TempDir(), "no-hosts")
	t.Cleanup(network.SetHostsFilePath(missingHosts))

	// Snapshot original default transport TLS config so we can verify
	// preservation without mutating process state permanently.
	defaultTr, ok := http.DefaultTransport.(*http.Transport)
	require.True(t, ok)
	origTLS := defaultTr.TLSClientConfig
	t.Cleanup(func() { defaultTr.TLSClientConfig = origTLS })
	defaultTr.TLSClientConfig = certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})

	restoreGuard := network.EnforceNoResolvConf()
	t.Cleanup(restoreGuard)

	assert.True(t, net.DefaultResolver.PreferGo, "PreferGo must be true so macOS cannot bypass Dial")
	assert.True(t, net.DefaultResolver.StrictErrors, "StrictErrors must be true")

	_, err := net.DefaultResolver.LookupHost(t.Context(), "guard-probe.example.invalid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network.LookupHost")

	// Start a local HTTP server reachable only through Ze's registered DNSClient.
	ln, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &http.Server{
		ReadHeaderTimeout: 2 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "guarded-ok")
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "guard-http.example.invalid" && qtype == network.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	})))

	url := "http://" + net.JoinHostPort("guard-http.example.invalid", port) + "/"

	// Default http.Client uses Ze's LookupHost.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	assert.Equal(t, "guarded-ok", string(body))

	// CloneDefaultHTTPTransport preserves certpath TLS config and HTTP/2.
	cloned := network.CloneDefaultHTTPTransport()
	assert.True(t, cloned.ForceAttemptHTTP2)
	require.NotNil(t, cloned.TLSClientConfig)
	assert.NotNil(t, cloned.TLSClientConfig.VerifyConnection)
	assert.Equal(t, uint16(tls.VersionTLS12), cloned.TLSClientConfig.MinVersion)

	// NewHTTPTransport refuses unstated SourceAddress and runs CheckAddr.
	_, err = network.NewHTTPTransport(network.WithDialSource(network.SourceAddress{}))
	require.ErrorIs(t, err, network.ErrUnstatedSource)

	var seenIP netip.Addr
	customTr, err := network.NewHTTPTransport(
		network.WithDialSource(network.SourceAddressAuto()),
		network.WithDialTimeout(2*time.Second),
		network.WithDialCheckAddr(func(addr netip.Addr) error {
			seenIP = addr
			return nil
		}),
	)
	require.NoError(t, err)
	assert.True(t, customTr.ForceAttemptHTTP2)
	require.NotNil(t, customTr.TLSClientConfig)
	assert.NotNil(t, customTr.TLSClientConfig.VerifyConnection)

	customClient := &http.Client{Transport: customTr}
	req2, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp2, err := customClient.Do(req2)
	require.NoError(t, err)
	body2, err := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	require.NoError(t, err)
	assert.Equal(t, "guarded-ok", string(body2))
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), seenIP)

	// EnableHostResolverForTooling restores the host resolver and registers a
	// DNSClient adapter, and its restore returns to the guarded state.
	restoreTooling := network.EnableHostResolverForTooling()
	assert.Nil(t, net.DefaultResolver.Dial)
	assert.NotNil(t, network.CurrentDNSClient())
	restoreTooling()
	assert.NotNil(t, net.DefaultResolver.Dial)

	// Calling restoreGuard cleanly restores pre-guard state and is idempotent.
	restoreGuard()
	restoreGuard()
	assert.Nil(t, net.DefaultResolver.Dial)
}

func acceptAndClose(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
	}
}

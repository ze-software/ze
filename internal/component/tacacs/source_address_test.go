// Design: docs/architecture/aaa-tacacs.md -- per-server TACACS+ source-address binding
// Related: client.go -- dial, which binds each server's outbound source address
// Related: register.go -- tacacsBackend.Build, which refuses a backend with no usable server

// Source-address binding for outbound TACACS+ TCP.
package tacacs

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
)

// tacacsSourceTree builds the config tree shape ExtractConfig reads: one keyed
// server with its own source-address leaf.
func tacacsSourceTree(address, sourceAddress string) *config.Tree {
	tree := config.NewTree()
	sys := config.NewTree()
	auth := config.NewTree()
	tac := config.NewTree()

	srv := config.NewTree()
	srv.Set("key", "secret")
	if sourceAddress != "" {
		srv.Set("source-address", sourceAddress)
	}
	tac.AddListEntry("server", address, srv)

	auth.SetContainer("tacacs", tac)
	sys.SetContainer("authentication", auth)
	tree.SetContainer("system", sys)
	return tree
}

// recordingListener wraps a net.Listener and sends each accepted client host IP
// to peerIPs before returning the connection.
type recordingListener struct {
	net.Listener
	peerIPs chan<- string
}

func (l *recordingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	host, _, splitErr := net.SplitHostPort(conn.RemoteAddr().String())
	if splitErr == nil {
		select {
		case l.peerIPs <- host:
		default:
		}
	}
	return conn, nil
}

// VALIDATES: tacacsBackend.Build refuses a single server whose source-address
// it cannot parse, and the error names the address the operator typed.
// METHOD: build the AAA contribution from a config tree carrying "10.0.0.256".
// PREVENTS: the daemon starting on a mistyped source-address.
func TestTacacsBuildRefusesUnparseableSourceAddress(t *testing.T) {
	_, err := tacacsBackend{}.Build(aaa.BuildParams{
		Ctx:        context.Background(),
		ConfigTree: tacacsSourceTree("10.0.0.1", "10.0.0.256"),
		Logger:     slog.Default(),
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "10.0.0.256")
}

// VALIDATES: a server with a valid source-address still builds the backend.
// METHOD: build the same contribution with "127.0.0.1".
// PREVENTS: the refusal above rejecting a valid configuration.
func TestTacacsBuildAcceptsParseableSourceAddress(t *testing.T) {
	contrib, err := tacacsBackend{}.Build(aaa.BuildParams{
		Ctx:        context.Background(),
		ConfigTree: tacacsSourceTree("10.0.0.1", "127.0.0.1"),
		Logger:     slog.Default(),
	})

	require.NoError(t, err)
	assert.NotNil(t, contrib.Authenticator)
	require.NotNil(t, contrib.Close)
	require.NoError(t, contrib.Close())
}

// TestTACACSBuildWithNoUsableServer checks that when every TACACS+ server lacks
// a usable source-address, Build fails even with authorization, accounting, and
// strict-fallback enabled so the AAA chain drops TACACS+ and local accounts plus
// local profiles keep working.
//
// VALIDATES: AC-12 -- zero usable TACACS+ servers drop the backend cleanly.
// PREVENTS: strict-fallback locking operators out when no server has a source.
func TestTACACSBuildWithNoUsableServer(t *testing.T) {
	tree := config.NewTree()
	tac := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("tacacs")
	tac.Set("authorization", "true")
	tac.Set("accounting", "true")
	tac.Set("strict-fallback", "true")

	s1 := config.NewTree()
	s1.Set("key", "secret-one")
	tac.AddListEntry("server", "192.0.2.10", s1)

	s2 := config.NewTree()
	s2.Set("key", "secret-two")
	s2.Set("source-address", "0.0.0.0")
	tac.AddListEntry("server", "192.0.2.20", s2)

	_, err := tacacsBackend{}.Build(aaa.BuildParams{
		Ctx:        context.Background(),
		ConfigTree: tree,
		Logger:     slog.Default(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "192.0.2.10")
	assert.Contains(t, err.Error(), "source-address")
}

// TestTacacsBuildKeepsUnusableServerBesideUsable checks that one server lacking
// a source-address stays in the list and is never contacted while a usable
// sibling still builds and serves logins.
//
// VALIDATES: AC-11 -- unusable server kept out of contact while usable sibling serves.
// PREVENTS: one missing source-address taking down a healthy TACACS+ server.
func TestTacacsBuildKeepsUnusableServerBesideUsable(t *testing.T) {
	var lc net.ListenConfig
	badLn, err := lc.Listen(context.Background(), "tcp6", "[::1]:0")
	require.NoError(t, err)
	defer closeIgnore(badLn)
	badHit := make(chan struct{}, 1)
	go func() {
		conn, err := badLn.Accept()
		if err != nil {
			return
		}
		closeIgnore(conn)
		badHit <- struct{}{}
	}()

	goodKey := []byte("secret-good")
	goodSrv := newTestServer(t, goodKey, profileReplies(15))
	t.Cleanup(goodSrv.close)

	badHost, badPort, err := net.SplitHostPort(badLn.Addr().String())
	require.NoError(t, err)
	goodHost, goodPort, err := net.SplitHostPort(goodSrv.addr())
	require.NoError(t, err)

	tree := config.NewTree()
	tac := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("tacacs")
	bad := config.NewTree()
	bad.Set("port", badPort)
	bad.Set("key", "secret-bad")
	tac.AddListEntry("server", badHost, bad)
	good := config.NewTree()
	good.Set("port", goodPort)
	good.Set("key", string(goodKey))
	good.Set("source-address", "127.0.0.1")
	tac.AddListEntry("server", goodHost, good)

	cfg := ExtractConfig(tree)
	require.Len(t, cfg.Servers, 2)

	client := NewTacacsClient(TacacsClientConfig{Servers: cfg.Servers, Timeout: 200 * time.Millisecond})
	defer client.Close()
	reply, err := client.Authenticate("alice", "pw", portSSH, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, uint8(AuthenStatusPass), reply.Status)

	select {
	case <-badHit:
		t.Fatal("client contacted a TACACS+ server with no source-address")
	case <-time.After(150 * time.Millisecond):
	}
}

// VALIDATES: Authenticate opens no connection when the configured
// source-address cannot be parsed or is unstated.
// METHOD: point a client at a live listener that accepts anything, then watch
// whether the listener is reached at all.
// PREVENTS: the wildcard bind on an unparseable or missing source-address.
func TestTacacsAuthenticateRefusesUnparseableSourceAddress(t *testing.T) {
	for _, raw := range []string{"", "10.0.0.256", "0.0.0.0"} {
		t.Run("src="+raw, func(t *testing.T) {
			listener := listenTCP(t)
			defer closeIgnore(listener)

			accepted := make(chan struct{}, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				closeIgnore(conn)
				accepted <- struct{}{}
			}()

			client := NewTacacsClient(TacacsClientConfig{
				Servers: []TacacsServer{{Address: listener.Addr().String(), Key: []byte("secret"), SourceAddress: raw}},
				Timeout: 200 * time.Millisecond,
			})
			defer client.Close()

			reply, err := client.Authenticate("operator", "password", portSSH, "127.0.0.1")
			require.Error(t, err)
			assert.Nil(t, reply)
			assert.Contains(t, err.Error(), "source-address")

			select {
			case <-accepted:
				t.Fatalf("client reached server with source-address %q", raw)
			case <-time.After(150 * time.Millisecond):
			}
		})
	}
}

// TestTacacsPerServerSourceIPv4IPv6Failover verifies each server dials from its
// own configured source-address across IPv4 and IPv6 failover (AC-7).
//
// VALIDATES: AC-7 -- IPv4 down fails over to IPv6, each bound to its own source.
// PREVENTS: one shared source-address breaking mixed-family TACACS+ failover.
func TestTacacsPerServerSourceIPv4IPv6Failover(t *testing.T) {
	var lc net.ListenConfig
	v6ln, err := lc.Listen(context.Background(), "tcp6", "[::1]:0")
	require.NoError(t, err)
	peerIPs := make(chan string, 1)
	v6srv := &testTacacsServer{
		listener: &recordingListener{Listener: v6ln, peerIPs: peerIPs},
		key:      []byte("dual-stack-key"),
		replyFn: func(_ PacketHeader, _ []byte) []byte {
			return []byte{AuthenStatusPass, 0, 0, 0, 0, 0}
		},
	}
	t.Cleanup(v6srv.close)
	go v6srv.serve()

	downV4 := refusingAddress(t)
	key := []byte("dual-stack-key")
	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{
			{Address: downV4, Key: key, SourceAddress: "127.0.0.1"},
			{Address: v6srv.addr(), Key: key, SourceAddress: "::1"},
		},
		Timeout: 200 * time.Millisecond,
	})
	defer client.Close()

	reply, err := client.Authenticate("alice", "pw", portSSH, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, uint8(AuthenStatusPass), reply.Status)
	select {
	case got := <-peerIPs:
		assert.Equal(t, "::1", got)
	case <-time.After(time.Second):
		t.Fatal("IPv6 failover server did not record client source address")
	}
}

// TestTacacsClientResolvesHostnameViaSharedLookup proves TacacsClient dials
// server hostnames through network.RealDialer / network.RegisterDNSClient and
// fails closed with a no-DNS-server refusal when no DNS client is registered.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- TACACS+ client
// resolves server hostnames through Ze's shared dialer.
// PREVENTS: TACACS+ dialing hostnames through Go's default resolver or
// /etc/resolv.conf.
func TestTacacsClientResolvesHostnameViaSharedLookup(t *testing.T) {
	const tacacsHost = "tacacs.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	key := []byte("hostname-shared-secret")
	srv := newTestServer(t, key, profileReplies(15))
	t.Cleanup(srv.close)

	_, port, err := net.SplitHostPort(srv.addr())
	require.NoError(t, err)
	hostPort := net.JoinHostPort(tacacsHost, port)

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			assert.Equal(t, tacacsHost, name)
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: hostPort, Key: key, SourceAddress: "127.0.0.1"}},
			Timeout: time.Second,
		})
		defer client.Close()

		reply, authErr := client.Authenticate("alice", "pw", portSSH, "127.0.0.1")
		require.NoError(t, authErr)
		assert.Equal(t, uint8(AuthenStatusPass), reply.Status)
		assert.Positive(t, queried.Load())
	})

	t.Run("fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: hostPort, Key: key, SourceAddress: "127.0.0.1"}},
			Timeout: time.Second,
		})
		defer client.Close()

		reply, authErr := client.Authenticate("alice", "pw", portSSH, "127.0.0.1")
		require.Error(t, authErr)
		assert.Contains(t, authErr.Error(), "no DNS server")
		assert.Nil(t, reply)
	})
}

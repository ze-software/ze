// Design: docs/research/l2tpv2-ze-integration.md -- CoA named-server periodic refresh and per-server secrets
// Related: register.go -- reconcileCoAListener, runCoARefreshLoop, resolveCoAServers
// Related: coa.go -- coaListener.setTrustedSources, coaListener.secretForSource

package l2tpauthradius

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/network"
)

func reserveFreeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	require.NoError(t, err)
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)
	port := addr.Port
	require.NoError(t, conn.Close())
	return port
}

func currentCoAListener() *coaListener {
	coaMu.Lock()
	defer coaMu.Unlock()
	return activeCoA
}

func waitCondition(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

// TestCoAListRepeatsTheLookup verifies Section 6 and AC-5: while a RADIUS
// server is written as a name, the CoA allow list repeats the lookup on
// coaRefreshInterval: a name that resolves later opens the CoA port, a changed
// answer updates both the allow list and per-server secrets, and a failed
// lookup keeps the last resolved addresses unchanged.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 6, AC-5.
// PREVENTS: a CoA listener staying closed until the next commit when DNS comes
// up after startup, or losing trusted servers during a transient DNS outage.
func TestCoAListRepeatsTheLookup(t *testing.T) {
	restoreAuthSeams(t)
	coaRefreshInterval = 25 * time.Millisecond
	coaResolveTimeout = 200 * time.Millisecond

	var (
		mu      sync.Mutex
		answer  string
		fail    = true
		lookups atomic.Int32
	)
	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if qtype == network.DNSTypeA {
			lookups.Add(1)
		}
		mu.Lock()
		curAnswer := answer
		curFail := fail
		mu.Unlock()
		if curFail {
			return nil, 0, "", errTestResolve
		}
		if name == "coa.example.test" && qtype == network.DNSTypeA && curAnswer != "" {
			return []string{curAnswer}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restoreDNS)

	secret := []byte("named-coa-secret")
	cfg := &radiusConfig{
		CoAPort: reserveFreeUDPPort(t),
		Servers: []radius.Server{{
			Address:   "coa.example.test:1812",
			SharedKey: secret,
		}},
	}

	reconcileCoAListener(cfg, nil, nil)
	require.Nil(t, currentCoAListener(), "CoA listener must stay closed while no server resolves")

	// 1. Name resolves later -> CoA port opens with the resolved IP and its secret.
	mu.Lock()
	answer = "127.0.0.1"
	fail = false
	mu.Unlock()

	waitCondition(t, 2*time.Second, func() bool {
		return currentCoAListener() != nil
	}, "CoA listener did not open after named server resolved")

	cl := currentCoAListener()
	require.True(t, cl.admitSource(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000}))
	assert.Equal(t, secret, cl.secretForSource(net.IPv4(127, 0, 0, 1)))

	// 2. Changed answer -> allow list and secret map move to the new address.
	mu.Lock()
	answer = "192.0.2.42"
	mu.Unlock()

	waitCondition(t, 2*time.Second, func() bool {
		cur := currentCoAListener()
		if cur == nil {
			return false
		}
		return cur.admitSource(&net.UDPAddr{IP: net.IPv4(192, 0, 2, 42), Port: 50000}) &&
			!cur.admitSource(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000})
	}, "CoA allow list did not switch to the new resolved address")
	assert.Equal(t, secret, currentCoAListener().secretForSource(net.IPv4(192, 0, 2, 42)))

	// 3. Failed lookup -> keeps the last resolved address unchanged.
	mu.Lock()
	fail = true
	mu.Unlock()
	before := lookups.Load()
	waitCondition(t, 2*time.Second, func() bool {
		return lookups.Load() >= before+2
	}, "CoA refresher did not retry after failure")

	cur := currentCoAListener()
	require.NotNil(t, cur, "failed refresh must not close the active CoA listener")
	assert.True(t, cur.admitSource(&net.UDPAddr{IP: net.IPv4(192, 0, 2, 42), Port: 50000}))
	assert.False(t, cur.admitSource(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000}))
	assert.Equal(t, secret, cur.secretForSource(net.IPv4(192, 0, 2, 42)))

	closeCoAListener()
	assert.Nil(t, currentCoAListener())
}

// TestCoASecretOfNamedServer verifies AC-23: when two RADIUS servers are
// written as names with distinct shared secrets, a CoA/Disconnect request from
// the second server signed with its own secret is accepted and answered, while
// the same request signed with the first server's secret is silently discarded.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-23.
// PREVENTS: named RADIUS servers falling back to the first server's secret.
func TestCoASecretOfNamedServer(t *testing.T) {
	restoreAuthSeams(t)
	coaRefreshInterval = time.Minute

	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if qtype != network.DNSTypeA {
			return nil, 0, "NOERROR", nil
		}
		switch name {
		case "radius1.example.test":
			return []string{"192.0.2.10"}, 60, "NOERROR", nil
		case "radius2.example.test":
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		default:
			return nil, 0, "NXDOMAIN", nil
		}
	}))
	t.Cleanup(restoreDNS)

	firstSecret := []byte("first-named-secret")
	secondSecret := []byte("second-named-secret")
	cfg := &radiusConfig{
		CoAPort: reserveFreeUDPPort(t),
		Servers: []radius.Server{
			{Address: "radius1.example.test:1812", SharedKey: firstSecret},
			{Address: "radius2.example.test:1812", SharedKey: secondSecret},
		},
	}

	reconcileCoAListener(cfg, nil, nil)
	cl := currentCoAListener()
	require.NotNil(t, cl, "CoA listener should start when named servers resolve")

	dst := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: cfg.CoAPort}

	// Signed with the first server's secret -> must be silently discarded.
	wrongPkt := buildSignedDisconnect(t, 11, firstSecret)
	reply, gotReply := sendCoAFrom(t, net.IPv4(127, 0, 0, 1), dst, wrongPkt, 150*time.Millisecond)
	assert.False(t, gotReply, "request from second named server signed with first server's secret must be discarded (got %+v)", reply)

	// Signed with the second server's own secret -> must be accepted and answered.
	rightPkt := buildSignedDisconnect(t, 12, secondSecret)
	reply, gotReply = sendCoAFrom(t, net.IPv4(127, 0, 0, 1), dst, rightPkt, time.Second)
	require.True(t, gotReply, "request from second named server signed with its own secret must be answered")
	assert.Equal(t, uint8(radius.CodeDisconnectNAK), reply.Code)
	assert.Equal(t, uint8(12), reply.Identifier)
}

// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// RFC: standards/rfc/short/rfc5176.md -- Section 2.3 and Section 6.1 untrusted sources
// Related: coa.go -- composeCoAPolicy and coaListener.admitSource
// Related: register.go -- ConfigReads and RegisterServiceChildren for CoA

package l2tpauthradius

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func buildSignedDisconnect(t *testing.T, id uint8, secret []byte) []byte {
	t.Helper()
	var ts [4]byte
	binary.BigEndian.PutUint32(ts[:], uint32(time.Now().Unix()))
	pkt := &radius.Packet{
		Code:       radius.CodeDisconnectRequest,
		Identifier: id,
		Attrs: []radius.Attr{
			{Type: radius.AttrEventTimestamp, Value: ts[:]},
		},
	}
	raw := make([]byte, radius.MaxPacketLen)
	n, err := pkt.EncodeTo(raw, 0)
	require.NoError(t, err)
	raw = raw[:n]
	auth := radius.AccountingRequestAuth(raw, len(raw), secret)
	copy(raw[4:20], auth[:])
	return raw
}

func sendCoAFrom(t *testing.T, fromIP net.IP, dstAddr *net.UDPAddr, raw []byte, wait time.Duration) (*radius.Packet, bool) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: fromIP, Port: 0})
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	_, err = conn.WriteToUDP(raw, dstAddr)
	require.NoError(t, err)

	require.NoError(t, conn.SetReadDeadline(time.Now().Add(wait)))
	buf := make([]byte, radius.MaxPacketLen)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		return nil, false
	}
	pkt, err := radius.Decode(buf[:n])
	require.NoError(t, err)
	return pkt, true
}

func waitCoACounter(t *testing.T, read func() uint64, want uint64) {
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

// TestCoAOperatorListOnlyNarrows proves that the operator's allow-from and
// deny-from lists compose as an intersection with the configured RADIUS
// servers: a denied configured server is silently discarded, an allowed IP
// that is not a configured server is still silently discarded, an empty
// server set cannot be widened by 0.0.0.0/0, and atomic reload updates the
// policy without rebinding the UDP socket.
//
// VALIDATES: AC-17, AC-18, AC-23, AC-24 for RADIUS CoA listener.
// PREVENTS: operator allow-from widening CoA beyond configured RADIUS servers
// (RFC 5176 Section 6.1) or rebinding on list-only reload.
func TestCoAOperatorListOnlyNarrows(t *testing.T) {
	secret := []byte("coa-narrow-secret")
	configuredServers := []net.IP{
		net.IPv4(127, 0, 0, 1),
		net.IPv4(127, 0, 0, 2),
	}

	// Operator allows 127.0.0.1, 127.0.0.2, and 127.0.0.3 (not a configured server),
	// and explicitly denies configured server 127.0.0.2.
	operatorPol, err := sourceaccess.Build(
		"l2tp auth radius",
		[]string{"127.0.0.1", "127.0.0.2", "127.0.0.3"},
		[]string{"127.0.0.2"},
		policygroup.Lookup{},
	)
	require.NoError(t, err)

	cl, err := newCoAListener(coaListenerConfig{
		AllowedSources: configuredServers,
		SourceAccess:   operatorPol,
		DefaultSecret:  secret,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cl.Close() })

	udpAddr, ok := cl.conn.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)
	dstAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: udpAddr.Port}

	// 1. Configured server 127.0.0.1 admitted by operator -> answered (Disconnect-NAK).
	resp, got := sendCoAFrom(t, net.IPv4(127, 0, 0, 1), dstAddr, buildSignedDisconnect(t, 1, secret), 2*time.Second)
	require.True(t, got, "configured server admitted by operator must receive a response")
	require.Equal(t, uint8(radius.CodeDisconnectNAK), resp.Code)

	// 2. Configured server 127.0.0.2 denied by operator -> silently discarded and counted as denied.
	_, got = sendCoAFrom(t, net.IPv4(127, 0, 0, 2), dstAddr, buildSignedDisconnect(t, 2, secret), 150*time.Millisecond)
	require.False(t, got, "configured server denied by operator must be silently discarded")
	waitCoACounter(t, cl.counters.Denied, 1)

	// 3. Unconfigured source 127.0.0.3 in operator allow-from -> still silently discarded (never widens).
	_, got = sendCoAFrom(t, net.IPv4(127, 0, 0, 3), dstAddr, buildSignedDisconnect(t, 3, secret), 150*time.Millisecond)
	require.False(t, got, "operator allow-from must never widen CoA to an unconfigured source")
	waitCoACounter(t, cl.counters.NotAllowed, 1)

	// 4. Atomic policy swap without rebinding: now deny 127.0.0.1 and admit 127.0.0.2.
	boundBefore := cl.conn.LocalAddr().String()
	swappedPol, err := sourceaccess.Build(
		"l2tp auth radius",
		nil,
		[]string{"127.0.0.1"},
		policygroup.Lookup{},
	)
	require.NoError(t, err)
	require.NoError(t, cl.setSourceAccess(configuredServers, swappedPol))
	require.Equal(t, boundBefore, cl.conn.LocalAddr().String())

	_, got = sendCoAFrom(t, net.IPv4(127, 0, 0, 1), dstAddr, buildSignedDisconnect(t, 4, secret), 150*time.Millisecond)
	require.False(t, got, "127.0.0.1 must be discarded after atomic policy swap")
	waitCoACounter(t, cl.counters.Denied, 2)

	resp, got = sendCoAFrom(t, net.IPv4(127, 0, 0, 2), dstAddr, buildSignedDisconnect(t, 5, secret), 2*time.Second)
	require.True(t, got, "127.0.0.2 must be answered after atomic policy swap")
	require.Equal(t, uint8(radius.CodeDisconnectNAK), resp.Code)

	// 5. Empty configured server list cannot be widened even by allow-from [ 0.0.0.0/0 ].
	widePol, err := sourceaccess.Build("l2tp auth radius", []string{"0.0.0.0/0"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	emptyCL, err := newCoAListener(coaListenerConfig{
		AllowedSources: nil,
		SourceAccess:   widePol,
		DefaultSecret:  secret,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = emptyCL.Close() })

	emptyUDPAddr, ok := emptyCL.conn.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)
	emptyDst := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: emptyUDPAddr.Port}
	_, got = sendCoAFrom(t, net.IPv4(127, 0, 0, 1), emptyDst, buildSignedDisconnect(t, 6, secret), 150*time.Millisecond)
	require.False(t, got, "empty configured server set must refuse all sources regardless of operator allow-from")
	waitCoACounter(t, emptyCL.counters.NotAllowed, 1)
}

// TestCoASectionsAndServiceChildrenRegistration checks that parseRadiusSections
// resolves @group references from the delivered policy section and that the
// registered children block covers CoA leaves without removing RADIUS servers.
//
// VALIDATES: AC-5, AC-35 for l2tp auth radius CoA.
// PREVENTS: a CoA list failure dropping RADIUS authentication/accounting or
// failing to read @groups from the policy section.
func TestCoASectionsAndServiceChildrenRegistration(t *testing.T) {
	sections := []sdk.ConfigSection{
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{"radius-coa":{"cidr":["127.0.0.1/32"]}}}}`,
		},
		{
			Root: configRootL2TP,
			Data: `{"l2tp":{"auth":{"radius":{"coa-port":"3799","allow-from":["@radius-coa"],"server":{"primary":{"address":"127.0.0.1","shared-key":"secret"}}}}}}`,
		},
	}

	cfg, present, err := parseRadiusSections(sections)
	require.NoError(t, err)
	require.True(t, present)
	require.NotNil(t, cfg.SourceAccess)

	composed, err := composeCoAPolicy([]net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(127, 0, 0, 2)}, cfg.SourceAccess)
	require.NoError(t, err)
	require.True(t, composed.Allows(netip.MustParseAddr("127.0.0.1")))
	require.False(t, composed.Allows(netip.MustParseAddr("127.0.0.2")))

	// A startup refusal on l2tp/auth/radius/allow-from must drop only CoA children
	// and keep l2tp/auth/radius/server intact (AC-35).
	path, svc, matched := config.MatchServiceBlock("l2tp/auth/radius/allow-from")
	require.True(t, matched)
	require.Equal(t, "l2tp/auth/radius", path)
	require.Equal(t, "radius-coa", svc)
	require.True(t, config.ServiceBlockRemoves("l2tp/auth/radius/allow-from", "l2tp/auth/radius/coa-port"))
	require.True(t, config.ServiceBlockRemoves("l2tp/auth/radius/allow-from", "l2tp/auth/radius/coa-require-message-authenticator"))
	require.True(t, config.ServiceBlockRemoves("l2tp/auth/radius/allow-from", "l2tp/auth/radius/deny-from"))
	require.False(t, config.ServiceBlockRemoves("l2tp/auth/radius/allow-from", "l2tp/auth/radius/server"))
}

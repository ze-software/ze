// Design: docs/architecture/config/yang-config-design.md -- per-server RADIUS sockets and NAS identity
// RFC: standards/rfc/short/rfc2865.md -- NAS-IP-Address / NAS-Identifier (Section 4.1, Section 5.4)

package radius

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
)

// TestRADIUSSourcePerServerRequired verifies RADIUS login no longer treats an
// absent source-address as auto, keeps servers with missing or invalid sources
// in cfg.Servers with SourceErr set, and accepts auto or a concrete IPv4 source.
//
// VALIDATES: Phase 2a / AC-1, AC-3, AC-11, AC-28 -- per-server explicit source-address.
// PREVENTS: an absent, unspecified, IPv6, or listener source opening a socket silently.
func TestRADIUSSourcePerServerRequired(t *testing.T) {
	buildTree := func(source string) *config.Tree {
		tree := config.NewTree()
		rad := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("radius")
		srv := config.NewTree()
		srv.Set("key", "secret")
		if source != "" {
			srv.Set("source-address", source)
		}
		rad.AddListEntry("server", "192.0.2.10", srv)
		return tree
	}

	cfg, err := ExtractConfig(buildTree("auto"))
	require.NoError(t, err)
	require.Len(t, cfg.Servers, 1)
	assert.NoError(t, cfg.Servers[0].SourceErr)
	assert.True(t, cfg.Servers[0].SourceAddress.IsAuto())
	assert.True(t, cfg.HasUsableServers())

	for _, invalid := range []string{"", "0.0.0.0", "::1", "listener"} {
		t.Run("invalid_"+invalid, func(t *testing.T) {
			cfg, err := ExtractConfig(buildTree(invalid))
			require.NoError(t, err, "ExtractConfig keeps server entries for startup resilience")
			require.Len(t, cfg.Servers, 1)
			assert.Error(t, cfg.Servers[0].SourceErr)
			assert.False(t, cfg.Servers[0].SourceAddress.IsStated())
			assert.False(t, cfg.HasUsableServers())
		})
	}
}

// TestRADIUSSocketForEachSource verifies the client opens one udp4 socket per
// distinct source address, reuses sockets for identical sources, and keys
// waiting requests by socket so an answer arriving on another socket is ignored.
//
// VALIDATES: Phase 2a / R-3, AC-8 -- one socket per distinct source and socket-keyed reply matching.
// PREVENTS: a response on one source socket matching a request sent on another.
func TestRADIUSSocketForEachSource(t *testing.T) {
	secret := []byte("testing123")
	srv1 := newReplyServer(t, secret, CodeAccessAccept, nil)
	defer srv1.close()
	srv2 := newReplyServer(t, secret, CodeAccessAccept, nil)
	defer srv2.close()

	src1, err := network.ParseSourceAddress("127.0.0.1")
	require.NoError(t, err)
	srcAuto := network.SourceAddressAuto()

	client, err := NewClient(ClientConfig{
		Servers: []Server{
			{Address: srv1.addr, SharedKey: secret, SourceAddress: src1},
			{Address: srv2.addr, SharedKey: secret, SourceAddress: srcAuto},
			{Address: srv2.addr, SharedKey: secret, SourceAddress: src1},
		},
		Timeout:       500 * time.Millisecond,
		Retries:       1,
		NASIdentifier: "router1",
	})
	require.NoError(t, err)
	defer closeSilent(client)

	client.mu.Lock()
	sockCount := len(client.sockets)
	sock1 := client.sockets[socketKey{source: src1}]
	sockAuto := client.sockets[socketKey{source: srcAuto}]
	client.mu.Unlock()
	assert.Equal(t, 2, sockCount, "two distinct sources must open two sockets")
	require.NotNil(t, sock1)
	require.NotNil(t, sockAuto)
	assert.NotEqual(t, sock1, sockAuto)

	// Waiter registered on sock1 must ignore a response dispatched for sockAuto.
	auth, err := RandomAuthenticator()
	require.NoError(t, err)
	key1 := responseKey{socket: sock1, server: srv1.addr, id: 7}
	w, err := client.registerWaiter(key1, auth, secret, false, "")
	require.NoError(t, err)
	defer client.unregisterWaiter(key1, w)

	req := &Packet{Code: CodeAccessRequest, Identifier: 7, Authenticator: auth}
	wire := make([]byte, MaxPacketLen)
	n, err := req.EncodeTo(wire, 0)
	require.NoError(t, err)
	resp := buildResponse(CodeAccessAccept, wire[:n], secret)

	client.dispatchResponse(responseKey{socket: sockAuto, server: srv1.addr, id: 7}, resp)
	select {
	case <-w.ch:
		t.Fatal("response on wrong socket matched waiter registered on sock1")
	default:
	}

	client.dispatchResponse(key1, resp)
	select {
	case got := <-w.ch:
		assert.NotEmpty(t, got)
	default:
		t.Fatal("response on matching socket did not wake waiter")
	}
}

// TestRADIUSNASIdentityForEachServer verifies failover and silent-server checks
// attach each server's own NAS-IP-Address when concrete, and omit NAS-IP-Address
// while sending NAS-Identifier when source-address is auto.
//
// VALIDATES: Phase 2a / AC-8, AC-9 -- per-server NAS identity on login and check requests.
// PREVENTS: failover carrying server 1's NAS-IP-Address to server 2, or auto
// omitting NAS-Identifier / inventing NAS-IP-Address.
func TestRADIUSNASIdentityForEachServer(t *testing.T) {
	secret := []byte("testing123")
	silent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	defer closeSilent(silent)

	autoServer := newRequestCaptureServer(t, secret, []Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	defer autoServer.close()
	concreteServer := newRequestCaptureServer(t, secret, []Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	defer concreteServer.close()

	srcConcrete, err := network.ParseSourceAddress("127.0.0.1")
	require.NoError(t, err)
	srcAuto := network.SourceAddressAuto()

	client, err := NewClient(ClientConfig{
		Servers: []Server{
			{Address: silent.LocalAddr().String(), SharedKey: secret, SourceAddress: srcConcrete},
			{Address: autoServer.addr, SharedKey: secret, SourceAddress: srcAuto},
			{Address: concreteServer.addr, SharedKey: secret, SourceAddress: srcConcrete},
		},
		Timeout:       120 * time.Millisecond,
		Retries:       1,
		Purpose:       aaa.PurposeLogin,
		NASIdentifier: "nas-edge1",
	})
	require.NoError(t, err)
	defer closeSilent(client)

	auth, err := RandomAuthenticator()
	require.NoError(t, err)
	pkt := &Packet{
		Code:          CodeAccessRequest,
		Authenticator: auth,
		Attrs: []Attr{
			{Type: AttrUserName, Value: AttrString("alice")},
			{Type: AttrUserPassword, Value: []byte("pw")},
		},
	}
	resp, addr, err := client.sendLogin(context.Background(), pkt, aaa.AnyServer, "")
	require.NoError(t, err)
	assert.Equal(t, autoServer.addr, addr)
	assert.Equal(t, uint8(CodeAccessAccept), resp.Code)

	gotAuto := autoServer.captured(t)
	assert.Nil(t, gotAuto.FindAttr(AttrNASIPAddress), "auto server must carry no NAS-IP-Address")
	assert.Equal(t, []byte("nas-edge1"), gotAuto.FindAttr(AttrNASIdentifier), "auto server must carry NAS-Identifier")

	// Silent-server check against the concrete server sends NAS-IP-Address.
	require.NoError(t, client.checkServer(context.Background(), concreteServer.addr))
	gotConcrete := concreteServer.captured(t)
	assert.Equal(t, net.IPv4(127, 0, 0, 1).To4(), net.IP(gotConcrete.FindAttr(AttrNASIPAddress)))
	assert.Equal(t, []byte("nas-edge1"), gotConcrete.FindAttr(AttrNASIdentifier))

	// Silent-server check against the auto server sends NAS-Identifier and no NAS-IP-Address.
	require.NoError(t, client.checkServer(context.Background(), autoServer.addr))
	gotAutoCheck := autoServer.captured(t)
	assert.Nil(t, gotAutoCheck.FindAttr(AttrNASIPAddress))
	assert.Equal(t, []byte("nas-edge1"), gotAutoCheck.FindAttr(AttrNASIdentifier))
}

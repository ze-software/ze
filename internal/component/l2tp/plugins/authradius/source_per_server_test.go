// Design: docs/architecture/config/yang-config-design.md -- L2TP RADIUS Option A listener source reuse, accounting NAS identity, AC-22
// RFC: standards/rfc/short/rfc2865.md -- NAS-IP-Address / NAS-Identifier (Section 4.1)
// RFC: standards/rfc/short/rfc2866.md -- NAS-IP-Address / NAS-Identifier (Section 4.1)

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/network"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestL2TPRADIUSOptionAListenerResolution verifies Option A resolution via
// parseRadiusSections reading separate l2tp and environment sections.
//
// VALIDATES: Phase 2a / AC-43f -- source-address listener, source-listener,
// dangling name, wildcard refusal, IPv4-only listener filtering, and mutual
// exclusion with source-address.
// PREVENTS: duplicating listener IPs or silently picking an ambiguous/wildcard listener.
func TestL2TPRADIUSOptionAListenerResolution(t *testing.T) {
	sections := func(envJSON, l2tpJSON string) []sdk.ConfigSection {
		return []sdk.ConfigSection{
			{Root: "environment", Data: envJSON},
			{Root: "l2tp", Data: l2tpJSON},
		}
	}

	// Single non-wildcard IPv4 listener resolves cleanly (wildcard and IPv6 ignored).
	cfg, present, err := parseRadiusSections(sections(
		`{"environment":{"l2tp":{"server":[
			{"name":"any","ip":"0.0.0.0","port":1701},
			{"name":"v6","ip":"2001:db8::1","port":1701},
			{"name":"main","ip":"127.0.0.1","port":1701}
		]}}}`,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-address":"listener"}
		]}}}}`,
	))
	require.NoError(t, err)
	require.True(t, present)
	require.Len(t, cfg.Servers, 1)
	assert.NoError(t, cfg.Servers[0].SourceErr)
	assert.Equal(t, "127.0.0.1", cfg.Servers[0].SourceAddress.Addr().String())
	assert.Equal(t, "127.0.0.1", cfg.AccountingServers[0].SourceAddress.Addr().String())

	// Ambiguous non-wildcard IPv4 listeners refuse listener and require source-listener.
	twoV4Env := `{"environment":{"l2tp":{"server":[
		{"name":"a","ip":"127.0.0.1","port":1701},
		{"name":"b","ip":"127.0.0.2","port":1701}
	]}}}`
	cfg, _, err = parseRadiusSections(sections(twoV4Env,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-address":"listener"}
		]}}}}`))
	require.NoError(t, err)
	assert.Error(t, cfg.Servers[0].SourceErr)
	assert.Contains(t, cfg.Servers[0].SourceErr.Error(), "source-listener")
	assert.Error(t, verifyRadiusAuthConfig(sections(twoV4Env,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-address":"listener"}
		]}}}}`)))

	// Explicit source-listener selects the named listener.
	cfg, _, err = parseRadiusSections(sections(twoV4Env,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-listener":"b"}
		]}}}}`))
	require.NoError(t, err)
	assert.NoError(t, cfg.Servers[0].SourceErr)
	assert.Equal(t, "127.0.0.2", cfg.Servers[0].SourceAddress.Addr().String())

	// Setting both source-address and source-listener is refused.
	cfg, _, err = parseRadiusSections(sections(twoV4Env,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-address":"auto","source-listener":"a"}
		]}}}}`))
	require.NoError(t, err)
	assert.Error(t, cfg.Servers[0].SourceErr)
	assert.Contains(t, cfg.Servers[0].SourceErr.Error(), "both source-address and source-listener")

	// Dangling source-listener is refused listing declared names.
	cfg, _, err = parseRadiusSections(sections(twoV4Env,
		`{"l2tp":{"auth":{"radius":{"server":[
			{"name":"isp1","address":"192.0.2.30","key":"s","source-listener":"missing"}
		]}}}}`))
	require.NoError(t, err)
	assert.Error(t, cfg.Servers[0].SourceErr)
	assert.Contains(t, cfg.Servers[0].SourceErr.Error(), "a, b")
}

// TestL2TPRADIUSNASIdentityOnAccounting verifies accounting requests carry the
// per-server NAS-IP-Address when concrete and NAS-Identifier without
// NAS-IP-Address when source-address is auto.
//
// VALIDATES: Phase 2a / AC-9, AC-43f -- per-server NAS identity on Accounting-Request.
// PREVENTS: accounting leaking one server's NAS-IP-Address to another or omitting NAS-Identifier.
func TestL2TPRADIUSNASIdentityOnAccounting(t *testing.T) {
	secret := []byte("testing123")
	captureOne := func(t *testing.T) (string, <-chan *radius.Packet, func()) {
		t.Helper()
		pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		require.NoError(t, err)
		got := make(chan *radius.Packet, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			buf := make([]byte, radius.MaxPacketLen)
			n, from, readErr := pc.ReadFromUDP(buf)
			if readErr != nil || n < radius.MinPacketLen {
				return
			}
			pkt, decErr := radius.Decode(buf[:n])
			if decErr == nil {
				got <- pkt
			}
			var reqAuth [radius.AuthenticatorLen]byte
			copy(reqAuth[:], buf[4:4+radius.AuthenticatorLen])
			resp := &radius.Packet{Code: radius.CodeAccountingResp, Identifier: buf[1], Authenticator: reqAuth}
			wire := make([]byte, radius.MaxPacketLen)
			rlen, err := resp.EncodeTo(wire, 0)
			if err != nil {
				return
			}
			respAuth := radius.ResponseAuthenticator(resp.Code, resp.Identifier, uint16(rlen), reqAuth, wire[radius.HeaderLen:rlen], secret)
			copy(wire[4:4+radius.AuthenticatorLen], respAuth[:])
			_, _ = pc.WriteToUDP(wire[:rlen], from) //nolint:errcheck // best-effort test server reply
		}()
		return pc.LocalAddr().String(), got, func() {
			_ = pc.Close()
			<-done
		}
	}

	addr1, got1, stop1 := captureOne(t)
	defer stop1()
	addr2, got2, stop2 := captureOne(t)
	defer stop2()

	src1, err := network.ParseSourceAddress("127.0.0.1")
	require.NoError(t, err)
	servers := []radius.Server{
		{Address: addr1, SharedKey: secret, SourceAddress: src1},
		{Address: addr2, SharedKey: secret, SourceAddress: network.SourceAddressAuto()},
	}
	client, err := radius.NewClient(radius.ClientConfig{
		Servers:       servers,
		Timeout:       time.Second,
		Retries:       1,
		NASIdentifier: "bng-edge1",
	})
	require.NoError(t, err)
	defer func() { _ = client.Close() }()

	acct := newRADIUSAcct()
	sess := &acctSession{username: "alice", acctSessID: "1-1-1", sessionID: 1}
	pkt := acct.buildAcctPacket(sess, "bng-edge1", nil, radius.AcctStatusStart, 0)

	_, err = client.Exchange(context.Background(), pkt, servers[0])
	require.NoError(t, err)
	p1 := <-got1
	assert.Equal(t, net.IPv4(127, 0, 0, 1).To4(), net.IP(p1.FindAttr(radius.AttrNASIPAddress)))

	_, err = client.Exchange(context.Background(), pkt, servers[1])
	require.NoError(t, err)
	p2 := <-got2
	assert.Nil(t, p2.FindAttr(radius.AttrNASIPAddress))
	assert.Equal(t, []byte("bng-edge1"), p2.FindAttr(radius.AttrNASIdentifier))
}

// TestL2TPRADIUSZeroUsableServersRefusesLogin verifies AC-22: when every L2TP
// RADIUS server lacks a usable source-address at start, activateRadiusConfig
// succeeds, keeps AuthPriorityRemote installed, and refuses subscriber logins
// without falling back to local users.
//
// VALIDATES: Phase 2a / AC-22 -- zero usable servers at start keep plugin running and refuse logins.
// PREVENTS: falling back to the local L2TP user list when RADIUS has no usable server.
func TestL2TPRADIUSZeroUsableServersRefusesLogin(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"l2tp": map[string]any{
			"auth": map[string]any{
				"radius": map[string]any{
					"server": []any{
						map[string]any{"name": "isp1", "address": "192.0.2.30", "key": "secret"},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	cfg, present, err := parseRadiusSections([]sdk.ConfigSection{{Root: "l2tp", Data: string(raw)}})
	require.NoError(t, err)
	require.True(t, present)
	require.Len(t, cfg.Servers, 1)
	require.Error(t, cfg.Servers[0].SourceErr)

	t.Cleanup(func() {
		l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
		retireAuthClient()
		acctInstance.detach()
		closeCoAListener()
	})
	require.NoError(t, activateRadiusConfig(cfg, nil))

	verdict := make(chan bool, 1)
	req := ppp.EventAuthRequest{
		SubscriberID: "l2tp:1:1",
		TunnelID:     1,
		SessionID:    1,
		Username:     "alice",
		Response:     []byte("pw"),
		Method:       ppp.AuthMethodPAP,
	}
	res := authInstance.handle(req, func(accept bool, _ string, _ []byte) error {
		verdict <- accept
		return nil
	})
	assert.True(t, res.Handled, "AuthPriorityRemote must handle and refuse rather than yield to local")
	select {
	case accepted := <-verdict:
		assert.False(t, accepted, "login must be refused when no server has a usable source")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for refusal")
	}
}

// TestL2TPRADIUSSourcePerServerRequired verifies L2TP RADIUS requires an
// explicit per-server source-address or source-listener, keeps unusable entries
// in cfg.Servers with SourceErr set, and accepts auto.
//
// VALIDATES: Phase 2a / AC-1, AC-3, AC-28 -- per-server source-address on L2TP RADIUS.
// PREVENTS: an absent or unspecified source silently opening a socket.
func TestL2TPRADIUSSourcePerServerRequired(t *testing.T) {
	buildTree := func(source string) map[string]any {
		srv := map[string]any{
			"name":    "isp1",
			"address": "192.0.2.30",
			"key":     "secret",
		}
		if source != "" {
			srv["source-address"] = source
		}
		return map[string]any{
			"l2tp": map[string]any{
				"auth": map[string]any{
					"radius": map[string]any{
						"server": []any{srv},
					},
				},
			},
		}
	}

	cfg, err := parseConfigFromTree(buildTree("auto"))
	require.NoError(t, err)
	require.Len(t, cfg.Servers, 1)
	assert.NoError(t, cfg.Servers[0].SourceErr)
	assert.True(t, cfg.Servers[0].SourceAddress.IsAuto())

	for _, invalid := range []string{"", "0.0.0.0", "::1", "listener"} {
		t.Run("invalid_"+invalid, func(t *testing.T) {
			cfg, err := parseConfigFromTree(buildTree(invalid))
			require.NoError(t, err)
			require.Len(t, cfg.Servers, 1)
			assert.Error(t, cfg.Servers[0].SourceErr)
			assert.False(t, cfg.Servers[0].SourceAddress.IsStated())
		})
	}
}

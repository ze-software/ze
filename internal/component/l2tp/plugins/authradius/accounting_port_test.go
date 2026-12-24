// Design: docs/guide/l2tp.md -- the accounting-port leaf of a RADIUS server entry
// Related: config.go -- parseConfigFromTree builds the accounting server list
// Related: register.go -- activateRadiusConfig gives accounting its own client

package l2tpauthradius

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

// parseRADIUSConfigText runs operator config text through the production
// pipeline: YANG tree, Tree.ToPluginMap, then the plugin's own parser.
func parseRADIUSConfigText(t *testing.T, server string) *radiusConfig {
	t.Helper()
	text := "l2tp {\n    enabled true\n    auth {\n        radius {\n" +
		"            timeout 1\n            retries 1\n" +
		"            server primary {\n" + server + "                source-address auto\n            }\n" +
		"        }\n    }\n}\n"
	tree, err := parseAuthRadiusTree(t, text)
	if err != nil {
		t.Fatalf("parse tree: %v", err)
	}
	cfg, err := parseConfigFromTree(tree.ToPluginMap())
	if err != nil {
		t.Fatalf("parseConfigFromTree: %v", err)
	}
	return cfg
}

// VALIDATES: a server entry that sets only `port` sends its accounting to 1813,
// the port RFC 2866 Section 3 names, and its Access-Request to `port`.
// PREVENTS: the one-port entry that sent Accounting-Request to the
// authentication port, which a standard server refuses ("Invalid packet code 4
// sent to authentication port", FreeRADIUS 3.2.7, 2026-10-20).
func TestAccountingPortDefaultsTo1813(t *testing.T) {
	cfg := parseRADIUSConfigText(t, "                address 192.0.2.1\n"+
		"                port 1645\n                key testing123\n")
	if got := cfg.Servers[0].Address; got != "192.0.2.1:1645" {
		t.Errorf("Access-Request destination = %q, want 192.0.2.1:1645", got)
	}
	if len(cfg.AccountingServers) != 1 {
		t.Fatalf("accounting servers: got %d, want 1", len(cfg.AccountingServers))
	}
	if got := cfg.AccountingServers[0].Address; got != "192.0.2.1:1813" {
		t.Errorf("Accounting-Request destination = %q, want 192.0.2.1:1813", got)
	}
	if string(cfg.AccountingServers[0].SharedKey) != "testing123" {
		t.Errorf("accounting shared key = %q, want the entry's key", cfg.AccountingServers[0].SharedKey)
	}
}

// VALIDATES: the plain-map shape with neither port leaf gives 1812 and 1813.
// PREVENTS: the parser depending on the YANG default to reach 1813.
func TestAccountingPortDefaultWithoutSchemaDefaults(t *testing.T) {
	cfg, err := parseConfigFromTree(map[string]any{
		"l2tp": map[string]any{"auth": map[string]any{"radius": map[string]any{
			"server": []any{map[string]any{"name": "a", "address": "10.0.0.1", "key": "k", "source-address": "auto"}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.AccountingServers[0].Address; got != "10.0.0.1:1813" {
		t.Errorf("default accounting destination = %q, want 10.0.0.1:1813", got)
	}
}

// VALIDATES: accounting-port takes 1 and 65535 and refuses 0 and 65536 at the
// parser, the same bounds the YANG zt:port type declares.
// PREVENTS: a JSON-delivered config reaching the socket with an impossible port.
func TestAccountingPortBoundaries(t *testing.T) {
	for _, tc := range []struct {
		port     float64
		accepted bool
	}{
		{0, false}, {1, true}, {65535, true}, {65536, false},
	} {
		_, err := parseConfigFromTree(map[string]any{
			"l2tp": map[string]any{"auth": map[string]any{"radius": map[string]any{
				"server": []any{map[string]any{
					"name": "a", "address": "10.0.0.1", "key": "k", "accounting-port": tc.port, "source-address": "auto",
				}},
			}}},
		})
		if tc.accepted && err != nil {
			t.Errorf("accounting-port %v refused: %v", tc.port, err)
		}
		if !tc.accepted && err == nil {
			t.Errorf("accounting-port %v accepted, want refused", tc.port)
		}
	}
}

// awaitCode waits for one datagram on srv and returns its RADIUS Code.
func awaitCode(t *testing.T, srv *capturingRADIUS, what string) uint8 {
	t.Helper()
	select {
	case raw := <-srv.reqs:
		return raw[0]
	case <-time.After(5 * time.Second):
		t.Fatalf("no datagram reached the %s socket", what)
		return 0
	}
}

// expectSilence fails when srv received anything.
func expectSilence(t *testing.T, srv *capturingRADIUS, what string) {
	t.Helper()
	select {
	case raw := <-srv.reqs:
		t.Errorf("the %s socket received code %d, want nothing", what, raw[0])
	default:
	}
}

// expectOnlyServerChecks fails when srv received anything but the checks Ze
// sends to a server that is down: an Access-Request as aaa.ServerCheckUser.
func expectOnlyServerChecks(t *testing.T, srv *capturingRADIUS, what string) {
	t.Helper()
	for {
		select {
		case raw := <-srv.reqs:
			pkt, err := radius.Decode(raw)
			if err != nil {
				t.Errorf("the %s socket received a packet that does not decode: %v", what, err)
				continue
			}
			user := string(pkt.FindAttr(radius.AttrUserName))
			if pkt.Code == radius.CodeAccessRequest && user == aaa.ServerCheckUser {
				continue
			}
			t.Errorf("the %s socket received code %d for user %q, want only server checks", what, pkt.Code, user)
		default:
			return
		}
	}
}

// VALIDATES: through the production wiring (parser, activateRadiusConfig, the
// auth handler and the accountant), an Access-Request reaches the entry's
// `port` and every Accounting-Request reaches its `accounting-port`. Two
// capture sockets stand for the two server ports, and each must see only its
// own code. The authentication socket signs no answer, so Ze discards the
// answer, marks the server down and sends it a check, which is no login.
// PREVENTS: accounting sharing the authentication client, so that every
// Accounting-Request goes to the authentication port.
func TestAccountingRequestGoesToTheAccountingPort(t *testing.T) {
	key := []byte("testing123")
	authServer := startCapturingRADIUS(t, key, radius.CodeAccessReject)
	acctServer := startCapturingRADIUS(t, key, radius.CodeAccountingResp)
	_, authPort, err := net.SplitHostPort(authServer.addr)
	if err != nil {
		t.Fatal(err)
	}
	_, acctPort, err := net.SplitHostPort(acctServer.addr)
	if err != nil {
		t.Fatal(err)
	}

	cfg := parseRADIUSConfigText(t, "                address 127.0.0.1\n"+
		"                port "+authPort+"\n"+
		"                accounting-port "+acctPort+"\n"+
		"                key testing123\n")

	if err := activateRadiusConfig(cfg, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if c := authInstance.swapClient(nil, "", "", nil, ""); c != nil {
			c.Close() //nolint:errcheck // test cleanup
		}
		// The accountant owns its client and closes the replaced one.
		acctInstance.setClient(nil, "", 0, "", "")
		l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
	})

	resp := newFakeResponder()
	authInstance.handle(ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 2),
		TunnelID:     1, SessionID: 2, Method: ppp.AuthMethodPAP,
		Username: "alice", Response: []byte("password123"),
	}, resp.respond)
	resp.waitOne(t)
	if code := awaitCode(t, authServer, "authentication"); code != radius.CodeAccessRequest {
		t.Errorf("authentication socket received code %d, want Access-Request (%d)", code, radius.CodeAccessRequest)
	}
	expectSilence(t, acctServer, "accounting")

	acctInstance.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session: subscriber.Session{AccessType: subscriber.AccessL2TP, ID: "l2tp-1-2", TunnelID: 1, SessionID: 2, Username: "alice"},
		Address: netip.MustParseAddr("198.51.100.23"),
	})
	if code := awaitCode(t, acctServer, "accounting"); code != radius.CodeAccountingReq {
		t.Errorf("accounting socket received code %d, want Accounting-Request (%d)", code, radius.CodeAccountingReq)
	}
	acctInstance.onSessionDown(&subevents.SessionDownPayload{Session: subscriber.Session{AccessType: subscriber.AccessL2TP, ID: "l2tp-1-2", TunnelID: 1, SessionID: 2}})
	if code := awaitCode(t, acctServer, "accounting"); code != radius.CodeAccountingReq {
		t.Errorf("accounting socket received code %d for the Stop, want Accounting-Request (%d)", code, radius.CodeAccountingReq)
	}
	expectOnlyServerChecks(t, authServer, "authentication")
}

// VALIDATES: the dedicated managed-config server serves fleet clients end-to-end --
// auth, config-fetch (full + "current"), ping, config-changed push, duplicate-name
// rejection, and disconnect cleanup (spec-managed-hub-server AC-1..AC-8).
// PREVENTS: regressing the hub server back to dead code (the original defect: the
// ManagedConfigService existed but nothing served it, so config-fetch was never answered).

package hub

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	testClientName   = "edge-01"
	testClientSecret = "edge01-secret-that-is-at-least-32ch"
	testClientConfig = "bgp { peer p1 { } }\n"

	testClient2Name   = "edge-02"
	testClient2Secret = "edge02-secret-that-is-at-least-32ch"
	testClient2Config = "bgp { peer p2 { } }\n"
)

// startTestManagedServer starts a ManagedServer serving a single client "edge-01"
// whose config is testClientConfig, on a port-0 loopback listener. Returns the
// server and its bound address.
func startTestManagedServer(t *testing.T) (*ManagedServer, string) {
	t.Helper()
	readConfig := func(name string) ([]byte, error) {
		switch name {
		case testClientName:
			return []byte(testClientConfig), nil
		case testClient2Name:
			return []byte(testClient2Config), nil
		}
		return nil, ErrClientConfigNotFound
	}
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority: newTestCA(t),
		Listeners: []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{
			testClientName:  testClientSecret,
			testClient2Name: testClient2Secret,
		}}},
		ReadConfig: readConfig,
	})
	if err != nil {
		t.Fatalf("NewManagedServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(srv.Stop)
	addrs := srv.Addrs()
	if len(addrs) != 1 {
		t.Fatalf("expected 1 listener, got %d", len(addrs))
	}
	return srv, addrs[0].String()
}

// dialTestClient connects to the managed server, authenticates as name with token,
// and returns a MuxConn ready for RPCs. Fails the test on any auth error.
func dialTestClient(t *testing.T, addr, name, token string) *rpc.MuxConn {
	t.Helper()
	dialer := &tls.Dialer{Config: &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // test-only; self-signed server cert
		MinVersion:         tls.VersionTLS13,
	}}
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dialCancel()
	conn, err := dialer.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if authErr := pluginipc.SendAuth(context.Background(), conn, token, name); authErr != nil {
		t.Fatalf("send auth: %v", authErr)
	}
	line, readErr := pluginipc.ReadLineRaw(conn, 512)
	if readErr != nil {
		conn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("read auth response: %v", readErr)
	}
	_, verb, _, parseErr := rpc.ParseLine(line)
	if parseErr != nil || verb != "ok" {
		conn.Close() //nolint:errcheck // test cleanup
		t.Fatalf("auth not ok: verb=%q err=%v", verb, parseErr)
	}
	mc := rpc.NewMuxConn(rpc.NewConn(conn, conn))
	t.Cleanup(func() { mc.Close() }) //nolint:errcheck // test cleanup
	return mc
}

func fetch(t *testing.T, mc *rpc.MuxConn, version string) fleet.ConfigFetchResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := mc.CallRPC(ctx, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Version: version})
	if err != nil {
		t.Fatalf("config-fetch: %v", err)
	}
	var resp fleet.ConfigFetchResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal config-fetch response: %v", err)
	}
	return resp
}

// TestManagedServeLoopAnswersConfigFetch: AC-1/AC-2 -- a served client's config-fetch
// returns the client's config (base64) with the correct version hash.
func TestManagedServeLoopAnswersConfigFetch(t *testing.T) {
	_, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)

	resp := fetch(t, mc, "")
	wantVersion := fleet.VersionHash([]byte(testClientConfig))
	if resp.Version != wantVersion {
		t.Errorf("version = %q, want %q", resp.Version, wantVersion)
	}
	gotConfig, err := base64.StdEncoding.DecodeString(resp.Config)
	if err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if string(gotConfig) != testClientConfig {
		t.Errorf("config = %q, want %q", gotConfig, testClientConfig)
	}
}

// TestManagedServeConfigCurrent: AC-3 -- a fetch with the current version returns
// status "current" and no config body.
func TestManagedServeConfigCurrent(t *testing.T) {
	_, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)

	current := fleet.VersionHash([]byte(testClientConfig))
	resp := fetch(t, mc, current)
	if resp.Status != "current" {
		t.Errorf("status = %q, want current", resp.Status)
	}
	if resp.Config != "" {
		t.Errorf("config should be empty when current, got %d bytes", len(resp.Config))
	}
}

// TestManagedServeDuplicateNameRejected: AC-4 -- a second connection with an already-
// connected name is refused; the first stays served.
func TestManagedServeDuplicateNameRejected(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc1 := dialTestClient(t, addr, testClientName, testClientSecret)
	// First connection works.
	_ = fetch(t, mc1, "")

	waitForConnected(t, srv, testClientName, true)

	// The registry refuses the second session after authentication, so its fetch fails.
	mc2 := dialTestClient(t, addr, testClientName, testClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := mc2.CallRPC(ctx, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{}); err == nil {
		t.Error("duplicate connection fetch should fail (connection refused/closed)")
	}
	// First connection still works.
	_ = fetch(t, mc1, "")
}

// TestManagedServePingOK: AC-7.
func TestManagedServePingOK(t *testing.T) {
	_, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := mc.CallRPC(ctx, fleet.VerbPing, struct{}{}); err != nil {
		t.Errorf("ping: %v", err)
	}
}

// TestManagedServeConfigChangedPush: AC-5 -- NotifyConfigChanged pushes a config-
// changed request to the connected client.
func TestManagedServeConfigChangedPush(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	_ = fetch(t, mc, "") // ensure connected + registered
	waitForConnected(t, srv, testClientName, true)

	// NotifyConfigChanged only enqueues (non-blocking); notifyWorker delivers it.
	srv.NotifyConfigChanged(testClientName)

	select {
	case req, ok := <-mc.Requests():
		if !ok {
			t.Fatal("connection closed before config-changed arrived")
		}
		if req.Method != fleet.VerbConfigChanged {
			t.Errorf("method = %q, want %q", req.Method, fleet.VerbConfigChanged)
		}
		var cc fleet.ConfigChanged
		if err := json.Unmarshal(req.Params, &cc); err != nil {
			t.Fatalf("unmarshal config-changed: %v", err)
		}
		if cc.Version != fleet.VersionHash([]byte(testClientConfig)) {
			t.Errorf("config-changed version = %q, want %q", cc.Version, fleet.VersionHash([]byte(testClientConfig)))
		}
		if err := mc.SendOK(context.Background(), req.ID); err != nil {
			t.Errorf("reply ok: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for config-changed push")
	}
}

// TestManagedServeAuthReject: A-4 -- a wrong token is rejected (connection fails).
func TestManagedServeAuthReject(t *testing.T) {
	_, addr := startTestManagedServer(t)
	dialer := &tls.Dialer{Config: &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // test-only
		MinVersion:         tls.VersionTLS13,
	}}
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dialCancel()
	conn, err := dialer.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close() //nolint:errcheck // test cleanup
	if authErr := pluginipc.SendAuth(context.Background(), conn, "wrong-token-wrong-token-wrong-32", testClientName); authErr != nil {
		t.Fatalf("send auth: %v", authErr)
	}
	line, readErr := pluginipc.ReadLineRaw(conn, 512)
	if readErr != nil {
		return // conn closed on reject is acceptable
	}
	_, verb, _, _ := rpc.ParseLine(line)
	if verb == "ok" {
		t.Error("auth with wrong token should not be ok")
	}
}

// TestManagedServeDisconnectUnregisters: AC-8 -- closing the client connection
// unregisters it so a later config-changed is not pushed.
func TestManagedServeDisconnectUnregisters(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	_ = fetch(t, mc, "")
	waitForConnected(t, srv, testClientName, true)

	if err := mc.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	waitForConnected(t, srv, testClientName, false)

	// NotifyConfigChanged on a disconnected client is a no-op (does not block/panic).
	srv.NotifyConfigChanged(testClientName)
}

// TestManagedServeConfigAckRecorded: AC-6 -- a config-ack is accepted (the hub replies
// ok and keeps the connection served).
func TestManagedServeConfigAckRecorded(t *testing.T) {
	_, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ack := fleet.ConfigAck{Version: fleet.VersionHash([]byte(testClientConfig)), OK: true}
	if _, err := mc.CallRPC(ctx, fleet.VerbConfigAck, ack); err != nil {
		t.Errorf("config-ack: %v", err)
	}
	// Connection is still usable after the ack.
	_ = fetch(t, mc, "")
}

// TestHubRecordsHoldRefusal proves that a device that holds reaches the hub's
// doctor record with no hub change: a client sends the config-ack a hold sends
// (ok:false with the hold text), then a successful one.
//
// VALIDATES: fleet-6 AC-9 and A-8. The refusal is that client's last refusal,
// under the "refused configuration" cause, with the device's text kept as it
// was sent; the hub parses nothing in it. The next successful acknowledgement
// clears it.
// PREVENTS: a hold only the device knows about, and a hub that needs the
// wording of the refusal to record it.
func TestHubRecordsHoldRefusal(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	hold := "holding: the configuration this device runs differs from the last one this hub sent " +
		"(active 1111111111111111, baseline 2222222222222222); the device applied nothing and stays connected"
	offered := fleet.VersionHash([]byte(testClientConfig))

	if _, err := mc.CallRPC(ctx, fleet.VerbConfigAck, fleet.ConfigAck{Version: offered, OK: false, Error: hold}); err != nil {
		t.Fatalf("config-ack of a hold: %v", err)
	}

	// The hub records before it answers the ack, so the record is there now.
	rejection := waitForRejection(t, srv, testClientName)
	if rejection.Cause != ManagedRejectConfigRejected {
		t.Errorf("cause = %v, want the refused-configuration cause", rejection.Cause)
	}
	if rejection.Detail != hold {
		t.Errorf("detail = %q, want the device's hold text %q", rejection.Detail, hold)
	}
	// The device stays connected while it holds, and the hub keeps serving it.
	_ = fetch(t, mc, "")

	if _, err := mc.CallRPC(ctx, fleet.VerbConfigAck, fleet.ConfigAck{Version: offered, OK: true}); err != nil {
		t.Fatalf("config-ack after the hold ended: %v", err)
	}
	for _, left := range srv.doctor.snapshot().Rejected {
		if left.Client == testClientName {
			t.Errorf("the hold is still recorded after a successful acknowledgement: %+v", left)
		}
	}
}

// TestManagedServeConfigIsolation: AC-10 -- a client only ever receives its own config.
// The served config is keyed by the authenticated session name, and config-fetch carries
// no name field, so a client authenticated as edge-02 gets edge-02's config, never
// edge-01's.
func TestManagedServeConfigIsolation(t *testing.T) {
	srv, addr := startTestManagedServer(t)

	mc1 := dialTestClient(t, addr, testClientName, testClientSecret)
	resp1 := fetch(t, mc1, "")
	cfg1, _ := base64.StdEncoding.DecodeString(resp1.Config)
	if string(cfg1) != testClientConfig {
		t.Errorf("edge-01 got %q, want %q", cfg1, testClientConfig)
	}

	mc2 := dialTestClient(t, addr, testClient2Name, testClient2Secret)
	waitForConnected(t, srv, testClient2Name, true)
	resp2 := fetch(t, mc2, "")
	cfg2, _ := base64.StdEncoding.DecodeString(resp2.Config)
	if string(cfg2) != testClient2Config {
		t.Errorf("edge-02 got %q, want %q (isolation breach)", cfg2, testClient2Config)
	}
	if resp2.Version != fleet.VersionHash([]byte(testClient2Config)) {
		t.Errorf("edge-02 version = %q, want its own config hash", resp2.Version)
	}
}

// TestManagedServeResilientBinding: a server with one unavailable address (collision
// with an already-bound listener) still binds and serves on the remaining addresses,
// rather than failing wholesale. Regression for the review finding that a managed
// block coinciding with the plugin acceptor's block disabled the whole managed server.
func TestManagedServeResilientBinding(t *testing.T) {
	// srv1 occupies a real address.
	srv1, occupied := startTestManagedServer(t)
	_ = srv1

	readConfig := func(name string) ([]byte, error) { return []byte(testClientConfig), nil }
	srv2, err := NewManagedServer(ManagedServerConfig{
		Authority: newTestCA(t),
		Listeners: []ManagedListener{ // one colliding, one free
			{Addr: occupied, Clients: map[string]string{testClientName: testClientSecret}},
			{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}},
		},
		ReadConfig: readConfig,
	})
	if err != nil {
		t.Fatalf("NewManagedServer: %v", err)
	}
	if startErr := srv2.Start(context.Background()); startErr != nil {
		t.Fatalf("Start should succeed despite one colliding address: %v", startErr)
	}
	t.Cleanup(srv2.Stop)

	addrs := srv2.Addrs()
	if len(addrs) != 1 {
		t.Fatalf("expected 1 bound listener (colliding address skipped), got %d", len(addrs))
	}
	// The listener that did bind serves normally.
	mc := dialTestClient(t, addrs[0].String(), testClientName, testClientSecret)
	_ = fetch(t, mc, "")
}

// TestManagedServeAllAddressesUnavailable keeps the unavailable socket closed and
// reports its address, while allowing the live server to retry a later reload.
func TestManagedServeAllAddressesUnavailable(t *testing.T) {
	srv1, occupied := startTestManagedServer(t)
	_ = srv1

	srv2, err := NewManagedServer(ManagedServerConfig{
		Authority: newTestCA(t),
		// The only address is already in use.
		Listeners:  []ManagedListener{{Addr: occupied, Clients: map[string]string{testClientName: testClientSecret}}},
		ReadConfig: func(name string) ([]byte, error) { return []byte(testClientConfig), nil },
	})
	if err != nil {
		t.Fatalf("NewManagedServer: %v", err)
	}
	if startErr := srv2.Start(t.Context()); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(srv2.Stop)
	if len(srv2.Addrs()) != 0 {
		t.Fatal("an unavailable address was reported bound")
	}
	record := srv2.doctor.snapshot()
	if len(record.Unbound) != 1 || record.Unbound[0].Addr != occupied || record.Unbound[0].Error == "" {
		t.Fatalf("expected occupied address and bind error in doctor: %+v", record.Unbound)
	}
}

// TestManagedServeConfigChangedNoHeadOfLine: a client that accepts a config-changed
// notification but never replies must not block config-changed delivery to other
// clients. Regression for the review finding that the single serial notify worker,
// with no per-push timeout, let one stalled client stall the whole fleet's pushes.
func TestManagedServeConfigChangedNoHeadOfLine(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mcA := dialTestClient(t, addr, testClientName, testClientSecret)   // will stall
	mcB := dialTestClient(t, addr, testClient2Name, testClient2Secret) // must still get its push
	_ = fetch(t, mcA, "")
	_ = fetch(t, mcB, "")
	waitForConnected(t, srv, testClientName, true)
	waitForConnected(t, srv, testClient2Name, true)

	// Stall A: trigger A's config-changed but never read/reply to it, so the worker
	// handling A's push blocks on A's (absent) reply.
	srv.NotifyConfigChanged(testClientName)
	// Give a worker a moment to pick up and block on A.
	waitForPushed(t, mcA) // A's push is now in flight, unanswered

	// B's config-changed must still arrive promptly (a different pool worker handles it).
	srv.NotifyConfigChanged(testClient2Name)
	select {
	case req, ok := <-mcB.Requests():
		if !ok {
			t.Fatal("B connection closed before its config-changed arrived")
		}
		if req.Method != fleet.VerbConfigChanged {
			t.Fatalf("B method = %q, want %q", req.Method, fleet.VerbConfigChanged)
		}
		_ = mcB.SendOK(context.Background(), req.ID)
	case <-time.After(3 * time.Second):
		t.Fatal("B's config-changed was blocked by A's stalled push (head-of-line blocking)")
	}
}

// waitForPushed drains A's inbound config-changed (so it is confirmed in flight) but
// deliberately does NOT reply, keeping the serving worker blocked on A.
func waitForPushed(t *testing.T, mcA *rpc.MuxConn) {
	t.Helper()
	select {
	case req, ok := <-mcA.Requests():
		if !ok {
			t.Fatal("A connection closed before its config-changed arrived")
		}
		if req.Method != fleet.VerbConfigChanged {
			t.Fatalf("A method = %q, want %q", req.Method, fleet.VerbConfigChanged)
		}
		// Intentionally no reply: A stalls here.
	case <-time.After(3 * time.Second):
		t.Fatal("A's config-changed never arrived")
	}
}

// waitForConnected polls until the client's connected state matches want, or fails.
func waitForConnected(t *testing.T, srv *ManagedServer, name string, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if connectedHas(srv, name) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("client %q connected=%v not reached", name, want)
}

func connectedHas(srv *ManagedServer, name string) bool {
	return slices.Contains(srv.connectedClients(), name)
}

// TestManagedServeUnansweredPushDisconnects: a connected client that does not
// answer config-changed is disconnected and reported. Before, the push timed
// out and the client stayed connected on its previous config with nothing
// left to tell it, until something else made it reconnect.
//
// Method: shorten the push timeout, announce a change, read the push and never
// answer it, then wait for the hub to close the connection, release the name
// and raise the event that names the client.
func TestManagedServeUnansweredPushDisconnects(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	srv, addr := startTestManagedServer(t)
	srv.pushTimeout = 200 * time.Millisecond // Before any push: a worker reads it only once woken.
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	_ = fetch(t, mc, "")
	waitForConnected(t, srv, testClientName, true)

	srv.NotifyConfigChanged(testClientName)
	waitForPushed(t, mc) // Read, never answered.

	select {
	case <-mc.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("the hub kept a client that never answered config-changed connected")
	}
	waitForConnected(t, srv, testClientName, false)

	got := waitForNotifyDropped(t, testClientName)
	if !strings.Contains(got.Message, "the hub closed its connection") {
		t.Errorf("message %q does not say the client was disconnected", got.Message)
	}

	// The name is free again: the client reconnects and fetches.
	again := dialTestClient(t, addr, testClientName, testClientSecret)
	if resp := fetch(t, again, ""); resp.Config == "" {
		t.Error("the reconnected client was served no config")
	}
}

// TestManagedServeNotifyBurstDoesNotStarve: a burst of changes for one client
// that does not answer costs one notify worker and one push, so another
// client is still told at once. Before, each write was a queue entry: four of
// them held every worker on the silent client, the rest filled the queue, and
// a change for another client was dropped.
//
// Method: client A reads its push and never answers; A is then announced far
// more often than the old queue held; B is announced once and MUST receive its
// push. A MUST have received no second push while the first is unanswered.
func TestManagedServeNotifyBurstDoesNotStarve(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	srv, addr := startTestManagedServer(t)
	mcA := dialTestClient(t, addr, testClientName, testClientSecret)
	mcB := dialTestClient(t, addr, testClient2Name, testClient2Secret)
	_ = fetch(t, mcA, "")
	_ = fetch(t, mcB, "")
	waitForConnected(t, srv, testClientName, true)
	waitForConnected(t, srv, testClient2Name, true)

	srv.NotifyConfigChanged(testClientName)
	waitForPushed(t, mcA) // In flight and unanswered: one worker is now held.
	for range 500 {
		srv.NotifyConfigChanged(testClientName)
	}

	srv.NotifyConfigChanged(testClient2Name)
	select {
	case req, ok := <-mcB.Requests():
		if !ok {
			t.Fatal("B connection closed before its config-changed arrived")
		}
		if req.Method != fleet.VerbConfigChanged {
			t.Fatalf("B method = %q, want %q", req.Method, fleet.VerbConfigChanged)
		}
		_ = mcB.SendOK(context.Background(), req.ID)
	case <-time.After(3 * time.Second):
		t.Fatal("a burst of changes for a silent client kept another client from being told")
	}

	select {
	case req := <-mcA.Requests():
		t.Fatalf("A was pushed %q again while its first push is unanswered", req.Method)
	default:
	}
	for _, issue := range report.Errors(0) {
		if issue.Code == CodeDoctorManagedClientNotifyDropped {
			t.Errorf("a change was dropped: %+v", issue)
		}
	}
}

// startTwoListenerServer starts a ManagedServer with two listeners, edge-01
// declared under the first and edge-02 under the second, and returns the
// address of each.
func startTwoListenerServer(t *testing.T) (first, second string) {
	t.Helper()
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority: newTestCA(t),
		Listeners: []ManagedListener{
			{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}},
			{Addr: "127.0.0.1:0", Clients: map[string]string{testClient2Name: testClient2Secret}},
		},
		ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
	})
	if err != nil {
		t.Fatalf("NewManagedServer: %v", err)
	}
	if startErr := srv.Start(context.Background()); startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}
	t.Cleanup(srv.Stop)
	addrs := srv.Addrs()
	if len(addrs) != 2 {
		t.Fatalf("expected 2 listeners, got %d", len(addrs))
	}
	return addrs[0].String(), addrs[1].String()
}

// TestManagedServeClientAdmittedOnItsOwnListenerOnly: a client is admitted on
// the listener of the server block that declares it and refused on any other,
// with its own correct secret. Before, the clients of every block were one
// set, so a secret configured for one listener opened them all.
func TestManagedServeClientAdmittedOnItsOwnListenerOnly(t *testing.T) {
	first, second := startTwoListenerServer(t)

	if authAs(t, second, testClientName, testClientSecret) {
		t.Error("edge-01 was admitted on the listener of a block that does not declare it")
	}
	if authAs(t, first, testClient2Name, testClient2Secret) {
		t.Error("edge-02 was admitted on the listener of a block that does not declare it")
	}
	if !authAs(t, first, testClientName, testClientSecret) {
		t.Error("edge-01 was refused on its own listener")
	}
	if !authAs(t, second, testClient2Name, testClient2Secret) {
		t.Error("edge-02 was refused on its own listener")
	}
}

// TestManagedServeAnotherClientsSecretRefused: a secret is bound to its
// client's name, so one client's valid secret under another client's name is
// refused. The control is the same secret under its own name, admitted.
func TestManagedServeAnotherClientsSecretRefused(t *testing.T) {
	_, addr := startTestManagedServer(t)

	if authAs(t, addr, testClient2Name, testClientSecret) {
		t.Error("edge-01's secret authenticated as edge-02")
	}
	if !authAs(t, addr, testClientName, testClientSecret) {
		t.Error("edge-01's secret was refused under its own name")
	}
}

// VALIDATES: fleet-1 AC-16 -- handshake slots are released immediately after
// authentication, so far more than managedMaxHandshakes (129) authenticated
// sessions coexist simultaneously.
func TestHandshakeSlotReleasedAfterAuth(t *testing.T) {
	const count = 129
	clients := make(map[string]string, count)
	for i := range count {
		clients[fmt.Sprintf("edge-%03d", i)] = fmt.Sprintf("edge-%03d-secret-at-least-32-chars", i)
	}
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:  newTestCA(t),
		Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: clients}},
		ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)
	addr := srv.Addrs()[0].String()

	conns := make([]*rpc.MuxConn, 0, count)
	for i := range count {
		name := fmt.Sprintf("edge-%03d", i)
		conns = append(conns, dialTestClient(t, addr, name, clients[name]))
	}
	require.Eventually(t, func() bool {
		return len(srv.connectedClients()) == count
	}, 5*time.Second, 20*time.Millisecond)
	for _, mc := range conns {
		_ = mc.Close()
	}
}

// VALIDATES: fleet-1 AC-16 and AC-27 -- holding managedMaxHandshakes (32)
// unauthenticated connections saturates the handshake cap (recorded in doctor),
// and freeing one slot lets a declared client authenticate.
func TestHandshakeCapHoldsUnauthenticated(t *testing.T) {
	srv, addr := startTestManagedServer(t)

	// Open 32 unauthenticated TCP connections that never send a TLS ClientHello.
	held := make([]net.Conn, 0, managedMaxHandshakes)
	t.Cleanup(func() {
		for _, c := range held {
			_ = c.Close()
		}
	})
	for range managedMaxHandshakes {
		c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(t.Context(), "tcp", addr)
		require.NoError(t, err)
		held = append(held, c)
	}
	require.Eventually(t, func() bool {
		return srv.handshakes.Held() == managedMaxHandshakes
	}, 2*time.Second, 10*time.Millisecond)

	// 33rd connection hits the saturated handshake cap and waits until a slot frees.
	done := make(chan struct{})
	go func() {
		defer close(done)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		_ = fetch(t, mc, "")
	}()

	require.Eventually(t, func() bool {
		return srv.doctor.snapshotAt(srv.now()).HandshakeSaturation != nil
	}, 2*time.Second, 10*time.Millisecond)
	sat := srv.doctor.snapshotAt(srv.now()).HandshakeSaturation
	require.NotNil(t, sat)
	require.GreaterOrEqual(t, sat.Count, 1)
	require.Contains(t, sat.Holders, "127.0.0.1")

	// Free one unauthenticated slot: the waiting declared client authenticates promptly.
	require.NoError(t, held[0].Close())
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("declared client did not authenticate after a handshake slot freed")
	}
}

// VALIDATES: fleet-1 AC-17 -- a config-held upload carrying exactly
// fleet.HeldConfigMax raw bytes is accepted and stored through the bounded hub reader.
func TestManagedReadMaxAcceptsLargestHeld(t *testing.T) {
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:  newTestCA(t),
		Store:      store,
		Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}}},
		ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)

	mc := dialTestClient(t, srv.Addrs()[0].String(), testClientName, testClientSecret)

	// Build a valid YANG config of exact length fleet.HeldConfigMax (padded with whitespace).
	raw := []byte(strings.Repeat(" ", fleet.HeldConfigMax))
	require.Equal(t, fleet.HeldConfigMax, len(raw))

	_, err = mc.CallRPC(t.Context(), fleet.VerbConfigHeld, fleet.ConfigHeld{
		Version: fleet.VersionHash(raw),
		Config:  base64.StdEncoding.EncodeToString(raw),
	})
	require.NoError(t, err)
	rec, ok, err := ReadHeldRecord(store, testClientName)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, fleet.VersionHash(raw), rec.Version())
}

// VALIDATES: fleet-1 AC-18 -- a wire line one byte over managedReadMax closes
// that client's connection, records ManagedRejectOversize under
// doctor-managed-client-rejected, and keeps serving other clients.
func TestManagedReadMaxClosesOversize(t *testing.T) {
	srv, addr := startTestManagedServer(t)

	healthy := dialTestClient(t, addr, testClient2Name, testClient2Secret)
	_ = fetch(t, healthy, "")
	waitForConnected(t, srv, testClient2Name, true)

	// Authenticate edge-01 on a raw TLS conn so we can write a line of managedReadMax+1 bytes.
	dialer := &tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13}} //nolint:gosec // test
	conn, err := dialer.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, sendAuthFrame(conn, testClientSecret, testClientName))
	waitForConnected(t, srv, testClientName, true)

	oversize := make([]byte, managedReadMax+2)
	for i := range managedReadMax + 1 {
		oversize[i] = 'x'
	}
	oversize[managedReadMax+1] = '\n'
	_, _ = conn.Write(oversize)

	require.Eventually(t, func() bool {
		for _, r := range srv.doctor.snapshot().Rejected {
			if r.Client == testClientName && r.Cause == ManagedRejectOversize {
				return true
			}
		}
		return false
	}, 3*time.Second, 10*time.Millisecond)
	waitForConnected(t, srv, testClientName, false)

	// Other connected client keeps working.
	_, err = healthy.CallRPC(t.Context(), fleet.VerbPing, struct{}{})
	require.NoError(t, err)
}

func sendAuthFrame(conn net.Conn, token, name string) error {
	line := fmt.Sprintf("#0 auth {\"token\":%q,\"name\":%q}\n", token, name)
	if _, err := conn.Write([]byte(line)); err != nil {
		return err
	}
	buf := make([]byte, 256)
	_, err := conn.Read(buf)
	return err
}

func captureManagedWarnLogs(t *testing.T) *lockedWarnBuffer {
	t.Helper()
	buf := &lockedWarnBuffer{}
	orig := managedLogger
	captured := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	managedLogger = func() *slog.Logger { return captured }
	t.Cleanup(func() { managedLogger = orig })
	return buf
}

// TestManagedConfigFetchSendFailureLogsWarnWithDoctorCode verifies that a live
// config-fetch SendResult failure logs at WARN with
// CodeDoctorManagedConfigFetchUndelivered and raises a report-bus event naming
// the client, why, and fix without leaking any client secret, while a closed
// client connection or stopping hub stays silent.
//
// VALIDATES: AC-2 and AC-3 for ManagedServer.handleRequest config-fetch replies.
// PREVENTS: a failed config-fetch reply to a live managed client dropping below
// WARN, leaking the client's authentication secret, or warning on normal close.
func TestManagedConfigFetchSendFailureLogsWarnWithDoctorCode(t *testing.T) {
	const writeCause = "write deadline exceeded"

	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	logs := captureManagedWarnLogs(t)

	t.Run("live config-fetch SendResult failure warns and raises doctor code without leaking secret", func(t *testing.T) {
		report.ResetForTest()
		logs.Reset()

		srv, _ := startTestManagedServer(t)
		clientEnd, serverEnd := net.Pipe()
		t.Cleanup(func() {
			_ = clientEnd.Close()
			_ = serverEnd.Close()
		})
		wrapped := &failingWriteConn{Conn: serverEnd, writeErr: errors.New(writeCause)}
		mc := rpc.NewMuxConn(rpc.NewConn(wrapped, wrapped))
		t.Cleanup(func() { _ = mc.Close() })
		require.NoError(t, srv.admitOnListener(testClientName, netip.MustParseAddr("127.0.0.1"), mc, nil, testClientSecret))

		srv.handleRequest(testClientName, mc, &rpc.Request{
			ID:     7,
			Method: fleet.VerbConfigFetch,
		}, &managedSession{})

		gotLog := logs.String()
		require.Contains(t, gotLog, "level=WARN", "live config-fetch send failure must log at WARN")
		require.Contains(t, gotLog, "code="+CodeDoctorManagedConfigFetchUndelivered)
		require.Contains(t, gotLog, testClientName)
		require.Contains(t, gotLog, writeCause)
		require.NotContains(t, gotLog, testClientSecret, "WARN log must never leak the managed client secret")

		events := reportIssuesByCode(CodeDoctorManagedConfigFetchUndelivered)
		require.Len(t, events, 1, "live config-fetch send failure must raise one report-bus event")
		require.Equal(t, testClientName, events[0].Subject)
		require.Contains(t, events[0].Message, testClientName)
		require.Contains(t, events[0].Message, writeCause)
		require.NotEmpty(t, events[0].Fix)
		require.NotContains(t, events[0].Message, testClientSecret, "report message must never leak the client secret")
		require.NotContains(t, events[0].Fix, testClientSecret, "report fix must never leak the client secret")
	})

	t.Run("closed client connection stays silent", func(t *testing.T) {
		report.ResetForTest()
		logs.Reset()

		srv, _ := startTestManagedServer(t)
		clientEnd, serverEnd := net.Pipe()
		mc := rpc.NewMuxConn(rpc.NewConn(serverEnd, serverEnd))
		require.NoError(t, srv.admitOnListener(testClientName, netip.MustParseAddr("127.0.0.1"), mc, nil, testClientSecret))
		_ = clientEnd.Close()
		_ = mc.Close()
		select {
		case <-mc.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("closed MuxConn did not finish")
		}

		srv.handleRequest(testClientName, mc, &rpc.Request{
			ID:     8,
			Method: fleet.VerbConfigFetch,
		}, &managedSession{})

		require.Empty(t, logs.String(), "closed managed client must not emit a WARN log")
		require.Empty(t, reportIssuesByCode(CodeDoctorManagedConfigFetchUndelivered),
			"closed managed client must not raise a report event")
	})

	t.Run("stopping hub stays silent", func(t *testing.T) {
		report.ResetForTest()
		logs.Reset()

		srv, _ := startTestManagedServer(t)
		clientEnd, serverEnd := net.Pipe()
		t.Cleanup(func() {
			_ = clientEnd.Close()
			_ = serverEnd.Close()
		})
		wrapped := &failingWriteConn{Conn: serverEnd, writeErr: errors.New(writeCause)}
		mc := rpc.NewMuxConn(rpc.NewConn(wrapped, wrapped))
		t.Cleanup(func() { _ = mc.Close() })
		require.NoError(t, srv.admitOnListener(testClientName, netip.MustParseAddr("127.0.0.1"), mc, nil, testClientSecret))
		srv.cancel()

		srv.handleRequest(testClientName, mc, &rpc.Request{
			ID:     9,
			Method: fleet.VerbConfigFetch,
		}, &managedSession{})

		require.Empty(t, logs.String(), "stopping hub must not emit a WARN log")
		require.Empty(t, reportIssuesByCode(CodeDoctorManagedConfigFetchUndelivered),
			"stopping hub must not raise a report event")
	})
}

func TestSampleReportReleasesServerLock(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clk := newReportTestClock(t0)
	cfg := plugin.DefaultHubHistoryConfig()
	cfg.IntervalSeconds = 60
	srv, addr := startHistoryTestServer(t, storage.CreateMemory(), clk, cfg, map[string]string{
		testClientName: testClientSecret,
	}, nil)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	fetch(t, mc, "")
	srv.mu.Lock()
	serverMC := srv.devices[testClientName].conn
	srv.mu.Unlock()

	// Hold history store lock while recordSampleReport waits between Step 2 and Step 3.
	atStep2 := make(chan struct{})
	proceedStep3 := make(chan struct{})
	var step2Once sync.Once
	srv.beforeSampleIngest = func(name string) {
		if name == testClientName {
			step2Once.Do(func() {
				close(atStep2)
				<-proceedStep3
			})
		}
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.recordSampleReport(testClientName, serverMC, wiringCPUSampleReport(t0, 21))
	}()

	select {
	case <-atStep2:
	case err := <-errCh:
		t.Fatalf("recordSampleReport exited early before Step 2 hook: %v", err)
	}
	// Take history store lock, then release the sample to enter Step 3 where it waits on history.mu.
	srv.history.mu.Lock()
	close(proceedStep3)

	// Server lock must NOT be held while the sample waits for history.mu.
	srvLockDone := make(chan struct{})
	go func() {
		func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
		}()
		close(srvLockDone)
	}()
	<-srvLockDone
	srv.history.mu.Unlock()
	require.NoError(t, <-errCh)

	// Two samples of one session are stored in order.
	clk.Advance(time.Minute)
	srv.beforeSampleIngest = nil
	require.NoError(t, srv.recordSampleReport(testClientName, serverMC, wiringCPUSampleReport(clk.Now(), 42)))

	rows, err := srv.HistorySeries(allowAllFleetScope(), HistorySeriesQuery{
		Device: testClientName,
		Figure: fleet.FigureCPUUsed,
		From:   t0,
		Until:  t0.Add(2 * time.Minute),
	})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.NotNil(t, rows[0].Value)
	require.NotNil(t, rows[1].Value)
	require.Equal(t, 21.0, *rows[0].Value)
	require.Equal(t, 42.0, *rows[1].Value)
}

func TestSampleReportDuringDeletion(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	store := storage.CreateMemory()
	histCfg := plugin.DefaultHubHistoryConfig()
	histCfg.IntervalSeconds = 60
	srv := startAlarmWiringTestServer(t, store, clk, histCfg, alarmWiringTestConfig(), map[string]string{
		testClientName: testClientSecret,
	})
	mc := &rpc.MuxConn{}
	require.NoError(t, srv.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))

	forget := func() {
		srv.observeDeviceRecord(deviceRecordKey(testClientName), true)
	}

	// 1. Deleted before sample starts: accepted sample opens fresh history cleanly.
	clk.Add(time.Minute)
	require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 30)))
	forget()
	require.False(t, srv.history.HasDevice(testClientName))
	openPage, pageErr := srv.alarms.QueryOpen(allowAllFleetScope(), AlarmListQuery{})
	require.NoError(t, pageErr)
	require.Empty(t, openPage.Alarms)

	// Reconnect after forget and sustain CPU > 80% for 120s to open ResourceHigh.
	srv.disconnectDevice(testClientName, mc)
	require.NoError(t, srv.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))
	for range 3 {
		clk.Add(time.Minute)
		require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 96)))
	}
	require.True(t, srv.history.HasDevice(testClientName))
	openPage, pageErr = srv.alarms.QueryOpen(allowAllFleetScope(), AlarmListQuery{})
	require.NoError(t, pageErr)
	_, openBefore := findOpenAlarm(openPage.Alarms, AlarmKindResourceHigh, testClientName, "cpu")
	require.True(t, openBefore)
	forget()

	// 2. Deleted while waiting between Step 2 (server check) and Step 3 (store ingest).
	srv.disconnectDevice(testClientName, mc)
	require.NoError(t, srv.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))
	for range 2 {
		clk.Add(time.Minute)
		require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 95)))
	}
	var deletedBeforeIngest sync.Once
	srv.beforeSampleIngest = func(name string) {
		deletedBeforeIngest.Do(forget)
	}
	clk.Add(time.Minute)
	err := srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 97))
	require.Error(t, err)
	require.False(t, srv.history.HasDevice(testClientName))
	openPage, pageErr = srv.alarms.QueryOpen(allowAllFleetScope(), AlarmListQuery{})
	require.NoError(t, pageErr)
	require.Empty(t, openPage.Alarms)
	srv.beforeSampleIngest = nil

	// 3. Deleted after Step 3 (store ingest) and before Step 4 (alarm check).
	srv.disconnectDevice(testClientName, mc)
	require.NoError(t, srv.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))
	for range 2 {
		clk.Add(time.Minute)
		require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 95)))
	}
	var deletedAfterIngest sync.Once
	srv.afterSampleIngest = func(name string) {
		deletedAfterIngest.Do(forget)
	}
	clk.Add(time.Minute)
	require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 98)))
	require.False(t, srv.history.HasDevice(testClientName))
	openPage, pageErr = srv.alarms.QueryOpen(allowAllFleetScope(), AlarmListQuery{})
	require.NoError(t, pageErr)
	require.Empty(t, openPage.Alarms)
	srv.afterSampleIngest = nil

	// Next sample starts a new history cleanly.
	clk.Add(time.Minute)
	require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 15)))
	require.True(t, srv.history.HasDevice(testClientName))
	latest, err := srv.HistoryLatest(allowAllFleetScope(), HistoryLatestFilter{Device: testClientName})
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, 15.0, latest[0].Figures[fleet.FigureCPUUsed])
}

func TestSampleReportUndeclaredMeanwhile(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	histCfg := plugin.DefaultHubHistoryConfig()
	histCfg.IntervalSeconds = 60
	srv := startAlarmWiringTestServer(t, storage.CreateMemory(), clk, histCfg, alarmWiringTestConfig(), map[string]string{
		testClientName: testClientSecret,
	})
	mc := &rpc.MuxConn{}
	require.NoError(t, srv.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))

	// Prime 2 high-CPU samples so a 3rd high-CPU sample 60s later would open ResourceHigh if still declared.
	for range 2 {
		clk.Add(time.Minute)
		require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 95)))
	}

	var once sync.Once
	srv.beforeSampleIngest = func(name string) {
		once.Do(func() {
			srv.mu.Lock()
			if d := srv.devices[name]; d != nil {
				d.declared = false
			}
			srv.mu.Unlock()
		})
	}
	clk.Add(time.Minute)
	require.NoError(t, srv.recordSampleReport(testClientName, mc, wiringCPUSampleReport(clk.Now(), 99)))
	require.True(t, srv.history.HasDevice(testClientName))
	openPage, pageErr := srv.alarms.QueryOpen(allowAllFleetScope(), AlarmListQuery{})
	require.NoError(t, pageErr)
	require.Empty(t, openPage.Alarms)
}

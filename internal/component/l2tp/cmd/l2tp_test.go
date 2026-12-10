package cmd

import (
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config"
	l2tppkg "github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// fakeService is a minimal l2tppkg.Service for unit-testing handlers
// without a live subsystem. Every method returns the field values the
// test populated.
type fakeService struct {
	snapshot             l2tppkg.Snapshot
	listeners            []l2tppkg.ListenerSnapshot
	config               l2tppkg.ConfigSnapshot
	lookupTunnel         func(uint16) (l2tppkg.TunnelSnapshot, bool)
	lookupSession        func(uint16) (l2tppkg.SessionSnapshot, bool)
	teardownTunnelErr    error
	teardownAllTunnelsN  int
	teardownAllSessionsN int
	outgoingCall         func(remote, called string) (l2tppkg.OutgoingCallResult, error)
	tunnelFSMHistory     func(uint16) []l2tppkg.FSMTransition
	loginSamples         func(string) []l2tppkg.CQMBucket
	loginSummaries       []l2tppkg.LoginSummary
	reliableStats        func(uint16) *l2tppkg.ReliableStats
}

func (f *fakeService) Snapshot() l2tppkg.Snapshot              { return f.snapshot }
func (f *fakeService) Listeners() []l2tppkg.ListenerSnapshot   { return f.listeners }
func (f *fakeService) EffectiveConfig() l2tppkg.ConfigSnapshot { return f.config }
func (f *fakeService) CaptureSession(l2tppkg.SessionSelector) (l2tppkg.CapturedSession, error) {
	return nil, l2tppkg.ErrSessionNotFound
}
func (f *fakeService) TeardownTunnel(_ uint16) error { return f.teardownTunnelErr }
func (f *fakeService) TeardownAllTunnels() int       { return f.teardownAllTunnelsN }
func (f *fakeService) TeardownAllSessions() int      { return f.teardownAllSessionsN }
func (f *fakeService) LookupTunnel(id uint16) (l2tppkg.TunnelSnapshot, bool) {
	if f.lookupTunnel != nil {
		return f.lookupTunnel(id)
	}
	return l2tppkg.TunnelSnapshot{}, false
}
func (f *fakeService) LookupSession(id uint16) (l2tppkg.SessionSnapshot, bool) {
	if f.lookupSession != nil {
		return f.lookupSession(id)
	}
	return l2tppkg.SessionSnapshot{}, false
}
func (f *fakeService) SessionEvents(_ subscriberid.L2TPBirth) []l2tppkg.ObserverEvent { return nil }
func (f *fakeService) LoginSamples(login string) []l2tppkg.CQMBucket {
	if f.loginSamples != nil {
		return f.loginSamples(login)
	}
	return nil
}
func (f *fakeService) SessionSummaries() []l2tppkg.SessionSummary { return nil }
func (f *fakeService) LoginSummaries() []l2tppkg.LoginSummary     { return f.loginSummaries }
func (f *fakeService) EchoState(_ string) *l2tppkg.LoginEchoState { return nil }
func (f *fakeService) ReliableStats(id uint16) *l2tppkg.ReliableStats {
	if f.reliableStats != nil {
		return f.reliableStats(id)
	}
	return nil
}
func (f *fakeService) TunnelFSMHistory(id uint16) []l2tppkg.FSMTransition {
	if f.tunnelFSMHistory != nil {
		return f.tunnelFSMHistory(id)
	}
	return nil
}
func (f *fakeService) SessionFSMHistory(_ uint16) []l2tppkg.FSMTransition               { return nil }
func (f *fakeService) CaptureSnapshot(_ int, _ uint16, _ string) []l2tppkg.CaptureEntry { return nil }
func (f *fakeService) EnableRawCapture()                                                {}
func (f *fakeService) DisableRawCapture()                                               {}
func (f *fakeService) RawCaptureSnapshot(_ int) []l2tppkg.RawCaptureEntry               { return nil }
func (f *fakeService) RecordDisconnect(_ uint16, _, _ string, _ uint32)                 {}
func (f *fakeService) PlaceOutgoingCall(remote, called string) (l2tppkg.OutgoingCallResult, error) {
	if f.outgoingCall != nil {
		return f.outgoingCall(remote, called)
	}
	return l2tppkg.OutgoingCallResult{Remote: remote, Called: called}, nil
}

// publishFake wires fake into the service locator and returns a
// deferred unpublish.
func publishFake(t *testing.T, svc l2tppkg.Service) {
	t.Helper()
	l2tppkg.PublishService(svc)
	t.Cleanup(func() { l2tppkg.PublishService(nil) })
}

// responseString marshals Response.Data to a JSON string for assertion.
func responseString(t *testing.T, r *plugin.Response) string {
	t.Helper()
	require.NotNil(t, r.Data, "expected non-nil Response.Data")
	b, err := json.Marshal(r.Data)
	require.NoError(t, err, "marshal Response.Data")
	return string(b)
}

// VALIDATES: AC-6 summary handler returns JSON with aggregate counts.
func TestHandleSummaryReturnsAggregate(t *testing.T) {
	snap := l2tppkg.Snapshot{
		TunnelCount:  3,
		SessionCount: 7,
		CapturedAt:   time.Unix(1700000000, 0).UTC(),
	}
	publishFake(t, &fakeService{
		snapshot:  snap,
		listeners: []l2tppkg.ListenerSnapshot{{Addr: netip.MustParseAddrPort("0.0.0.0:1701")}},
	})

	resp, err := handleSummary(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, float64(3), got["tunnel-count"])
	require.Equal(t, float64(7), got["session-count"])
	require.Equal(t, float64(1), got["listener-count"])
}

// VALIDATES: handlers return StatusError + "subsystem not running"
// when no Service has been published.
func TestHandlerSubsystemDownReturnsStatusError(t *testing.T) {
	// Nothing published. LookupService returns nil.
	l2tppkg.PublishService(nil)

	resp, err := handleSummary(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "not running")
}

// limitIDArgs builds ValidatedArgs carrying a `| limit id <id>` pipe operation
// beside optional read qualifiers.
func limitIDArgs(id string, tokens ...string) command.ValidatedArgs {
	return commandtest.Args(tokens...).WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyID, id}},
	})
}

// VALIDATES: AC-8 handler returns detail JSON for a known tunnel.
func TestHandleTunnelReturnsDetail(t *testing.T) {
	publishFake(t, &fakeService{
		lookupTunnel: func(tid uint16) (l2tppkg.TunnelSnapshot, bool) {
			if tid == 100 {
				return l2tppkg.TunnelSnapshot{
					LocalTID:     100,
					RemoteTID:    200,
					PeerAddr:     netip.MustParseAddrPort("10.0.0.1:1701"),
					State:        "established",
					PeerFraming:  0x00000003,
					PeerHostName: "peer.example.net",
				}, true
			}
			return l2tppkg.TunnelSnapshot{}, false
		},
	})

	resp, err := handleTunnel(nil, limitIDArgs("100"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, float64(100), got["local-tid"])
	require.Equal(t, "peer.example.net", got["peer-hostname"])
	require.Equal(t, "async+sync", got["peer-framing"])
}

// VALIDATES: AC-18 unknown tunnel ID returns a StatusError naming the ID.
func TestHandleTunnelUnknownIDErrors(t *testing.T) {
	publishFake(t, &fakeService{})

	resp, err := handleTunnel(nil, limitIDArgs("999"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "999")
}

// VALIDATES: Positional arg parser rejects missing and zero IDs.
func TestParseIDArgRejectsInvalid(t *testing.T) {
	_, err := parseIDArg(nil, "tunnel-id")
	require.Error(t, err)
	require.Contains(t, err.Error(), "missing tunnel-id")

	_, err = parseIDArg([]string{"0"}, "session-id")
	require.Error(t, err)
	require.Contains(t, err.Error(), "reserved by RFC 2661")

	_, err = parseIDArg([]string{"abc"}, "tunnel-id")
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid tunnel-id")

	n, err := parseIDArg([]string{"-v", "42"}, "tunnel-id")
	require.NoError(t, err)
	require.Equal(t, uint16(42), n)
}

// VALIDATES: AC-14 tunnel teardown returns a JSON status on success.
func TestHandleTunnelTeardownSuccess(t *testing.T) {
	publishFake(t, &fakeService{})

	resp, err := handleTunnelTeardown(nil, commandtest.Args("42"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, "tunnel-teardown", got["action"])
	require.Equal(t, float64(42), got["tunnel-id"])
}

// VALIDATES: Teardown of unknown tunnel surfaces the wrapped error.
func TestHandleTunnelTeardownUnknownID(t *testing.T) {
	publishFake(t, &fakeService{
		teardownTunnelErr: errors.New("l2tp: tunnel not found: local-tid=999"),
	})

	resp, err := handleTunnelTeardown(nil, commandtest.Args("999"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "tunnel not found")
}

// VALIDATES: AC-15 tunnel teardown-all reports the count.
func TestHandleTunnelTeardownAllReportsCount(t *testing.T) {
	publishFake(t, &fakeService{teardownAllTunnelsN: 5})

	resp, err := handleTunnelTeardownAll(nil, commandtest.Args())
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, float64(5), got["tunnels-cleared"])
}

// VALIDATES: AC-13 config handler redacts the shared secret.
func TestHandleConfigRedactsSecret(t *testing.T) {
	publishFake(t, &fakeService{
		config: l2tppkg.ConfigSnapshot{
			Enabled:       true,
			AuthMethod:    "chap-md5",
			AllowNoAuth:   false,
			HelloInterval: 60 * time.Second,
			SharedSecret:  "<set>",
			ListenAddrs:   []netip.AddrPort{netip.MustParseAddrPort("0.0.0.0:1701")},
		},
	})

	resp, err := handleConfig(nil, commandtest.Args())
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, "<set>", got["shared-secret"])
	require.Equal(t, "chap-md5", got["auth-method"])
	require.Equal(t, false, got["allow-no-auth"])
	require.Equal(t, float64(60), got["hello-interval"])
}

// TestConfigJSONMRUAndAllowList reads the real subsystem's effective parameters
// through the command handler, including absent-leaf defaults and written order.
func TestConfigJSONMRUAndAllowList(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		mru    float64
		method string
		allow  []any
	}{
		{"default CHAP", "", 1500, "chap-md5", []any{"chap-md5"}},
		{"default MSCHAP", "auth-method ms-chap-v2;", 1500, "ms-chap-v2", []any{"ms-chap-v2"}},
		{"default PAP", "auth-method pap;", 1500, "pap", []any{"chap-md5", "pap"}},
		{"no auth", "auth-method none; allow-no-auth true;", 1500, "none", []any{}},
		{"explicit ordered policy", "mru 1492; auth-method pap; authentication { allow [ pap ms-chap-v2 chap-md5 ]; }",
			1492, "pap", []any{"pap", "ms-chap-v2", "chap-md5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded, err := config.LoadConfig("l2tp { enabled true; "+tc.body+" }", "policy.conf", nil)
			if err != nil {
				t.Fatal(err)
			}
			params, err := l2tppkg.ExtractParameters(loaded.Tree)
			if err != nil {
				t.Fatal(err)
			}
			publishFake(t, l2tppkg.NewSubsystem(&params))
			resp, err := handleConfig(nil, commandtest.Args())
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(responseString(t, resp)), &got); err != nil {
				t.Fatal(err)
			}
			if got["mru"] != tc.mru || got["auth-method"] != tc.method {
				t.Fatalf("effective config = %v, want MRU %v method %s", got, tc.mru, tc.method)
			}
			allow, ok := got["authentication-allow"].([]any)
			if !ok {
				t.Fatalf("effective allow list = %#v, want JSON array", got["authentication-allow"])
			}
			if len(allow) != len(tc.allow) {
				t.Fatalf("allow = %v, want %v", allow, tc.allow)
			}
			for i := range allow {
				if allow[i] != tc.allow[i] {
					t.Fatalf("allow = %v, want %v", allow, tc.allow)
				}
			}
		})
	}
}

// TestSessionJSONMRUAndAuthMethod checks detail and list command publication of
// measured values different from the configured policy, including unknown LCP.
func TestSessionJSONMRUAndAuthMethod(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mru    uint16
		method string
	}{
		{"negotiated PAP fallback", 1400, "pap"},
		{"negotiated CHAP", 1492, "chap-md5"},
		{"negotiated no-auth", 1500, "none"},
		{"not negotiated or LCP down", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss := l2tppkg.SessionSnapshot{LocalSID: 42, MRU: tc.mru, AuthMethod: tc.method}
			publishFake(t, &snapshotReadService{
				fakeService: &fakeService{
					config:   l2tppkg.ConfigSnapshot{MRU: 1492, AuthMethod: "chap-md5", AuthAllow: []string{"chap-md5", "pap"}},
					snapshot: l2tppkg.Snapshot{Tunnels: []l2tppkg.TunnelSnapshot{{Sessions: []l2tppkg.SessionSnapshot{ss}}}},
				},
				captured: cqmCommandCapture{snapshot: ss},
			})
			detail, err := handleSession(nil, limitIDArgs("42"))
			if err != nil {
				t.Fatal(err)
			}
			list, err := handleSessions(nil, commandtest.Args())
			if err != nil {
				t.Fatal(err)
			}
			var detailData map[string]any
			var listEnvelope struct {
				Sessions []map[string]any `json:"sessions"`
			}
			if err := json.Unmarshal([]byte(responseString(t, detail)), &detailData); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(responseString(t, list)), &listEnvelope); err != nil {
				t.Fatal(err)
			}
			if len(listEnvelope.Sessions) != 1 {
				t.Fatalf("session list = %v, want one session", listEnvelope.Sessions)
			}
			for _, got := range []map[string]any{detailData, listEnvelope.Sessions[0]} {
				if _, ok := got["mru"]; !ok {
					t.Fatal("session output omits mru")
				}
				if _, ok := got["auth-method"]; !ok {
					t.Fatal("session output omits auth-method")
				}
				if tc.mru == 0 {
					if got["mru"] != nil || got["auth-method"] != nil {
						t.Fatalf("unknown negotiation = %v, want null MRU/method", got)
					}
					continue
				}
				if got["mru"] != float64(tc.mru) || got["auth-method"] != tc.method {
					t.Fatalf("session output = %v, want measured MRU %d method %s", got, tc.mru, tc.method)
				}
			}
		})
	}
}

// TestSessionJSONInterfaceMTU checks that the session list and detail publish
// the pppN IP MTU as `mtu` beside the LCP `mru`, so a RADIUS Framed-MTU that
// lowered the interface (1400 under an MRU of 1500) is visible and distinct
// from the negotiated MRU, and that `mtu` is null before the network is up.
// Method: both handlers over a published snapshot per case.
func TestSessionJSONInterfaceMTU(t *testing.T) {
	for _, tc := range []struct {
		name string
		mtu  uint16
	}{
		{"Framed-MTU lowered the interface", 1400},
		{"interface at the LCP transmit limit", 1500},
		{"network lifetime not up", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss := l2tppkg.SessionSnapshot{LocalSID: 42, MRU: 1500, AuthMethod: "chap-md5", MTU: tc.mtu}
			publishFake(t, &snapshotReadService{
				fakeService: &fakeService{
					config:   l2tppkg.ConfigSnapshot{MRU: 1500, AuthMethod: "chap-md5", AuthAllow: []string{"chap-md5"}},
					snapshot: l2tppkg.Snapshot{Tunnels: []l2tppkg.TunnelSnapshot{{Sessions: []l2tppkg.SessionSnapshot{ss}}}},
				},
				captured: cqmCommandCapture{snapshot: ss},
			})
			detail, err := handleSession(nil, limitIDArgs("42"))
			if err != nil {
				t.Fatal(err)
			}
			list, err := handleSessions(nil, commandtest.Args())
			if err != nil {
				t.Fatal(err)
			}
			var detailData map[string]any
			var listEnvelope struct {
				Sessions []map[string]any `json:"sessions"`
			}
			if err := json.Unmarshal([]byte(responseString(t, detail)), &detailData); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(responseString(t, list)), &listEnvelope); err != nil {
				t.Fatal(err)
			}
			if len(listEnvelope.Sessions) != 1 {
				t.Fatalf("session list = %v, want one session", listEnvelope.Sessions)
			}
			for _, got := range []map[string]any{detailData, listEnvelope.Sessions[0]} {
				value, ok := got["mtu"]
				if !ok {
					t.Fatal("session output omits mtu")
				}
				if got["mru"] != float64(1500) {
					t.Fatalf("session output mru = %v, want the LCP value 1500 unchanged", got["mru"])
				}
				if tc.mtu == 0 {
					if value != nil {
						t.Fatalf("mtu = %v before the network is up, want null", value)
					}
					continue
				}
				if value != float64(tc.mtu) {
					t.Fatalf("mtu = %v, want %d", value, tc.mtu)
				}
			}
		})
	}
}

func TestParseKeywordArgs_ReasonAndCause(t *testing.T) {
	args := []string{"42", "reason", "maintenance", "window", "cause", "6"}
	actor, reason, cause, err := parseKeywordArgs(args)
	require.NoError(t, err)
	require.Equal(t, "", actor)
	require.Equal(t, "maintenance window", reason)
	require.Equal(t, uint32(6), cause)
}

func TestParseKeywordArgs_ReasonOnly(t *testing.T) {
	args := []string{"42", "reason", "scheduled"}
	actor, reason, cause, err := parseKeywordArgs(args)
	require.NoError(t, err)
	require.Equal(t, "", actor)
	require.Equal(t, "scheduled", reason)
	require.Equal(t, uint32(0), cause)
}

func TestParseKeywordArgs_Empty(t *testing.T) {
	args := []string{"42"}
	actor, reason, cause, err := parseKeywordArgs(args)
	require.NoError(t, err)
	require.Equal(t, "", actor)
	require.Equal(t, "", reason)
	require.Equal(t, uint32(0), cause)
}

func TestParseKeywordArgs_ActorReasonCause(t *testing.T) {
	args := []string{"42", "actor", "web", "reason", "maintenance", "cause", "6"}
	actor, reason, cause, err := parseKeywordArgs(args)
	require.NoError(t, err)
	require.Equal(t, "web", actor)
	require.Equal(t, "maintenance", reason)
	require.Equal(t, uint32(6), cause)
}

// outgoingCtx builds a CommandContext with the two typed selectors the
// outgoing-call grammar captures.
func outgoingCtx(remote, called string) *pluginserver.CommandContext {
	return &pluginserver.CommandContext{Selectors: map[string]string{"remote": remote, "called": called}}
}

// VALIDATES: AC-4 -- outgoing-call handler returns the established session
// identifiers on success.
func TestHandleOutgoingCall_Success(t *testing.T) {
	publishFake(t, &fakeService{
		outgoingCall: func(remote, called string) (l2tppkg.OutgoingCallResult, error) {
			require.Equal(t, "lns1", remote)
			require.Equal(t, "5551234", called)
			return l2tppkg.OutgoingCallResult{
				Remote: remote, Called: called, Established: true, LocalSID: 11, RemoteSID: 22,
			}, nil
		},
	})
	resp, err := handleOutgoingCall(outgoingCtx("lns1", "5551234"), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, true, got["established"])
	require.Equal(t, float64(11), got["local-sid"])
	require.Equal(t, float64(22), got["remote-sid"])
}

// VALIDATES: AC-4 -- a failed call surfaces StatusError plus the failure
// cause and RFC 2661 Result Code (tie-breaker loss / auth reject visibility).
func TestHandleOutgoingCall_FailureSurfacesResultCode(t *testing.T) {
	publishFake(t, &fakeService{
		outgoingCall: func(remote, called string) (l2tppkg.OutgoingCallResult, error) {
			return l2tppkg.OutgoingCallResult{Remote: remote, Called: called, ResultCode: 4},
				errors.New("tunnel authentication rejected")
		},
	})
	resp, err := handleOutgoingCall(outgoingCtx("lns1", "555"), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "failed")
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &got))
	require.Equal(t, false, got["established"])
	require.Equal(t, float64(4), got["result-code"])
}

// VALIDATES: AC-4 -- a missing selector is rejected with a clear error.
func TestHandleOutgoingCall_MissingArgs(t *testing.T) {
	publishFake(t, &fakeService{})
	resp, err := handleOutgoingCall(outgoingCtx("", "555"), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "remote")

	resp, err = handleOutgoingCall(outgoingCtx("lns1", ""), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "called")
}

// TestSessionJSONRelayRealmFields pins the AC-12 keys of spec-home-cpe-14.
//
// VALIDATES: a realm-relayed LAC session carries relay-realm, relay-remote,
// proxy-lcp-sent and proxy-auth-sent, plus proxy-auth-reason when proxy
// authentication was not sent; a session with no realm relay (a Service-Name
// relay or a local session) carries none of these keys.
func TestSessionJSONRelayRealmFields(t *testing.T) {
	relayKeys := []string{"relay-realm", "relay-remote", "proxy-lcp-sent", "proxy-auth-sent", "proxy-auth-reason"}

	chap := sessionJSON(&l2tppkg.SessionSnapshot{RealmRelay: &l2tppkg.RealmRelaySnapshot{
		Realm: "example.net", Remote: "lns-a", ProxyLCPSent: true, ProxyAuthSent: true,
	}}, true)
	require.Equal(t, "example.net", chap["relay-realm"])
	require.Equal(t, "lns-a", chap["relay-remote"])
	require.Equal(t, true, chap["proxy-lcp-sent"])
	require.Equal(t, true, chap["proxy-auth-sent"])
	require.NotContains(t, chap, "proxy-auth-reason")

	pap := sessionJSON(&l2tppkg.SessionSnapshot{RealmRelay: &l2tppkg.RealmRelaySnapshot{
		Realm: "example.net", Remote: "lns-a", ProxyLCPSent: true, ProxyAuthReason: "no-shared-secret",
	}}, true)
	require.Equal(t, false, pap["proxy-auth-sent"])
	require.Equal(t, "no-shared-secret", pap["proxy-auth-reason"])

	for _, detail := range []bool{false, true} {
		plain := sessionJSON(&l2tppkg.SessionSnapshot{}, detail)
		for _, k := range relayKeys {
			require.NotContains(t, plain, k)
		}
	}
}

// TestSessionJSONProxyLCPOutcome proves `show l2tp session | limit id <id>` carries
// the `proxy-lcp` key: the snapshot's accepted, renegotiated or none, and null
// before LCP first opened.
//
// VALIDATES: spec-home-cpe-15 AC-6 (rendering; the reactor side is
// TestHandleLCPUpRecordsProxyLCPOutcome).
func TestSessionJSONProxyLCPOutcome(t *testing.T) {
	for _, want := range []string{"accepted", "renegotiated", "none"} {
		for _, detail := range []bool{false, true} {
			m := sessionJSON(&l2tppkg.SessionSnapshot{MRU: 1500, ProxyLCP: want}, detail)
			require.Equal(t, want, m["proxy-lcp"], "detail=%v", detail)
		}
	}
	m := sessionJSON(&l2tppkg.SessionSnapshot{}, true)
	v, ok := m["proxy-lcp"]
	require.True(t, ok, "proxy-lcp key present before LCP opens")
	require.Nil(t, v, "proxy-lcp is null before LCP opens")
}

// TestClassKDisplayCommandsLimitByKey proves the five converted L2TP display
// commands declare `| limit id <id>` without leaking onto child or action
// commands, enforce bare/narrowed/retired rules, and format ambiguous read
// candidates using `| limit id`.
//
// VALIDATES: Class K nodes #2-#6 (`show l2tp tunnel`, `show l2tp tunnel history`,
// `show l2tp session`, `show l2tp session history`, `show l2tp session traffic`,
// `show l2tp observer`).
// PREVENTS: pipe filter leakage onto list or action commands, or silent
// acceptance of retired `id <n>` and bare `<n>` positional paths.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	converted := []string{
		cmdShowL2TPTunnel,
		cmdShowL2TPTunnelHistory,
		cmdShowL2TPSession,
		cmdShowL2TPSessionHistory,
		cmdShowL2TPSessionTraffic,
		cmdShowL2TPObserver,
		cmdShowL2TPReliable,
	}
	for _, path := range converted {
		filters := command.PipeFiltersForCommand(path)
		require.Len(t, filters, 1, "expected exactly one pipe filter on %s", path)
		require.Equal(t, pipeOpLimit, filters[0].Name, path)
		require.Equal(t, command.ArgText, filters[0].Argument, path)
		require.Equal(t, []string{limitKeyID}, filters[0].Keys, path)
	}

	l2tpRootFilters := command.PipeFiltersForCommand(cmdShowL2TP)
	require.Len(t, l2tpRootFilters, 1, "expected statistics pipe filter on show l2tp")
	require.Equal(t, pipeOpStatistics, l2tpRootFilters[0].Name)
	require.Equal(t, command.ArgNone, l2tpRootFilters[0].Argument)

	unconverted := []string{
		cmdShowL2TPTunnels,
		cmdShowL2TPSessions,
		cmdShowL2TPConfig,
		cmdShowL2TPListeners,
		"clear l2tp tunnel id",
		"clear l2tp session id",
		"request l2tp outgoing-call remote called",
	}
	for _, path := range unconverted {
		require.Empty(t, command.PipeFiltersForCommand(path), "unexpected pipe filter leaked onto %s", path)
	}

	t.Run("bare single-item commands refuse naming limit id fix", func(t *testing.T) {
		publishFake(t, &fakeService{})
		for _, tc := range []struct {
			name    string
			handler pluginserver.Handler
			wantFix string
		}{
			{name: "tunnel-history", handler: handleTunnelHistory, wantFix: fixShowL2TPTunnelHistory},
			{name: "session-history", handler: handleSessionHistory, wantFix: fixShowL2TPSessionHistory},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := tc.handler(nil, commandtest.Args())
				require.NoError(t, err)
				require.Equal(t, plugin.StatusError, resp.Status)
				require.Contains(t, resp.Error, "fix: "+tc.wantFix)
			})
		}
	})

	t.Run("retired path selectors are refused", func(t *testing.T) {
		publishFake(t, &fakeService{})
		for _, tc := range []struct {
			name    string
			handler pluginserver.Handler
			tokens  []string
		}{
			{name: "tunnel", handler: handleTunnel, tokens: []string{"id", "100"}},
			{name: "tunnel-history", handler: handleTunnelHistory, tokens: []string{"id", "100"}},
			{name: "tunnel-history-bare-id", handler: handleTunnelHistory, tokens: []string{"100"}},
			{name: "session", handler: handleSession, tokens: []string{"id", "7"}},
			{name: "session-history", handler: handleSessionHistory, tokens: []string{"id", "7"}},
			{name: "session-traffic", handler: handleSessionTraffic, tokens: []string{"id", "7"}},
			{name: "observer", handler: handleObserver, tokens: []string{"id", "7"}},
			{name: "observer-all", handler: handleObserver, tokens: []string{"all"}},
			{name: "statistics", handler: handleSummary, tokens: []string{"statistics"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := tc.handler(nil, commandtest.Args(tc.tokens...))
				require.NoError(t, err)
				require.Equal(t, plugin.StatusError, resp.Status)
			})
		}
	})

	t.Run("multiple limit id values are refused", func(t *testing.T) {
		publishFake(t, &fakeService{})
		multi := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "1"}},
			{Name: pipeOpLimit, Args: []string{limitKeyID, "2"}},
		})
		for _, handler := range []pluginserver.Handler{
			handleTunnel,
			handleTunnelHistory,
			handleSession,
			handleSessionHistory,
			handleSessionTraffic,
			handleObserver,
		} {
			resp, err := handler(nil, multi)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "multiple L2TP IDs")
		}
	})

	t.Run("ambiguous read candidate formats pipe limit while clear keeps path selector", func(t *testing.T) {
		birth, err := subscriberid.ParseL2TPBirth("l2tp-00000000000000000000000000001917")
		require.NoError(t, err)
		snap := &l2tppkg.SessionSnapshot{
			LocalSID:       7,
			TunnelLocalTID: 17,
			Listener:       netip.MustParseAddrPort("127.0.0.1:1917"),
			Birth:          birth,
		}
		require.Equal(t,
			"show l2tp session tunnel-id 17 listener 127.0.0.1:1917 expected-id l2tp-00000000000000000000000000001917 | limit id 7",
			sessionCandidateCommand("show", snap),
		)
		require.Equal(t,
			"clear l2tp session id 7 tunnel-id 17 listener 127.0.0.1:1917 expected-id l2tp-00000000000000000000000000001917",
			sessionCandidateCommand("clear", snap),
		)
	})

	t.Run("show l2tp statistics pipe and named list envelopes", func(t *testing.T) {
		publishFake(t, &fakeService{
			snapshot: l2tppkg.Snapshot{TunnelCount: 2, SessionCount: 5},
		})
		statsArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatistics}})
		resp, err := handleSummary(nil, statsArgs)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		var stats map[string]any
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &stats))
		require.Equal(t, float64(2), stats["tunnels-active"])
		require.Equal(t, float64(5), stats["sessions-active"])

		for _, tc := range []struct {
			key     string
			handler pluginserver.Handler
		}{
			{key: "tunnels", handler: handleTunnels},
			{key: "sessions", handler: handleSessions},
			{key: "listeners", handler: handleListeners},
		} {
			listResp, listErr := tc.handler(nil, commandtest.Args())
			require.NoError(t, listErr)
			require.Equal(t, plugin.StatusDone, listResp.Status)
			var env map[string]any
			require.NoError(t, json.Unmarshal([]byte(responseString(t, listResp)), &env))
			require.Contains(t, env, tc.key)
			_, isArray := env[tc.key].([]any)
			require.True(t, isArray, "%s envelope value must be a JSON array", tc.key)
		}
	})
}

// TestTunnelHistorySelectsByLimitID checks that `show l2tp tunnel history`
// reads its tunnel only from `| limit id <id>` and refuses a positional word.
//
// VALIDATES: the pipe selects the tunnel whose history is answered, inside the
// named `transitions` envelope, and a positional ID is refused with the pipe form.
// PREVENTS: the handler reading an undeclared positional argument as the tunnel ID.
func TestTunnelHistorySelectsByLimitID(t *testing.T) {
	stamp := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var asked []uint16
	publishFake(t, &fakeService{
		tunnelFSMHistory: func(id uint16) []l2tppkg.FSMTransition {
			asked = append(asked, id)
			if id != 42 {
				return nil
			}
			return []l2tppkg.FSMTransition{
				{Timestamp: stamp, From: "idle", To: "wait-ctl-reply", Trigger: "open"},
				{Timestamp: stamp.Add(time.Second), From: "wait-ctl-reply", To: "established", Trigger: "SCCCN"},
			}
		},
	})
	limitID := func(id string) command.ValidatedArgs {
		return commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, id}},
		})
	}

	t.Run("pipe selects the tunnel", func(t *testing.T) {
		asked = nil
		resp, err := handleTunnelHistory(nil, limitID("42"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		require.Equal(t, []uint16{42}, asked)
		var env struct {
			Transitions []map[string]any `json:"transitions"`
			Count       int              `json:"count"`
		}
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &env))
		require.Equal(t, 2, env.Count)
		require.Len(t, env.Transitions, 2)
		require.Equal(t, "idle", env.Transitions[0]["from"])
		require.Equal(t, "established", env.Transitions[1]["to"])
		require.Equal(t, "SCCCN", env.Transitions[1]["trigger"])
	})

	t.Run("unknown tunnel is refused naming the list command", func(t *testing.T) {
		resp, err := handleTunnelHistory(nil, limitID("43"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "no tunnel with local-tid=43")
		require.Contains(t, resp.Error, "fix: show l2tp tunnel")
	})

	t.Run("invalid ID is refused naming the pipe form", func(t *testing.T) {
		resp, err := handleTunnelHistory(nil, limitID("0"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "fix: "+fixShowL2TPTunnelHistory)
	})

	t.Run("positional ID is refused naming the pipe form", func(t *testing.T) {
		asked = nil
		resp, err := handleTunnelHistory(nil, commandtest.Args("42"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "unexpected positional arguments for show l2tp tunnel history")
		require.Contains(t, resp.Error, "fix: "+fixShowL2TPTunnelHistory)
		require.Empty(t, asked, "a refused positional ID must not reach the history lookup")
	})

	t.Run("positional ID beside the pipe is still refused", func(t *testing.T) {
		asked = nil
		args := commandtest.Args("42").WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
		})
		resp, err := handleTunnelHistory(nil, args)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "fix: "+fixShowL2TPTunnelHistory)
		require.Empty(t, asked)
	})
}

// limitArgs builds validated arguments carrying one `| limit <key> <value>` pipe.
func limitArgs(key, value string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{key, value}},
	})
}

// TestLineQualityCommandsDeclareLimitLogin checks the pipe registration of the
// login-keyed L2TP line-quality commands.
//
// VALIDATES: `show l2tp cqm` and `show l2tp echo` declare `| limit login <login>`.
// PREVENTS: the login selector reaching the handlers only as an undeclared token.
func TestLineQualityCommandsDeclareLimitLogin(t *testing.T) {
	for _, path := range []string{cmdShowL2TPCQM, cmdShowL2TPEcho} {
		filters := command.PipeFiltersForCommand(path)
		require.Len(t, filters, 1, "expected exactly one pipe filter on %s", path)
		require.Equal(t, pipeOpLimit, filters[0].Name, path)
		require.Equal(t, command.ArgText, filters[0].Argument, path)
		require.Equal(t, []string{limitKeyLogin}, filters[0].Keys, path)
	}
}

// TestCQMSelectsByLimitLogin checks that `show l2tp cqm` summarizes bare and
// reads one login only from `| limit login <login>`.
//
// VALIDATES: bare answers the `logins` envelope, the pipe answers the `buckets`
// envelope of the selected login, and positional words are refused with the pipe form.
// PREVENTS: the handler reading an undeclared positional argument as the login.
func TestCQMSelectsByLimitLogin(t *testing.T) {
	stamp := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var asked []string
	publishFake(t, &fakeService{
		loginSummaries: []l2tppkg.LoginSummary{{Login: "alice", BucketCount: 3, LastState: "established", EchoCount: 9}},
		loginSamples: func(login string) []l2tppkg.CQMBucket {
			asked = append(asked, login)
			if login != "alice" {
				return nil
			}
			return []l2tppkg.CQMBucket{{Start: stamp, EchoCount: 2, MinRTT: time.Millisecond, MaxRTT: 3 * time.Millisecond, SumRTT: 4 * time.Millisecond}}
		},
	})

	t.Run("bare summarizes every login", func(t *testing.T) {
		resp, err := handleCQM(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		var env struct {
			Logins []map[string]any `json:"logins"`
			Count  int              `json:"count"`
		}
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &env))
		require.Equal(t, 1, env.Count)
		require.Equal(t, "alice", env.Logins[0]["login"])
	})

	t.Run("pipe selects the login", func(t *testing.T) {
		asked = nil
		resp, err := handleCQM(nil, limitArgs(limitKeyLogin, "alice"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		require.Equal(t, []string{"alice"}, asked)
		var env struct {
			Login   string           `json:"login"`
			Buckets []map[string]any `json:"buckets"`
			Count   int              `json:"count"`
		}
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &env))
		require.Equal(t, "alice", env.Login)
		require.Equal(t, 1, env.Count)
		require.Equal(t, 2.0, env.Buckets[0]["avg-rtt-ms"])
	})

	t.Run("unknown login is refused", func(t *testing.T) {
		resp, err := handleCQM(nil, limitArgs(limitKeyLogin, "bob"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, `no CQM data for login "bob"`)
		require.Contains(t, resp.Error, "fix: "+cmdShowL2TPCQM)
	})

	for _, tokens := range [][]string{{"alice"}, {"summary"}, {"all"}} {
		t.Run("positional "+tokens[0]+" is refused naming the pipe form", func(t *testing.T) {
			asked = nil
			resp, err := handleCQM(nil, commandtest.Args(tokens...))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "unexpected positional arguments for show l2tp cqm")
			require.Contains(t, resp.Error, "fix: "+fixShowL2TPCQM)
			require.Empty(t, asked)
		})
	}

	t.Run("multiple logins are refused", func(t *testing.T) {
		multi := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyLogin, "alice"}},
			{Name: pipeOpLimit, Args: []string{limitKeyLogin, "bob"}},
		})
		resp, err := handleCQM(nil, multi)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "multiple L2TP logins")
	})
}

// TestEchoSelectsByLimitLogin checks that `show l2tp echo` reads its login
// only from `| limit login <login>`.
//
// VALIDATES: the pipe selects the login whose echo state is answered; a bare
// command, a positional login and an unknown login are refused with a fix.
// PREVENTS: the handler reading an undeclared positional argument as the login.
func TestEchoSelectsByLimitLogin(t *testing.T) {
	publishFake(t, &cqmEchoReadService{echo: l2tppkg.LoginEchoState{
		Login: "alice", LastRTT: 2 * time.Millisecond, BucketState: "established",
	}})

	t.Run("pipe selects the login", func(t *testing.T) {
		resp, err := handleEcho(nil, limitArgs(limitKeyLogin, "alice"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		var data map[string]any
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &data))
		require.Equal(t, "alice", data["login"])
		require.Equal(t, 2.0, data["last-rtt-ms"])
	})

	t.Run("unknown login is refused", func(t *testing.T) {
		resp, err := handleEcho(nil, limitArgs(limitKeyLogin, "bob"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, `no echo data for login "bob"`)
	})

	t.Run("bare is refused naming the pipe form", func(t *testing.T) {
		resp, err := handleEcho(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "fix: "+fixShowL2TPEcho)
	})

	t.Run("positional login is refused naming the pipe form", func(t *testing.T) {
		resp, err := handleEcho(nil, commandtest.Args("alice"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "unexpected positional arguments for show l2tp echo")
		require.Contains(t, resp.Error, "fix: "+fixShowL2TPEcho)
	})
}

// TestReliableSelectsByLimitID checks that `show l2tp reliable` reads its
// tunnel only from `| limit id <id>`.
//
// VALIDATES: the pipe selects the tunnel whose window is answered; a bare
// command, a positional ID, an invalid ID and an unknown tunnel are refused with a fix.
// PREVENTS: the handler reading an undeclared positional argument as the tunnel ID.
func TestReliableSelectsByLimitID(t *testing.T) {
	var asked []uint16
	publishFake(t, &fakeService{
		reliableStats: func(id uint16) *l2tppkg.ReliableStats {
			asked = append(asked, id)
			if id != 42 {
				return nil
			}
			return &l2tppkg.ReliableStats{NextSendSeq: 5, NextRecvSeq: 6, CWND: 4, PeerRWS: 8}
		},
	})

	t.Run("pipe selects the tunnel", func(t *testing.T) {
		asked = nil
		resp, err := handleReliable(nil, limitArgs(limitKeyID, "42"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		require.Equal(t, []uint16{42}, asked)
		var data map[string]any
		require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &data))
		require.Equal(t, float64(42), data["tunnel-id"])
		require.Equal(t, float64(5), data["ns"])
		require.Equal(t, float64(4), data["cwnd"])
	})

	t.Run("unknown tunnel is refused naming the list command", func(t *testing.T) {
		resp, err := handleReliable(nil, limitArgs(limitKeyID, "43"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "no tunnel with local-tid=43")
		require.Contains(t, resp.Error, "fix: show l2tp tunnel")
	})

	for _, tc := range []struct {
		name string
		args command.ValidatedArgs
	}{
		{name: "bare", args: commandtest.Args()},
		{name: "invalid ID", args: limitArgs(limitKeyID, "0")},
		{name: "positional ID", args: commandtest.Args("42")},
		{name: "positional ID beside the pipe", args: commandtest.Args("42").WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
		})},
	} {
		t.Run(tc.name+" is refused naming the pipe form", func(t *testing.T) {
			asked = nil
			resp, err := handleReliable(nil, tc.args)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "fix: "+fixShowL2TPReliable)
			require.Empty(t, asked)
		})
	}
}

// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- logins refused by the subscriber client
// Related: handler.go -- handle, doRADIUS, mschap2SuccessProblem

package l2tpauthradius

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/metrics"
)

// captureLogs sends the package log from level up to a buffer for the test. Read
// it only after the login it covers has answered.
func captureLogs(t *testing.T, level slog.Level) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := logger()
	loggerPtr.Store(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: level})))
	t.Cleanup(func() { loggerPtr.Store(previous) })
	return &logs
}

// authSentSeries reads ze_radius_auth_sent_total, which has no sample until a
// login is counted as sent.
func authSentSeries(t *testing.T) func() []string {
	t.Helper()
	return radiusSeries(t, "ze_radius_auth_sent_total")
}

// radiusSeries binds the RADIUS metrics to a new registry for the test. The
// function it answers reads the samples of name from a scrape.
func radiusSeries(t *testing.T, name string) func() []string {
	t.Helper()
	registry := metrics.NewPrometheusRegistry()
	previous := radiusMetricsPtr.Load()
	bindRADIUSMetrics(registry)
	t.Cleanup(func() { radiusMetricsPtr.Store(previous) })
	return func() []string {
		scrape := httptest.NewRecorder()
		registry.Handler().ServeHTTP(scrape, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		var samples []string
		for line := range strings.Lines(scrape.Body.String()) {
			if strings.HasPrefix(line, name+"{") {
				samples = append(samples, strings.TrimSpace(line))
			}
		}
		return samples
	}
}

// VALIDATES: a PAP password of 129 octets is refused at once with its own
// reason, no packet reaches the server, the sent counter does not move, and the
// password is not logged. A password of 128 octets, and a CHAP-MD5 response, are
// asked about and counted once.
// PREVENTS: the server judging the first 128 octets of a longer password, and a
// counter that claims a request nobody sent.
func TestSubscriberPasswordOverTheLimitIsRefusedUnsent(t *testing.T) {
	password := []byte(strings.Repeat("Secret-Pattern-!", 8) + "x")
	request := func(method ppp.AuthMethod, response []byte) ppp.EventAuthRequest {
		return ppp.EventAuthRequest{
			SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 81), TunnelID: 1, SessionID: 81,
			Method: method, Username: "alice", Challenge: make([]byte, 16), Response: response,
		}
	}

	t.Run("129 octets", func(t *testing.T) {
		logs := captureLogs(t, slog.LevelInfo)
		sent := authSentSeries(t)
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close() //nolint:errcheck // test cleanup
		address := conn.LocalAddr().String()
		client, err := radius.NewClient(radius.ClientConfig{
			Servers: []radius.Server{{Address: address, SharedKey: []byte("secret")}},
			Timeout: 2 * time.Second, Retries: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close() //nolint:errcheck // test cleanup
		a, resp := newRADIUSAuth(), newFakeResponder()
		a.swapClient(client, "test-nas", address, nil, "")

		// The answer is synchronous: Handled would mean a request goroutine runs.
		result := a.handle(request(ppp.AuthMethodPAP, password), resp.respond)
		if result.Handled {
			t.Fatal("a request was started for a password no request can carry")
		}
		if result.Accept {
			t.Fatal("the login was accepted")
		}
		if result.Message != longPasswordRefusal {
			t.Errorf("the subscriber was told %q, want %q", result.Message, longPasswordRefusal)
		}
		if err := conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if n, _, err := conn.ReadFromUDP(make([]byte, radius.MaxPacketLen)); err == nil {
			t.Errorf("the server received %d octets", n)
		}
		if samples := sent(); len(samples) != 0 {
			t.Errorf("a login that was not sent is counted: %v", samples)
		}
		if !strings.Contains(logs.String(), longPasswordRefusal) {
			t.Errorf("the refusal is not logged: %s", logs.String())
		}
		if strings.Contains(logs.String(), "Secret-Pattern") {
			t.Error("the password reached the log")
		}
	})

	for _, tc := range []struct {
		name     string
		method   ppp.AuthMethod
		response []byte
	}{
		{"128 octets", ppp.AuthMethodPAP, password[:radius.MaxUserPasswordLen]},
		{"chap-md5", ppp.AuthMethodCHAPMD5, make([]byte, 16)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := authSentSeries(t)
			a, resp, cleanup := setupAuth(t, []byte("secret"), radius.CodeAccessAccept)
			defer cleanup()
			if result := a.handle(request(tc.method, tc.response), resp.respond); !result.Handled {
				t.Fatalf("the login was answered without the server: %+v", result)
			}
			if call := resp.waitOne(t); !call.accept {
				t.Fatalf("the login was refused: %q", call.message)
			}
			if samples := sent(); len(samples) != 1 || !strings.HasSuffix(samples[0], "} 1") {
				t.Errorf("one login sent, counted as %v", samples)
			}
		})
	}
}

// VALIDATES: each check that leaves an MS-CHAPv2 login without an Authenticator
// Response names itself in the log line, and the subscriber text is true for
// all of them.
// PREVENTS: an operator told that the Accept has no MS-CHAP2-Success when it
// has one that Ze refuses.
func TestUnusableMSCHAP2SuccessNamesTheFailedCheck(t *testing.T) {
	const (
		ident  = 7
		digits = "0123456789ABCDEF0123456789ABCDEF01234567"
	)
	success := func(value []byte) radius.Attr {
		return buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success, value)
	}
	for _, tc := range []struct {
		name  string
		attrs []radius.Attr
		want  string
	}{
		{"none", nil, "carries no MS-CHAP2-Success"},
		{"no Ident", []radius.Attr{success(nil)}, "no Ident octet"},
		{"another exchange", []radius.Attr{success(mschap2SuccessAttr(ident+1, digits))}, "another MS-CHAPv2 exchange"},
		{"one digit more", []radius.Attr{success(mschap2SuccessAttr(ident, digits+"0"))}, "not 43 octets"},
		{"not hexadecimal", []radius.Attr{success(mschap2SuccessAttr(ident, "Z"+digits[1:]))}, "40 hexadecimal digits"},
		{"the one of this exchange decides", []radius.Attr{
			success(mschap2SuccessAttr(ident+1, digits)), success(mschap2SuccessAttr(ident, digits+"0")),
		}, "not 43 octets"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t, slog.LevelWarn)
			a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept, tc.attrs)
			defer cleanup()
			a.handle(ppp.EventAuthRequest{
				SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 82), TunnelID: 1, SessionID: 82,
				Method: ppp.AuthMethodMSCHAPv2, Identifier: ident, Username: "alice",
				Challenge: make([]byte, 16), Response: make([]byte, 40),
			}, resp.respond)
			call := resp.waitOne(t)
			if call.accept {
				t.Fatal("the login was accepted")
			}
			if call.message != mschap2SuccessRefusal {
				t.Errorf("the subscriber was told %q, want %q", call.message, mschap2SuccessRefusal)
			}
			var line map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
				t.Fatalf("decode the one log line: %v\n%s", err, logs.String())
			}
			problem, _ := line["problem"].(string)
			if !strings.Contains(problem, tc.want) {
				t.Errorf("the line names %q, want %q", problem, tc.want)
			}
			if line["code"] != codeDoctorRADIUSAttributeInvalid {
				t.Errorf("code = %v, want %s", line["code"], codeDoctorRADIUSAttributeInvalid)
			}
			if line["fix"] != mschap2SuccessFix {
				t.Errorf("fix = %v, want %s", line["fix"], mschap2SuccessFix)
			}
		})
	}
}

// VALIDATES: a login whose password no request can carry, started without the
// check of handle, is refused with the reason the subscriber can act on, and no
// server is reported down.
// PREVENTS: "RADIUS unreachable" and a server shown down when none was asked.
func TestOverLongPasswordPastHandleBlamesNoServer(t *testing.T) {
	logs := captureLogs(t, slog.LevelInfo)
	up := radiusSeries(t, "ze_radius_up")
	client, err := radius.NewClient(radius.ClientConfig{
		Servers: []radius.Server{{Address: "127.0.0.1:1", SharedKey: []byte("secret")}},
		Timeout: 100 * time.Millisecond, Retries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close() //nolint:errcheck // test cleanup
	resp := newFakeResponder()
	newRADIUSAuth().doRADIUS(ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 84), TunnelID: 1, SessionID: 84,
		Method: ppp.AuthMethodPAP, Username: "alice", Response: bytes.Repeat([]byte("p"), radius.MaxUserPasswordLen+1),
	}, client, "test-nas", nil, attributePolicy{}, resp.respond)
	call := resp.waitOne(t)
	if call.accept {
		t.Fatal("the login was accepted")
	}
	if call.message != longPasswordRefusal {
		t.Errorf("the subscriber was told %q, want %q", call.message, longPasswordRefusal)
	}
	if samples := up(); len(samples) != 0 {
		t.Errorf("a server that was not asked is reported: %v", samples)
	}
	if strings.Contains(logs.String(), "RADIUS request failed") {
		t.Errorf("the log blames a server: %s", logs.String())
	}
}

// VALIDATES: an answer that is neither an accept nor a reject refuses the login,
// and the one warning gives its doctor code, the packet code and a fix.
// PREVENTS: the packet code in the attribute that holds the doctor code.
func TestUnexpectedAnswerIsNamed(t *testing.T) {
	logs := captureLogs(t, slog.LevelWarn)
	a, resp, cleanup := setupAuth(t, []byte("secret"), radius.CodeAccessChallenge)
	defer cleanup()
	a.handle(ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 85), TunnelID: 1, SessionID: 85,
		Method: ppp.AuthMethodCHAPMD5, Username: "alice", Challenge: make([]byte, 16), Response: make([]byte, 16),
	}, resp.respond)
	if call := resp.waitOne(t); call.accept {
		t.Fatal("the login was accepted")
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
		t.Fatalf("decode the one log line: %v\n%s", err, logs.String())
	}
	if line["code"] != codeDoctorRADIUSUnexpectedAnswer {
		t.Errorf("code = %v, want %s", line["code"], codeDoctorRADIUSUnexpectedAnswer)
	}
	if line["packet-code"] != float64(radius.CodeAccessChallenge) {
		t.Errorf("packet-code = %v, want %d", line["packet-code"], radius.CodeAccessChallenge)
	}
	if line["fix"] != unexpectedAnswerFix {
		t.Errorf("fix = %v, want %s", line["fix"], unexpectedAnswerFix)
	}
}

// VALIDATES: an original MS-CHAPv2 login refused for its MS-CHAP2-Success leaves
// the session with no profile, also when an earlier login stored one, and logs
// none as stored. The same Access-Accept with a usable MS-CHAP2-Success stores
// its profile. TestPeriodicLoginKeepsTheProfile covers a re-authentication.
// PREVENTS: a refused login giving its session a profile, and a log line that
// says it stored one.
func TestLoginRefusedForMSCHAP2SuccessStoresNoProfile(t *testing.T) {
	const (
		ident  = 7
		digits = "0123456789ABCDEF0123456789ABCDEF01234567"
	)
	earlier := &l2tp.AuthMetadata{FramedPool: "earlier"}
	for _, tc := range []struct {
		name     string
		ident    byte
		before   *l2tp.AuthMetadata
		accepted bool
	}{
		{"first login", ident + 1, nil, false},
		{"after an earlier login", ident + 1, earlier, false},
		{"usable", ident, earlier, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t, slog.LevelInfo)
			a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept, []radius.Attr{
				{Type: radius.AttrFramedPool, Value: radius.AttrString("accept")},
				buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success, mschap2SuccessAttr(tc.ident, digits)),
			})
			defer cleanup()
			id := subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 83)
			l2tp.StoreSessionMetadata(id, tc.before)
			t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

			login := newLiveLogin(t, id).request
			login.TunnelID, login.SessionID = 1, 83
			login.Method, login.Identifier, login.Username = ppp.AuthMethodMSCHAPv2, ident, "alice"
			login.Challenge, login.Response = make([]byte, 16), make([]byte, 40)
			askRegistered(t, l2tp.AuthPriorityRemote, a.handle, login, resp.respond)
			if call := resp.waitOne(t); call.accept != tc.accepted {
				t.Fatalf("accept = %t, want %t: %q", call.accept, tc.accepted, call.message)
			}
			stored := l2tp.LoadSessionMetadata(id)
			if tc.accepted {
				if stored == nil || stored.FramedPool != "accept" {
					t.Errorf("an accepted login stored %+v", stored)
				}
				return
			}
			if stored != nil {
				t.Errorf("the profile is %+v after a refused login, want none", stored)
			}
			if strings.Contains(logs.String(), "stored session metadata") {
				t.Errorf("a refused login is logged as stored: %s", logs.String())
			}
		})
	}
}

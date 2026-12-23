// Design: docs/architecture/doctor-and-health-checks.md -- codes of the refused subscriber logins
// Related: handler.go -- handle, doRADIUS, raiseLoginRefusal, answerRefusal

package l2tpauthradius

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// oneLogLine decodes the one JSON line of logs.
func oneLogLine(t *testing.T, logs *bytes.Buffer) map[string]any {
	t.Helper()
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
		t.Fatalf("decode the one log line: %v\n%s", err, logs.String())
	}
	return line
}

// declaredCodes answers every code that this plugin's doctor checks and the
// event codes of the build declare.
func declaredCodes() []string {
	codes := diagnostic.EventCodes()
	if reg := registry.Lookup(Name); reg != nil {
		for i := range reg.DoctorChecks {
			codes = append(codes, reg.DoctorChecks[i].Codes...)
		}
	}
	return codes
}

// VALIDATES: the one warning of each refused login carries a declared code and a
// fix, and a refusal the server's answer or a Ze defect caused is on the report
// bus with the same two.
// PREVENTS: a warning that no diagnostic explains and that names nothing to do.
func TestEachRefusedLoginWarningHasACodeAndAFix(t *testing.T) {
	pap := ppp.EventAuthRequest{
		SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 86), TunnelID: 1, SessionID: 86,
		Method: ppp.AuthMethodPAP, Username: "alice", Response: []byte("pap-password"),
	}
	shortMSCHAP := pap
	shortMSCHAP.Method, shortMSCHAP.Response = ppp.AuthMethodMSCHAPv2, make([]byte, 39)
	accept := func(attr radius.Attr) func(*testing.T) *radiusAuth {
		return func(t *testing.T) *radiusAuth {
			t.Helper()
			a, _, cleanup := setupAuthWithAttrs(t, []byte("secret"), radius.CodeAccessAccept, []radius.Attr{attr})
			t.Cleanup(cleanup)
			return a
		}
	}
	for _, tc := range []struct {
		name    string
		request ppp.EventAuthRequest
		auth    func(*testing.T) *radiusAuth
		message string
		code    string
		fix     string
		raised  bool
	}{
		{"no client", pap, func(*testing.T) *radiusAuth { return newRADIUSAuth() },
			"no RADIUS client", codeDoctorRADIUSUnreachable, noClientFix, false},
		{"no answer", pap, func(t *testing.T) *radiusAuth {
			t.Helper()
			client, err := radius.NewClient(radius.ClientConfig{
				Servers: []radius.Server{{Address: "127.0.0.1:1", SharedKey: []byte("secret")}},
				Timeout: 50 * time.Millisecond, Retries: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = client.Close() })
			a := newRADIUSAuth()
			a.swapClient(client, "test-nas", "127.0.0.1:1", nil, "")
			return a
		}, "RADIUS unreachable", codeDoctorRADIUSUnreachable, serverStateFix, false},
		{"no credential", shortMSCHAP, accept(radius.Attr{Type: radius.AttrFramedPool, Value: []byte("x")}),
			"no usable credential", report.CodeInternalDefect, internalDefectFix, true},
		{"Service-Type", pap, accept(radius.Attr{Type: radius.AttrServiceType, Value: radius.AttrUint32(1)}),
			"unsupported Service-Type", codeDoctorRADIUSAttributeInvalid, serviceTypeFix, true},
		{"Framed-Protocol", pap, accept(radius.Attr{Type: radius.AttrFramedProtocol, Value: radius.AttrUint32(2)}),
			"unsupported Framed-Protocol", codeDoctorRADIUSAttributeInvalid, framedProtocolFix, true},
		{"no decision", pap, func(t *testing.T) *radiusAuth {
			t.Helper()
			a, _, cleanup := setupAuth(t, []byte("secret"), radius.CodeAccessChallenge)
			t.Cleanup(cleanup)
			return a
		}, "unexpected RADIUS response", codeDoctorRADIUSUnexpectedAnswer, unexpectedAnswerFix, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logs := captureLogs(t, slog.LevelWarn)
			resp := newFakeResponder()
			result := tc.auth(t).handle(tc.request, resp.respond)
			message := result.Message
			if result.Handled {
				message = resp.waitOne(t).message
			}
			if message != tc.message {
				t.Errorf("the subscriber was told %q, want %q", message, tc.message)
			}
			line := oneLogLine(t, logs)
			if line["code"] != tc.code {
				t.Errorf("code = %v, want %s", line["code"], tc.code)
			}
			if line["fix"] != tc.fix {
				t.Errorf("fix = %v, want %s", line["fix"], tc.fix)
			}
			if tc.code != report.CodeInternalDefect && !slices.Contains(declaredCodes(), tc.code) {
				t.Errorf("no doctor check or event declares %s", tc.code)
			}
			entries := report.Errors(0)
			if !tc.raised {
				if len(entries) != 0 {
					t.Errorf("the refusal raised %+v, want nothing", entries)
				}
				return
			}
			if len(entries) != 1 {
				t.Fatalf("the refusal raised %d events, want one: %+v", len(entries), entries)
			}
			if entries[0].Code != tc.code {
				t.Errorf("the event code is %q, want %q", entries[0].Code, tc.code)
			}
		})
	}
}

// VALIDATES: a login whose session ended before its refusal arrived is one Info
// line with no warning and no report. A login that PPP refuses for another
// reason is a warning with the internal-defect code, and a report.
// PREVENTS: a subscriber who hangs up being shown to the operator as a defect in
// Ze, and a login answered twice being hidden as a hang-up.
func TestRefusalOfAnEndedLoginIsNoDefect(t *testing.T) {
	request := ppp.EventAuthRequest{SubscriberID: "pppoe-7-1", TunnelID: 1, SessionID: 7, Username: "alice"}
	for _, tc := range []struct {
		name   string
		cause  error
		defect bool
	}{
		{"request expired", ppp.ErrRequestExpired, false},
		{"session gone", ppp.ErrSessionNotFound, false},
		{"session canceled", ppp.ErrSessionAttemptCanceled, false},
		{"answered twice", ppp.ErrAuthResponsePending, true},
		{"unknown", errors.New("other"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logs := captureLogs(t, slog.LevelInfo)
			var respond l2tp.AuthRespondFunc = func(bool, string, []byte) error { return tc.cause }
			answerRefusal(request, respond, "RADIUS rejected")
			line := oneLogLine(t, logs)
			if !tc.defect {
				if line["level"] != slog.LevelInfo.String() {
					t.Errorf("level = %v, want INFO: %s", line["level"], logs.String())
				}
				if raised := report.Warnings(); len(raised) != 0 {
					t.Errorf("a login that ended raised %+v", raised)
				}
				return
			}
			if line["code"] != report.CodeInternalDefect {
				t.Errorf("code = %v, want %s", line["code"], report.CodeInternalDefect)
			}
			if raised := report.Warnings(); len(raised) != 1 {
				t.Errorf("a defect raised %d warnings, want one: %+v", len(raised), raised)
			}
		})
	}
}

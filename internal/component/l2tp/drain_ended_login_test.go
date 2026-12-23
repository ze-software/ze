// Design: docs/architecture/l2tp/subscriber-session-model.md -- a login that ends before its answer
// Related: drain.go -- LogUndeliveredAnswer

package l2tp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: the warning of an answer PPP refused names, in the log and on the
// report bus, the command that lists it.
// PREVENTS: a fix that sends the operator to ze show errors, which does not list
// a warning.
func TestUndeliveredAnswerNamesTheCommandThatListsIt(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var logs bytes.Buffer
	request := ppp.EventAuthRequest{SubscriberID: "opaque-subscriber-A", TunnelID: 7, SessionID: 42}
	LogUndeliveredAnswer(slog.New(slog.NewTextHandler(&logs, nil)), request, ppp.ErrLoginAnswered)

	const fix = "ze show warnings"
	if !strings.Contains(logs.String(), fix) {
		t.Errorf("the log line does not name %q: %s", fix, logs.String())
	}
	raised := report.Warnings()
	if len(raised) != 1 {
		t.Fatalf("raised %d warnings, want one: %+v", len(raised), raised)
	}
	if raised[0].Fix != fix {
		t.Errorf("the fix is %q, want %q", raised[0].Fix, fix)
	}
}

// VALIDATES: the L2TP auth drain writes no warning and raises nothing when the
// subscriber left before its answer. A second answer to one login is a warning
// with the internal-defect code, and a report.
// PREVENTS: each subscriber who hangs up during its login being shown to the
// operator as a defect in Ze.
func TestAuthDrainTreatsAnEndedLoginAsOrdinary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		defect bool
	}{
		{"request expired", ppp.ErrRequestExpired, false},
		{"session gone", ppp.ErrSessionNotFound, false},
		{"answered twice", ppp.ErrAuthResponsePending, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			driver := &identityAuthDriver{events: make(chan ppp.AuthEvent, 1), err: tc.cause}
			driver.events <- ppp.EventAuthRequest{SubscriberID: "opaque-subscriber-A", TunnelID: 7, SessionID: 42, Username: "alice"}
			close(driver.events)
			var logs bytes.Buffer
			accept := func(ppp.EventAuthRequest, AuthRespondFunc) AuthResult { return AuthResult{Accept: true} }
			<-startAuthDrain(slog.New(slog.NewTextHandler(&logs, nil)), driver, func() AuthHandler { return accept }, nil)

			if driver.calls != 1 {
				t.Fatalf("the drain answered %d times, want once", driver.calls)
			}
			raised := report.Warnings()
			if !tc.defect {
				if strings.Contains(logs.String(), "level=WARN") {
					t.Errorf("a login that ended is a warning: %s", logs.String())
				}
				if !strings.Contains(logs.String(), "login ended before its answer") {
					t.Errorf("a login that ended leaves no line: %s", logs.String())
				}
				if len(raised) != 0 {
					t.Errorf("a login that ended raised %+v", raised)
				}
				return
			}
			if !strings.Contains(logs.String(), "code="+report.CodeInternalDefect) {
				t.Errorf("a login answered twice has no code: %s", logs.String())
			}
			if len(raised) != 1 {
				t.Errorf("a login answered twice raised %d warnings, want one: %+v", len(raised), raised)
			}
		})
	}
}

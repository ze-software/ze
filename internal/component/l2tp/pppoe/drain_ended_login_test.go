// Design: docs/architecture/l2tp/subscriber-session-model.md -- a login that ends before its answer
// Related: drain.go -- sendPPPoEAuthDrainResponse

package pppoe

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: the PPPoE auth drain writes no warning and raises nothing when the
// subscriber left before its answer. A second answer to one login is a warning
// with the internal-defect code, and a report.
// PREVENTS: each subscriber who hangs up during its login being shown to the
// operator as a defect in Ze.
func TestPPPoEAuthDrainTreatsAnEndedLoginAsOrdinary(t *testing.T) {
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
			var pending sync.Map
			refuse := func(ppp.EventAuthRequest, subscriber.AuthRespondFunc) subscriber.AuthResult {
				return subscriber.AuthResult{Accept: false, Message: "refused"}
			}
			<-startPPPoEAuthDrain(slog.New(slog.NewTextHandler(&logs, nil)), driver,
				func() subscriber.AuthHandler { return refuse }, nil, &pending, nil)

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

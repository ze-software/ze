// Related: drain.go -- startPPPoEAuthDrain, sendPPPoEAuthDrainResponse

package pppoe

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// VALIDATES: a plain refusal of an MS-CHAPv2 login reaches the PPP driver as
// the E= R= C= V= M= fields, whichever way the handler answers.
// PREVENTS: a PPPoE subscriber refused in plain text, which its client cannot
// parse, while an L2TP subscriber is refused with the fields.
func TestAuthDrainFormatsAnMSCHAPv2Refusal(t *testing.T) {
	fields := "E=691 R=0 C=" + strings.Repeat("AB", 16) + " V=3 M="
	for _, tc := range []struct {
		name, id, want string
		handler        subscriber.AuthHandler
	}{
		{"synchronous", "opaque-subscriber-A", fields + "denied", func(ppp.EventAuthRequest, subscriber.AuthRespondFunc) subscriber.AuthResult {
			return subscriber.AuthResult{Message: "denied"}
		}},
		{"asynchronous", "opaque-subscriber-A", fields + "denied", func(_ ppp.EventAuthRequest, respond subscriber.AuthRespondFunc) subscriber.AuthResult {
			if err := respond(false, "denied", nil); err != nil {
				t.Errorf("respond: %v", err)
			}
			return subscriber.AuthResult{Handled: true}
		}},
		{"no handler", "opaque-subscriber-A", fields + "no auth handler configured", nil},
		{"no identity", "", fields, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver := &identityAuthDriver{events: make(chan ppp.AuthEvent, 1)}
			driver.events <- ppp.EventAuthRequest{SubscriberID: tc.id, TunnelID: 7, SessionID: 42,
				Method: ppp.AuthMethodMSCHAPv2, Username: "alice", Challenge: bytes.Repeat([]byte{0xAB}, 16)}
			close(driver.events)
			var pending sync.Map
			done := startPPPoEAuthDrain(slog.New(slog.NewTextHandler(io.Discard, nil)), driver,
				func() subscriber.AuthHandler { return tc.handler }, nil, &pending, nil)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("auth drain did not join after input closure")
			}
			if driver.calls != 1 || driver.accept {
				t.Fatalf("calls=%d accept=%v, want one refusal", driver.calls, driver.accept)
			}
			if !strings.HasPrefix(driver.message, tc.want) {
				t.Fatalf("message %q, want it to open with %q", driver.message, tc.want)
			}
		})
	}
}

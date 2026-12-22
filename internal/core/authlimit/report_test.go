// Design: docs/architecture/doctor-and-health-checks.md -- recent events: a login refused at the refused-login limit
// Related: report.go -- LogRefusal

package authlimit

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestLogRefusalIsBoundedAndCoded reports a limited login of each of two
// clients, whose username is very long.
//
// VALIDATES: each writes one line under a declared code with the username cut,
// and the report bus holds one event for both.
// PREVENTS: a refused client choosing the size of a log line, or refused
// clients filling the error ring.
func TestLogRefusalIsBoundedAndCoded(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	username := strings.Repeat("u", 50000)
	limiter := NewDefault()
	for _, remote := range []string{attemptClient, attemptOther} {
		spendBudget(limiter, remote)
		limiter.LogRefusal(log, "web", username, remote, &Refusal{RetryAfter: DefaultWindow})
	}

	assert.Equal(t, 2, strings.Count(out.String(), "code="+CodeLoginLimited))
	assert.Contains(t, out.String(), "too many failed login attempts")
	assert.Contains(t, out.String(), "50000 bytes total")
	assert.NotContains(t, out.String(), strings.Repeat("u", 1000))

	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, CodeLoginLimited, events[0].Code)
	assert.Contains(t, events[0].Message, attemptClient)
	assert.Contains(t, diagnostic.EventCodes(), CodeLoginLimited)
}

// TestUnauditedRefusalNamesNoAuditRecord reports a limited login of a surface
// that records none.
//
// VALIDATES: the line and the event share the client's bound, and their fix is
// the page of the code.
// PREVENTS: a fix that lists audit records nobody wrote.
func TestUnauditedRefusalNamesNoAuditRecord(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	limiter := NewDefault()
	spendBudget(limiter, attemptClient)
	for range 3 {
		limiter.LogUnauditedRefusal(log, "prometheus", "scraper", attemptClient, &Refusal{RetryAfter: DefaultWindow})
	}

	assert.Equal(t, 1, strings.Count(out.String(), "code="+CodeLoginLimited))
	assert.NotContains(t, out.String(), "show audit")
	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, "ze show diagnostic "+CodeLoginLimited, events[0].Fix)
}

// TestRefusalsOfOneClientShareALine reports three limited logins of one client
// in one window, and a fourth once the window ended.
//
// VALIDATES: a client gets one line in a window, and its next line counts the
// refusals that got none.
// PREVENTS: a refused client filling the log, or refusals the log never counts.
func TestRefusalsOfOneClientShareALine(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		log := slog.New(slog.NewTextHandler(&out, nil))
		limiter := NewDefault()
		for range DefaultMaxFailures {
			refuseLogin(limiter, attemptClient, time.Now())
		}
		refusal := &Refusal{RetryAfter: DefaultWindow}
		for range 3 {
			limiter.LogRefusal(log, "web", "alice", attemptClient, refusal)
		}
		assert.Equal(t, 1, strings.Count(out.String(), "code="+CodeLoginLimited))
		assert.Contains(t, out.String(), "suppressed=0")

		out.Reset()
		time.Sleep(DefaultWindow)
		limiter.LogRefusal(log, "web", "alice", attemptClient, refusal)
		assert.Equal(t, 1, strings.Count(out.String(), "code="+CodeLoginLimited))
		assert.Contains(t, out.String(), "suppressed=2")
	})
}

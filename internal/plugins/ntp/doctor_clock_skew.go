// Design: docs/architecture/doctor-and-health-checks.md -- the clock-skew readiness check
// Overview: doctor.go -- the table that registers this check
// Related: reply.go -- acceptReply, which decides whether the reply is usable
// Related: query.go -- queryWithin, which bounds the wait for the server
//
// The check compares the system clock with a public server, whether or not the
// NTP client is enabled. It lives here so that it refuses the replies the
// client refuses, through the same function.

package ntp

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeClockSkew names a system clock that a usable reply shows to be wrong.
const codeClockSkew = "doctor-clock-skew"

const (
	clockSkewThreshold    = 5 * time.Minute
	clockSkewProbeTimeout = 3 * time.Second
)

// clockSkewServer is the server the check asks. It is a variable so a test
// points it at its own server; nothing else assigns it.
var clockSkewServer = "pool.ntp.org"

// checkClockSkew warns when the system clock is more than clockSkewThreshold
// from the time of a public NTP server.
//
// No reply, and a reply acceptReply refuses, give no finding. The check then
// knows nothing about the clock, and a host that cannot reach the public pool
// is not a fault: the ntp-client check reports the configured servers.
func checkClockSkew(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	resp, err := queryWithin(clockSkewServer, diagnostic.DoctorProbeTimeout(clockSkewProbeTimeout))
	// refuse-by-default: guards ntpDoctorChecks -- no reply says nothing about the clock, and a host with no route to the public pool is not a fault
	if err != nil {
		return nil
	}
	if acceptReply(resp) != nil {
		return nil
	}

	skew := absDuration(resp.ClockOffset)
	if skew <= clockSkewThreshold {
		return nil
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeClockSkew,
		Fix:      "set environment ntp enabled true",
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("system clock skewed by ").Int(int64(skew / time.Second)).Str("s (threshold ").Int(int64(clockSkewThreshold / time.Second)).Str("s)").String(),
	}}
}

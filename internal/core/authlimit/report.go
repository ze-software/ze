// Design: docs/architecture/doctor-and-health-checks.md -- recent events: a login refused at the refused-login limit
// Related: limiter.go -- Refusal, the answer reported here
// Related: register_doctor_code.go -- CodeLoginLimited

package authlimit

import (
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// reportSource names the producer of a limited login on the report bus.
const reportSource = "login"

// refusalLine is the last line LogRefusal wrote for one client, and how many
// refusals it wrote no line for since.
type refusalLine struct {
	writtenAt  time.Time // zero before the first line
	suppressed uint64
}

// allow reports whether a refusal at now gets a line, and how many refusals
// since the last line got none. A refusal it does not allow is counted for the
// next line.
func (r *refusalLine) allow(now time.Time, window time.Duration) (suppressed uint64, ok bool) {
	if !r.writtenAt.IsZero() {
		if now.Sub(r.writtenAt).Abs() < window {
			r.suppressed++
			return 0, false
		}
	}
	suppressed = r.suppressed
	*r = refusalLine{writtenAt: now}
	return suppressed, true
}

// allowLine is refusalLine.allow for the client at remote. The clients the
// limiter does not track, which found its table full, share one line.
func (l *Limiter) allowLine(remote string, now time.Time) (suppressed uint64, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := &l.untracked
	if bucket, known := l.clients[extractClientKey(remote)]; known {
		line = &bucket.line
	}
	return line.allow(now, l.window)
}

// LogRefusal logs the login that refusal, an answer of l, stopped before its
// credential was checked, and raises it on the report bus. surface is the audit
// surface of the login (audit.SSH, audit.Web), and the fix lists the refused
// logins recorded under it. A surface that records none MUST call
// LogUnauditedRefusal instead.
//
// The client chooses how often this runs and what username it offers. So a
// client gets one line in a window, whose "suppressed" counts the refusals
// since its line before that got none, the username is cut, and the bus holds
// one event per surface in a window. Safe for concurrent use.
func (l *Limiter) LogRefusal(log *slog.Logger, surface, username, remote string, refusal *Refusal) {
	var fix textbuf.Buffer
	fix.Str("ze show audit | limit action auth-fail | limit surface ").Str(surface)
	l.logRefusal(log, surface, username, remote, fix.String(), refusal)
}

// LogUnauditedRefusal is LogRefusal for a surface whose refused logins are not
// in the audit log. Its fix explains the limit and names no record.
func (l *Limiter) LogUnauditedRefusal(log *slog.Logger, surface, username, remote string, refusal *Refusal) {
	var fix textbuf.Buffer
	fix.Str("ze show diagnostic ").Str(CodeLoginLimited)
	l.logRefusal(log, surface, username, remote, fix.String(), refusal)
}

func (l *Limiter) logRefusal(log *slog.Logger, surface, username, remote, fix string, refusal *Refusal) {
	problem := refusal.Problem("login")
	if suppressed, ok := l.allowLine(remote, time.Now()); ok {
		log.Warn("login refused without checking its credential: "+problem+" from this client",
			"code", CodeLoginLimited, "surface", surface,
			"username", slogutil.BoundText(username), "remote", remote,
			"retry-after", refusal.RetryAfter, "suppressed", suppressed, "fix", fix)
	}

	var message textbuf.Buffer
	message.Str(problem).Str(" on ").Str(surface).Str(" from ").Str(remote).
		Str(", so its credential was not checked. The log names every client refused this way.")
	report.RaiseErrorFixOnce(reportSource, CodeLoginLimited, surface,
		report.FitMessage(message.String()), fix, DefaultWindow)
}

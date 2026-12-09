// Design: docs/guide/bmp.md -- the doctor report of a malformed monitored UPDATE
// Related: rib_inject.go -- handleInjectWireRoute, whose RFC 7606 verdicts this file reports
// Related: doctor_codes.go -- codeDoctorBGPInjectedUpdateMalformed and its event registration
// Related: doctor_runtime.go -- raiseTransientIssue, the report-bus route

package rib

import (
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// injectMalformedReportWindow bounds the WARN line and the report-bus event
	// of one monitored peer and verdict to one per window. A monitored router
	// can repeat the same malformed UPDATE for every prefix it holds, and the
	// report bus is shared with every other producer in the daemon.
	injectMalformedReportWindow = time.Minute
	// injectMalformedKeysMax bounds the limiter's memory. A new key past the
	// bound evicts the key whose last report is the oldest.
	injectMalformedKeysMax = 4096
)

// injectMalformedKey names one monitored peer and one RFC 7606 verdict, so
// each verdict a peer draws is reported on its own.
type injectMalformedKey struct {
	protocol string
	peer     string
	verdict  message.RFC7606Action
}

// injectMalformedEntry is the report state of one key.
type injectMalformedEntry struct {
	lastReport time.Time
	unreported uint64
}

// injectMalformedLimiter rate-limits the report of malformed injected UPDATEs
// per monitored peer and verdict. The zero value is ready to use.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex: it is never held
// while peerMu, a shard lock or an RPC is taken.
type injectMalformedLimiter struct {
	mu      sync.Mutex
	entries map[injectMalformedKey]injectMalformedEntry
}

// note records one malformed UPDATE under key at now. It answers whether the
// UPDATE is reported now and, when it is, how many UPDATEs of the same key went
// unreported since the previous report.
func (l *injectMalformedLimiter) note(key injectMalformedKey, now time.Time) (unreported uint64, due bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = make(map[injectMalformedKey]injectMalformedEntry)
	}
	entry, exists := l.entries[key]
	if exists {
		if now.Sub(entry.lastReport) < injectMalformedReportWindow {
			entry.unreported++
			l.entries[key] = entry
			return entry.unreported, false
		}
	} else {
		l.evictOldestWhenFull()
	}
	l.entries[key] = injectMalformedEntry{lastReport: now}
	return entry.unreported, true
}

// evictOldestWhenFull removes the key whose last report is the oldest when the
// limiter holds injectMalformedKeysMax keys. MUST be called with mu held.
func (l *injectMalformedLimiter) evictOldestWhenFull() {
	if len(l.entries) < injectMalformedKeysMax {
		return
	}
	var oldestKey injectMalformedKey
	var oldest time.Time
	first := true
	for key, entry := range l.entries {
		if first {
			oldestKey, oldest, first = key, entry.lastReport, false
			continue
		}
		if entry.lastReport.Before(oldest) {
			oldestKey, oldest = key, entry.lastReport
		}
	}
	delete(l.entries, oldestKey)
}

// reportInjectedUpdateMalformed tells the operator that a monitored peer sent a
// malformed UPDATE and what RFC 7606 made of it: a WARN line and an error event
// on the report bus, both under codeDoctorBGPInjectedUpdateMalformed, at most
// once per injectMalformedReportWindow for each peer and verdict. description is
// the validator's account of the fault, and outcome says what became of the
// UPDATE's routes. Safe for concurrent use; takes no RIB lock.
func (r *RIBManager) reportInjectedUpdateMalformed(protocol, peerKey string, verdict message.RFC7606Action, description, outcome string) {
	unreported, due := r.injectMalformed.note(injectMalformedKey{protocol: protocol, peer: peerKey, verdict: verdict}, time.Now())
	if !due {
		return
	}
	var fixBuf textbuf.Buffer
	fix := fixBuf.Str(fixShowBGPRIB).Str(" | limit protocol ").Str(protocol).Str(" | limit peer ").Str(peerKey).String()
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: monitored peer ").Str(peerKey).Str(" (").Str(protocol).
		Str(") sent a malformed UPDATE: ").Str(description).
		Str("; RFC 7606 ").Str(verdict.String()).Str(": ").Str(outcome)
	if unreported > 0 {
		msgBuf.Str("; ").Uint(unreported).Str(" more such UPDATEs from this peer since the last report")
	}
	msg := msgBuf.String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPInjectedUpdateMalformed, peerKey, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPInjectedUpdateMalformed,
		"protocol", protocol,
		"peer", peerKey,
		"verdict", verdict.String(),
		"description", description,
		"unreported", unreported,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

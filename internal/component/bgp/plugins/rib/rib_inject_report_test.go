// Design: docs/guide/bmp.md -- the doctor report of a malformed monitored UPDATE
// Related: rib_inject_report.go -- reportInjectedUpdateMalformed and its limiter

package rib

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// malformedAggregatorUpdate is an UPDATE body for 10.0.0.0/24 whose AGGREGATOR
// is 6 octets where four-octet AS numbering needs 8, so RFC 7606 Section 7.7
// discards the attribute and keeps the route.
func malformedAggregatorUpdate() []byte {
	return []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x17, // Total Path Attribute Length 23
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x00, // AS_PATH: empty
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01, // NEXT_HOP: 10.0.0.1
		0xc0, 0x07, 0x06, // AGGREGATOR: flags 0xc0, type 7, length 6 (8 expected)
		0xfd, 0xe8, 0x0a, 0x00, 0x00, 0x01, // AS 65000 (two octets), 10.0.0.1
		0x18, 0x0a, 0x00, 0x00, // NLRI 10.0.0.0/24
	}
}

// TestInjectAttributeDiscardRaisesDoctorCodeOncePerPeer verifies the doctor
// report of a malformed injected UPDATE.
//
// VALIDATES: two BMP-injected UPDATEs from one monitored peer whose AGGREGATOR
// RFC 7606 discards log one WARN and raise one error event under
// doctor-bgp-injected-update-malformed; the event's subject is the peer key, its
// message names the peer, the fault and the verdict, and its fix is the one
// command that shows what was stored for that peer. A second peer drawing the
// same verdict inside the window is reported on its own.
// PREVENTS: the RFC 7606 repair of a monitored UPDATE logged without a doctor
// code, and a monitored router flooding the report bus with one event per UPDATE.
func TestInjectAttributeDiscardRaisesDoctorCodeOncePerPeer(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)
	pub := attachTestIssues(t, r)
	const peerKey = "10.0.0.1:12345:192.168.1.1"
	const otherPeerKey = "10.0.0.1:12345:192.168.1.2"

	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, malformedAggregatorUpdate()))
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, malformedAggregatorUpdate()))
	r.issues.Flush()

	assert.Equal(t, 1, logs.count(t, "WARN", codeDoctorBGPInjectedUpdateMalformed),
		"the second UPDATE inside the window is not logged again")
	raised := pub.issues()
	require.Len(t, raised, 1, "the second UPDATE inside the window is not raised again")
	issue := raised[0]
	assert.Equal(t, codeDoctorBGPInjectedUpdateMalformed, issue.Code)
	assert.Equal(t, rpc.ReportError, issue.Severity)
	assert.Equal(t, peerKey, issue.Subject)
	assert.Contains(t, issue.Message, peerKey)
	assert.Contains(t, issue.Message, "AGGREGATOR length 6")
	assert.Contains(t, issue.Message, "attribute-discard")
	assert.Equal(t, "ze show bgp rib | limit protocol bmp | limit peer "+peerKey, issue.Fix)
	assertSingleCommandFix(t, issue.Fix)

	require.NoError(t, r.handleInjectWireRoute("bmp", otherPeerKey, malformedAggregatorUpdate()))
	r.issues.Flush()
	raised = pub.issues()
	require.Len(t, raised, 2, "another peer is reported on its own")
	assert.Equal(t, otherPeerKey, raised[1].Subject)
	assert.Equal(t, 2, logs.count(t, "WARN", codeDoctorBGPInjectedUpdateMalformed))

	assert.Contains(t, diagnostic.EventCodes(), codeDoctorBGPInjectedUpdateMalformed,
		"the report bus admits the code")
	meta := diagnostic.Lookup(codeDoctorBGPInjectedUpdateMalformed)
	require.NotNil(t, meta, "ze show diagnostic explains the code")
	assert.Contains(t, meta.Description, "RFC 7606")
}

// TestInjectMalformedLimiterWindowAndBound verifies the limiter's window, its
// count of unreported UPDATEs, and its memory bound.
//
// VALIDATES: a key is due on its first note, not due again inside
// injectMalformedReportWindow, due again after it with the count of notes in
// between, and a different verdict of the same peer is its own key; a full
// limiter evicts its oldest key rather than growing.
// PREVENTS: a report suppressed forever, a lost count, or unbounded memory under
// a flood of peer keys.
func TestInjectMalformedLimiterWindowAndBound(t *testing.T) {
	var l injectMalformedLimiter
	start := time.Unix(1_000_000, 0)
	key := injectMalformedKey{protocol: "bmp", peer: "p1", verdict: message.RFC7606ActionAttributeDiscard}

	unreported, due := l.note(key, start)
	assert.True(t, due)
	assert.Zero(t, unreported)
	_, due = l.note(key, start.Add(10*time.Second))
	assert.False(t, due)
	_, due = l.note(key, start.Add(20*time.Second))
	assert.False(t, due)
	unreported, due = l.note(key, start.Add(injectMalformedReportWindow))
	assert.True(t, due)
	assert.Equal(t, uint64(2), unreported)

	withdraw := key
	withdraw.verdict = message.RFC7606ActionTreatAsWithdraw
	_, due = l.note(withdraw, start.Add(injectMalformedReportWindow+time.Second))
	assert.True(t, due, "another verdict of the same peer is reported on its own")

	var full injectMalformedLimiter
	oldest := injectMalformedKey{protocol: "bmp", peer: "oldest"}
	_, due = full.note(oldest, start)
	require.True(t, due)
	for i := range injectMalformedKeysMax - 1 {
		_, due = full.note(injectMalformedKey{protocol: "bmp", peer: "p", verdict: message.RFC7606Action(i + 10)}, start.Add(time.Second))
		require.True(t, due)
	}
	require.Len(t, full.entries, injectMalformedKeysMax)
	_, due = full.note(injectMalformedKey{protocol: "bmp", peer: "newest"}, start.Add(2*time.Second))
	assert.True(t, due)
	assert.Len(t, full.entries, injectMalformedKeysMax, "the bound holds")
	_, kept := full.entries[oldest]
	assert.False(t, kept, "the oldest key is evicted")
}

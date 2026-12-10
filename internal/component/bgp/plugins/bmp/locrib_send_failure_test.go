// Design: docs/guide/bmp.md -- Loc-RIB sender behavior and collector status.
// Related: bmp_locrib.go -- handleBestChange fans out each best change.
// Related: sender_drain.go -- enqueueLocked returns a disconnected sender's error.

package bmp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestLocRIBSendFailureWarnsAndKeepsHealthyCollector drives a valid best change
// through a connected sender whose transmit queue overflows and a healthy
// sender. A WARN-level logger must expose the failed collector and original
// error while the other collector receives the route. The transient failure
// must be raised through issuequeue (never internal/core/report) under
// codeDoctorBMPLocRIBInert. No test replaces writeRouteMonitoring or
// enqueueLocked. A sender that is not connected yet is counted and stays silent
// (TestBMPSenderUnconnectedCollectorCountsWithoutReporting).
func TestLocRIBSendFailureWarnsAndKeepsHealthyCollector(t *testing.T) {
	// This package's tests are serial, so no other test produces report-bus
	// events while this fixture owns the bus. Callers MUST NOT add t.Parallel.
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	logs := newRecordingConn()
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(previous) })

	pub := &bmpTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	failed := newTestSession(t, "failed-locrib-collector", newRecordingConn())
	// Smaller than one Route Monitoring message: the collector is connected and
	// the enqueue overflows, which is a real delivery failure.
	failed.txLimit = 10
	conn := newRecordingConn()
	healthy := newTestSession(t, "healthy-locrib-collector", conn)
	// Both sessions were primed before this event. Peer Up failure is a
	// separate producer from this test.
	failed.locRIBUpSent.Store(true)
	healthy.locRIBUpSent.Store(true)
	bp := &bmpPlugin{
		issues:   q,
		senders:  []*senderSession{failed, healthy},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}

	bp.handleBestChange(locRIBBatch(1, false))
	waitQueueDrained(t, healthy)
	q.Flush()

	messages := decodeBMPStream(t, conn.written())
	if len(messages) != 1 {
		t.Fatalf("healthy collector received %d messages, want one route: %T", len(messages), messages)
	}
	route, ok := messages[0].(*RouteMonitoring)
	if !ok {
		t.Fatalf("healthy collector received %T, want RouteMonitoring", messages[0])
	}
	if route.Peer.PeerType != PeerTypeLocRIB {
		t.Fatalf("healthy collector peer type = %d, want Loc-RIB", route.Peer.PeerType)
	}
	if len(route.BGPUpdate) < message.HeaderLen {
		t.Fatalf("healthy collector received a truncated BGP message: %x", route.BGPUpdate)
	}
	body := route.BGPUpdate[message.HeaderLen:]
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		t.Fatalf("healthy collector received an invalid UPDATE: %v", err)
	}
	if got := sections.NLRI(body); !bytes.Equal(got, []byte{24, 10, 20, 0}) {
		t.Fatalf("healthy collector NLRI = %x, want 10.20.0.0/24", got)
	}

	out := string(logs.written())
	// The overflow also logs an ERROR ("collector connection stalled") naming
	// the same collector, so the warning's content is checked on its own line.
	var warns []string
	for line := range strings.Lines(out) {
		if strings.Contains(line, "level=WARN") {
			warns = append(warns, line)
		}
	}
	if len(warns) != 1 {
		t.Fatalf("got %d WARN lines, want one for the Loc-RIB send failure: %q", len(warns), out)
	}
	warn := warns[0]
	if !strings.Contains(warn, "code="+codeDoctorBMPLocRIBInert) {
		t.Fatalf("warning does not name %s: %q", codeDoctorBMPLocRIBInert, warn)
	}
	if !strings.Contains(warn, "collector=failed-locrib-collector") {
		t.Fatalf("warning does not name the failed collector: %q", warn)
	}
	if !strings.Contains(warn, errQueueOverflow.Error()) {
		t.Fatalf("warning lost the original sender error %q: %q", errQueueOverflow, warn)
	}
	if !strings.Contains(warn, fixShowBMPCollectors) {
		t.Fatalf("warning names no collector diagnosis command: %q", warn)
	}
	if !strings.Contains(warn, "report=queued") {
		t.Fatalf("warning did not queue issue report: %q", warn)
	}
	if strings.Contains(out, "collector=healthy-locrib-collector") {
		t.Fatalf("healthy collector was reported as failed: %q", out)
	}

	if direct := report.Errors(0); len(direct) != 0 {
		t.Fatalf("direct process-local report bus must stay empty, got %+v", direct)
	}

	pub.mu.Lock()
	raises := append([]sdk.Issue(nil), pub.raises...)
	pub.mu.Unlock()
	if len(raises) != 1 {
		t.Fatalf("issuequeue has %d errors, want only the failed collector's event: %+v", len(raises), raises)
	}
	issue := raises[0]
	if issue.Code != codeDoctorBMPLocRIBInert {
		t.Fatalf("report code = %q, want %q", issue.Code, codeDoctorBMPLocRIBInert)
	}
	if issue.Subject != failed.name {
		t.Fatalf("report subject = %q, want failed collector %q", issue.Subject, failed.name)
	}
	if issue.Severity != rpc.ReportError {
		t.Fatalf("report severity = %v, want %v", issue.Severity, rpc.ReportError)
	}
	if issue.Fix != fixShowBMPCollectors {
		t.Fatalf("report fix = %q, want %q", issue.Fix, fixShowBMPCollectors)
	}
	if !strings.Contains(issue.Message, errQueueOverflow.Error()) {
		t.Fatalf("report event lost the original sender error: %q", issue.Message)
	}
	if !strings.Contains(issue.Message, fixShowBMPCollectors) {
		t.Fatalf("report event names no collector diagnosis command: %q", issue.Message)
	}
}

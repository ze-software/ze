// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- how a dropped message reaches the operator
// Related: rfc792_transit_ttl_test.go -- which messages are dropped
package rsvpte

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// reportRecorder keeps every event an engine raises. Safe for concurrent use.
type reportRecorder struct {
	queue  *issuequeue.Queue
	mu     sync.Mutex
	raised []sdk.Issue
}

func (r *reportRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raised = append(r.raised, issue)
	return nil
}

func (r *reportRecorder) ClearIssue(context.Context, string, string) error {
	return errors.New("a dropped message is an event, and an event is never cleared")
}

// events returns the events raised so far, the queued ones included.
func (r *reportRecorder) events() []sdk.Issue {
	r.queue.Flush()
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sdk.Issue(nil), r.raised...)
}

// recordReports gives e a report queue over a recorder, stopped with the test.
func recordReports(t *testing.T, e *engine) *reportRecorder {
	t.Helper()
	recorder := &reportRecorder{}
	recorder.queue = issuequeue.Start(recorder)
	t.Cleanup(recorder.queue.Stop)
	e.drops.issues = recorder.queue
	return recorder
}

// VALIDATES: a message whose IP TTL ran out in transit is logged and raised under
// doctor-rsvpte-ttl-exhausted; a flood of them, each to another destination, raises one
// event per dropEventInterval on one subject; the doctor check counts them all and goes
// quiet dropShownFor after the last one.
// PREVENTS: a sender filling the report bus, or growing the record, with messages it
// chooses the number and the addresses of.
func TestTTLExhaustedFloodRaisesOneEventPerInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _, _ := testEngine(t, rfc2205Transit.String(), nil)
		var log bytes.Buffer
		e.log = slog.New(slog.NewTextHandler(&log, nil))
		reports := recordReports(t, e)
		tx := newRSVPTETxState(slogutil.DiscardLogger(), e.table, e.admission)
		require.Empty(t, tx.droppedMessageFindings(), "no engine, nothing dropped")
		tx.attachEngine(e, nil)
		require.Empty(t, tx.droppedMessageFindings(), "nothing dropped yet")

		const flood = 200
		drop := func(host byte) {
			e.handlePacket(Packet{Src: rfc2205Ingress, Dst: netip.AddrFrom4([4]byte{203, 0, 113, host}), TTL: 1})
		}
		for host := range byte(flood) {
			drop(host)
		}
		require.Equal(t, flood, strings.Count(log.String(), "code=doctor-rsvpte-ttl-exhausted"), "each drop is logged under the code")
		raised := reports.events()
		require.Len(t, raised, 1, "one event for the flood")
		require.Equal(t, rpc.ReportError, raised[0].Severity)
		require.Equal(t, "doctor-rsvpte-ttl-exhausted", raised[0].Code)
		require.Equal(t, "ze show traceroute 203.0.113.0", raised[0].Fix)

		time.Sleep(dropEventInterval - time.Nanosecond)
		drop(1)
		require.Len(t, reports.events(), 1, "no second event inside the interval")
		time.Sleep(time.Nanosecond)
		drop(2)
		raised = reports.events()
		require.Len(t, raised, 2, "a loss that lasts is told again")
		require.Equal(t, raised[0].Subject, raised[1].Subject, "one subject, so one row in show doctor")
		require.Contains(t, raised[1].Message, "started: 202, the last from "+rfc2205Ingress.String()+" to 203.0.113.2")

		findings := tx.droppedMessageFindings()
		require.Len(t, findings, 1)
		require.Equal(t, "doctor-rsvpte-ttl-exhausted", findings[0].Code)
		require.Equal(t, "warning", findings[0].Severity)
		require.Equal(t, raised[1].Message, findings[0].Message)
		require.Equal(t, "ze show traceroute 203.0.113.2", findings[0].Fix)

		time.Sleep(dropShownFor)
		require.Empty(t, tx.droppedMessageFindings(), "an old loss is no longer reported")
	})
}

// VALIDATES: a message that is alive, dropped because this node's addresses cannot be
// read, is logged, raised and reported by the doctor check under
// doctor-rsvpte-address-lookup-failed, with the cause; a long cause still fits the bus.
// PREVENTS: the second lookup in handlePacket losing a PATH with only a log line.
func TestAddressLookupFailureIsReported(t *testing.T) {
	e, ft, psb := rfc2205TransitWithPath(t)
	e.transport = longLookupFailure{ft}
	var log bytes.Buffer
	e.log = slog.New(slog.NewTextHandler(&log, nil))
	reports := recordReports(t, e)
	before := sentCount(ft)

	e.handlePacket(Packet{Src: rfc2205Ingress, Dst: rfc2205Egress, TTL: defaultIPTTL,
		Payload: buildPath(psb, rfc2205Ingress, defaultIPTTL)})

	require.Empty(t, sentTypesSince(t, ft, before))
	require.Contains(t, log.String(), "code=doctor-rsvpte-address-lookup-failed")
	raised := reports.events()
	require.Len(t, raised, 1)
	require.Equal(t, "doctor-rsvpte-address-lookup-failed", raised[0].Code)
	require.Equal(t, "ze show interface", raised[0].Fix)
	require.Contains(t, raised[0].Message, "Last cause: netlink")
	require.LessOrEqual(t, len(raised[0].Message), rpc.ReportMessageMax)

	findings := e.drops.findings(time.Now())
	require.Len(t, findings, 1)
	require.Equal(t, "doctor-rsvpte-address-lookup-failed", findings[0].Code)
	require.Equal(t, raised[0].Message, findings[0].Message)
	require.Equal(t, "ze show interface", findings[0].Fix)
}

// longLookupFailure fails each address lookup with a cause longer than the report bus
// takes.
type longLookupFailure struct{ *fakeTransport }

func (longLookupFailure) LocalAddresses() ([]InterfaceAddress, error) {
	return nil, errors.New(strings.Repeat("netlink ", rpc.ReportMessageMax))
}

// VALIDATES: an event the report queue refuses is logged under its code.
// PREVENTS: show errors missing an event with no line that says so.
func TestDroppedMessageEventRefusalIsLogged(t *testing.T) {
	e, _, _ := testEngine(t, rfc2205Transit.String(), nil)
	var log bytes.Buffer
	e.log = slog.New(slog.NewTextHandler(&log, nil))

	e.handlePacket(Packet{Src: rfc2205Ingress, Dst: rfc2205Egress, TTL: 1})

	require.Contains(t, log.String(), issuequeue.ErrNotStarted.Error())
	require.Equal(t, 2, strings.Count(log.String(), "code=doctor-rsvpte-ttl-exhausted"), "the drop and the refused event")
}

// VALIDATES: the check rsvp-te declares names both codes, `ze show diagnostic` describes
// each, and the daemon accepts each as an event.
// PREVENTS: the daemon refusing every raise of an undeclared event code.
func TestDroppedMessageCodesAreDeclared(t *testing.T) {
	require.Equal(t, rpc.DoctorPhaseRuntime, droppedMessagesCheckDecl.Phase)
	require.Equal(t, []string{"doctor-rsvpte-ttl-exhausted", "doctor-rsvpte-address-lookup-failed", "doctor-rsvpte-lsp-table-full"}, droppedMessagesCheckDecl.Codes)
	for _, code := range droppedMessagesCheckDecl.Codes {
		require.NotNil(t, diagnostic.Lookup(code), code)
		require.Contains(t, diagnostic.EventCodes(), code)
	}
}

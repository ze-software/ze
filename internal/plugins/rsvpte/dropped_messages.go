// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- how a dropped message reaches the operator
// Related: engine.go -- handlePacket drops the messages and logs each one
// Related: register_doctor_codes.go -- the codes and the check that declares them
// Related: register.go -- starts the report queue and answers the check
//
// A sender decides how many messages this router drops, so nothing here grows
// with their number. Each cause has one fixed-size record and one report-bus
// subject, and raises at most one event per dropEventInterval. The events go
// through the plugin report queue, so the signaling goroutine never waits for
// the daemon.
package rsvpte

import (
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// dropEventInterval is the least time between two events of one cause. The
	// daemon's error ring holds 256 events by default for every owner, and a
	// flood at this rate adds six an hour.
	dropEventInterval = 10 * time.Minute
	// dropShownFor is how long after the last drop the doctor check reports it.
	dropShownFor = time.Hour

	// The subjects are constants, never an address: a sender chooses the
	// addresses, and each new subject would be a new row in show doctor.
	subjectTTLExhausted  = "messages in transit"
	subjectAddressLookup = "local address lookup"
	subjectLSPTableFull  = "LSP table"

	fixAddressLookup = "ze show interface"
	fixLSPTableFull  = "ze show rsvp-te lsp"
	fixUndelivered   = "ze show doctor"

	// showErrorsCommand lists the problems that Ze reported.
	showErrorsCommand = "ze show errors"
)

// dropRecord is what Ze keeps about the messages dropped for one cause.
type dropRecord struct {
	count    uint64 // since the engine started
	raisedAt time.Time
	lastAt   time.Time
	lastSrc  netip.Addr
	lastDst  netip.Addr
	lastErr  error // nil when the cause has no error
}

// droppedMessages records the messages handlePacket drops for a cause the
// operator can act on. The zero value is ready, and its nil queue refuses each
// event. Safe for concurrent use once issues is set, which MUST happen before
// the engine handles a packet.
type droppedMessages struct {
	issues *issuequeue.Queue

	mu            sync.Mutex
	ttlExhausted  dropRecord
	addressLookup dropRecord
	lspTableFull  dropRecord
}

// note counts one dropped message in record, a field of d. It answers a copy
// of the record, and whether an event is due for it.
func (d *droppedMessages) note(record *dropRecord, pkt Packet, cause error, now time.Time) (noted dropRecord, eventDue bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	record.count++
	record.lastAt, record.lastSrc, record.lastDst, record.lastErr = now, pkt.Src, pkt.Dst, cause
	if record.raisedAt.IsZero() || now.Sub(record.raisedAt) >= dropEventInterval {
		record.raisedAt = now
		eventDue = true
	}
	return *record, eventDue
}

// noteTTLExhausted records a message in transit whose IP TTL ran out here.
func (e *engine) noteTTLExhausted(pkt Packet) {
	record, eventDue := e.drops.note(&e.drops.ttlExhausted, pkt, nil, time.Now())
	if !eventDue {
		return
	}
	undelivered := func(err error) {
		e.log.Warn("rsvp-te: the daemon did not take the report of messages whose IP TTL ran out, so show errors does not list it",
			"code", codeDoctorRSVPTETTLExhausted, "error", err, "fix", fixUndelivered)
	}
	if err := e.drops.issues.RaiseError(codeDoctorRSVPTETTLExhausted, subjectTTLExhausted,
		record.ttlExhaustedMessage(), record.ttlExhaustedFix(), undelivered); err != nil {
		undelivered(err)
	}
}

// noteAddressLookupFailed records a message dropped because this node's
// addresses could not be read, with the cause of the failed read.
func (e *engine) noteAddressLookupFailed(pkt Packet, cause error) {
	record, eventDue := e.drops.note(&e.drops.addressLookup, pkt, cause, time.Now())
	if !eventDue {
		return
	}
	undelivered := func(err error) {
		e.log.Warn("rsvp-te: the daemon did not take the report of messages dropped at a failed address lookup, so show errors does not list it",
			"code", codeDoctorRSVPTEAddressLookupFailed, "error", err, "fix", fixUndelivered)
	}
	if err := e.drops.issues.RaiseError(codeDoctorRSVPTEAddressLookupFailed, subjectAddressLookup,
		record.addressLookupMessage(), fixAddressLookup, undelivered); err != nil {
		undelivered(err)
	}
}

// noteLSPTableFull records a PATH from src refused because the LSP table holds
// receivedLSPsMax. Unlike the other causes it writes one line for each event and not
// for each message, because one sender can make the table full and keep sending.
func (e *engine) noteLSPTableFull(src netip.Addr, msg *ParsedMessage) {
	refused := Packet{Src: src, Dst: msg.Session.TunnelEndpoint}
	record, eventDue := e.drops.note(&e.drops.lspTableFull, refused, nil, time.Now())
	if !eventDue {
		return
	}
	e.log.Warn("rsvp-te: PATH refused, the LSP table is full", "src", src, "max", receivedLSPsMax,
		"refused", record.count, "code", codeDoctorRSVPTELSPTableFull, "fix", fixLSPTableFull)
	undelivered := func(err error) {
		e.log.Warn("rsvp-te: the daemon did not take the report of a full LSP table, so show errors does not list it",
			"code", codeDoctorRSVPTELSPTableFull, "error", err, "fix", fixUndelivered)
	}
	if err := e.drops.issues.RaiseError(codeDoctorRSVPTELSPTableFull, subjectLSPTableFull,
		record.lspTableFullMessage(), fixLSPTableFull, undelivered); err != nil {
		undelivered(err)
	}
}

// findings answers the rsvp-te-dropped-messages check: one warning per cause
// that dropped a message in the last dropShownFor.
func (d *droppedMessages) findings(now time.Time) []rpc.DoctorCheckDiagnostic {
	d.mu.Lock()
	ttlExhausted, addressLookup, lspTableFull := d.ttlExhausted, d.addressLookup, d.lspTableFull
	d.mu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	if ttlExhausted.shown(now) {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorRSVPTETTLExhausted,
			Severity: string(diagnostic.SeverityWarning),
			Message:  ttlExhausted.ttlExhaustedMessage(),
			Fix:      ttlExhausted.ttlExhaustedFix(),
		})
	}
	if addressLookup.shown(now) {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorRSVPTEAddressLookupFailed,
			Severity: string(diagnostic.SeverityWarning),
			Message:  addressLookup.addressLookupMessage(),
			Fix:      fixAddressLookup,
		})
	}
	if lspTableFull.shown(now) {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorRSVPTELSPTableFull,
			Severity: string(diagnostic.SeverityWarning),
			Message:  lspTableFull.lspTableFullMessage(),
			Fix:      fixLSPTableFull,
		})
	}
	return findings
}

// shown reports whether the last drop is recent enough for the doctor check.
func (r *dropRecord) shown(now time.Time) bool {
	return r.count > 0 && now.Sub(r.lastAt) < dropShownFor
}

func (r *dropRecord) ttlExhaustedMessage() string {
	var message textbuf.Buffer
	r.writeDrops(&message)
	message.Str(". Their IP TTL ran out on this router: the path is longer than the sender's TTL, or it loops. " +
		"An LSP that depends on them does not come up, or times out")
	return message.String()
}

// ttlExhaustedFix is the command that shows whether the path to the last
// message's destination loops.
func (r *dropRecord) ttlExhaustedFix() string {
	return "ze show traceroute " + r.lastDst.String()
}

func (r *dropRecord) addressLookupMessage() string {
	var message textbuf.Buffer
	r.writeDrops(&message)
	message.Str(". Ze could not read this router's own addresses, so it could not tell which messages were for this router. " +
		"An LSP that depends on them does not come up, or times out")
	if r.lastErr != nil {
		message.Str(". Last cause: ").Str(r.lastErr.Error())
	}
	return report.FitMessage(message.String())
}

func (r *dropRecord) lspTableFullMessage() string {
	var message textbuf.Buffer
	r.writeDrops(&message)
	message.Str(". Other routers set up ").Int(receivedLSPsMax).
		Str(" LSPs on this router, which is its limit, so it refuses new ones. The LSPs it has stay up")
	return message.String()
}

// writeDrops writes how many messages were dropped, and which one was last.
func (r *dropRecord) writeDrops(message *textbuf.Buffer) {
	message.Str("RSVP-TE messages dropped since RSVP-TE started: ").Uint(r.count).
		Str(", the last from ").Str(r.lastSrc.String()).Str(" to ").Str(r.lastDst.String()).
		Str(" at ").Str(r.lastAt.UTC().Format(time.RFC3339))
}

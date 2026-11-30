// Design: docs/guide/l2tp.md -- dynamic authorization backend failures
// Related: coa_transaction.go -- failed application and successful retry
// Related: coa_disconnect.go -- handleDisconnect and disconnectSubscriber record a Disconnect their transport could not apply

package l2tpauthradius

import (
	"github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const coaHealthCheckName = "l2tp-radius-coa-apply"
const coaHealthFix = "show l2tp shaper"

// disconnectFailureFix is the fix a failed Disconnect-Request finding names:
// the session listing, which shows whether the session is still up.
const disconnectFailureFix = "show subscriber"

func coaHealthDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name: coaHealthCheckName, Phase: rpc.DoctorPhaseRuntime, Order: 711,
		Codes: []string{codeDoctorRADIUSCoAApply},
	}
}

// coaHealthSubject names one session independently of the lookup route. It is
// the same value a session-down event can produce without retaining a second
// map of failures. The report bus owns the bounded warning population.
func coaHealthSubject(session *subscriber.Session) string {
	if session.AccessType == subscriber.AccessPPPoE {
		return "pppoe:" + session.ID
	}
	var subject textbuf.Buffer
	return subject.Str("l2tp:").Uint16(session.TunnelID).Byte('-').Uint16(session.SessionID).String()
}

func recordCoAHealth(session *subscriber.Session, err error) {
	subject := coaHealthSubject(session)
	if err == nil {
		report.ClearWarning(Name, codeDoctorRADIUSCoAApply, subject)
		return
	}
	report.RaiseWarningFix(Name, codeDoctorRADIUSCoAApply, subject,
		"Subscriber authorization was not confirmed; inspect shaping and repair the backend before retrying the request",
		coaHealthFix, map[string]any{findingDetailError: err.Error()})
}

// checkCoAHealth answers the runtime check coaHealthDeclaration declares;
// checkRuntimeHealth routes the callback to it.
func checkCoAHealth() []rpc.DoctorCheckDiagnostic {
	return retainedFindings(codeDoctorRADIUSCoAApply)
}

func subscribeCoAHealth(bus ze.EventBus) func() {
	if bus == nil {
		return func() {}
	}
	unsubL2TP := events.SessionDown.Subscribe(bus, func(event *events.SessionDownPayload) {
		recordCoAHealth(&subscriber.Session{TunnelID: event.TunnelID, SessionID: event.SessionID}, nil)
	})
	unsubSubscriber := subevents.SessionDown.Subscribe(bus, func(event *subevents.SessionDownPayload) {
		recordCoAHealth(&event.Session, nil)
	})
	return func() {
		unsubL2TP()
		unsubSubscriber()
	}
}

// recordDisconnectFailure raises the doctor-radius-coa-apply finding for a
// session its transport could not end, then withdraws it at once when the
// registry no longer holds the session. The finding clears at the session's
// session-down (subscribeCoAHealth), and the transport removes the registry
// entry before it publishes that session-down. A session that ended while its
// handler was failing (it timed out, or found the admission already ending)
// published its session-down, and cleared nothing, before the finding was
// raised: without this check nothing would ever clear the finding. The finding
// names the session listing as its fix, not the shaper a CoA failure names:
// what the operator checks is whether the session is still up.
func recordDisconnectFailure(sess *subscriber.Session, err error) {
	report.RaiseWarningFix(Name, codeDoctorRADIUSCoAApply, coaHealthSubject(sess),
		"A RADIUS Disconnect-Request named this subscriber session and its transport could not end it, so the RADIUS server was answered Disconnect-NAK; check whether the session is still up, then retry the request from the RADIUS server",
		disconnectFailureFix, map[string]any{findingDetailError: err.Error()})
	svc := subscriber.LookupService()
	if svc == nil {
		recordCoAHealth(sess, nil)
		return
	}
	if _, registered := svc.Registry.Get(sess.ID); registered {
		return
	}
	recordCoAHealth(sess, nil)
}

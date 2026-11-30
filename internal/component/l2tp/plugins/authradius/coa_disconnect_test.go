// Design: docs/guide/l2tp.md -- how a Disconnect-Request ends a PPPoE session
// Related: coa_test.go -- the route fixture and the issued-id matching proof

package l2tpauthradius

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
)

// pppoeDisconnects is a fake PPPoE transport's DisconnectHandler: it records
// each session it was asked to end and its cause, then removes the registry
// entry as the PPPoE withdrawal does, or answers failure without removing it.
type pppoeDisconnects struct {
	mu      sync.Mutex
	ended   []string
	causes  []l2tpevents.TerminateCause
	failure error
}

func (d *pppoeDisconnects) handle(_ context.Context, sess *subscriber.Session, cause l2tpevents.TerminateCause, _ string) error {
	d.mu.Lock()
	d.ended = append(d.ended, sess.ID)
	d.causes = append(d.causes, cause)
	failure := d.failure
	d.mu.Unlock()
	if failure != nil {
		return failure
	}
	subscriber.DefaultRegistry.Remove(sess.ID)
	return nil
}

func (d *pppoeDisconnects) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.ended)
}

func (d *pppoeDisconnects) last() (string, l2tpevents.TerminateCause) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.ended) == 0 {
		return "", l2tpevents.TerminateCauseUnspecified
	}
	return d.ended[len(d.ended)-1], d.causes[len(d.causes)-1]
}

// registerPPPoEDisconnect registers a fake PPPoE DisconnectHandler that answers
// failure (nil: it ends the session) until the test ends. A failure raises a
// doctor-radius-coa-apply finding that only the session's session-down clears,
// and the fake transport publishes none, so the test's end clears the
// provider's findings as the other CoA health tests do.
func registerPPPoEDisconnect(t *testing.T, failure error) *pppoeDisconnects {
	t.Helper()
	ends := &pppoeDisconnects{failure: failure}
	subscriber.RegisterDisconnectHandler(subscriber.AccessPPPoE, ends.handle)
	t.Cleanup(func() { subscriber.UnregisterDisconnectHandler(subscriber.AccessPPPoE) })
	t.Cleanup(func() { report.ClearSource(Name) })
	return ends
}

// coaFindingRaised reports whether the provider holds a doctor-radius-coa-apply
// warning for sess.
func coaFindingRaised(sess *subscriber.Session) bool {
	subject := coaHealthSubject(sess)
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source != Name {
			continue
		}
		if issue.Code != codeDoctorRADIUSCoAApply {
			continue
		}
		if issue.Subject == subject {
			return true
		}
	}
	return false
}

// VALIDATES: AC-15 survivor -- a Disconnect-Request whose PPPoE transport could
// not end the session, which stays registered, leaves one
// doctor-radius-coa-apply finding for that session on the report bus, which
// `ze doctor` answers until the session's end clears it.
// PREVENTS: a failed Disconnect visible only in the log. Red when the failure
// path in disconnectSubscriber raises no finding (recordDisconnectFailure or
// its recordCoAHealth call removed).
func TestPPPoEDisconnectFailureRaisesFinding(t *testing.T) {
	f := newCoARouteFixture(t)
	registerPPPoEDisconnect(t, errors.New("pppoe: the session holds no PPP attempt to stop"))
	sess, issued := f.issuedPPPoE(t)

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if !coaFindingRaised(&sess) {
		t.Fatalf("the failed Disconnect of a registered session raised no %s finding for %s",
			codeDoctorRADIUSCoAApply, coaHealthSubject(&sess))
	}
}

// VALIDATES: AC-15 survivor -- a Disconnect-Request whose PPPoE session ended
// while its transport was failing to end it (the handler answers an error, and
// the registry no longer holds the session) leaves no doctor-radius-coa-apply
// finding behind.
// PREVENTS: a warning no event can ever clear: the session's session-down,
// which clears the finding, was published before the failure raised it. Red
// when recordDisconnectFailure keeps the finding without checking the registry
// (finding still raised).
func TestPPPoEDisconnectFailureOfEndedSessionLeavesNoFinding(t *testing.T) {
	f := newCoARouteFixture(t)
	t.Cleanup(func() { report.ClearSource(Name) })
	subscriber.RegisterDisconnectHandler(subscriber.AccessPPPoE,
		func(_ context.Context, sess *subscriber.Session, _ l2tpevents.TerminateCause, _ string) error {
			subscriber.DefaultRegistry.Remove(sess.ID)
			return errors.New("pppoe: the session is no longer admitted on its access interface")
		})
	t.Cleanup(func() { subscriber.UnregisterDisconnectHandler(subscriber.AccessPPPoE) })
	sess, issued := f.issuedPPPoE(t)

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if _, found := subscriber.DefaultRegistry.Get(sess.ID); found {
		t.Fatal("the fake transport did not remove the ended session")
	}
	if coaFindingRaised(&sess) {
		t.Errorf("a Disconnect failure for a session that already ended left a %s finding for %s",
			codeDoctorRADIUSCoAApply, coaHealthSubject(&sess))
	}
}

// issuedPPPoE publishes the fixture's PPPoE session and starts its accounting,
// answering the Acct-Session-Id its Accounting-Start carried.
func (f *coaRouteFixture) issuedPPPoE(t *testing.T) (subscriber.Session, string) {
	t.Helper()
	sess := f.addPPPoE(t)
	acct, capture := newCounterAccounting(t, time.Hour)
	issued := f.issueAcctSessionID(t, acct, capture, &sess, "198.51.100.31")
	return sess, issued
}

// VALIDATES: AC-15 -- a Disconnect-Request naming a live PPPoE session whose
// transport cannot end it (the DisconnectHandler answers an error) is answered
// Disconnect-NAK with Error-Cause 504 (Session Context Not Removable), after the
// handler was asked once with Admin Reset; the session stays registered and the
// failure is logged under doctor-radius-coa-apply.
// PREVENTS: a Disconnect-ACK for a session that is still up (RFC 5176 Section
// 2.3: "a NAS MUST send a Disconnect-NAK in reply if any of the matching
// sessions cannot be successfully terminated"), or a 503 for a session the NAS
// located. Red when disconnectSubscriber ignores the handler's error (ACK), or
// answers it with ErrorCauseSessionNotFound.
func TestPPPoEDisconnectUnremovableAnswersNAK(t *testing.T) {
	f := newCoARouteFixture(t)
	ends := registerPPPoEDisconnect(t, errors.New("pppoe: the session is no longer admitted on its access interface"))
	sess, issued := f.issuedPPPoE(t)

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if got := ends.count(); got != 1 {
		t.Fatalf("PPPoE disconnect handler calls: got %d, want 1", got)
	}
	if ended, cause := ends.last(); ended != sess.ID || cause != l2tpevents.TerminateCauseAdminReset {
		t.Errorf("PPPoE disconnect handler asked to end %q with cause %d, want %q with Admin Reset", ended, cause, sess.ID)
	}
	if _, found := subscriber.DefaultRegistry.Get(sess.ID); !found {
		t.Error("a session the transport could not end left the registry")
	}
	if !f.logs.contains(codeDoctorRADIUSCoAApply) {
		t.Errorf("the failed Disconnect logged no %s warning: %s", codeDoctorRADIUSCoAApply, f.logs.text())
	}
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("a PPPoE Disconnect-Request tore down %d L2TP sessions", got)
	}
}

// VALIDATES: AC-15 -- a Disconnect-Request naming a registered PPPoE session
// while no PPPoE transport has registered a DisconnectHandler (the subsystem
// stopped after the session was registered) is answered Disconnect-NAK 504:
// the NAS located the session and cannot remove it.
// PREVENTS: such a request falling to the L2TP walk, which answers 503 for a
// session the registry located, or being ACKed with nothing ended. Red when
// handleDisconnect sends a PPPoE registry hit with no handler down the walk.
func TestPPPoEDisconnectWithoutTransportAnswersNAK(t *testing.T) {
	f := newCoARouteFixture(t)
	subscriber.UnregisterDisconnectHandler(subscriber.AccessPPPoE)
	sess, issued := f.issuedPPPoE(t)

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if _, found := subscriber.DefaultRegistry.Get(sess.ID); !found {
		t.Error("a session no transport ended left the registry")
	}
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("a PPPoE Disconnect-Request tore down %d L2TP sessions", got)
	}
}

// VALIDATES: a Disconnect-Request naming a registered L2TP session whose
// teardown fails leaves one doctor-radius-coa-apply finding for that session,
// as a PPPoE session's failed Disconnect does, and logs the warning under that
// code.
// PREVENTS: a failed L2TP Disconnect visible only in the log. Red when the
// teardown failure path in handleDisconnect raises no finding
// (recordDisconnectFailure removed).
func TestL2TPDisconnectFailureRaisesFinding(t *testing.T) {
	f := newCoARouteFixture(t)
	refusing := &teardownRefusingService{fakeL2TPService: f.service}
	l2tp.PublishService(refusing)
	sess := subscriber.Session{ID: f.l2tpID, AccessType: subscriber.AccessL2TP, TunnelID: 10, SessionID: 20}
	if coaFindingRaised(&sess) {
		t.Fatalf("precondition: a %s finding for %s is already raised", codeDoctorRADIUSCoAApply, coaHealthSubject(&sess))
	}

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrUserName, Value: radius.AttrString("alice")})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if got := refusing.attempts.Load(); got != 1 {
		t.Fatalf("L2TP teardown attempts: got %d, want 1", got)
	}
	if !coaFindingRaised(&sess) {
		t.Fatalf("the failed L2TP Disconnect of a registered session raised no %s finding for %s",
			codeDoctorRADIUSCoAApply, coaHealthSubject(&sess))
	}
	if !f.logs.contains(codeDoctorRADIUSCoAApply) {
		t.Errorf("the failed L2TP Disconnect logged no %s warning: %s", codeDoctorRADIUSCoAApply, f.logs.text())
	}
}

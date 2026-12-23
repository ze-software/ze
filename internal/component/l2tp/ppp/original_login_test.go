// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an original login starts with no profile
// Related: auth.go -- awaitAuthDecision marks the original login
// Related: request.go -- OriginalLogin, LoginEnded

package ppp

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// loginAfterLCPRestart restarts LCP from the peer side, answers the CHAP
// Challenge that follows as alice, and returns the login request PPP then sends.
func loginAfterLCPRestart(t *testing.T, peer net.Conn, auth <-chan AuthEvent) EventAuthRequest {
	t.Helper()
	renegotiateLCP(t, peer)
	challenge := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
	response := append([]byte{chapMD5DigestLen}, bytes.Repeat([]byte{0x33}, chapMD5DigestLen)...)
	writeLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeResponse, challenge.Identifier, append(response, "alice"...))
	return awaitAuthRequest(t, auth)
}

// VALIDATES: a login after the peer restarted LCP during IPCP, before the
// session ever came up, is an original login.
// PREVENTS: a mark set for the very first round alone, which would leave the
// session with the profile of the account that logged in before the restart.
func TestLoginAfterLCPRestartBeforeSessionUpIsOriginal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, auth, ips, _ := renegotiationSession(t, AuthMethodCHAPMD5, true)
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
		// Ze's IPCP Configure-Request stays without an Ack, so the network phase
		// has started and the session is not up.
		pendingLifecycleNCP(t, peer, ips, AddressFamilyIPv4)

		if login := loginAfterLCPRestart(t, peer, auth); !login.OriginalLogin() {
			t.Error("the login after an LCP restart before session-up is not an original one")
		}
	})
}

// VALIDATES: a login after the peer restarted LCP on an established session is
// not an original login, although its network phase has not started again.
// PREVENTS: a mark that reads the network phase alone, which would clear the
// address, rate and time limit of a subscriber who is up.
func TestLoginAfterLCPRestartOfAnEstablishedSessionIsPeriodic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, _, _ := renegotiationSession(t, AuthMethodCHAPMD5, false)
		s.reauthInterval = time.Hour
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
		renegotiationEventsUntil[EventSessionUp](t, events)

		if login := loginAfterLCPRestart(t, peer, auth); login.OriginalLogin() {
			t.Error("the login after an LCP restart of an established session is an original one")
		}
	})
}

// VALIDATES: LoginEnded is true for each error of a login that nobody waits for,
// wrapped or not, and false for a second answer, another error and none.
// PREVENTS: a hang-up reported as a defect in Ze, and a defect hidden as one.
func TestLoginEndedTellsAHangUpFromADefect(t *testing.T) {
	for _, ended := range []error{ErrRequestExpired, ErrSessionNotFound, ErrSessionAttemptCanceled, ErrDriverStopped} {
		if !LoginEnded(ended) {
			t.Errorf("%v is not an ended login", ended)
		}
		if !LoginEnded(fmt.Errorf("answer: %w", ended)) {
			t.Errorf("a wrapped %v is not an ended login", ended)
		}
	}
	for _, defect := range []error{ErrAuthResponsePending, ErrFramedMTUBelowIPv4, errors.New("other"), nil} {
		if LoginEnded(defect) {
			t.Errorf("%v is an ended login", defect)
		}
	}
}

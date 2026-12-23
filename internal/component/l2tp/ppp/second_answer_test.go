// Design: docs/architecture/l2tp/subscriber-session-model.md -- a second answer to one login
// Related: request.go -- expiredLocked, LoginEnded
// Related: manager.go -- AuthResponse, hasAnswer, ErrLoginAnswered

package ppp

import (
	"errors"
	"testing"
	"time"
)

// waitingLogin starts a session with unit fd on a real driver and returns the
// driver and the login request it waits on.
func waitingLogin(t *testing.T, fd int) (*Driver, EventAuthRequest) {
	t.Helper()
	reg := newPipeRegistry()
	installPipeRegistry(t, reg)
	pair := newPipePair(reg, fd)
	t.Cleanup(func() { closeConn(pair.peerEnd) })
	ops, _, _ := newFakeOps()
	driver := newTestDriverNoResponder(&fakeBackend{}, ops)
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	stream := buildOptionStream([]LCPOption{mruOpt(1500), magicOpt(0xCAFEBABE)})
	driver.SessionsIn() <- testStartForDriver(driver, &StartSession{
		LCP: testLCPConfig(), TunnelID: 7, SessionID: 8, LNSMode: true,
		MaxMRU: 1500, DisableIPCP: true, DisableIPv6CP: true,
		ProxyLCPInitialRecv: stream, ProxyLCPLastSent: stream, ProxyLCPLastRecv: stream,
	}, fd, fd+1, 7)
	select {
	case event := <-driver.AuthEventsOut():
		request, ok := event.(EventAuthRequest)
		if !ok {
			t.Fatalf("event %T, want a login request", event)
		}
		return driver, request
	case <-time.After(5 * time.Second):
		t.Fatal("the session sent no login request")
	}
	return nil, EventAuthRequest{}
}

// VALIDATES: a second answer that arrives after PPP took the first is no ended
// login, while the session is up and after it is gone.
// PREVENTS: a handler that answers twice being logged as a subscriber who hung
// up, which hides a defect in Ze.
func TestSecondAnswerIsNoEndedLogin(t *testing.T) {
	driver, request := waitingLogin(t, 7911)
	if err := driver.AuthResponse(request, true, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, up := waitForEventOfType[EventSessionUp](t, driver.EventsOut(), 5*time.Second); !up {
		t.Fatal("the accepted session did not come up")
	}
	second := driver.AuthResponse(request, true, "", nil)
	if !errors.Is(second, ErrLoginAnswered) {
		t.Errorf("the second answer of a session that is up = %v, want ErrLoginAnswered", second)
	}
	if LoginEnded(second) {
		t.Errorf("the second answer of a session that is up reads as an ended login: %v", second)
	}
	if stored := request.StoreProfile(func() {}); LoginEnded(stored) {
		t.Errorf("a profile stored after the answer reads as an ended login: %v", stored)
	}

	if err := driver.StopSession(request.Control); err != nil {
		t.Fatal(err)
	}
	late := driver.AuthResponse(request, false, "", nil)
	if !errors.Is(late, ErrSessionNotFound) {
		t.Errorf("the second answer of a session that is gone = %v, want ErrSessionNotFound in it", late)
	}
	if LoginEnded(late) {
		t.Errorf("the second answer of a session that is gone reads as an ended login: %v", late)
	}
}

// VALIDATES: the first answer to a login whose session ended is an ended login.
// PREVENTS: a check for a second answer that reports every subscriber who hangs
// up as a defect in Ze.
func TestFirstAnswerAfterTheSessionEndedIsAnEndedLogin(t *testing.T) {
	driver, request := waitingLogin(t, 7921)
	if err := driver.StopSession(request.Control); err != nil {
		t.Fatal(err)
	}
	if err := driver.AuthResponse(request, true, "", nil); !LoginEnded(err) {
		t.Errorf("the only answer of a session that is gone = %v, want an ended login", err)
	}
}

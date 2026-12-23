// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an original login starts with no profile
// Related: ../../handler_registry.go -- clearEarlierProfile, which RegisterAuthHandler runs
// Related: late_accept_test.go -- quietLease and newLiveLogin

package l2tpauthradius

import (
	"encoding/binary"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
)

// chapLease is a quietLease whose peer answers every CHAP Challenge as alice.
type chapLease struct {
	*quietLease
	answers chan []byte
}

func (l *chapLease) Control() io.ReadWriter { return l }

func (l *chapLease) Read(buf []byte) (int, error) {
	select {
	case frame := <-l.answers:
		return copy(buf, frame), nil
	case <-l.done:
		return 0, io.EOF
	}
}

// Write answers a CHAP Challenge (protocol 0xC223, code 1) with a Response of 16
// octets under its Identifier (RFC 1994 Section 4.1), and ignores the rest.
func (l *chapLease) Write(frame []byte) (int, error) {
	if len(frame) < 4 {
		return len(frame), nil
	}
	if binary.BigEndian.Uint16(frame) != ppp.ProtoCHAP {
		return len(frame), nil
	}
	if frame[2] != 1 {
		return len(frame), nil
	}
	const name = "alice"
	response := make([]byte, 23, 23+len(name))
	binary.BigEndian.PutUint16(response, ppp.ProtoCHAP)
	response[2], response[3] = 2, frame[3]
	binary.BigEndian.PutUint16(response[4:], uint16(21+len(name)))
	response[6] = 16
	select {
	case l.answers <- append(response, name...):
	default:
	}
	return len(frame), nil
}

// periodicLogin runs a CHAP session under id to its session-up, stores profile
// for it, and answers the login request of its periodic re-authentication. PPP
// still waits for that answer.
func periodicLogin(t *testing.T, id string, profile *l2tp.AuthMetadata) ppp.EventAuthRequest {
	t.Helper()
	driver := ppp.NewProductionDriver(slog.New(slog.DiscardHandler))
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	lease := &chapLease{quietLease: &quietLease{done: make(chan struct{})}, answers: make(chan []byte, 4)}
	attempt, err := ppp.NewSessionAttempt(id, lease)
	if err != nil {
		t.Fatal(err)
	}
	lcp, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	// The proxied LCP exchange opens the link: MRU 1500 from the peer, and MRU
	// 1492 with CHAP-MD5 from Ze.
	received, sent := []byte{1, 4, 5, 220}, []byte{1, 4, 5, 212, 3, 5, 0xC2, 0x23, 5}
	driver.SessionsIn() <- ppp.StartSession{
		LCP: lcp, SubscriberID: id, Attempt: attempt, TunnelID: 1, SessionID: 7,
		Frames: lease, Dataplane: lease, LNSMode: true, MaxMRU: 1492,
		AuthMethod: ppp.AuthMethodCHAPMD5, AuthRequired: true, AuthFallbackOrder: []ppp.AuthMethod{ppp.AuthMethodCHAPMD5},
		AuthTimeout: time.Minute, ReauthInterval: 50 * time.Millisecond, DisableIPCP: true, DisableIPv6CP: true,
		ProxyLCPInitialRecv: received, ProxyLCPLastRecv: received, ProxyLCPLastSent: sent,
	}
	next := func() ppp.EventAuthRequest {
		deadline := time.After(5 * time.Second)
		for {
			select {
			case event := <-driver.AuthEventsOut():
				if request, ok := event.(ppp.EventAuthRequest); ok {
					return request
				}
			case <-deadline:
				t.Fatal("PPP sent no login request")
			}
		}
	}
	first := next()
	if !first.OriginalLogin() {
		t.Fatal("the first login of a session is not an original one")
	}
	if err := first.StoreProfile(func() { l2tp.StoreSessionMetadata(id, profile) }); err != nil {
		t.Fatal(err)
	}
	if err := driver.AuthResponse(first, true, "", nil); err != nil {
		t.Fatal(err)
	}
	return next()
}

// localStandInPriority is a priority no plugin owns. It is ahead of
// AuthPriorityLocal, whose handler l2tp-auth-local registers once in init. A test
// that took that priority would remove the handler for every later test.
const localStandInPriority l2tp.AuthPriority = 100

// askRegistered registers handler at priority for the test and passes it login
// the way the auth drain of each transport does. priority MUST be one that no
// plugin holds at that moment, because the cleanup removes its handler.
func askRegistered(t *testing.T, priority l2tp.AuthPriority, handler l2tp.AuthHandler, login ppp.EventAuthRequest, respond l2tp.AuthRespondFunc) l2tp.AuthResult {
	t.Helper()
	l2tp.RegisterAuthHandler(priority, handler)
	t.Cleanup(func() { l2tp.UnregisterAuthHandler(priority) })
	return l2tp.GetAuthHandler()(login, respond)
}

// VALIDATES: an original login that the local users decide leaves its session
// with no profile that RADIUS stored before.
// PREVENTS: a session keeping the address, rate and time limit of a RADIUS
// account, because a reload removed RADIUS between two logins of one session.
func TestOriginalLoginWithoutRADIUSClearsTheEarlierProfile(t *testing.T) {
	id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
	login := newLiveLogin(t, id).request
	l2tp.StoreSessionMetadata(id, &l2tp.AuthMetadata{FramedPool: "first"})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
	accept := func(ppp.EventAuthRequest, l2tp.AuthRespondFunc) l2tp.AuthResult { return l2tp.AuthResult{Accept: true} }
	if result := askRegistered(t, localStandInPriority, accept, login, nil); !result.Accept {
		t.Fatalf("the login was refused: %q", result.Message)
	}
	if stored := l2tp.LoadSessionMetadata(id); stored != nil {
		t.Errorf("the session keeps the profile of the earlier login: %+v", stored)
	}
}

// VALIDATES: a login that ended before its handler reads it reaches no handler
// and leaves the profile of a later session under the same identifier.
// PREVENTS: a late login clearing the profile of the next subscriber.
func TestEndedLoginReachesNoHandler(t *testing.T) {
	id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
	login := newLiveLogin(t, id)
	login.end(t)
	later := &l2tp.AuthMetadata{FramedPool: "later"}
	l2tp.StoreSessionMetadata(id, later)
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
	asked := false
	handler := func(ppp.EventAuthRequest, l2tp.AuthRespondFunc) l2tp.AuthResult {
		asked = true
		return l2tp.AuthResult{Accept: true}
	}
	if result := askRegistered(t, l2tp.AuthPriorityRemote, handler, login.request, nil); result.Accept {
		t.Error("an ended login was accepted")
	}
	if asked {
		t.Error("an ended login reached its handler")
	}
	if stored := l2tp.LoadSessionMetadata(id); stored != later {
		t.Errorf("the identifier holds the profile %+v, want that of the later session", stored)
	}
}

// VALIDATES: an original login leaves its session with the profile of its own
// answer only: none when the Access-Accept carries none, when the login is
// rejected, and when the session has no authentication.
// PREVENTS: the profile of the first login surviving an LCP restart, so the
// session gets the address, rate and time limit of another account.
func TestOriginalLoginClearsTheEarlierProfile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method ppp.AuthMethod
		answer uint8
		accept bool
	}{
		{"accept with no profile", ppp.AuthMethodPAP, radius.CodeAccessAccept, true},
		{"reject", ppp.AuthMethodPAP, radius.CodeAccessReject, false},
		{"no authentication", ppp.AuthMethodNone, radius.CodeAccessReject, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, resp, cleanup := setupAuth(t, []byte("secret"), tc.answer)
			defer cleanup()
			id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
			login := newLiveLogin(t, id).request
			login.Method = tc.method
			l2tp.StoreSessionMetadata(id, &l2tp.AuthMetadata{FramedPool: "first"})
			t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })

			result := askRegistered(t, l2tp.AuthPriorityRemote, a.handle, login, resp.respond)
			accepted := result.Accept
			if result.Handled {
				accepted = resp.waitOne(t).accept
			}
			if accepted != tc.accept {
				t.Fatalf("accept = %t, want %t", accepted, tc.accept)
			}
			if stored := l2tp.LoadSessionMetadata(id); stored != nil {
				t.Errorf("the session keeps the profile of the earlier login: %+v", stored)
			}
		})
	}
}

// VALIDATES: a periodic re-authentication keeps the profile of its session when
// its Access-Accept carries none, and when it is refused, by the server or by Ze.
// PREVENTS: the clear of an original login taking the address, rate and time
// limit of a session that is up.
func TestPeriodicLoginKeepsTheProfile(t *testing.T) {
	const digits = "0123456789ABCDEF0123456789ABCDEF01234567"
	for _, tc := range []struct {
		name   string
		method ppp.AuthMethod
		answer uint8
		attrs  func(t *testing.T, identifier uint8) []radius.Attr
		accept bool
	}{
		{"accept with no profile", ppp.AuthMethodCHAPMD5, radius.CodeAccessAccept, nil, true},
		{"reject", ppp.AuthMethodCHAPMD5, radius.CodeAccessReject, nil, false},
		{"unusable MS-CHAP2-Success", ppp.AuthMethodMSCHAPv2, radius.CodeAccessAccept, func(t *testing.T, identifier uint8) []radius.Attr {
			t.Helper()
			return []radius.Attr{
				{Type: radius.AttrFramedPool, Value: radius.AttrString("refused")},
				buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success, mschap2SuccessAttr(identifier+1, digits)),
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
			t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
			profile := &l2tp.AuthMetadata{FramedPool: "first"}
			login := periodicLogin(t, id, profile)
			if login.OriginalLogin() {
				t.Fatal("a periodic re-authentication is an original login")
			}
			var attrs []radius.Attr
			if tc.attrs != nil {
				attrs = tc.attrs(t, login.Identifier)
			}
			if tc.method == ppp.AuthMethodMSCHAPv2 {
				login.Method, login.Response = tc.method, make([]byte, 40)
			}
			a, resp, cleanup := setupAuthWithAttrs(t, []byte("secret"), tc.answer, attrs)
			defer cleanup()
			if result := askRegistered(t, l2tp.AuthPriorityRemote, a.handle, login, resp.respond); !result.Handled {
				t.Fatalf("the login was answered without the server: %+v", result)
			}
			if call := resp.waitOne(t); call.accept != tc.accept {
				t.Fatalf("accept = %t, want %t: %q", call.accept, tc.accept, call.message)
			}
			if stored := l2tp.LoadSessionMetadata(id); stored != profile {
				t.Errorf("the session has the profile %+v, want the one it was admitted with", stored)
			}
		})
	}
}

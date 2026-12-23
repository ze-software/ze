// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- a late Access-Accept stores no profile
// Related: handler.go -- doRADIUS

package l2tpauthradius

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// quietLease is a PPP session whose peer never sends a frame and whose native
// operations succeed and do nothing. Close and InterruptRead end the read.
type quietLease struct {
	done chan struct{}
	once sync.Once
}

func (l *quietLease) Read([]byte) (int, error) {
	<-l.done
	return 0, io.EOF
}

func (*quietLease) Write(frame []byte) (int, error) { return len(frame), nil }

func (l *quietLease) InterruptRead() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *quietLease) Close() error { return l.InterruptRead() }

func (l *quietLease) Control() io.ReadWriter { return l }

func (*quietLease) Opened() io.Reader { return nil }

func (*quietLease) Identity() ppp.SessionIdentity {
	return ppp.SessionIdentity{InterfaceName: "ppp-quiet", NativeIndex: 1}
}

func (*quietLease) SetMTU(int) error { return nil }

func (*quietLease) Connect() error { return nil }

func (*quietLease) Disconnect() error { return nil }

func (*quietLease) SetReceiveMRU(uint16) error { return nil }

func (*quietLease) SetAdminUp() error { return nil }

func (*quietLease) AddAddressP2P(netip.Prefix, netip.Prefix) error { return nil }

func (*quietLease) RemoveAddress(netip.Prefix) error { return nil }

func (*quietLease) AddRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error { return nil }

func (*quietLease) RemoveRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error { return nil }

func (*quietLease) Counters() (ppp.SessionCounters, error) { return ppp.SessionCounters{}, nil }

// OpenIPv6Carrier is never reached: the session negotiates no IPv6.
func (*quietLease) OpenIPv6Carrier(context.Context) (ppp.IPv6Carrier, error) {
	return nil, io.ErrClosedPipe
}

// liveLogin is a login request of a session that a real PPP driver runs.
type liveLogin struct {
	request ppp.EventAuthRequest
	attempt ppp.SessionAttempt
	events  <-chan ppp.Event
}

// newLiveLogin starts a session under id and answers its login request, turned
// into a PAP login. PPP still waits for the answer.
func newLiveLogin(t *testing.T, id string) *liveLogin {
	t.Helper()
	driver := ppp.NewProductionDriver(slog.New(slog.DiscardHandler))
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	lease := &quietLease{done: make(chan struct{})}
	attempt, err := ppp.NewSessionAttempt(id, lease)
	if err != nil {
		t.Fatal(err)
	}
	lcp, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	// The proxied LCP exchange (MRU 1500 from the peer, 1492 from Ze) opens the
	// link without a frame from the peer.
	received, sent := []byte{1, 4, 5, 220}, []byte{1, 4, 5, 212}
	driver.SessionsIn() <- ppp.StartSession{
		LCP: lcp, SubscriberID: id, Attempt: attempt, TunnelID: 1, SessionID: 7,
		Frames: lease, Dataplane: lease, LNSMode: true, MaxMRU: 1492,
		AuthTimeout: time.Minute, DisableIPCP: true, DisableIPv6CP: true,
		ProxyLCPInitialRecv: received, ProxyLCPLastRecv: received, ProxyLCPLastSent: sent,
	}
	select {
	case event := <-driver.AuthEventsOut():
		request, ok := event.(ppp.EventAuthRequest)
		if !ok {
			t.Fatalf("PPP sent %T, want a login request", event)
		}
		request.Method = ppp.AuthMethodPAP
		request.Username = "alice"
		request.Response = []byte("pap-password")
		return &liveLogin{request: request, attempt: attempt, events: driver.EventsOut()}
	case <-time.After(5 * time.Second):
		t.Fatal("PPP sent no login request")
		return nil
	}
}

// end disconnects the subscriber and clears its profile once PPP has published
// the end of the session, as the PPPoE transport does.
func (l *liveLogin) end(t *testing.T) {
	t.Helper()
	l.attempt.Cancel()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-l.events:
			if _, down := event.(ppp.EventSessionDown); down {
				l2tp.ClearSessionMetadata(l.request.SubscriberID)
				return
			}
		case <-deadline:
			t.Fatal("PPP did not publish the end of the session")
		}
	}
}

// answerAccept answers one Access-Request with an Access-Accept that carries attrs.
func answerAccept(t *testing.T, conn *net.UDPConn, to *net.UDPAddr, request, key []byte, attrs []radius.Attr) {
	t.Helper()
	buf := make([]byte, radius.MaxPacketLen)
	n, err := (&radius.Packet{Code: radius.CodeAccessAccept, Identifier: request[1], Attrs: attrs}).EncodeTo(buf, 0)
	if err != nil {
		t.Fatal(err)
	}
	var requestAuth [radius.AuthenticatorLen]byte
	copy(requestAuth[:], request[4:])
	answer := signAccessAnswer(buf[:n], requestAuth, key)
	auth := radius.ResponseAuthenticator(radius.CodeAccessAccept, request[1], uint16(len(answer)), requestAuth, answer[radius.HeaderLen:], key)
	copy(answer[4:], auth[:])
	if _, err := conn.WriteToUDP(answer, to); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: an Access-Accept that arrives after the subscriber disconnected
// changes no profile and answers nobody: none is stored, and a later session
// that holds the same PPPoE identifier keeps its own. The disconnect cancels the
// session. TestStoreProfileRefusesALoginThatNoLongerWaits (ppp) covers a login
// that ended another way.
// PREVENTS: a later subscriber inheriting the pool, rate, timeouts and Class of
// the one who left.
func TestLateAcceptStoresNoProfile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		later *l2tp.AuthMetadata
	}{
		{"no later session", nil},
		{"a later session has its own profile", &l2tp.AuthMetadata{FramedPool: "later"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := []byte("secret")
			conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close() //nolint:errcheck // test cleanup
			client, err := radius.NewClient(radius.ClientConfig{
				Servers: []radius.Server{{Address: conn.LocalAddr().String(), SharedKey: key}},
				Timeout: 10 * time.Second, Retries: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close() //nolint:errcheck // test cleanup

			id := subscriber.SessionID(subscriber.AccessPPPoE, 7, 1)
			t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
			login := newLiveLogin(t, id)
			resp := newFakeResponder()
			handled := make(chan struct{})
			go func() {
				defer close(handled)
				newRADIUSAuth().doRADIUS(login.request, client, "test-nas", nil, attributePolicy{}, resp.respond)
			}()

			if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			request := make([]byte, radius.MaxPacketLen)
			n, from, err := conn.ReadFromUDP(request)
			if err != nil {
				t.Fatalf("the login did not reach the server: %v", err)
			}

			login.end(t)
			if tc.later != nil {
				l2tp.StoreSessionMetadata(id, tc.later)
			}
			answerAccept(t, conn, from, request[:n], key, []radius.Attr{
				{Type: radius.AttrFramedPool, Value: radius.AttrString("departed")},
				{Type: radius.AttrFilterID, Value: radius.AttrString("10mbit")},
			})
			select {
			case <-handled:
			case <-time.After(5 * time.Second):
				t.Fatal("the late Access-Accept was not handled")
			}
			if stored := l2tp.LoadSessionMetadata(id); stored != tc.later {
				t.Errorf("the identifier holds the profile %+v, want %+v", stored, tc.later)
			}
			if len(resp.waitCh) != 0 {
				t.Error("a login that has ended was answered")
			}
		})
	}
}

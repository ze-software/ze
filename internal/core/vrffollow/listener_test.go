// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Related: listener.go -- Listener
// Related: follower_test.go -- stepClock, linkBus and receive

package vrffollow

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errInUse is what the opener of these tests answers while it refuses.
var errInUse = errors.New("address already in use")

// firstPort is the port that listenHost chooses first for port 0.
const firstPort = 40001

// fakeSocket is a listening socket. A test connects through conns.
type fakeSocket struct {
	addr   netip.AddrPort
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (s *fakeSocket) Accept() (net.Conn, error) {
	select {
	case conn := <-s.conns:
		return conn, nil
	case <-s.closed:
		return nil, net.ErrClosed
	}
}

func (s *fakeSocket) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *fakeSocket) Addr() net.Addr { return net.TCPAddrFromAddrPort(s.addr) }

func (s *fakeSocket) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

// listenHost is a host with one VRF device, red, and a Follower of it.
type listenHost struct {
	follower *Follower
	looks    chan error
	waiting  chan error

	mu       sync.Mutex
	index    int   // of red, 0 while it does not exist
	refuse   error // the answer of each open, nil for a socket
	reads    int
	asked    []string // device, network and address of each open
	sockets  []*fakeSocket
	nextPort uint16
	// duringOpen runs at the start of each open, with mu not held.
	duringOpen func()
}

func newListenHost(index int) *listenHost {
	h := &listenHost{
		looks: make(chan error, 64), waiting: make(chan error, 64), index: index, nextPort: firstPort,
	}
	h.follower = NewFollower(FollowerInputs{
		Bus:    newLinkBus(),
		Clock:  newStepClock(),
		Links:  h.links,
		Looked: func(err error) { h.looks <- err },
		Unread: func(error) {},
	})
	return h
}

func (h *listenHost) links() (map[string]int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reads++
	if h.index == 0 {
		return map[string]int{}, nil
	}
	return map[string]int{"red": h.index}, nil
}

func (h *listenHost) open(_ context.Context, device, network, address string) (net.Listener, error) {
	if h.duringOpen != nil {
		h.duringOpen()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, device+" "+network+" "+address)
	if h.refuse != nil {
		return nil, h.refuse
	}
	if h.index == 0 {
		return nil, errRefusedOpen
	}
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	if addr.Port() == 0 {
		addr = netip.AddrPortFrom(addr.Addr(), h.nextPort)
		h.nextPort++
	}
	socket := &fakeSocket{addr: addr, conns: make(chan net.Conn, 1), closed: make(chan struct{})}
	h.sockets = append(h.sockets, socket)
	return socket, nil
}

// set changes the device and the answer of the opener.
func (h *listenHost) set(index int, refuse error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.index, h.refuse = index, refuse
}

func (h *listenHost) linkReads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reads
}

func (h *listenHost) askedFor() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

// socket is the socket that was opened as number i, counted from 0.
func (h *listenHost) socket(t *testing.T, i int) *fakeSocket {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if i >= len(h.sockets) {
		t.Fatalf("%d sockets were opened, want at least %d", len(h.sockets), i+1)
	}
	return h.sockets[i]
}

// inputs are those of a Listener in red at address.
func (h *listenHost) inputs(t *testing.T, address string) ListenerInputs {
	t.Helper()
	red, err := networkinstance.NamedScope("red")
	if err != nil {
		t.Fatal(err)
	}
	return h.inputsIn(t, red, address)
}

func (h *listenHost) inputsIn(t *testing.T, scope networkinstance.Scope, address string) ListenerInputs {
	t.Helper()
	endpoint, err := vrfnet.NewEndpoint(scope, address)
	if err != nil {
		t.Fatal(err)
	}
	return ListenerInputs{
		Follower: h.follower, Endpoint: endpoint, Network: "tcp4", Open: h.open,
		Waiting: func(cause error) { h.waiting <- cause },
	}
}

// start starts the Follower, whose one look at the start it waits for.
func (h *listenHost) start(t *testing.T) {
	t.Helper()
	t.Cleanup(h.follower.Start())
	if err := receive(t, h.looks, "the look at the start"); err != nil {
		t.Fatalf("the look at the start: %v", err)
	}
}

// look makes the worker look once, and answers the outcome.
func (h *listenHost) look(t *testing.T) error {
	t.Helper()
	h.follower.Look()
	return receive(t, h.looks, "a look")
}

// told answers the one cause that Waiting got since the last call, and fails for none or more.
func (h *listenHost) told(t *testing.T, when string) error {
	t.Helper()
	if got := len(h.waiting); got != 1 {
		t.Fatalf("%s: Waiting was called %d times, want 1", when, got)
	}
	return <-h.waiting
}

func (h *listenHost) toldNothing(t *testing.T, when string) {
	t.Helper()
	if got := len(h.waiting); got != 0 {
		t.Errorf("%s: Waiting was called %d times, want none", when, got)
	}
}

func listenNow(t *testing.T, inputs ListenerInputs) *Listener {
	t.Helper()
	l, err := ListenNow(inputs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeListener(t, l) })
	return l
}

func listenNowOrLater(t *testing.T, inputs ListenerInputs) *Listener {
	t.Helper()
	l, err := ListenNowOrLater(inputs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeListener(t, l) })
	return l
}

func closeListener(t *testing.T, l *Listener) {
	t.Helper()
	if err := l.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}

// accepted is the answer of one Accept.
type accepted struct {
	conn net.Conn
	err  error
}

// acceptOnce calls Accept in a goroutine that ends with it.
func acceptOnce(l *Listener) <-chan accepted {
	answer := make(chan accepted, 1)
	go acceptInto(l, answer)
	return answer
}

func acceptInto(l *Listener, answer chan<- accepted) {
	conn, err := l.Accept()
	answer <- accepted{conn: conn, err: err}
}

// connect gives socket a connection, and answers the end of the server.
func connect(t *testing.T, socket *fakeSocket) net.Conn {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() {
		_ = server.Close()
		_ = client.Close()
	})
	socket.conns <- server
	return server
}

// VALIDATES: spec-vrf-management-listeners AC-5a and A-3: the device of red is deleted, and the
// Accept that was called before goes on waiting, with no error. The device is made again with
// another index, and the same Accept answers a connection of the new socket. A device that is
// replaced between two looks gets a new socket too, and a connection that the old socket
// accepted stays open.
// PREVENTS: a server whose accept loop ends when its VRF device is lost, and one that listens
// on a device that is gone.
//
// MUTATION: in settle, answer nil for any index while there is a socket (the socket is not
// replaced on a new index), or in Accept answer each error of a socket (the loop ends).
func TestListenerSurvivesDevice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newListenHost(7)
		l := listenNow(t, h.inputs(t, "192.0.2.1:22"))
		h.start(t)
		answer := acceptOnce(l)
		synctest.Wait()

		h.set(0, nil)
		if err := h.look(t); err != nil {
			t.Fatalf("the look with no device: %v", err)
		}
		if !h.socket(t, 0).isClosed() {
			t.Error("the socket on the deleted device is open")
		}
		synctest.Wait()
		select {
		case got := <-answer:
			t.Fatalf("Accept answered %v, %v while there is no device", got.conn, got.err)
		default:
		}

		h.set(9, nil)
		if err := h.look(t); err != nil {
			t.Fatalf("the look at the new device: %v", err)
		}
		want := connect(t, h.socket(t, 1))
		got := receive(t, answer, "the connection on the new device")
		unwrapped, hasNetConn := got.conn.(interface{ NetConn() net.Conn })
		if got.err != nil || !hasNetConn || unwrapped.NetConn() != want {
			t.Errorf("Accept answered %v, %v, want the connection of the new socket", got.conn, got.err)
		}
		if got.conn != nil && vrfnet.AddrNetworkInstance(got.conn.LocalAddr()) != "red" {
			t.Errorf("Accept LocalAddr instance = %q, want %q", vrfnet.AddrNetworkInstance(got.conn.LocalAddr()), "red")
		}

		h.set(11, nil)
		if err := h.look(t); err != nil {
			t.Fatalf("the look at the replaced device: %v", err)
		}
		if !h.socket(t, 1).isClosed() {
			t.Error("the socket on the replaced device is open")
		}
		if h.socket(t, 2).isClosed() {
			t.Error("the socket on the last device is closed")
		}
		// A closed end of a pipe refuses a deadline.
		if err := want.SetDeadline(time.Time{}); err != nil {
			t.Errorf("the connection of the replaced socket: %v, want it open", err)
		}
	})
}

// VALIDATES: spec-vrf-management-listeners AC-5b and AC-16: ListenNow refuses a device that
// does not exist, or that is deleted during the open, names it, and leaves no registration.
// ListenNowOrLater waits in both cases, tells the cause, and opens when the device is there.
// Another error refuses both.
// PREVENTS: a commit that says "done" while nobody can log in, and a start or a return to the
// old configuration that a lost device stops.
//
// MUTATION: make ListenNow go on after an error as ListenNowOrLater does ("now" is accepted),
// make openFirst answer false for index 0 ("later" is refused), drop the second read of the
// index in openFirst ("deleted during the open"), or make ListenNowOrLater accept each error
// ("address in use").
func TestListenerOpenNowRefusesAbsentDevice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		index  int
		during func(h *listenHost)
	}{
		{name: "absent"},
		{name: "deleted during the open", index: 7, during: func(h *listenHost) { h.set(0, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newListenHost(tc.index)
			if tc.during != nil {
				h.duringOpen = func() { tc.during(h) }
			}
			_, err := ListenNow(h.inputs(t, "192.0.2.1:22"))
			if !errors.Is(err, ErrNoDevice) {
				t.Fatalf("ListenNow answered %v, want %v", err, ErrNoDevice)
			}
			if want := "VRF device red does not exist"; !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal %q does not say %q", err, want)
			}
			if h.follower.follows("red") {
				t.Error("a refused listener is registered")
			}
			h.toldNothing(t, "after a refusal")

			h.set(tc.index, nil)
			l := listenNowOrLater(t, h.inputs(t, "192.0.2.1:22"))
			if cause := h.told(t, "with no device"); !errors.Is(cause, ErrNoDevice) {
				t.Errorf("Waiting got %v, want %v", cause, ErrNoDevice)
			}
			if got := l.Addr().String(); got != "192.0.2.1:22" {
				t.Errorf("the address while it waits is %s, want that of the endpoint", got)
			}
			h.duringOpen = nil
			h.set(9, nil)
			h.start(t)
			if h.socket(t, 0).isClosed() {
				t.Error("the listener has no socket on the device that is back")
			}
		})
	}

	t.Run("address in use", func(t *testing.T) {
		h := newListenHost(7)
		h.set(7, errInUse)
		for name, listen := range map[string]func(ListenerInputs) (*Listener, error){
			"now": ListenNow, "now or later": ListenNowOrLater,
		} {
			if _, err := listen(h.inputs(t, "192.0.2.1:22")); !errors.Is(err, errInUse) {
				t.Errorf("%s: the answer is %v, want %v", name, err, errInUse)
			}
			if h.follower.follows("red") {
				t.Errorf("%s: a refused listener is registered", name)
			}
		}
		h.toldNothing(t, "after two refusals")
	})
}

// VALIDATES: Listen waits for an absent device with a context of WithWait, also when another
// context was made from it, and refuses with each other one. The refusal says which listener
// has no device.
// PREVENTS: a commit that is accepted while nobody can reach the listener, a start that a lost
// device stops, and a refusal from which the hub cannot find the entry of the config.
//
// MUTATION: make Listen call ListenNow always ("wait"), or ListenNowOrLater always ("plain").
func TestListenWaitsOnlyWhenAsked(t *testing.T) {
	h := newListenHost(0)
	inputs := h.inputs(t, "192.0.2.1:22")

	_, err := Listen(t.Context(), inputs)
	absent, ok := errors.AsType[*NoDeviceError](err)
	if !ok {
		t.Fatalf("plain: Listen answered %v, want a NoDeviceError", err)
	}
	if absent.Endpoint != inputs.Endpoint {
		t.Errorf("plain: the refusal is of %s, want %s", absent.Endpoint, inputs.Endpoint)
	}
	if !errors.Is(err, ErrNoDevice) {
		t.Errorf("plain: %v is not ErrNoDevice", err)
	}
	h.toldNothing(t, "after a refusal")

	ctx, cancel := context.WithCancel(WithWait(t.Context()))
	defer cancel()
	l, err := Listen(ctx, inputs)
	if err != nil {
		t.Fatalf("wait: Listen answered %v, want a listener that waits", err)
	}
	t.Cleanup(func() { closeListener(t, l) })
	if cause := h.told(t, "wait"); !errors.Is(cause, ErrNoDevice) {
		t.Errorf("wait: Waiting got %v, want %v", cause, ErrNoDevice)
	}
}

// VALIDATES: an endpoint of the default instance, one that nobody stated, and an address that
// is a name are refused by both functions, and the opener is not called.
// PREVENTS: a listener of an instance that opens in the default one, because the opener reads
// an empty device that way, and a lookup of a name that holds the worker.
//
// MUTATION: take the check of the empty device out of newListener, or the Validate call ("no
// instance" then has the wrong error).
func TestListenerNeedsANamedInstance(t *testing.T) {
	h := newListenHost(7)
	unstated := h.inputs(t, "192.0.2.1:22")
	unstated.Endpoint = vrfnet.Endpoint{}
	for name, tc := range map[string]struct {
		inputs ListenerInputs
		want   error // nil for any error
	}{
		"the default instance": {h.inputsIn(t, networkinstance.DefaultScope(), "192.0.2.1:22"), errDefaultInstance},
		"no instance":          {unstated, networkinstance.ErrUnstatedScope},
		"a host name":          {h.inputs(t, "router.example:22"), nil},
	} {
		for way, listen := range map[string]func(ListenerInputs) (*Listener, error){
			"now": ListenNow, "now or later": ListenNowOrLater,
		} {
			_, err := listen(tc.inputs)
			if err == nil {
				t.Errorf("%s, %s: accepted", name, way)
				continue
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("%s, %s: the answer is %v, want %v", name, way, err, tc.want)
			}
		}
	}
	if asked := h.askedFor(); len(asked) != 0 {
		t.Errorf("the opener was asked for %v, want nothing", asked)
	}
}

// VALIDATES: Close ends an Accept that waits for a device, and one that waits on a socket, with
// net.ErrClosed. A second Close answers nil, and so does each later Accept with net.ErrClosed.
// PREVENTS: a server that cannot stop while its VRF device is gone.
//
// MUTATION: drop the Broadcast of Close ("no device": Accept never ends), or the closed check
// of awaitSocket (both).
func TestListenerCloseEndsAccept(t *testing.T) {
	for name, index := range map[string]int{"no device": 0, "a socket": 7} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newListenHost(index)
				l := listenNowOrLater(t, h.inputs(t, "192.0.2.1:22"))
				answer := acceptOnce(l)
				synctest.Wait()
				if len(answer) != 0 {
					t.Fatal("Accept did not wait")
				}
				for range 2 {
					if err := l.Close(); err != nil {
						t.Errorf("close: %v", err)
					}
				}
				if got := receive(t, answer, "the end of Accept"); !errors.Is(got.err, net.ErrClosed) {
					t.Errorf("Accept answered %v, want %v", got.err, net.ErrClosed)
				}
				if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
					t.Errorf("Accept after Close answered %v, want %v", err, net.ErrClosed)
				}
			})
		})
	}
}

// VALIDATES: spec-vrf-management-listeners, "Boundary Tests": the system chooses the port of a
// listener with port 0 at the first open, and the socket on a new device asks for that port.
// Addr answers it, also while the listener waits.
// PREVENTS: a service whose port changes when its VRF device is made again.
//
// MUTATION: drop the assignment of l.address in open.
func TestListenerKeepsItsPort(t *testing.T) {
	h := newListenHost(7)
	l := listenNow(t, h.inputs(t, "192.0.2.1:0"))
	h.start(t)
	for _, index := range []int{0, 9} {
		h.set(index, nil)
		if err := h.look(t); err != nil {
			t.Fatalf("the look at index %d: %v", index, err)
		}
		if got := l.Addr().String(); got != "192.0.2.1:40001" {
			t.Errorf("the address at index %d is %s, want 192.0.2.1:40001", index, got)
		}
	}
	want := []string{"red tcp4 192.0.2.1:0", "red tcp4 192.0.2.1:40001"}
	if asked := h.askedFor(); !slices.Equal(asked, want) {
		t.Errorf("the opener was asked for %q, want %q", asked, want)
	}
}

// VALIDATES: the first look after ListenNow opens no second socket on the same device. When
// the device was made again during the open, that look replaces the socket.
// PREVENTS: a second bind of the address, which the system refuses, and a listener that stays
// on the device that ListenNow looked at.
//
// MUTATION: give open 0 in place of before in openFirst ("the same device": two opens), or
// read the index for l after the open ("made again during the open": one open).
func TestListenerOpensOneSocketNow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		during int // the index of the device from the first open on
		opens  int
	}{
		{"the same device", 7, 1},
		{"made again during the open", 9, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newListenHost(7)
			h.duringOpen = func() { h.set(tc.during, nil) }
			listenNow(t, h.inputs(t, "192.0.2.1:22"))
			h.start(t)
			if err := h.look(t); err != nil {
				t.Fatalf("the second look: %v", err)
			}
			if asked := h.askedFor(); len(asked) != tc.opens {
				t.Fatalf("the opener was asked %d times, want %d", len(asked), tc.opens)
			}
			for i := range tc.opens {
				last := i == tc.opens-1
				if h.socket(t, i).isClosed() == last {
					t.Errorf("socket %d of %d: closed is %t", i+1, tc.opens, last)
				}
			}
		})
	}
}

// VALIDATES: spec-vrf-management-listeners, "When the device is not there": Waiting gets one
// cause once, however many looks find it, and the next cause once. It gets nil once, when the
// socket is open. The error of a failed open also reaches Looked at each look, which makes the
// Follower try again.
// PREVENTS: a log line for each look at an address that is in use, and a finding that stays
// after the listener opened.
//
// MUTATION: drop the comparison with l.told in tell, or the assignment of l.cause from l.open
// in settle, or the join of l.cause in its answer (Looked gets nil).
func TestListenerTellsEachCauseOnce(t *testing.T) {
	h := newListenHost(0)
	listenNowOrLater(t, h.inputs(t, "192.0.2.1:22"))
	h.start(t)
	if cause := h.told(t, "with no device"); !errors.Is(cause, ErrNoDevice) {
		t.Errorf("Waiting got %v, want %v", cause, ErrNoDevice)
	}

	h.set(9, errInUse)
	for range 3 {
		if err := h.look(t); !errors.Is(err, errInUse) {
			t.Errorf("Looked got %v, want %v", err, errInUse)
		}
	}
	if cause := h.told(t, "with the address in use"); !errors.Is(cause, errInUse) {
		t.Errorf("Waiting got %v, want %v", cause, errInUse)
	}

	h.set(9, nil)
	for range 2 {
		if err := h.look(t); err != nil {
			t.Errorf("Looked got %v, want nil", err)
		}
	}
	if cause := h.told(t, "with a socket"); cause != nil {
		t.Errorf("Waiting got %v, want nil", cause)
	}
}

// VALIDATES: Close withdraws the registration, so the links are not read for it any more, and
// takes back the cause that Waiting got. A look that had started before it opens nothing.
// PREVENTS: a listener that a commit removed and that opens again with its device, and a
// finding about it that stays.
//
// MUTATION: drop the withdraw call of Close, its tell call, or the closed check of settle.
func TestClosedListenerIsForgotten(t *testing.T) {
	h := newListenHost(0)
	l := listenNowOrLater(t, h.inputs(t, "192.0.2.1:22"))
	h.start(t)
	_ = h.told(t, "with no device")
	closeListener(t, l)
	if cause := h.told(t, "after Close"); cause != nil {
		t.Errorf("Waiting got %v, want nil", cause)
	}
	if h.follower.follows("red") {
		t.Error("a closed listener is registered")
	}

	h.set(9, nil)
	before := h.linkReads()
	if err := h.look(t); err != nil {
		t.Errorf("a look with no registration: %v", err)
	}
	if got := h.linkReads() - before; got != 0 {
		t.Errorf("the links were read %d times for a closed listener, want none", got)
	}
	if err := l.look(9); err != nil {
		t.Errorf("the look that had started: %v", err)
	}
	if asked := h.askedFor(); len(asked) != 0 {
		t.Errorf("the opener was asked for %v after Close, want nothing", asked)
	}
	h.toldNothing(t, "after a late look")
}

// VALIDATES: Close at any moment of a look that replaces the socket: once it returned, each
// socket that was ever opened is closed, and the Accept that ran beside it has ended. The race
// detector judges the rest.
// PREVENTS: a socket that nobody owns and that keeps the address in use.
//
// MUTATION: drop the closed check of settle (the last look opens a socket), or release mu
// during the open of settle without a second look at closed.
func TestListenerCloseRacesWithReopen(t *testing.T) {
	for range 200 {
		h := newListenHost(7)
		l, err := ListenNow(h.inputs(t, "192.0.2.1:22"))
		if err != nil {
			t.Fatal(err)
		}
		answer := acceptOnce(l)

		opening := make(chan struct{})
		var once sync.Once
		h.duringOpen = func() { once.Do(func() { close(opening) }) }
		var looks sync.WaitGroup
		looks.Go(func() {
			for index := 8; index < 12; index++ {
				if err := l.look(index); err != nil {
					t.Errorf("the look at index %d: %v", index, err)
				}
			}
		})
		<-opening // The first of the four looks is in its open.
		closeListener(t, l)

		h.mu.Lock()
		opened := slices.Clone(h.sockets)
		h.mu.Unlock()
		for i, socket := range opened {
			if !socket.isClosed() {
				t.Fatalf("socket %d of %d is open after Close", i+1, len(opened))
			}
		}
		looks.Wait()
		if err := l.look(12); err != nil {
			t.Fatalf("a look after Close: %v", err)
		}
		if got := len(h.askedFor()); got != len(opened) {
			t.Fatalf("%d sockets were opened, and %d of them after Close", got, got-len(opened))
		}
		if got := receive(t, answer, "the end of Accept"); !errors.Is(got.err, net.ErrClosed) {
			t.Fatalf("Accept answered %v, want %v", got.err, net.ErrClosed)
		}
	}
}

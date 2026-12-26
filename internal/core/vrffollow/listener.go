// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Overview: follower.go -- Follower, which tells the listener the index of its device
// Related: ../vrfnet/endpoint.go -- the instance and the address of a listener

package vrffollow

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// ErrNoDevice is in each error of a Listener that has no socket because the VRF device of its
// instance does not exist. The text is the end of a sentence that names the device.
var ErrNoDevice = errors.New("does not exist")

// NoDeviceError is ErrNoDevice with the listener that has no socket, for a caller that opens
// more than one and tells the operator which.
type NoDeviceError struct {
	Endpoint vrfnet.Endpoint
}

// Error says which VRF device does not exist.
func (e *NoDeviceError) Error() string {
	return "VRF device " + e.Endpoint.Device() + " " + ErrNoDevice.Error()
}

// Unwrap answers ErrNoDevice.
func (e *NoDeviceError) Unwrap() error { return ErrNoDevice }

var (
	errDefaultInstance = errors.New("the default network instance has no device to follow")
	errNoPort          = errors.New("the socket does not say which port the system chose")
)

// ListenerInputs is what a Listener works with. Every field MUST be set.
type ListenerInputs struct {
	// Follower tells the Listener of its device. It can start before the Listener is made
	// or after. Its Links MUST be safe for concurrent use.
	Follower *Follower
	// Endpoint is a named instance, and an IP address with a port in it. Port 0 lets the
	// system choose at the first open, and the Listener keeps that port from then on.
	Endpoint vrfnet.Endpoint
	// Network is "tcp", "tcp4" or "tcp6", as for net.Listen.
	Network string
	// Open opens a socket on device, and MUST NOT open one when device does not exist.
	// vrfnet.Listen is the opener of a running router.
	Open func(ctx context.Context, device, network, address string) (net.Listener, error)
	// Waiting gets the reason why the Listener has no socket: once for each cause, not for
	// each look. It gets nil when the Listener has a socket again, or is closed. The calls
	// come one at a time, and none comes after Close returned. Waiting MUST NOT call Close,
	// and it MUST NOT take a lock that a caller of Close or ListenNowOrLater holds.
	Waiting func(cause error)
}

// Listener is a net.Listener in a named network instance that outlives the VRF device of the
// instance. While the device does not exist there is no socket, and Accept waits. When the
// device is made again, the next look of the Follower opens a socket on it.
//
// A socket that is replaced leaves the connections it accepted alone. The Listener never
// opens a socket in another instance, the default one included.
//
// Make it with ListenNow or ListenNowOrLater. The owner MUST call Close. Safe for concurrent
// use.
type Listener struct {
	inputs   ListenerInputs
	withdraw func()

	mu sync.Mutex
	// changed wakes Accept when there is a socket, and when the Listener is closed.
	changed *sync.Cond
	// address is the one of the Endpoint, with the port of the first socket.
	address netip.AddrPort
	socket  net.Listener
	// index is the index of the device when socket was asked for, and 0 with no socket.
	index int
	// cause says why there is no socket, and is nil when there is one.
	cause  error
	closed bool

	// telling is held for a whole call of inputs.Waiting. It is taken before mu.
	telling sync.Mutex
	// told is the text of the last cause that inputs.Waiting got, empty for nil.
	told string
}

// ListenNow opens a Listener that has its socket when ListenNow returns. It refuses when the
// VRF device does not exist (ErrNoDevice), and for each other error, and then leaves nothing
// open and nothing registered. It is the way of a commit: an operator who reads that the
// commit succeeded can connect.
func ListenNow(inputs ListenerInputs) (*Listener, error) {
	l, err := newListener(inputs)
	if err != nil {
		return nil, err
	}
	if _, err := l.openFirst(); err != nil {
		return nil, err
	}
	l.register()
	return l, nil
}

// ListenNowOrLater is ListenNow for a caller that a lost device must not stop: a start, and a
// listener that goes back after a refused commit. When the device does not exist, or changes
// during the open, the Listener waits for it, and Waiting has the cause before
// ListenNowOrLater returns. It refuses for each other error, an address in use for example.
func ListenNowOrLater(inputs ListenerInputs) (*Listener, error) {
	l, err := newListener(inputs)
	if err != nil {
		return nil, err
	}
	deviceChanged, err := l.openFirst()
	if err != nil {
		if !deviceChanged {
			return nil, err
		}
		l.cause = err
	}
	l.tell()
	l.register()
	return l, nil
}

// waitKey is the key of the value that WithWait puts in a context.
type waitKey struct{}

// WithWait answers a context that makes Listen wait for a device that does not exist. It is
// for a start, and for a return to an earlier configuration: both go on without the device. A
// server that moves its listeners cannot tell such a return from a commit, and its caller can.
func WithWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, waitKey{}, true)
}

// Listen is ListenNowOrLater for a context of WithWait, and ListenNow for each other one.
func Listen(ctx context.Context, inputs ListenerInputs) (*Listener, error) {
	if wait, _ := ctx.Value(waitKey{}).(bool); wait {
		return ListenNowOrLater(inputs)
	}
	return ListenNow(inputs)
}

// newListener checks the endpoint. The Listener it answers has no socket yet.
func newListener(inputs ListenerInputs) (*Listener, error) {
	if err := inputs.Endpoint.Validate(); err != nil {
		return nil, err
	}
	// The opener reads an empty device as the default instance.
	if inputs.Endpoint.Device() == "" {
		return nil, fmt.Errorf("follow the device of %s: %w", inputs.Endpoint, errDefaultInstance)
	}
	// A host name would be looked up in the default instance, and would hold the worker of
	// the Follower for as long as the lookup takes.
	address, err := netip.ParseAddrPort(inputs.Endpoint.Address())
	if err != nil {
		return nil, fmt.Errorf("a listener in a network instance needs an IP address and a port: %w", err)
	}
	l := &Listener{inputs: inputs, address: address}
	l.changed = sync.NewCond(&l.mu)
	return l, nil
}

// openFirst opens the first socket, before anybody else has l. deviceChanged is true for an
// error that the next look can end: the device does not exist, or it was made again during
// the open.
//
// The index is read before the open. A device that is made again in between leaves the socket
// on the new device and the old index in l, so the next look replaces the socket.
func (l *Listener) openFirst() (deviceChanged bool, err error) {
	before, err := l.deviceIndex()
	if err != nil {
		return false, err
	}
	if before == 0 {
		return true, l.noDevice()
	}
	openErr := l.open(before)
	if openErr == nil {
		return false, nil
	}
	after, err := l.deviceIndex()
	if err != nil {
		return false, errors.Join(openErr, err)
	}
	if after == 0 {
		return true, l.noDevice()
	}
	return after != before, openErr
}

// deviceIndex reads the index of the device now, 0 when it does not exist.
func (l *Listener) deviceIndex() (int, error) {
	indexes, err := l.inputs.Follower.inputs.Links()
	if err != nil {
		return 0, err
	}
	return indexes[l.inputs.Endpoint.Device()], nil
}

func (l *Listener) noDevice() error {
	return &NoDeviceError{Endpoint: l.inputs.Endpoint}
}

// register makes each look of the Follower call l.look. The look that Register starts finds
// the index that the first socket is on, and opens no second one.
func (l *Listener) register() {
	l.withdraw = l.inputs.Follower.Register(l.inputs.Endpoint.Device(), l.look)
}

// look is what the worker of the Follower calls, with the index that the device has now. The
// error makes the Follower try again.
func (l *Listener) look(index int) error {
	err := l.settle(index)
	l.tell()
	return err
}

// settle puts the socket on the device with this index, and does nothing when it is there.
// With index 0 there is no device, and no socket after the call.
//
// It holds mu during the open, so no socket is opened after Close returned. The open does not
// wait for anything: the address is no name, and a bind answers at once.
func (l *Listener) settle(index int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	// refuse-by-default: guards Close -- a look that had started can call once more after the registration ended
	if l.closed {
		return nil
	}
	if index == 0 {
		l.cause = l.noDevice()
		return l.dropSocket()
	}
	if index == l.index {
		return nil
	}
	dropErr := l.dropSocket()
	l.cause = l.open(index)
	return errors.Join(l.cause, dropErr)
}

// open opens a socket on the device, which has this index. l MUST have no socket. The caller
// MUST hold mu, or be the only one that has l.
func (l *Listener) open(index int) error {
	// The context bounds the lookup of a name, and the address is none.
	socket, err := l.inputs.Open(context.Background(), l.inputs.Endpoint.Device(), l.inputs.Network, l.address.String())
	if err != nil {
		return fmt.Errorf("open %s: %w", l.inputs.Endpoint, err)
	}
	if l.address.Port() == 0 {
		chosen, isTCP := socket.Addr().(*net.TCPAddr)
		if !isTCP {
			return errors.Join(errNoPort, socket.Close())
		}
		l.address = netip.AddrPortFrom(l.address.Addr(), chosen.AddrPort().Port())
	}
	l.socket, l.index = socket, index
	l.changed.Broadcast()
	return nil
}

// dropSocket closes the socket, if there is one. l has none after the call, also when the
// close fails. The caller MUST hold mu.
func (l *Listener) dropSocket() error {
	socket := l.socket
	// refuse-by-default: guards settle -- a listener that waits has no socket to close
	if socket == nil {
		return nil
	}
	// Accept compares its socket with l.socket after an error, so this comes first.
	l.socket, l.index = nil, 0
	return socket.Close()
}

// tell gives the cause to inputs.Waiting when its text is not the one that Waiting got last.
// The caller MUST NOT hold mu.
func (l *Listener) tell() {
	l.telling.Lock()
	defer l.telling.Unlock()
	l.mu.Lock()
	cause := l.cause
	l.mu.Unlock()

	text := ""
	if cause != nil {
		text = cause.Error()
	}
	if text == l.told {
		return
	}
	l.told = text
	l.inputs.Waiting(cause)
}

// Accept answers the next connection. It waits while there is no socket, and goes on with the
// new socket when one is replaced. After Close it answers an error that is net.ErrClosed. An
// error of a socket that is still in use is answered as it is.
func (l *Listener) Accept() (net.Conn, error) {
	// Each turn after the first is for a socket that was replaced or closed meanwhile.
	for {
		socket, err := l.awaitSocket()
		if err != nil {
			return nil, err
		}
		conn, err := socket.Accept()
		if err == nil {
			return vrfnet.WrapConnInstance(conn, l.inputs.Endpoint.Scope()), nil
		}
		if l.holds(socket) {
			return nil, err
		}
	}
}

// awaitSocket answers the socket, and waits until there is one or the Listener is closed.
func (l *Listener) awaitSocket() (net.Listener, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.socket == nil {
		if l.closed {
			return nil, &net.OpError{
				Op: "accept", Net: l.inputs.Network, Addr: net.TCPAddrFromAddrPort(l.address), Err: net.ErrClosed,
			}
		}
		l.changed.Wait()
	}
	return l.socket, nil
}

// holds reports whether socket is the one in use.
func (l *Listener) holds(socket net.Listener) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.socket == socket
}

// Close ends the Listener: it closes the socket, ends each Accept, withdraws the registration
// and takes back what Waiting got. When it returned, the address is free, and the Listener
// never opens a socket again. The connections stay open. A second call does nothing and
// answers nil.
func (l *Listener) Close() error {
	l.mu.Lock()
	// refuse-by-default: guards Accept -- a server closes its listener from more than one goroutine
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	l.cause = nil
	err := l.dropSocket()
	l.changed.Broadcast()
	l.mu.Unlock()

	l.withdraw()
	l.tell()
	return err
}

// Addr is the address of the Endpoint, also while the Listener waits. For port 0 it has the
// port that the system chose, and port 0 until the first open.
func (l *Listener) Addr() net.Addr {
	l.mu.Lock()
	defer l.mu.Unlock()
	return net.TCPAddrFromAddrPort(l.address)
}

// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- a socket is secured before it is read
// Related: transport.go -- SetSecurer and publish, the code under test
package transport

import (
	"errors"
	"net/netip"
	"slices"
	"syscall"
	"testing"
)

// The steps secureBench records.
const (
	stepOpen    = "open"    // the backend creates the socket
	stepSecure  = "secure"  // the securer runs
	stepDiscard = "discard" // what the socket received so far is dropped
	stepJoin    = "join"    // the socket joins ff02::5
	stepUp      = "up"      // the OnInterfaceUp callback runs
	stepClose   = "close"   // the socket is closed
	stepDown    = "down"    // the OnInterfaceDown callback runs
)

// secureBench is a backend that records, in one list, what the transport does with a
// socket and when it calls back. NOT safe for concurrent use: the transport runs every
// step in the goroutine that calls HandleLinkUp, HandleLinkDown or RescanInterfaces.
type secureBench struct {
	steps  []string
	fail   map[string]error // the error a step answers
	socket benchSocket
}

func (b *secureBench) step(name string) error {
	b.steps = append(b.steps, name)
	return b.fail[name]
}

// take returns the steps since the last take.
func (b *secureBench) take() []string {
	steps := b.steps
	b.steps = nil
	return steps
}

func (b *secureBench) OpenInterface(string, DropRecorder) (InterfaceHandle, error) {
	if err := b.step(stepOpen); err != nil {
		return nil, err
	}
	return &secureHandle{
		fakeHandle: &fakeHandle{ifindex: 10, src: netip.MustParseAddr("fe80::1"), recv: make(chan RawPacket, 4)},
		bench:      b,
	}, nil
}

type secureHandle struct {
	*fakeHandle
	bench *secureBench
}

func (h *secureHandle) DiscardQueued() error                { return h.bench.step(stepDiscard) }
func (h *secureHandle) JoinAllSPFRouters() error            { return h.bench.step(stepJoin) }
func (h *secureHandle) RawSocket() (syscall.RawConn, error) { return &h.bench.socket, nil }

func (h *secureHandle) Close() error {
	if err := h.bench.step(stepClose); err != nil {
		return err
	}
	return h.fakeHandle.Close()
}

// benchSocket stands for the kernel socket. A test compares its address and never uses it.
type benchSocket struct{ _ byte }

func (*benchSocket) Control(func(fd uintptr)) error    { return errors.ErrUnsupported }
func (*benchSocket) Read(func(fd uintptr) bool) error  { return errors.ErrUnsupported }
func (*benchSocket) Write(func(fd uintptr) bool) error { return errors.ErrUnsupported }

// newSecureTransport returns a transport over a secureBench with eth0 enabled and not
// open. during, when it is not nil, runs inside the securer.
func newSecureTransport(t *testing.T, during func(*Transport)) (*Transport, *secureBench) {
	t.Helper()
	bench := &secureBench{fail: make(map[string]error)}
	tr := New(bench)
	tr.SetSecurer(func(ifindex int, name string) error {
		if ifindex != 10 || name != "eth0" {
			t.Errorf("the securer got interface %q with index %d, want eth0 with 10", name, ifindex)
		}
		if during != nil {
			during(tr)
		}
		return bench.step(stepSecure)
	})
	tr.OnInterfaceUp(func(int, string) { _ = bench.step(stepUp) })
	tr.OnInterfaceDown(func(int, string) { _ = bench.step(stepDown) })
	tr.EnableInterface("eth0", 0)
	t.Cleanup(tr.Close)
	return tr, bench
}

// requireNotOpen fails when the transport still gives access to eth0.
func requireNotOpen(t *testing.T, tr *Transport) {
	t.Helper()
	if tr.InterfaceOpen("eth0") {
		t.Error("eth0 is open")
	}
	if _, _, ok := tr.InterfaceSource("eth0"); ok {
		t.Error("InterfaceSource still answers for the closed socket")
	}
	if _, err := tr.InterfaceSocket("eth0"); !errors.Is(err, ErrInterfaceNotOpen) {
		t.Errorf("InterfaceSocket answers %v for the closed socket, want ErrInterfaceNotOpen", err)
	}
}

// TestOSPFv3TransportRefusedSecurerClosesTheSocket makes the securer refuse eth0 and then
// accept it.
//
// VALIDATES: a refusal closes the socket, reaches the caller, and joins no group; the next
// rescan opens the interface in the order secure, discard, join.
// PREVENTS: an interface that receives OSPF without the protection it is configured with
// (RFC 4552 Section 3).
func TestOSPFv3TransportRefusedSecurerClosesTheSocket(t *testing.T) {
	tr, bench := newSecureTransport(t, nil)
	refused := errors.New("no IPsec")
	bench.fail[stepSecure] = refused

	if err := tr.HandleLinkUp("eth0"); !errors.Is(err, refused) {
		t.Fatalf("HandleLinkUp = %v, want the securer's error", err)
	}
	if got, want := bench.take(), []string{stepOpen, stepSecure, stepClose}; !slices.Equal(got, want) {
		t.Fatalf("a refused interface took the steps %v, want %v", got, want)
	}
	requireNotOpen(t, tr)

	delete(bench.fail, stepSecure)
	tr.RescanInterfaces()
	if got, want := bench.take(), []string{stepOpen, stepSecure, stepDiscard, stepJoin, stepUp}; !slices.Equal(got, want) {
		t.Fatalf("the rescan took the steps %v, want %v", got, want)
	}
	if !tr.InterfaceOpen("eth0") {
		t.Fatal("eth0 stays closed after the securer accepted it")
	}
}

// TestOSPFv3TransportAnswersWhileTheSecurerRuns reads the lookups from inside the securer.
//
// VALIDATES: InterfaceSource and InterfaceSocket answer for the interface that is being
// secured, and for no other one, while the interface is not open yet.
// PREVENTS: an IPsec installer that finds neither the address nor the socket it protects,
// so that no interface with an ipsec block ever opens.
func TestOSPFv3TransportAnswersWhileTheSecurerRuns(t *testing.T) {
	var bench *secureBench
	runs := 0
	lookUp := func(tr *Transport) {
		src, ifindex, ok := tr.InterfaceSource("eth0")
		if !ok || src != netip.MustParseAddr("fe80::1") || ifindex != 10 {
			t.Errorf("InterfaceSource(eth0) = %v, %d, %v, want fe80::1, 10, true", src, ifindex, ok)
		}
		socket, err := tr.InterfaceSocket("eth0")
		if err != nil {
			t.Errorf("InterfaceSocket(eth0): %v", err)
		}
		if socket != syscall.RawConn(&bench.socket) {
			t.Error("InterfaceSocket(eth0) is not the socket the backend opened")
		}
		if _, _, ok := tr.InterfaceSource("eth1"); ok {
			t.Error("InterfaceSource answers for eth1, which no socket belongs to")
		}
		if _, err := tr.InterfaceSocket("eth1"); !errors.Is(err, ErrInterfaceNotOpen) {
			t.Errorf("InterfaceSocket(eth1) = %v, want ErrInterfaceNotOpen", err)
		}
	}
	tr, opened := newSecureTransport(t, func(tr *Transport) {
		runs++
		if tr.InterfaceOpen("eth0") {
			t.Error("eth0 is open before it is secured")
		}
		lookUp(tr)
	})
	bench = opened

	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if runs != 1 {
		t.Fatalf("the securer ran %d times, want 1", runs)
	}
	lookUp(tr) // and once the interface is open
}

// TestOSPFv3TransportFailureAfterTheSecurerClosesFirst makes each step after the securer
// fail.
//
// VALIDATES: the socket closes before the down callback, which takes the protection off,
// and the interface does not open.
// PREVENTS: an open socket whose protection is gone, and kernel entries that stay for an
// interface OSPFv3 does not use.
func TestOSPFv3TransportFailureAfterTheSecurerClosesFirst(t *testing.T) {
	for _, tc := range []struct {
		step string
		want []string
	}{
		{stepDiscard, []string{stepOpen, stepSecure, stepDiscard, stepClose, stepDown}},
		{stepJoin, []string{stepOpen, stepSecure, stepDiscard, stepJoin, stepClose, stepDown}},
	} {
		t.Run(tc.step, func(t *testing.T) {
			tr, bench := newSecureTransport(t, nil)
			broken := errors.New("the kernel refused")
			bench.fail[tc.step] = broken

			if err := tr.HandleLinkUp("eth0"); !errors.Is(err, broken) {
				t.Fatalf("HandleLinkUp = %v, want the error of the failed step", err)
			}
			if got := bench.take(); !slices.Equal(got, tc.want) {
				t.Fatalf("the steps were %v, want %v", got, tc.want)
			}
			requireNotOpen(t, tr)
		})
	}
}

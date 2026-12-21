// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- what a close, a rescan and a new address do to a socket
// Related: secure_test.go -- secureBench, the backend that records the steps
// Related: transport.go -- Close, RescanInterfaces, closeMoved and rxLoop, the code under test
package transport

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestOSPFv3TransportCloseDuringASecurer closes the transport while an interface is being
// secured.
//
// VALIDATES: the interface does not open, its protection is taken off, and Close returns.
// PREVENTS: a stop of Ze that hangs, because nothing ends the reader of an interface that
// opened after Close looked.
func TestOSPFv3TransportCloseDuringASecurer(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	tr, bench := newSecureTransport(t, func(*Transport) {
		close(entered)
		<-release
	})
	opened := make(chan error, 1)
	tr.wg.Go(func() { opened <- tr.HandleLinkUp("eth0") }) // as a rescan does
	<-entered
	closed := make(chan struct{})
	go func() {
		tr.Close()
		close(closed)
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		tr.mu.Lock()
		started := tr.closed
		tr.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Close did not start")
		}
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs")
	}
	if err := <-opened; err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if got, want := bench.take(), []string{stepOpen, stepSecure, stepDiscard, stepJoin, stepClose, stepDown}; !slices.Equal(got, want) {
		t.Fatalf("the steps were %v, want %v", got, want)
	}
	requireNotOpen(t, tr)
}

// TestOSPFv3TransportRescanLogsAFailureOnce lets one fault last over several rescans.
//
// VALIDATES: a rescan says nothing about the failure the first caller already got, and logs
// a different one once.
// PREVENTS: the same line every 30 seconds for as long as a fault lasts.
func TestOSPFv3TransportRescanLogsAFailureOnce(t *testing.T) {
	var log bytes.Buffer
	previous := logger()
	SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { SetLogger(previous) })

	tr, bench := newSecureTransport(t, nil)
	bench.fail[stepSecure] = errors.New("no IPsec")
	if err := tr.HandleLinkUp("eth0"); err == nil {
		t.Fatal("HandleLinkUp opened an interface the securer refused")
	}
	tr.RescanInterfaces()
	tr.RescanInterfaces()
	if got := log.String(); got != "" {
		t.Fatalf("the rescan repeats a failure its caller knows:\n%s", got)
	}
	bench.fail[stepSecure] = errors.New("no link-local")
	tr.RescanInterfaces()
	tr.RescanInterfaces()
	if got := strings.Count(log.String(), "no link-local"); got != 1 {
		t.Fatalf("%d lines about the new failure, want 1:\n%s", got, log.String())
	}
}

// movedBackend opens handles whose address goes away when gone is set, and that send from
// another address when source is set. A new handle has neither.
type movedBackend struct {
	*secureBench
	gone    bool
	source  netip.Addr
	readErr error // what a read of the interface's addresses answers
}

type movedHandle struct {
	InterfaceHandle
	backend *movedBackend
}

func (h movedHandle) SourceGone(source netip.Addr) (bool, error) {
	if source != h.InterfaceHandle.LinkLocalSource() {
		return false, errors.New("the transport asks about an address the interface was not opened with")
	}
	return h.backend.gone, h.backend.readErr
}

func (h movedHandle) LinkLocalSource() netip.Addr {
	if h.backend.source.IsValid() {
		return h.backend.source
	}
	return h.InterfaceHandle.LinkLocalSource()
}

func (b *movedBackend) OpenInterface(name string, drops DropRecorder) (InterfaceHandle, error) {
	handle, err := b.secureBench.OpenInterface(name, drops)
	b.gone, b.source = false, netip.Addr{}
	return movedHandle{InterfaceHandle: handle, backend: b}, err
}

// TestOSPFv3TransportOpensAgainForANewLinkLocal takes the interface's address away, and
// changes the source while the old address stays.
//
// VALIDATES: the next rescan closes the interface, takes its protection off, and secures
// and opens it again. A rescan with the address in place, or one that cannot read the
// addresses, does nothing.
// PREVENTS: an interface whose neighbors send to an address no IPsec SA covers.
func TestOSPFv3TransportOpensAgainForANewLinkLocal(t *testing.T) {
	for name, move := range map[string]func(*movedBackend){
		"the address is gone":    func(b *movedBackend) { b.gone = true },
		"the source has changed": func(b *movedBackend) { b.source = netip.MustParseAddr("fe80::2") },
	} {
		t.Run(name, func(t *testing.T) {
			tr, bench := newSecureTransport(t, nil)
			backend := &movedBackend{secureBench: bench}
			tr.backend = backend
			if err := tr.HandleLinkUp("eth0"); err != nil {
				t.Fatalf("HandleLinkUp: %v", err)
			}
			bench.take()
			for _, unread := range []error{nil, errors.New("no answer")} {
				backend.readErr = unread
				tr.RescanInterfaces()
				if got := bench.take(); len(got) != 0 {
					t.Fatalf("a rescan with the read error %v took the steps %v", unread, got)
				}
			}
			backend.readErr = nil
			move(backend)
			if source, _, ok := tr.InterfaceSource("eth0"); !ok || source != netip.MustParseAddr("fe80::1") {
				t.Fatalf("InterfaceSource = %v, %v, want the address eth0 was secured with", source, ok)
			}
			tr.RescanInterfaces()
			if got, want := bench.take(), []string{stepClose, stepDown, stepOpen, stepSecure, stepJoin, stepUp}; !slices.Equal(got, want) {
				t.Fatalf("the steps were %v, want %v", got, want)
			}
		})
	}
}

// TestOSPFv3TransportMarksPacketsOfAClosedSocket leaves a packet in the receive queue while
// its socket closes and the interface opens again.
//
// VALIDATES: the packet of the closed socket is stale, and one of the new socket is not.
// PREVENTS: a clear packet that reaches OSPF after the interface got its IPsec.
func TestOSPFv3TransportMarksPacketsOfAClosedSocket(t *testing.T) {
	backend := newFakeBackend()
	tr := New(backend)
	t.Cleanup(tr.Close)
	tr.EnableInterface("eth0", 0)
	receive := func() RawPacket {
		t.Helper()
		if err := tr.HandleLinkUp("eth0"); err != nil {
			t.Fatalf("HandleLinkUp: %v", err)
		}
		backend.handles["eth0"].recv <- RawPacket{Payload: ospfv3Packet(1, 0)}
		select {
		case got := <-tr.Receive():
			return got
		case <-time.After(5 * time.Second):
			t.Fatal("the packet did not arrive")
			return RawPacket{}
		}
	}
	first := receive()
	if first.Stale() {
		t.Fatal("a packet of the open socket is stale")
	}
	if err := tr.HandleLinkDown("eth0"); err != nil {
		t.Fatalf("HandleLinkDown: %v", err)
	}
	second := receive()
	if !first.Stale() {
		t.Error("the packet of the closed socket is not stale")
	}
	if second.Stale() {
		t.Error("the packet of the new socket is stale")
	}
}

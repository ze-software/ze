// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- transport orchestrator tests

package transport

import (
	"bytes"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeBackend struct {
	handles map[string]*fakeHandle
	opens   []string
}

func newFakeBackend() *fakeBackend { return &fakeBackend{handles: make(map[string]*fakeHandle)} }

func (b *fakeBackend) OpenInterface(name string, _ dropRecorder) (InterfaceHandle, error) {
	h := &fakeHandle{ifindex: len(b.opens) + 10, recv: make(chan RawPacket, 4)}
	b.handles[name] = h
	b.opens = append(b.opens, name)
	return h, nil
}

type blockingBackend struct {
	opened  chan struct{}
	release chan struct{}
	handle  *fakeHandle
}

func (b *blockingBackend) OpenInterface(name string, _ dropRecorder) (InterfaceHandle, error) {
	close(b.opened)
	<-b.release
	b.handle = &fakeHandle{ifindex: 20, recv: make(chan RawPacket, 4)}
	return b.handle, nil
}

type fakeHandle struct {
	ifindex int
	recv    chan RawPacket
	closed  bool
	joins   []netip.Addr
	leaves  []netip.Addr
	sends   []fakeSend
	routed  []fakeSend
}

type fakeSend struct {
	dst     netip.Addr
	payload []byte
}

func (h *fakeHandle) IfIndex() int           { return h.ifindex }
func (h *fakeHandle) Recv() <-chan RawPacket { return h.recv }
func (h *fakeHandle) JoinAllSPFRouters() error {
	h.joins = append(h.joins, AllSPFRouters)
	return nil
}
func (h *fakeHandle) JoinAllDRouters() error {
	h.joins = append(h.joins, AllDRouters)
	return nil
}
func (h *fakeHandle) LeaveAllDRouters() error {
	h.leaves = append(h.leaves, AllDRouters)
	return nil
}
func (h *fakeHandle) Send(dst netip.Addr, payload []byte) error {
	cp := append([]byte(nil), payload...)
	h.sends = append(h.sends, fakeSend{dst: dst, payload: cp})
	return nil
}

// SendRouted records a routed (TTL > 1) send, satisfying the routedSender capability so
// SendPacketRouted takes the routed path rather than the TTL-1 link-local Send.
func (h *fakeHandle) SendRouted(dst netip.Addr, payload []byte) error {
	cp := append([]byte(nil), payload...)
	h.routed = append(h.routed, fakeSend{dst: dst, payload: cp})
	return nil
}
func (h *fakeHandle) Close() error {
	if !h.closed {
		h.closed = true
		close(h.recv)
	}
	return nil
}

func TestStripIPv4Header(t *testing.T) {
	packet := []byte{
		0x45, 0, 0, 24, 0, 0, 0, 0, 1, Protocol, 0, 0,
		192, 0, 2, 1, 224, 0, 0, 5,
		0xde, 0xad, 0xbe, 0xef,
	}
	payload, src, ok := StripIPv4Header(packet)
	if !ok || src != netip.MustParseAddr("192.0.2.1") || !bytes.Equal(payload, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("StripIPv4Header = payload % x src %v ok %v", payload, src, ok)
	}
	if _, _, ok := StripIPv4Header(packet[:10]); ok {
		t.Fatalf("short datagram accepted")
	}
	badIHL := append([]byte(nil), packet...)
	badIHL[0] = 0x44
	if _, _, ok := StripIPv4Header(badIHL); ok {
		t.Fatalf("IHL < 20 accepted")
	}
	badIHL[0] = 0x4f
	if _, _, ok := StripIPv4Header(badIHL); ok {
		t.Fatalf("IHL overrun accepted")
	}
}

func TestMulticastGroupConstants(t *testing.T) {
	if Protocol != 89 || AllSPFRouters.String() != "224.0.0.5" || AllDRouters.String() != "224.0.0.6" {
		t.Fatalf("wrong OSPF constants: proto=%d all=%s dr=%s", Protocol, AllSPFRouters, AllDRouters)
	}
}

func TestPacketTypeLabel(t *testing.T) {
	cases := []struct {
		payload []byte
		want    string
	}{
		{[]byte{2, 1}, "hello"},
		{[]byte{2, 2}, "dbdesc"},
		{[]byte{2, 3}, "lsreq"},
		{[]byte{2, 4}, "lsupdate"},
		{[]byte{2, 5}, "lsack"},
		{[]byte{2, 99}, "unknown"},
		{[]byte{2}, "short"},
	}
	for _, tc := range cases {
		if got := packetTypeLabel(tc.payload); got != tc.want {
			t.Fatalf("packetTypeLabel(% x) = %s, want %s", tc.payload, got, tc.want)
		}
	}
}

func TestOSPFTransportOpenOnLinkUp(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if !tr.InterfaceOpen("eth0") || tr.OpenInterfaceCount() != 1 {
		t.Fatalf("interface not open")
	}
	if len(fb.handles["eth0"].joins) != 1 || fb.handles["eth0"].joins[0] != AllSPFRouters {
		t.Fatalf("AllSPFRouters not joined: %+v", fb.handles["eth0"].joins)
	}
}

func TestOSPFTransportDoesNotPublishDisabledInterfaceAfterSlowOpen(t *testing.T) {
	backend := &blockingBackend{opened: make(chan struct{}), release: make(chan struct{})}
	tr := New(backend)
	tr.EnableInterface("eth0", 0)
	errCh := make(chan error, 1)
	go func() { errCh <- tr.HandleLinkUp("eth0") }()
	<-backend.opened
	tr.DisableInterface("eth0")
	close(backend.release)
	if err := <-errCh; err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if tr.InterfaceOpen("eth0") {
		t.Fatal("disabled interface was published after slow open")
	}
	if backend.handle == nil || !backend.handle.closed {
		t.Fatalf("disabled interface handle not closed: %#v", backend.handle)
	}
}

func TestOSPFTransportSendMulticastDoesNotAlterPayload(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	payload := []byte{1, 2, 3, 4}
	if err := tr.SendPacket("eth0", AllSPFRouters, payload); err != nil {
		t.Fatalf("SendPacket: %v", err)
	}
	got := fb.handles["eth0"].sends[0]
	if got.dst != AllSPFRouters || !bytes.Equal(got.payload, payload) {
		t.Fatalf("send = dst %v payload % x", got.dst, got.payload)
	}
	payload[0] = 9
	if got.payload[0] != 1 {
		t.Fatalf("fake should capture original payload copy")
	}
}

func TestOSPFTransportSendUnicastDoesNotAlterPayload(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	payload := []byte{2, 2, 0, 24}
	dst := netip.MustParseAddr("192.0.2.2")
	if err := tr.SendPacket("eth0", dst, payload); err != nil {
		t.Fatalf("SendPacket: %v", err)
	}
	got := fb.handles["eth0"].sends[0]
	if got.dst != dst || !bytes.Equal(got.payload, payload) {
		t.Fatalf("send = dst %v payload % x", got.dst, got.payload)
	}
}

// VALIDATES: spec-ospf-ext-7 AC-6 / A-7 / R-1 -- a virtual-link send takes the routed path
// (SendRouted, TTL > 1), distinct from the TTL-1 link-local Send used for normal OSPF.
func TestVirtualLinkSendUsesRoutedTTL(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	dst := netip.MustParseAddr("172.16.0.2")
	payload := []byte{1, 2, 3, 4}
	if err := tr.SendPacketRouted("eth0", dst, netip.Addr{}, payload); err != nil {
		t.Fatalf("SendPacketRouted: %v", err)
	}
	h := fb.handles["eth0"]
	if len(h.routed) != 1 || h.routed[0].dst != dst || !bytes.Equal(h.routed[0].payload, payload) {
		t.Fatalf("routed send not used: routed=%+v", h.routed)
	}
	if len(h.sends) != 0 {
		t.Fatalf("virtual-link packet leaked onto the TTL-1 link-local path: %+v", h.sends)
	}
	// An IPv6 destination is rejected by the IPv4 routed path.
	if err := tr.SendPacketRouted("eth0", netip.MustParseAddr("2001:db8::1"), netip.Addr{}, payload); !errors.Is(err, ErrInvalidDestination) {
		t.Fatalf("IPv6 dst on IPv4 routed send err = %v, want ErrInvalidDestination", err)
	}
}

// A signer refusal must never reach either socket send path, while a signer
// returning wire bytes must still reach the selected path unchanged.
func TestOSPFTransportSignerRefusal(t *testing.T) {
	for _, routed := range []bool{false, true} {
		name := "link-local"
		if routed {
			name = "routed"
		}
		t.Run(name, func(t *testing.T) {
			fb := newFakeBackend()
			tr := New(fb)
			defer tr.Close()
			tr.EnableInterface("eth0", 0)
			if err := tr.HandleLinkUp("eth0"); err != nil {
				t.Fatal(err)
			}
			dst := netip.MustParseAddr("192.0.2.2")
			payload := []byte{2, 1, 0, 24}
			send := func() error {
				if routed {
					return tr.SendPacketRouted("eth0", dst, netip.Addr{}, payload)
				}
				return tr.SendPacket("eth0", dst, payload)
			}
			tr.SetSigner(func(string, []byte) []byte { return nil })
			if err := send(); !errors.Is(err, errSigningRefused) {
				t.Fatalf("refused send error = %v, want signing refusal", err)
			}
			h := fb.handles["eth0"]
			if len(h.sends) != 0 {
				t.Fatal("signer refusal reached the link-local socket")
			}
			if len(h.routed) != 0 {
				t.Fatal("signer refusal reached the routed socket")
			}
			tr.SetSigner(func(_ string, wire []byte) []byte { return wire })
			if err := send(); err != nil {
				t.Fatal(err)
			}
			sends := h.sends
			if routed {
				sends = h.routed
				if len(h.sends) != 0 {
					t.Fatal("routed control packet reached the link-local socket")
				}
			}
			if len(sends) != 1 {
				t.Fatalf("socket sends = %d, want 1", len(sends))
			}
			if !bytes.Equal(sends[0].payload, payload) {
				t.Fatalf("socket payload = %x, want %x", sends[0].payload, payload)
			}
		})
	}
}

func TestOSPFTransportJoinLeaveAllDRouters(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	if err := tr.JoinAllDRouters("eth0"); err != nil {
		t.Fatalf("JoinAllDRouters: %v", err)
	}
	if err := tr.LeaveAllDRouters("eth0"); err != nil {
		t.Fatalf("LeaveAllDRouters: %v", err)
	}
	h := fb.handles["eth0"]
	if h.joins[len(h.joins)-1] != AllDRouters || h.leaves[len(h.leaves)-1] != AllDRouters {
		t.Fatalf("DR group join/leave wrong: joins=%v leaves=%v", h.joins, h.leaves)
	}
}

func TestOSPFTransportReceiveDispatchByIfindex(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	h := fb.handles["eth0"]
	want := RawPacket{IfIndex: h.ifindex, Src: netip.MustParseAddr("192.0.2.1"), Payload: []byte{2, 1}}
	h.recv <- want
	select {
	case got := <-tr.Receive():
		if got.IfIndex != want.IfIndex || got.Src != want.Src || !bytes.Equal(got.Payload, want.Payload) {
			t.Fatalf("receive = %+v, want %+v", got, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for receive")
	}
}

func TestOSPFTransportCloseOnLinkDown(t *testing.T) {
	fb := newFakeBackend()
	tr := New(fb)
	tr.EnableInterface("eth0", 0)
	var downIf int
	tr.OnInterfaceDown(func(ifindex int, name string) { downIf = ifindex })
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp: %v", err)
	}
	h := fb.handles["eth0"]
	if err := tr.HandleLinkDown("eth0"); err != nil {
		t.Fatalf("HandleLinkDown: %v", err)
	}
	if tr.InterfaceOpen("eth0") || !h.closed || downIf != h.ifindex {
		t.Fatalf("down did not close: open=%v closed=%v downIf=%d", tr.InterfaceOpen("eth0"), h.closed, downIf)
	}
}

func TestOSPFTransportErrors(t *testing.T) {
	tr := New(newFakeBackend())
	if err := tr.SendPacket("missing", AllSPFRouters, []byte{1}); !errors.Is(err, ErrInterfaceNotOpen) {
		t.Fatalf("SendPacket unopened err = %v", err)
	}
	if err := tr.SendPacket("missing", netip.MustParseAddr("2001:db8::1"), []byte{1}); !errors.Is(err, ErrInvalidDestination) {
		t.Fatalf("SendPacket IPv6 err = %v", err)
	}
}

type rebindHandle struct {
	*fakeHandle
	onClose func()
}

func (h *rebindHandle) Close() error {
	if h.onClose != nil {
		h.onClose()
	}
	return h.fakeHandle.Close()
}

type rebindBackend struct {
	mu       sync.Mutex
	ctlIndex map[string]int
	ctlErr   map[string]error
	openErr  map[string]error
	handles  map[string][]*rebindHandle
	opens    map[string]int
	onClose  func(name string, h *rebindHandle)
}

func newRebindBackend() *rebindBackend {
	return &rebindBackend{
		ctlIndex: make(map[string]int),
		ctlErr:   make(map[string]error),
		openErr:  make(map[string]error),
		handles:  make(map[string][]*rebindHandle),
		opens:    make(map[string]int),
	}
}

func (b *rebindBackend) setControl(name string, idx int, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ctlIndex[name] = idx
	b.ctlErr[name] = err
}

func (b *rebindBackend) setOpenError(name string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.openErr[name] = err
}

func (b *rebindBackend) ControlIndex(name string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ctlErr[name]; err != nil {
		return 0, err
	}
	idx, ok := b.ctlIndex[name]
	if !ok {
		return 0, errors.New("not resolved")
	}
	return idx, nil
}

func (b *rebindBackend) OpenInterface(name string, _ dropRecorder) (InterfaceHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.openErr[name]; err != nil {
		return nil, err
	}
	idx := b.ctlIndex[name]
	b.opens[name]++
	fh := &fakeHandle{ifindex: idx, recv: make(chan RawPacket, 4)}
	rh := &rebindHandle{fakeHandle: fh}
	rh.onClose = func() {
		b.mu.Lock()
		cb := b.onClose
		b.mu.Unlock()
		if cb != nil {
			cb(name, rh)
		}
	}
	b.handles[name] = append(b.handles[name], rh)
	return rh, nil
}

// VALIDATES: spec-vpp-failure-lifecycle AC-32 -- an up event for an already-open
// interface whose control device moved to a new kernel ifindex opens a new
// handle, closes the old handle, updates the ifindex map, and never calls OnInterfaceDown.
func TestUpUnderNewIndexRebindsOpenInterface(t *testing.T) {
	rb := newRebindBackend()
	rb.setControl("eth0", 10, nil)
	tr := New(rb)
	t.Cleanup(tr.Close)

	var ups, downs int
	tr.OnInterfaceUp(func(int, string) { ups++ })
	tr.OnInterfaceDown(func(int, string) { downs++ })
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	oldH := rb.handles["eth0"][0]

	rb.setControl("eth0", 20, nil)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("rebind HandleLinkUp: %v", err)
	}
	if downs != 0 {
		t.Fatalf("OnInterfaceDown called %d times during rebind, want 0", downs)
	}
	if ups != 1 {
		t.Fatalf("OnInterfaceUp called %d times, want 1 (initial open only)", ups)
	}
	if !oldH.closed {
		t.Fatal("old handle was not closed after rebind")
	}
	if len(rb.handles["eth0"]) != 2 {
		t.Fatalf("open count = %d, want 2", len(rb.handles["eth0"]))
	}
	newH := rb.handles["eth0"][1]
	if newH.ifindex != 20 || !slices.Contains(newH.joins, AllSPFRouters) {
		t.Fatalf("new handle = %+v, want ifindex 20 with AllSPFRouters joined", newH)
	}
	if got, ok := tr.InterfaceNameByIfIndex(20); !ok || got != "eth0" {
		t.Fatalf("InterfaceNameByIfIndex(20) = (%q, %v), want (eth0, true)", got, ok)
	}
	if got, ok := tr.InterfaceNameByIfIndex(10); ok {
		t.Fatalf("InterfaceNameByIfIndex(10) = (%q, true), want stale index gone", got)
	}
	if err := tr.SendPacket("eth0", AllSPFRouters, []byte{2, 1, 0, 24}); err != nil {
		t.Fatalf("SendPacket after rebind: %v", err)
	}
	if len(newH.sends) != 1 || len(oldH.sends) != 0 {
		t.Fatalf("sends after rebind: new=%d old=%d, want 1 and 0", len(newH.sends), len(oldH.sends))
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 -- an up event for an open interface
// whose control device kept its kernel ifindex is a no-op.
func TestUpUnderSameIndexChangesNothing(t *testing.T) {
	rb := newRebindBackend()
	rb.setControl("eth0", 10, nil)
	tr := New(rb)
	t.Cleanup(tr.Close)

	var downs int
	tr.OnInterfaceDown(func(int, string) { downs++ })
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("repeat HandleLinkUp: %v", err)
	}
	if rb.opens["eth0"] != 1 {
		t.Fatalf("OpenInterface called %d times, want 1", rb.opens["eth0"])
	}
	if rb.handles["eth0"][0].closed {
		t.Fatal("existing handle was closed under same ifindex")
	}
	if downs != 0 {
		t.Fatalf("downs = %d, want 0", downs)
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 -- RescanInterfaces rebinds an
// open interface whose control device moved even when no link event arrived.
func TestRescanRebindsMovedInterface(t *testing.T) {
	rb := newRebindBackend()
	rb.setControl("eth0", 10, nil)
	tr := New(rb)
	t.Cleanup(tr.Close)

	var downs int
	tr.OnInterfaceDown(func(int, string) { downs++ })
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	oldH := rb.handles["eth0"][0]

	rb.setControl("eth0", 25, nil)
	tr.RescanInterfaces()

	if !oldH.closed {
		t.Fatal("RescanInterfaces did not close old handle on moved control device")
	}
	if downs != 0 {
		t.Fatalf("downs = %d, want 0", downs)
	}
	if got, ok := tr.InterfaceNameByIfIndex(25); !ok || got != "eth0" {
		t.Fatalf("InterfaceNameByIfIndex(25) = (%q, %v), want (eth0, true)", got, ok)
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 -- if resolving the moved control
// device or opening the new handle fails, the old handle stays open, no down
// callback runs, and the next up event completes the rebind.
func TestFailedRebindKeepsOldHandle(t *testing.T) {
	rb := newRebindBackend()
	rb.setControl("eth0", 10, nil)
	tr := New(rb)
	t.Cleanup(tr.Close)

	var downs int
	tr.OnInterfaceDown(func(int, string) { downs++ })
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("initial HandleLinkUp: %v", err)
	}
	oldH := rb.handles["eth0"][0]

	// First failure: control device temporarily absent while TAP recreates.
	rb.setControl("eth0", 0, errors.New("tap recreating"))
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("HandleLinkUp on temporary resolve error returned %v, want nil", err)
	}
	if oldH.closed || !tr.InterfaceOpen("eth0") || downs != 0 {
		t.Fatalf("old handle disrupted on control resolve error: closed=%v open=%v downs=%d", oldH.closed, tr.InterfaceOpen("eth0"), downs)
	}

	// Second failure: new index resolved, but OpenInterface fails (no IP yet).
	rb.setControl("eth0", 20, nil)
	rb.setOpenError("eth0", errors.New("no ipv4 address yet"))
	if err := tr.HandleLinkUp("eth0"); err == nil {
		t.Fatal("HandleLinkUp succeeded despite OpenInterface error")
	}
	if oldH.closed || !tr.InterfaceOpen("eth0") || downs != 0 {
		t.Fatalf("old handle disrupted on open failure: closed=%v open=%v downs=%d", oldH.closed, tr.InterfaceOpen("eth0"), downs)
	}
	if got, ok := tr.InterfaceNameByIfIndex(10); !ok || got != "eth0" {
		t.Fatalf("InterfaceNameByIfIndex(10) = (%q, %v), want old handle retained", got, ok)
	}

	// Recovery on next event succeeds and swaps to index 20.
	rb.setOpenError("eth0", nil)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("recovery HandleLinkUp: %v", err)
	}
	if !oldH.closed || downs != 0 {
		t.Fatalf("recovery state wrong: oldClosed=%v downs=%d", oldH.closed, downs)
	}
	if got, ok := tr.InterfaceNameByIfIndex(20); !ok || got != "eth0" {
		t.Fatalf("InterfaceNameByIfIndex(20) = (%q, %v), want (eth0, true)", got, ok)
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 -- a rebind rejoins AllDRouters on
// the new handle when and only when the interface held AllDRouters membership.
func TestRebindRejoinsAllDRouters(t *testing.T) {
	t.Run("rejoins when joined before rebind", func(t *testing.T) {
		rb := newRebindBackend()
		rb.setControl("eth0", 10, nil)
		tr := New(rb)
		t.Cleanup(tr.Close)
		tr.EnableInterface("eth0", 0)
		if err := tr.HandleLinkUp("eth0"); err != nil {
			t.Fatal(err)
		}
		if err := tr.JoinAllDRouters("eth0"); err != nil {
			t.Fatal(err)
		}
		rb.setControl("eth0", 20, nil)
		if err := tr.HandleLinkUp("eth0"); err != nil {
			t.Fatal(err)
		}
		newH := rb.handles["eth0"][1]
		if !slices.Contains(newH.joins, AllSPFRouters) || !slices.Contains(newH.joins, AllDRouters) {
			t.Fatalf("new handle joins = %v, want both AllSPFRouters and AllDRouters", newH.joins)
		}
	})

	t.Run("omits AllDRouters when not joined or after leave", func(t *testing.T) {
		rb := newRebindBackend()
		rb.setControl("eth1", 11, nil)
		tr := New(rb)
		t.Cleanup(tr.Close)
		tr.EnableInterface("eth1", 0)
		if err := tr.HandleLinkUp("eth1"); err != nil {
			t.Fatal(err)
		}
		if err := tr.JoinAllDRouters("eth1"); err != nil {
			t.Fatal(err)
		}
		if err := tr.LeaveAllDRouters("eth1"); err != nil {
			t.Fatal(err)
		}
		rb.setControl("eth1", 21, nil)
		if err := tr.HandleLinkUp("eth1"); err != nil {
			t.Fatal(err)
		}
		newH := rb.handles["eth1"][1]
		if slices.Contains(newH.joins, AllDRouters) {
			t.Fatalf("new handle joined AllDRouters after LeaveAllDRouters: %v", newH.joins)
		}
	})
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 -- during rebind, the new state is
// registered and the old stop channel closed BEFORE the old handle is closed,
// so the old reader's exit into receiveEnded invokes no down callback.
func TestRebindRetiresOldStateBeforeClose(t *testing.T) {
	rb := newRebindBackend()
	rb.setControl("eth0", 10, nil)
	tr := New(rb)
	t.Cleanup(tr.Close)

	var downs int
	tr.OnInterfaceDown(func(int, string) { downs++ })
	tr.EnableInterface("eth0", 0)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatal(err)
	}

	tr.mu.Lock()
	oldSt := tr.interfaces["eth0"]
	tr.mu.Unlock()

	var closeChecked bool
	rb.onClose = func(name string, h *rebindHandle) {
		if h.ifindex != 10 {
			return
		}
		closeChecked = true
		tr.mu.Lock()
		cur := tr.interfaces[name]
		tr.mu.Unlock()
		if cur == oldSt || cur == nil || cur.ifindex != 20 {
			t.Fatalf("new state not registered before old handle close: cur=%+v", cur)
		}
		select {
		case <-oldSt.stop:
		default:
			t.Fatal("old stop channel was NOT closed before old handle close")
		}
		// Calling receiveEnded directly on the retired state must also be a no-op.
		tr.receiveEnded(oldSt)
	}

	rb.setControl("eth0", 20, nil)
	if err := tr.HandleLinkUp("eth0"); err != nil {
		t.Fatalf("rebind HandleLinkUp: %v", err)
	}
	if !closeChecked {
		t.Fatal("old handle Close hook did not run")
	}
	if downs != 0 {
		t.Fatalf("OnInterfaceDown called %d times, want 0", downs)
	}
	if !tr.InterfaceOpen("eth0") {
		t.Fatal("interface not open after rebind")
	}
}

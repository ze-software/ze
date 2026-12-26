// Design: docs/research/vpp-deployment-reference.md -- one GoVPP channel per request in flight

package ifacevpp

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
)

// oneAtATime is a channel that refuses a request while another is in flight, as
// the GoVPP contract does for its channels.
type oneAtATime struct {
	progChannel
	mu     sync.Mutex
	busy   bool
	mixed  bool
	closed bool
	fail   error
}

func (c *oneAtATime) begin() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy || c.closed {
		c.mixed = true
	}
	c.busy = true
}

func (c *oneAtATime) SendRequest(api.Message) api.RequestCtx {
	c.begin()
	return &oneReply{ch: c}
}

func (c *oneAtATime) SendMultiRequest(api.Message) api.MultiRequestCtx {
	c.begin()
	return &twoReplies{ch: c}
}

func (c *oneAtATime) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

func (c *oneAtATime) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy = false
}

type oneReply struct{ ch *oneAtATime }

func (r *oneReply) ReceiveReply(api.Message) error {
	r.ch.end()
	return r.ch.fail
}

type twoReplies struct {
	ch   *oneAtATime
	seen int
}

func (r *twoReplies) ReceiveReply(api.Message) (bool, error) {
	r.seen++
	if r.seen < 2 {
		return false, nil
	}
	r.ch.end()
	return true, nil
}

// openedChannels records the channels a set opens.
type openedChannels struct {
	mu   sync.Mutex
	all  []*oneAtATime
	fail error
}

func (o *openedChannels) open() (api.Channel, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	ch := &oneAtATime{fail: o.fail}
	o.all = append(o.all, ch)
	return ch, nil
}

// TestRequestsInFlightNeverShareAChannel covers a commit that reads the
// interfaces while another goroutine reads them too.
//
// VALIDATES: a dump, the requests inside its loop, and the dumps of other
// goroutines each have a channel of their own, and a channel is used again.
// PREVENTS: a reply given to the wrong request, which fails the commit or
// leaves it waiting forever.
func TestRequestsInFlightNeverShareAChannel(t *testing.T) {
	opened := &openedChannels{}
	set := newChannelSet(&oneAtATime{}, opened.open)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 50 {
				dump := set.SendMultiRequest(&interfaces.SwInterfaceDump{})
				for {
					last, err := dump.ReceiveReply(&interfaces.SwInterfaceDetails{})
					if err != nil {
						t.Errorf("dump: %v", err)
						return
					}
					if last {
						break
					}
					if err := set.SendRequest(&interfaces.CreateLoopback{}).ReceiveReply(&interfaces.CreateLoopbackReply{}); err != nil {
						t.Errorf("request inside the dump: %v", err)
					}
				}
			}
		})
	}
	group.Wait()
	if len(opened.all) > 16 {
		t.Errorf("the set opened %d channels for at most 16 requests in flight", len(opened.all))
	}
	set.Close()
	for i, ch := range opened.all {
		if ch.mixed {
			t.Errorf("channel %d carried two requests at once", i)
		}
		if !ch.closed {
			t.Errorf("channel %d is open after Close", i)
		}
	}
}

// TestChannelOfAFailedRequestIsNotUsedAgain covers a reply that comes too late.
//
// VALIDATES: the channel is closed, and a closed set answers its own error.
func TestChannelOfAFailedRequestIsNotUsedAgain(t *testing.T) {
	broken := errors.New("reply timeout")
	opened := &openedChannels{fail: broken}
	set := newChannelSet(&oneAtATime{}, opened.open)
	for range 2 {
		if err := set.SendRequest(&interfaces.CreateLoopback{}).ReceiveReply(&interfaces.CreateLoopbackReply{}); !errors.Is(err, broken) {
			t.Fatalf("request = %v, want the reply timeout", err)
		}
	}
	if len(opened.all) != 2 || !opened.all[0].closed {
		t.Errorf("the set opened %d channels, want 2 with the first one closed", len(opened.all))
	}
	set.Close()
	if _, err := set.SendMultiRequest(&interfaces.SwInterfaceDump{}).ReceiveReply(&interfaces.SwInterfaceDetails{}); !errors.Is(err, errBackendClosed) {
		t.Errorf("dump on a closed set = %v, want errBackendClosed", err)
	}
}

// fakeVPP is a connector and the VPP behind it. As the real connector does, it
// sets the reply limit on a channel before it hands the channel out, and it
// gives each connection a generation of its own.
type fakeVPP struct {
	mu         sync.Mutex
	connected  bool
	generation uint64
	channels   []*fakeVPPChannel
	requests   []api.Message // what VPP received
	nextIndex  interface_types.InterfaceIndex
	links      map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	// failure answers the error a request ends with, and nil for an answer.
	failure func(api.Message) error
	// pairRetval is VPP's answer to the add of an LCP pair.
	pairRetval int32
}

var _ incarnation.Source = (*fakeVPP)(nil)

func (v *fakeVPP) IsConnected() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.connected
}

func (v *fakeVPP) NewChannel() (api.Channel, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.connected {
		return nil, core.ErrNotConnected
	}
	ch := &fakeVPPChannel{vpp: v, generation: v.generation}
	v.channels = append(v.channels, ch)
	ch.events = append(ch.events, "limit")
	return ch, nil
}

func (v *fakeVPP) ConnectionGeneration() (uint64, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.connected {
		return 0, core.ErrNotConnected
	}
	return v.generation, nil
}

func (v *fakeVPP) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errTestNoProcess
}

// setFailure makes each later request end as failure says. Nil answers them all.
func (v *fakeVPP) setFailure(failure func(api.Message) error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.failure = failure
}

func (v *fakeVPP) disconnect() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.connected = false
}

func (v *fakeVPP) reconnect() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.connected = true
	v.generation++
}

func (v *fakeVPP) received() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.requests)
}

// receivedKinds answers the name of each message after the first skip ones.
func (v *fakeVPP) receivedKinds(skip int) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var kinds []string
	for _, msg := range v.requests[skip:] {
		kinds = append(kinds, msg.GetMessageName())
	}
	return kinds
}

// accept records msg, and answers the error its request ends with.
func (v *fakeVPP) accept(ch *fakeVPPChannel, msg api.Message) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	ch.events = append(ch.events, "request")
	if !v.connected || ch.generation != v.generation {
		return core.ErrNotConnected
	}
	v.requests = append(v.requests, msg)
	if v.failure == nil {
		return nil
	}
	return v.failure(msg)
}

// fakeVPPChannel is one channel of a fakeVPP.
type fakeVPPChannel struct {
	vpp        *fakeVPP
	generation uint64
	events     []string // guarded by vpp.mu
	closed     bool     // guarded by vpp.mu
}

func (c *fakeVPPChannel) SendRequest(msg api.Message) api.RequestCtx {
	return &fakeVPPReply{vpp: c.vpp, req: msg, err: c.vpp.accept(c, msg)}
}

func (c *fakeVPPChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	err := c.vpp.accept(c, msg)
	dump, interfaceDump := msg.(*interfaces.SwInterfaceDump)
	if !interfaceDump {
		return &fakeVPPDump{err: err}
	}
	c.vpp.mu.Lock()
	var rows []interfaces.SwInterfaceDetails
	for idx := range c.vpp.links {
		if dump.SwIfIndex == ^interface_types.InterfaceIndex(0) || idx == dump.SwIfIndex {
			rows = append(rows, c.vpp.links[idx])
		}
	}
	c.vpp.mu.Unlock()
	return &fakeVPPDump{err: err, rows: rows}
}

func (c *fakeVPPChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("fakeVPP sends no notification")
}

func (c *fakeVPPChannel) SetReplyTimeout(time.Duration) {
	c.vpp.mu.Lock()
	defer c.vpp.mu.Unlock()
	c.events = append(c.events, "limit")
}

func (c *fakeVPPChannel) CheckCompatiblity(...api.Message) error { return nil }

func (c *fakeVPPChannel) Close() {
	c.vpp.mu.Lock()
	defer c.vpp.mu.Unlock()
	c.closed = true
}

type fakeVPPReply struct {
	vpp *fakeVPP
	req api.Message
	err error
}

func (r *fakeVPPReply) ReceiveReply(msg api.Message) error {
	if r.err != nil {
		return r.err
	}
	r.vpp.mu.Lock()
	defer r.vpp.mu.Unlock()
	if r.vpp.links == nil {
		r.vpp.links = map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{}
	}
	switch reply := msg.(type) {
	case *interfaces.CreateLoopbackReply:
		r.vpp.nextIndex++
		idx := r.vpp.nextIndex
		reply.SwIfIndex = idx
		r.vpp.links[idx] = interfaces.SwInterfaceDetails{SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "loop"}
	case *gre.GreTunnelAddDelReply:
		if req, ok := r.req.(*gre.GreTunnelAddDel); ok && !req.IsAdd {
			delete(r.vpp.links, req.Tunnel.SwIfIndex)
			return nil
		}
		r.vpp.nextIndex++
		idx := r.vpp.nextIndex
		reply.SwIfIndex = idx
		r.vpp.links[idx] = interfaces.SwInterfaceDetails{SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "gre"}
	case *interfaces.SwInterfaceTagAddDelReply:
		if req, ok := r.req.(*interfaces.SwInterfaceTagAddDel); ok {
			if details, held := r.vpp.links[req.SwIfIndex]; held {
				if req.IsAdd {
					details.Tag = req.Tag
				} else {
					details.Tag = ""
				}
				r.vpp.links[req.SwIfIndex] = details
			}
		}
	case *interfaces.DeleteSubifReply:
		if req, ok := r.req.(*interfaces.DeleteSubif); ok {
			delete(r.vpp.links, req.SwIfIndex)
		}
	case *interfaces.DeleteLoopbackReply:
		if req, ok := r.req.(*interfaces.DeleteLoopback); ok {
			delete(r.vpp.links, req.SwIfIndex)
		}
	case *lcp.LcpItfPairAddDelReply:
		reply.Retval = r.vpp.pairRetval
	}
	return nil
}

// fakeVPPDump answers the matching SwInterfaceDetails rows or nothing.
type fakeVPPDump struct {
	err  error
	rows []interfaces.SwInterfaceDetails
	pos  int
}

func (d *fakeVPPDump) ReceiveReply(msg api.Message) (bool, error) {
	if d.err != nil {
		return false, d.err
	}
	if d.pos >= len(d.rows) {
		return true, nil
	}
	if details, ok := msg.(*interfaces.SwInterfaceDetails); ok {
		*details = d.rows[d.pos]
	}
	d.pos++
	return false, nil
}

// newFakeVPPBackend answers a connected VPP that already holds eth0, and the
// backend made by the registered factory over it.
func newFakeVPPBackend(t *testing.T) (*fakeVPP, *vppBackendImpl) {
	t.Helper()
	vpp := &fakeVPP{
		connected:  true,
		generation: 1,
		nextIndex:  100,
		links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
			5: {SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0"},
		},
	}
	t.Cleanup(withConnector(vpp))
	return vpp, newRestoredTestBackend(t)
}

// silence is the failure of a VPP that accepts every message for which match
// answers true and never answers it.
func silence(match func(api.Message) bool) func(api.Message) error {
	return func(msg api.Message) error {
		if match(msg) {
			return core.ErrReplyTimeout
		}
		return nil
	}
}

func everyMessage(api.Message) bool { return true }

func isInterfaceDump(msg api.Message) bool {
	_, ok := msg.(*interfaces.SwInterfaceDump)
	return ok
}

// wantTimeout checks that err is a missing answer, for both sentinels.
func wantTimeout(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, iface.ErrBackendTimeout) {
		t.Errorf("%s = %v, want iface.ErrBackendTimeout", what, err)
	}
	if errors.Is(err, iface.ErrBackendNotConnected) {
		t.Errorf("%s = %v, which also says that there is no connection", what, err)
	}
}

// wantNotConnected checks that err says that the connection is gone, and nothing
// that a caller would take for a silent VPP or for one that is not ready yet.
func wantNotConnected(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, iface.ErrBackendNotConnected) {
		t.Errorf("%s = %v, want iface.ErrBackendNotConnected", what, err)
	}
	if errors.Is(err, iface.ErrBackendTimeout) {
		t.Errorf("%s = %v, which also says that VPP did not answer", what, err)
	}
	if errors.Is(err, iface.ErrBackendNotReady) {
		t.Errorf("%s = %v, which a caller waits for", what, err)
	}
}

// TestChannelSetMarksMissingAnswer covers a VPP that accepts a request and never
// answers it.
//
// VALIDATES: AC-1, the limit is on each channel before its first request. AC-2,
// the error of a request and of a dump matches iface.ErrBackendTimeout and
// core.ErrReplyTimeout, counts once, and closes the channel. AC-10, the next
// request on the same backend works and counts nothing.
// PREVENTS: a silent VPP taken for a refusal, and a late answer given to the
// next request.
func TestChannelSetMarksMissingAnswer(t *testing.T) {
	vpp, b := newFakeVPPBackend(t)
	if err := b.ensureChannel(); err != nil {
		t.Fatalf("ensureChannel: %v", err)
	}
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"request", func() error { return b.CreateDummy("lo1") }},
		{"dump", func() error { _, err := b.ListInterfaces(); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := iface.BackendTimeouts()
			vpp.setFailure(silence(everyMessage))
			err := tc.call()
			wantTimeout(t, tc.name, err)
			if !errors.Is(err, core.ErrReplyTimeout) {
				t.Errorf("%s = %v, want core.ErrReplyTimeout in it", tc.name, err)
			}
			if got := iface.BackendTimeouts() - before; got != 1 {
				t.Errorf("one missing answer counted %d times", got)
			}
			vpp.setFailure(nil)
			if err := tc.call(); err != nil {
				t.Errorf("%s once VPP answers again = %v", tc.name, err)
			}
			if got := iface.BackendTimeouts() - before; got != 1 {
				t.Errorf("the count is %d after an answered request, want 1", got)
			}
		})
	}
	vpp.mu.Lock()
	defer vpp.mu.Unlock()
	closed := 0
	for i, ch := range vpp.channels {
		if ch.events[0] != "limit" {
			t.Errorf("channel %d: %v, want the limit before a request", i, ch.events)
		}
		if ch.closed {
			closed++
		}
	}
	if closed != 2 {
		t.Errorf("%d channels are closed, want the 2 that wait for a late answer", closed)
	}
}

// TestCommitViewKeepsFirstMissingAnswer covers a step of a commit in which VPP
// leaves one request unanswered.
//
// VALIDATES: AC-13 (e), (f) and (g): the view keeps the first missing answer of
// a channel or of an LCP stream, and VPP receives nothing after it; the names of
// the interfaces are read again; a missing answer of `show` counts and does not
// reach the view.
// PREVENTS: a commit that succeeds, or goes on writing, after a read whose error
// nothing reports.
func TestCommitViewKeepsFirstMissingAnswer(t *testing.T) {
	t.Run("the names are read again", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		vpp.setFailure(silence(isInterfaceDump))
		view := b.OpenCommitView()
		wantTimeout(t, "SetAdminUp", view.SetAdminUp("eth0"))
		wantNothingMore(t, vpp, view)
		if err := view.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if err := view.SetAdminUp("eth0"); !errors.Is(err, errViewClosed) {
			t.Errorf("a request on a closed view = %v, want %v", err, errViewClosed)
		}

		vpp.setFailure(nil)
		sent := vpp.received()
		next := b.OpenCommitView()
		if err := next.SetAdminUp("eth0"); err != nil {
			t.Fatalf("SetAdminUp once VPP answers again: %v", err)
		}
		if kinds := vpp.receivedKinds(sent); len(kinds) < 2 || kinds[0] != "sw_interface_dump" {
			t.Errorf("VPP received %v, want the read of the names and then the change", kinds)
		}
		if err := next.MissingAnswer(); err != nil {
			t.Errorf("MissingAnswer = %v, want nil", err)
		}
	})

	for _, tc := range []struct {
		name string
		read func(*testing.T, iface.CommitView) error
	}{
		{"the LCP pair VPP kept", func(_ *testing.T, view iface.CommitView) error {
			sides, ok := view.(iface.HostSideBackend)
			if !ok {
				return errors.New("the view gives no Linux side, and its backend does")
			}
			_, err := sides.EnsureHostSide(iface.HostSideRequest{
				Interface: "eth0", Configured: "eth0", HostName: "eth0", Kind: iface.HostSideOwned,
			})
			return err
		}},
		{"the LCP pair of a session", func(t *testing.T, view iface.CommitView) error {
			reader, ok := view.(iface.LCPPairReader)
			if !ok {
				t.Fatal("the view reads no LCP pair, and its backend does")
			}
			_, err := reader.GetLCPPair(t.Context(), "eth0")
			return err
		}},
		{"the TAPs of every LCP pair", func(t *testing.T, view iface.CommitView) error {
			own, ok := view.(*commitView)
			if !ok {
				t.Fatalf("the view is a %T", view)
			}
			_, err := own.lcpHostTAPs()
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withLCPSettings(t, vppcomp.LCPSettings{Enabled: true})
			stream := openLCPDump(t)
			stream.recvErr = context.DeadlineExceeded
			vpp, b := newFakeVPPBackend(t)
			vpp.pairRetval = int32(api.VALUE_EXIST)
			if err := b.ensureChannel(); err != nil {
				t.Fatalf("ensureChannel: %v", err)
			}
			before := iface.BackendTimeouts()
			view := b.OpenCommitView()
			wantTimeout(t, tc.name, tc.read(t, view))
			if got := iface.BackendTimeouts() - before; got != 1 {
				t.Errorf("one missing answer counted %d times", got)
			}
			if stream.closed != 1 {
				t.Errorf("the stream was closed %d times, want 1", stream.closed)
			}
			wantNothingMore(t, vpp, view)
		})
	}

	t.Run("a missing answer of show is not the commit's", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		view := b.OpenCommitView()
		if err := view.CreateDummy("lo1"); err != nil {
			t.Fatalf("CreateDummy: %v", err)
		}
		before := iface.BackendTimeouts()
		vpp.setFailure(silence(isInterfaceDump))
		_, err := b.ListInterfaces()
		wantTimeout(t, "ListInterfaces", err)
		if got := iface.BackendTimeouts() - before; got != 1 {
			t.Errorf("the missing answer of show counted %d times, want 1", got)
		}
		if err := view.CreateDummy("lo2"); err != nil {
			t.Errorf("CreateDummy after it = %v, want nil", err)
		}
		if err := view.MissingAnswer(); err != nil {
			t.Errorf("MissingAnswer = %v, want nil", err)
		}
	})

	t.Run("the undo sends every request", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		view := b.OpenCommitView()
		if err := view.CreateDummy("lo1"); err != nil {
			t.Fatalf("CreateDummy: %v", err)
		}
		vpp.setFailure(silence(everyMessage))
		wantTimeout(t, "CreateDummy", view.CreateDummy("lo2"))
		if err := view.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if !view.BeginUndo() {
			t.Fatal("BeginUndo = false on the same connection, want true")
		}
		if err := view.MissingAnswer(); err != nil {
			t.Errorf("MissingAnswer as the undo begins = %v, want nil", err)
		}
		wantTimeout(t, "SetAdminDown", view.SetAdminDown("eth0"))
		sent := vpp.received()
		vpp.setFailure(nil)
		if err := view.DeleteInterface("lo1"); err != nil {
			t.Errorf("DeleteInterface after a missing answer of the undo = %v, want nil", err)
		}
		if vpp.received() == sent {
			t.Error("the undo stopped at its first missing answer")
		}
		wantTimeout(t, "MissingAnswer", view.MissingAnswer())
	})
}

// wantNothingMore checks that view kept a missing answer, and sends VPP nothing
// after it.
func wantNothingMore(t *testing.T, vpp *fakeVPP, view iface.CommitView) {
	t.Helper()
	kept := view.MissingAnswer()
	wantTimeout(t, "MissingAnswer", kept)
	sent := vpp.received()
	if err := view.CreateDummy("after"); !errors.Is(err, kept) {
		t.Errorf("a write after the missing answer = %v, want %v", err, kept)
	}
	if _, err := view.ListInterfaces(); !errors.Is(err, kept) {
		t.Errorf("a read after the missing answer = %v, want %v", err, kept)
	}
	if kinds := vpp.receivedKinds(sent); len(kinds) != 0 {
		t.Errorf("VPP received %v after the missing answer, want nothing", kinds)
	}
}

// TestStoredDeleteOutlivesItsView covers a tunnel that one commit makes and a
// later one deletes.
//
// VALIDATES: R-11, the stored delete runs through the view that deletes, not
// through the closed one that created, and a delete VPP did not answer can run
// again.
// PREVENTS: a tunnel that no later commit can delete.
func TestStoredDeleteOutlivesItsView(t *testing.T) {
	vpp, b := newFakeVPPBackend(t)
	first := b.OpenCommitView()
	if err := first.CreateTunnel(iface.TunnelSpec{
		Kind: iface.TunnelKindGRE, Name: "gre1", LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2",
	}); err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	isTunnelDelete := func(msg api.Message) bool {
		change, ok := msg.(*gre.GreTunnelAddDel)
		return ok && !change.IsAdd
	}
	vpp.setFailure(silence(isTunnelDelete))
	second := b.OpenCommitView()
	wantTimeout(t, "DeleteInterface", second.DeleteInterface("gre1"))

	vpp.setFailure(nil)
	sent := vpp.received()
	third := b.OpenCommitView()
	if err := third.DeleteInterface("gre1"); err != nil {
		t.Fatalf("DeleteInterface once VPP answers again: %v", err)
	}
	if kinds := vpp.receivedKinds(sent); !slices.Contains(kinds, "gre_tunnel_add_del") {
		t.Errorf("VPP received %v, want the delete of the tunnel", kinds)
	}
}

// TestCommitViewAfterLostConnection covers a step of a commit that loses its
// connection to VPP.
//
// VALIDATES: AC-18 (a) to (d): the first cause is the error of the step; a lost
// connection matches iface.ErrBackendNotConnected and counts nothing; no request
// of the step reaches the new connection, and its undo reaches the same VPP
// process and not a new one.
// PREVENTS: half a commit sent to a new VPP, whose interfaces have the indexes
// of others.
func TestCommitViewAfterLostConnection(t *testing.T) {
	sameProcess := func(t *testing.T, same bool) {
		t.Helper()
		previous := sameVPPProcess
		sameVPPProcess = func(*incarnation.Tracker, incarnation.Source) bool { return same }
		t.Cleanup(func() { sameVPPProcess = previous })
	}

	t.Run("lost after a missing answer", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		view := b.OpenCommitView()
		vpp.setFailure(silence(everyMessage))
		wantTimeout(t, "CreateDummy", view.CreateDummy("lo1"))
		vpp.disconnect()
		wantTimeout(t, "CreateDummy without a connection", view.CreateDummy("lo2"))
		wantTimeout(t, "MissingAnswer", view.MissingAnswer())
	})

	t.Run("gone before the first request", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		if err := b.ensureChannel(); err != nil {
			t.Fatalf("ensureChannel: %v", err)
		}
		vpp.disconnect()
		before, sent := iface.BackendTimeouts(), vpp.received()
		view := b.OpenCommitView()
		wantNotConnected(t, "CreateDummy", view.CreateDummy("lo1"))
		wantNotConnected(t, "MissingAnswer", view.MissingAnswer())
		if vpp.received() != sent || iface.BackendTimeouts() != before {
			t.Error("a request that was not sent reached VPP, or counts as a missing answer")
		}
	})

	t.Run("never connected", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		vpp.disconnect()
		view := b.OpenCommitView()
		if err := view.CreateDummy("lo1"); !errors.Is(err, iface.ErrBackendNotReady) || errors.Is(err, iface.ErrBackendNotConnected) {
			t.Errorf("CreateDummy = %v, want iface.ErrBackendNotReady alone", err)
		}
		if err := view.MissingAnswer(); err != nil {
			t.Errorf("MissingAnswer = %v, want nil, because the apply waits for VPP", err)
		}
	})

	for _, tc := range []struct {
		name string
		same bool
	}{{"made again to a new process", false}, {"made again to the same process", true}} {
		t.Run(tc.name, func(t *testing.T) {
			sameProcess(t, tc.same)
			vpp, b := newFakeVPPBackend(t)
			view := b.OpenCommitView()
			if err := view.CreateDummy("lo1"); err != nil {
				t.Fatalf("CreateDummy: %v", err)
			}
			vpp.disconnect()
			vpp.reconnect()
			before, sent := iface.BackendTimeouts(), vpp.received()
			wantNotConnected(t, "CreateDummy", view.CreateDummy("lo2"))
			wantNotConnected(t, "MissingAnswer", view.MissingAnswer())
			if kinds := vpp.receivedKinds(sent); len(kinds) != 0 {
				t.Errorf("the new connection received %v, want nothing", kinds)
			}
			if got := iface.BackendTimeouts() - before; got != 0 {
				t.Errorf("a lost connection counted %d missing answers", got)
			}

			if got := view.BeginUndo(); got != tc.same {
				t.Fatalf("BeginUndo = %t, want %t", got, tc.same)
			}
			err := view.DeleteInterface("lo1")
			if tc.same {
				if err != nil {
					t.Errorf("the undo on the same process = %v, want nil", err)
				}
				if vpp.received() == sent {
					t.Error("the undo sent nothing to the same process")
				}
				return
			}
			wantNotConnected(t, "an undo on a new process", err)
			if kinds := vpp.receivedKinds(sent); len(kinds) != 0 {
				t.Errorf("the new process received %v, want nothing", kinds)
			}
		})
	}

	t.Run("a new process before the step", func(t *testing.T) {
		sameProcess(t, false)
		vpp, b := newFakeVPPBackend(t)
		if err := b.ensureChannel(); err != nil {
			t.Fatalf("ensureChannel: %v", err)
		}
		vpp.disconnect()
		vpp.reconnect()
		sent := vpp.received()
		view := b.OpenCommitView()
		wantNotConnected(t, "CreateDummy", view.CreateDummy("lo1"))
		if vpp.received() != sent {
			t.Error("a step sent a request to a VPP that this backend did not program")
		}
	})

	t.Run("the backend was replaced", func(t *testing.T) {
		_, b := newFakeVPPBackend(t)
		view := b.OpenCommitView()
		if err := view.CreateDummy("lo1"); err != nil {
			t.Fatalf("CreateDummy: %v", err)
		}
		if err := b.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		wantNotConnected(t, "CreateDummy", view.CreateDummy("lo2"))
		wantNotConnected(t, "MissingAnswer", view.MissingAnswer())
	})
}

// VALIDATES: the interface component learns a limit that covers each request of
// this backend, LCP reads included.
// PREVENTS: a commit budget shorter than one answer.
func TestReplyLimitIsRegistered(t *testing.T) {
	limit, known := iface.BackendReplyLimit()
	if !known {
		t.Fatal("no backend registered a reply limit")
	}
	if limit < vppcomp.ReplyTimeout() || limit < lcpPairReadTimeout {
		t.Errorf("the limit is %s, want at least %s and %s", limit, vppcomp.ReplyTimeout(), lcpPairReadTimeout)
	}
}

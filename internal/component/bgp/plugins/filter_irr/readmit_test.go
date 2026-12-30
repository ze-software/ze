package filter_irr

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fakeReadmitEngine answers the worker's two engine questions and records
// every ROUTE-REFRESH it was asked for on sent.
type fakeReadmitEngine struct {
	mu         sync.Mutex
	sess       peerSession
	sessErr    error
	refreshErr error
	sent       chan peerFamily

	// afterRefresh, when set, replaces sess once a ROUTE-REFRESH was sent: the
	// peer went down while the request was in flight.
	afterRefresh *peerSession

	// afterRefreshErr, when set, is what session answers once a ROUTE-REFRESH
	// was sent: the confirming read failed.
	afterRefreshErr error

	// duringRefresh, when set, runs inside refresh before it answers: an
	// UPDATE the filter judged while the request was in flight.
	duringRefresh func()
}

func newFakeReadmitEngine() *fakeReadmitEngine {
	return &fakeReadmitEngine{
		sess: peerSession{established: true, routeRefresh: true},
		sent: make(chan peerFamily, 16),
	}
}

func (e *fakeReadmitEngine) session(context.Context, netip.Addr) (peerSession, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sess, e.sessErr
}

func (e *fakeReadmitEngine) refresh(_ context.Context, peer netip.Addr, family string) error {
	e.mu.Lock()
	err := e.refreshErr
	during := e.duringRefresh
	e.mu.Unlock()
	if during != nil {
		during()
	}
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.afterRefresh != nil {
		e.sess = *e.afterRefresh
	}
	if e.afterRefreshErr != nil {
		e.sessErr = e.afterRefreshErr
	}
	e.mu.Unlock()
	e.sent <- peerFamily{peer: peer, family: family}
	return nil
}

func (e *fakeReadmitEngine) setRefreshErr(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshErr = err
}

func (e *fakeReadmitEngine) setSession(sess peerSession) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sess = sess
}

const readmitTestPeer = "127.0.0.1"

// readmitPlugin builds a plugin enrolled for AS65001 / AS-TEST, published to
// the snapshot the evaluator reads, with no list until readStored runs. The
// store holds AS-TEST with stored (space-separated prefixes), or nothing for
// an empty one.
func readmitPlugin(t *testing.T, stored string, engine readmitEngine, interval time.Duration) *irrPlugin {
	t.Helper()
	state := newFakeConsumerState()
	if stored != "" {
		state.storeList(t, "AS-TEST", stored)
	}
	plug := storedPlugin(state, map[uint32]string{65001: "AS-TEST"})
	plug.readmit = newReadmitter(engine, plug, interval)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		plug.readmit.run(stop)
		close(done)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
	})
	return plug
}

// holdPrefixes holds prefixes for peer as AS65001's filter would.
func holdPrefixes(r *readmitter, peer netip.Addr, family string, prefixes []netip.Prefix) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, prefix := range prefixes {
		r.insert(heldKey{peer: peer, family: family, prefix: prefix}, session{name: testPeerName})
	}
	r.changed()
}

func announce(plug *irrPlugin, prefix string) sdk.FilterAction {
	out := plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: announceFields(prefix),
	}))
	return out.Action
}

func waitRefresh(t *testing.T, engine *fakeReadmitEngine) peerFamily {
	t.Helper()
	const within = 5 * time.Second
	select {
	case pf := <-engine.sent:
		return pf
	case <-time.After(within):
		t.Fatalf("no ROUTE-REFRESH was asked for within %s", within)
		return peerFamily{}
	}
}

func expectNoRefresh(t *testing.T, engine *fakeReadmitEngine, during time.Duration) {
	t.Helper()
	select {
	case pf := <-engine.sent:
		t.Fatalf("unexpected ROUTE-REFRESH for %v", pf)
	case <-time.After(during):
	}
}

// VALIDATES: a prefix rejected because its ASN's list was not resolved yet is
// asked for again once the list arrives, without the peer sending anything.
// METHOD: the UPDATE is rejected as no-prefix-list and held; the list then
// arrives through the real read path (the reader over a fake store); the
// worker must ask the peer for ipv4/unicast, and the peer's answer is accepted.
func TestReadmitWhenListArrives(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)

	if got := announce(plug, "10.0.0.0/24"); got != sdk.FilterReject {
		t.Fatalf("action before the list = %v, want reject", got)
	}
	if got := plug.readmit.heldCount(); got != 1 {
		t.Fatalf("held = %d, want 1", got)
	}
	expectNoRefresh(t, engine, 50*time.Millisecond)

	readStored(plug)

	pf := waitRefresh(t, engine)
	if pf.peer != netip.MustParseAddr(readmitTestPeer) || pf.family != "ipv4/unicast" {
		t.Fatalf("refresh asked for %v, want 127.0.0.1 ipv4/unicast", pf)
	}
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held after the refresh = %d, want 0", got)
	}
	if got := announce(plug, "10.0.0.0/24"); got != sdk.FilterAccept {
		t.Errorf("the route the peer sent again = %v, want accept", got)
	}
}

// VALIDATES: a prefix rejected by a resolved list is asked for again when a
// refresh grows the list to include it, and not before.
func TestReadmitWhenListGrows(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
	readStored(plug)

	if got := announce(plug, "192.0.2.0/24"); got != sdk.FilterReject {
		t.Fatalf("out-of-list action = %v, want reject", got)
	}
	// A refresh that does not change the verdict asks for nothing.
	readStored(plug)
	expectNoRefresh(t, engine, 100*time.Millisecond)

	testState(plug).storeList(t, "AS-TEST", "10.0.0.0/24 192.0.2.0/24")
	readStored(plug)

	waitRefresh(t, engine)
}

// countingSource is a readmitSource that counts what the worker asks of it.
type countingSource struct {
	mu    sync.Mutex
	asked int
}

func (c *countingSource) heldLists(session) ([]*irrPrefixList, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked++
	return nil, false
}

func (c *countingSource) readmissionOf(session) (readmission, bool) { return readmission{}, false }

func (c *countingSource) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked
}

// VALIDATES: TestReadmitterNoLookup -- the worker's timer, with prefixes held
// for an ASN that has no list, reads the published list and nothing else: the
// filter never fetches (AC-14), and nothing is asked of the peer while no list
// admits the prefix.
// METHOD: a source with no fetch method answers heldLists; the timer ticks
// with a held prefix; the source must be asked and the peer must not.
func TestReadmitterNoLookup(t *testing.T) {
	engine := newFakeReadmitEngine()
	source := &countingSource{}
	r := newReadmitter(engine, source, 10*time.Millisecond)
	holdPrefixes(r, netip.MustParseAddr(readmitTestPeer), "ipv4/unicast", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		r.run(stop)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for source.count() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond) // sleep(poll-interval): the source has no change notification
	}
	close(stop)
	<-done
	if source.count() < 3 {
		t.Fatalf("the timer asked the source %d times, want at least 3 ticks", source.count())
	}
	expectNoRefresh(t, engine, 20*time.Millisecond)
	var _ readmitSource = source // the worker's whole view of the filter: one list read
}

// VALIDATES: the held set never grows past heldPrefixMax.
func TestReadmitHeldSetCapped(t *testing.T) {
	r := newReadmitter(newFakeReadmitEngine(), nil, time.Hour)
	peer := netip.MustParseAddr(readmitTestPeer)
	prefixes := make([]netip.Prefix, 0, heldPrefixMax+10)
	for i := range heldPrefixMax + 10 {
		addr := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		prefixes = append(prefixes, netip.PrefixFrom(addr, 32))
	}
	holdPrefixes(r, peer, "ipv4/unicast", prefixes)
	if got := r.heldCount(); got != heldPrefixMax {
		t.Fatalf("held = %d, want the cap %d", got, heldPrefixMax)
	}
	r.forget(peer, "ipv4/unicast", prefixes[:1])
	holdPrefixes(r, peer, "ipv4/unicast", prefixes[heldPrefixMax:heldPrefixMax+1])
	if got := r.heldCount(); got != heldPrefixMax {
		t.Fatalf("held after one freed slot = %d, want %d", got, heldPrefixMax)
	}
}

// VALIDATES: a withdrawal, an accept and a reconfigure that stops filtering the
// ASN each drop the held prefix.
func TestReadmitHeldPrefixDropped(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
	readStored(plug)

	announce(plug, "192.0.2.0/24")
	plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: withdrawFields("192.0.2.0/24"),
	}))
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held after the withdrawal = %d, want 0", got)
	}

	peer := netip.MustParseAddr(readmitTestPeer)
	holdPrefixes(plug.readmit, peer, "ipv4/unicast", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")})
	if got := announce(plug, "10.0.0.0/24"); got != sdk.FilterAccept {
		t.Fatalf("in-list action = %v, want accept", got)
	}
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held after the accept = %d, want 0", got)
	}

	announce(plug, "192.0.2.0/24")
	plug.configureOf(map[string]any{})
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held after a reconfigure without AS65001 = %d, want 0", got)
	}
}

// VALIDATES: the timer drops what a peer that is no longer established holds,
// and asks it for nothing.
func TestReadmitPeerDownDropsHeld(t *testing.T) {
	engine := newFakeReadmitEngine()
	engine.setSession(peerSession{established: false, routeRefresh: true})
	plug := readmitPlugin(t, "10.0.0.0/24", engine, 20*time.Millisecond)
	readStored(plug)

	announce(plug, "192.0.2.0/24")
	deadline := time.Now().Add(5 * time.Second)
	for plug.readmit.heldCount() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the held prefix of a peer that is down was not dropped")
		}
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): heldCount has no change notification
	}
	expectNoRefresh(t, engine, 50*time.Millisecond)
}

// VALIDATES: a peer without the Route Refresh capability, or a refused
// ROUTE-REFRESH, drops the admitted prefixes instead of asking forever.
func TestReadmitCannotAskDrops(t *testing.T) {
	for _, tc := range []struct {
		name string
		sess peerSession
		err  error
	}{
		{name: "no capability", sess: peerSession{established: true}},
		{name: "refused", sess: peerSession{established: true, routeRefresh: true}, err: errors.New(sendNotPermittedText + " (peers=127.0.0.1)")},
		{name: "family not carried", sess: peerSession{established: true, routeRefresh: true}, err: errors.New("no route refresh was sent: " + familyNotNegotiatedText)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newFakeReadmitEngine()
			engine.setSession(tc.sess)
			engine.refreshErr = tc.err
			plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
			announce(plug, "10.0.0.0/24")
			readStored(plug)
			deadline := time.Now().Add(5 * time.Second)
			for plug.readmit.heldCount() != 0 {
				if time.Now().After(deadline) {
					t.Fatal("the admitted prefix stayed held")
				}
				time.Sleep(10 * time.Millisecond) // sleep(poll-interval): heldCount has no change notification
			}
			expectNoRefresh(t, engine, 50*time.Millisecond)
		})
	}
}

// VALIDATES: the worker returns when its stop channel closes, mid-timer.
func TestReadmitWorkerStops(t *testing.T) {
	r := newReadmitter(newFakeReadmitEngine(), nil, 10*time.Millisecond)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		r.run(stop)
		close(done)
	}()
	r.notify()
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not stop")
	}
}

// waitHeld polls until the held set has want prefixes.
func waitHeld(t *testing.T, plug *irrPlugin, want int, why string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for plug.readmit.heldCount() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%s: held = %d, want %d", why, plug.readmit.heldCount(), want)
		}
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): heldCount has no change notification
	}
}

// VALIDATES: a reconfigure that removes a peer drops what that peer holds even
// when its ASN stays enrolled through another peer.
// METHOD: 127.0.0.1 holds a prefix for AS65001; the new config enrolls AS65001
// for 127.0.0.2 only, which still runs the filter. Keyed on the ASN alone, the
// stale prefix stayed held.
func TestReadmitRetainDropsRemovedPeer(t *testing.T) {
	irrAddr := "10.0.0.0/24"
	plug := readmitPlugin(t, irrAddr, newFakeReadmitEngine(), time.Hour)
	readStored(plug)
	announce(plug, "192.0.2.0/24")
	if got := plug.readmit.heldCount(); got != 1 {
		t.Fatalf("held = %d, want 1", got)
	}
	plug.configureOf(map[string]any{
		"peer": map[string]any{
			"peer2": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "127.0.0.2"}},
				"session": map[string]any{
					"asn": map[string]any{"remote": float64(65001)},
					"irr": map[string]any{"as-set": "AS-TEST"},
				},
				"filter": map[string]any{"import": map[string]any{"filters": []any{"bgp-filter-irr"}, "final": "accept"}},
			},
		},
	})
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held after the peer left the config = %d, want 0", got)
	}
}

// VALIDATES: an UPDATE for an ASN this config does not enroll holds nothing: no
// refresh of that ASN ever runs, so the hold could only leak.
func TestReadmitUnenrolledASNHoldsNothing(t *testing.T) {
	plug := readmitPlugin(t, "", newFakeReadmitEngine(), time.Hour)
	out := plug.handleFilterUpdate(fromPeer("stranger", 65099, sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: announceFields("10.0.0.0/24"),
	}))
	if out.Action != sdk.FilterReject {
		t.Fatalf("action = %v, want reject", out.Action)
	}
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held for an unenrolled ASN = %d, want 0", got)
	}
}

// VALIDATES: the timer drops what a peer the engine no longer knows holds.
func TestReadmitAbsentPeerDropsHeld(t *testing.T) {
	engine := newFakeReadmitEngine()
	engine.sessErr = errReadmitPeerAbsent
	plug := readmitPlugin(t, "10.0.0.0/24", engine, 20*time.Millisecond)
	readStored(plug)
	announce(plug, "192.0.2.0/24")
	waitHeld(t, plug, 0, "a peer absent from the engine")
	expectNoRefresh(t, engine, 50*time.Millisecond)
}

// VALIDATES: a ROUTE-REFRESH that fails for a reason other than a refused
// permission (a timeout) keeps the admitted prefix held, and the next pass
// asks again.
func TestReadmitRefreshFailureRetries(t *testing.T) {
	engine := newFakeReadmitEngine()
	engine.setRefreshErr(context.DeadlineExceeded)
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
	announce(plug, "10.0.0.0/24")
	readStored(plug)
	expectNoRefresh(t, engine, 100*time.Millisecond)
	if got := plug.readmit.heldCount(); got != 1 {
		t.Fatalf("held after a timed-out refresh = %d, want 1", got)
	}
	engine.setRefreshErr(nil)
	plug.readmit.notify()
	waitRefresh(t, engine)
	waitHeld(t, plug, 0, "after the refresh that worked")
}

// VALIDATES: a peer that went down while its ROUTE-REFRESH was in flight is
// treated as down, because the engine answers a refresh to a peer it skipped
// with success.
// METHOD: the peer holds an admitted ipv4 prefix and an ipv6 prefix the list
// does not admit. After the refresh the session reads not established, so the
// ipv6 prefix must go too; without the re-read it stayed held.
func TestReadmitPeerDownDuringRefresh(t *testing.T) {
	engine := newFakeReadmitEngine()
	engine.afterRefresh = &peerSession{established: false, routeRefresh: true}
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
	peer := netip.MustParseAddr(readmitTestPeer)
	holdPrefixes(plug.readmit, peer, "ipv6/unicast", []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")})
	announce(plug, "10.0.0.0/24")
	readStored(plug)
	waitRefresh(t, engine)
	waitHeld(t, plug, 0, "a peer that went down during the refresh")
}

// VALIDATES: an UPDATE that announces and withdraws is tracked family by
// family: the withdrawal forgets what it names, the announced prefix the list
// rejects is removed by the answer and held.
func TestReadmitMultiBlockUpdate(t *testing.T) {
	plug := readmitPlugin(t, "10.0.0.0/24", newFakeReadmitEngine(), time.Hour)
	readStored(plug)
	peer := netip.MustParseAddr(readmitTestPeer)
	withdrawn := heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("198.51.100.0/24")}
	rejected := heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("192.0.2.0/24")}
	holdPrefixes(plug.readmit, peer, withdrawn.family, []netip.Prefix{withdrawn.prefix})
	out := plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: routeFields(map[string][]string{"ipv4/unicast": {"10.0.0.0/24", "192.0.2.0/24"}},
			map[string][]string{"ipv4/unicast": {"198.51.100.0/24"}}),
	}))
	if out.Action != sdk.FilterModify {
		t.Fatalf("action = %v, want modify", out.Action)
	}
	if got := removedValues(t, out); !slices.Equal(got, []string{`"192.0.2.0/24"`}) {
		t.Fatalf("removes = %v, want the rejected 192.0.2.0/24 alone", got)
	}
	plug.readmit.mu.Lock()
	_, stillWithdrawn := plug.readmit.held[withdrawn]
	_, heldRejected := plug.readmit.held[rejected]
	plug.readmit.mu.Unlock()
	if stillWithdrawn {
		t.Error("the withdrawn prefix is still held")
	}
	if !heldRejected {
		t.Error("the rejected announced prefix is not held")
	}
}

// VALIDATES: a refresh that fails does not hold again a prefix the filter
// accepted while the request was in flight.
// PREVENTS: restore re-holding a key an accept deleted between take and
// restore, so the worker later asked the peer for a route it already has.
// METHOD: readmit is called directly, without the worker; the fake engine
// tracks an accept of the prefix inside refresh and then answers a timeout.
func TestReadmitRestoreSkipsAcceptedDuringRefresh(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
	peer := netip.MustParseAddr(readmitTestPeer)
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	holdPrefixes(plug.readmit, peer, "ipv4/unicast", []netip.Prefix{prefix})
	engine.refreshErr = context.DeadlineExceeded
	engine.duringRefresh = func() {
		accepted := familyNLRI{family: "ipv4/unicast", prefixes: []netip.Prefix{prefix}, admitted: []bool{true}}
		plug.readmit.track(peer, session{name: testPeerName}, true, &accepted)
	}
	key := heldKey{peer: peer, family: "ipv4/unicast", prefix: prefix}
	if err := plug.readmit.readmit(peerFamily{peer: peer, family: "ipv4/unicast"}, []heldKey{key}); err != nil {
		t.Fatalf("readmit = %v, want nil: it handles a failed refresh itself", err)
	}
	if got := plug.readmit.heldCount(); got != 0 {
		t.Fatalf("held after a failed refresh of a prefix accepted meanwhile = %d, want 0", got)
	}
}

// VALIDATES: after a ROUTE-REFRESH went out, only an absent or a down peer
// drops what it holds; a session read that fails for another reason does not.
// PREVENTS: a failed confirming read, a timeout for one, dropping the peer's
// held prefixes of every other family, which nothing then asks for again.
// METHOD: readmit is called directly, without the worker, for the admitted
// ipv4 prefix; the peer also holds an ipv6 prefix the list does not admit.
func TestReadmitConfirmReadFailureKeepsHeld(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{name: "read failed", err: context.DeadlineExceeded, want: 1},
		{name: "peer absent", err: errReadmitPeerAbsent, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newFakeReadmitEngine()
			engine.afterRefreshErr = tc.err
			plug := readmitPlugin(t, "10.0.0.0/24", engine, time.Hour)
			peer := netip.MustParseAddr(readmitTestPeer)
			holdPrefixes(plug.readmit, peer, "ipv6/unicast", []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")})
			prefix := netip.MustParsePrefix("10.0.0.0/24")
			holdPrefixes(plug.readmit, peer, "ipv4/unicast", []netip.Prefix{prefix})
			key := heldKey{peer: peer, family: "ipv4/unicast", prefix: prefix}
			if err := plug.readmit.readmit(peerFamily{peer: peer, family: "ipv4/unicast"}, []heldKey{key}); err != nil {
				t.Fatalf("readmit = %v, want nil: it handles both confirming reads itself", err)
			}
			waitRefresh(t, engine)
			if got := plug.readmit.heldCount(); got != tc.want {
				t.Fatalf("held after the confirming read = %d, want %d", got, tc.want)
			}
		})
	}
}

// VALIDATES: an UPDATE the filter rejects whole, from an enrolled ASN whose
// list has not arrived, holds every prefix it announced, so a pass can ask for
// them once the list authorizes them.
// PREVENTS: an announced prefix of a whole reject going unheld, so nothing
// asked the peer for it again.
// METHOD: ASN 65001 is enrolled and never resolved; the UPDATE announces
// 10.0.0.0/24 and 192.0.2.0/24 and withdraws nothing, so the answer is the
// on-error reject.
func TestReadmitWholeRejectHoldsEveryAnnounced(t *testing.T) {
	plug := readmitPlugin(t, "10.0.0.0/24", newFakeReadmitEngine(), time.Hour)
	out := plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: announceFields("10.0.0.0/24", "192.0.2.0/24"),
	}))
	if out.Action != sdk.FilterReject || len(out.Sets) != 0 {
		t.Fatalf("answer %+v, want FilterReject with no Sets", out)
	}
	peer := netip.MustParseAddr(readmitTestPeer)
	plug.readmit.mu.Lock()
	held := len(plug.readmit.held)
	_, heldA := plug.readmit.held[heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("10.0.0.0/24")}]
	_, heldB := plug.readmit.held[heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("192.0.2.0/24")}]
	plug.readmit.mu.Unlock()
	if held != 2 || !heldA || !heldB {
		t.Fatalf("held = %d (10.0.0.0/24 %v, 192.0.2.0/24 %v), want both announced prefixes", held, heldA, heldB)
	}
}

// VALIDATES: the NLRI of a family the list cannot judge (FlowSpec) passes as
// received: beside an admitted prefix the UPDATE is accepted unmodified and
// nothing is held.
// PREVENTS: a FlowSpec rule's destination judged as if it were an announced
// prefix, which rejected the UPDATE and its admitted routes with it.
func TestReadmitNonCIDRFamilyPassesUnjudged(t *testing.T) {
	plug := readmitPlugin(t, "10.0.0.0/24", newFakeReadmitEngine(), time.Hour)
	readStored(plug)
	out := plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: routeFields(map[string][]string{
			"ipv4/unicast": {"10.0.0.0/24"},
			"ipv4/flow":    {`{"destination":[["192.0.2.0/24"]]}`},
		}, nil),
	}))
	if out.Action != sdk.FilterAccept || len(out.Sets) != 0 {
		t.Fatalf("answer %+v, want FilterAccept with no Sets", out)
	}
	if got := plug.readmit.heldCount(); got != 0 {
		t.Errorf("held = %d, want 0", got)
	}
}

// VALIDATES: an UPDATE announcing admitted ipv4/unicast prefixes (in the body
// and in MP_REACH_NLRI, which the prefix field carries as one family) beside
// one refused prefix is a modify whose Sets remove the refused prefix alone,
// and only the refused prefix is held, so no pass asks the peer again.
// PREVENTS: the whole reject such an UPDATE used to get, which held the
// admitted legacy prefix; the list admitted it, so every pass asked the peer
// for ipv4/unicast, the peer resent the same UPDATE, and it was rejected again,
// once a minute for as long as the session lasted.
// METHOD: the list admits 10.0.0.0/24 and 10.1.0.0/24; the UPDATE announces
// those and 192.0.2.0/24; a pass is forced and no ROUTE-REFRESH may follow.
func TestReadmitMixedMPModifyHoldsOnlyRefused(t *testing.T) {
	engine := newFakeReadmitEngine()
	plug := readmitPlugin(t, "10.0.0.0/24 10.1.0.0/24", engine, time.Hour)
	readStored(plug)
	out := plug.handleFilterUpdate(fromTestPeer(sdk.FilterUpdateInput{
		Filter: filterDefault,
		Peer:   readmitTestPeer,
		Fields: announceFields("10.0.0.0/24", "10.1.0.0/24", "192.0.2.0/24"),
	}))
	if out.Action != sdk.FilterModify {
		t.Fatalf("action = %v, want modify", out.Action)
	}
	if got := removedValues(t, out); !slices.Equal(got, []string{`"192.0.2.0/24"`}) {
		t.Fatalf("removes = %v, want the refused 192.0.2.0/24 alone", got)
	}
	peer := netip.MustParseAddr(readmitTestPeer)
	refused := heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("192.0.2.0/24")}
	plug.readmit.mu.Lock()
	_, heldRefused := plug.readmit.held[refused]
	held := len(plug.readmit.held)
	plug.readmit.mu.Unlock()
	if !heldRefused || held != 1 {
		t.Fatalf("held = %d (refused prefix held: %v), want the refused prefix alone", held, heldRefused)
	}
	plug.readmit.notify()
	expectNoRefresh(t, engine, 300*time.Millisecond)
}

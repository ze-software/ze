// Design: docs/architecture/bgp/filter-irr.md -- re-admitting a route the list did not yet authorize
// Overview: filter_irr.go -- handleFilterUpdate holds a rejected prefix, apply wakes the worker after a publish
// Related: readmit_engine.go -- the engine commands the worker sends
// RFC: standards/rfc/short/rfc2918.md -- ROUTE-REFRESH as the way to re-examine a peer's prefixes

package filter_irr

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// heldPrefixMax bounds the prefixes held for re-evaluation, across every
	// peer and every family. A prefix rejected while the set is full is not held:
	// it is re-evaluated only when its peer sends it again, as before the set
	// existed, and the first refusal logs a warning.
	heldPrefixMax = 100_000

	// readmitWarnedMax bounds per-peer deduplication entries in readmitter.warned.
	readmitWarnedMax = 256

	readmitWarnReasonConfirm = "confirm"

	// readmitInterval is the worker's timer. Each tick drops what a peer that
	// is no longer established holds, and asks again for what the published
	// lists now admit. It fetches nothing: retrying a fetch that failed is the
	// irr plugin's schedule, and a list it stores reaches the worker through
	// the reader's publish (AC-14).
	readmitInterval = time.Minute

	// readmitCommandTimeout bounds each engine command the worker sends.
	readmitCommandTimeout = 10 * time.Second

	// The engine refuses the peer rows while a config transaction is in flight, and
	// config-complete is part of it: the refusal ends only once every participant
	// answered its completion. So the worker serves a completed transaction
	// readmitRetryMin later, and tries a pass the engine refused again after that
	// wait, doubled up to readmitRetryMax, readmitRetries times: about 25 seconds.
	// A transaction still in flight then is left to its completion, or to the
	// worker's timer when this plugin takes no part in it.
	readmitRetryMin = 250 * time.Millisecond
	readmitRetryMax = 2 * time.Second
	readmitRetries  = 15
)

// heldKey names one prefix a peer announced and the IRR filter rejected.
// family is the family token of the filter text ("ipv4/unicast"), which the
// ROUTE-REFRESH command takes back unchanged.
type heldKey struct {
	peer   netip.Addr
	family string
	prefix netip.Prefix
}

// hold is what one held prefix records: the session it came from, and its place in
// the order the holds were made. A worker that reads the engine's peers takes the
// mark first, and drops by what it read only the holds up to that mark: a later one
// can be from a newer session, which the read did not show.
type hold struct {
	from session
	seq  uint64
}

// peerFamily is the unit a ROUTE-REFRESH asks for: one peer, one family.
type peerFamily struct {
	peer   netip.Addr
	family string
}

// peerSession is what the worker needs to know about a peer before it asks the
// peer to send its routes again.
type peerSession struct {
	established  bool
	routeRefresh bool
}

// readmitEngine is the part of the engine the worker reaches. The production
// implementation dispatches commands (readmit_engine.go).
type readmitEngine interface {
	session(ctx context.Context, peer netip.Addr) (peerSession, error)
	refresh(ctx context.Context, peer netip.Addr, family string) error
}

// readmitSource is the part of the filter the worker reads: the lists as last
// published. The worker has no way to fetch one.
type readmitSource interface {
	// heldLists answers the list of every IRR reference s has now. ready is false
	// when one has no list yet, or when s has no reference left.
	heldLists(s session) (lists []*irrPrefixList, ready bool)
	// readmissionOf answers what the configurations that judge now state about
	// asking s for its routes again, and false when none names s any more.
	readmissionOf(s session) (readmission, bool)
}

// heldRetention is what the judging configurations let stay held: the sessions
// that have an IRR reference in one of them.
type heldRetention struct {
	// peers holds the configured sessions by the address they connect from. Two
	// configurations can name one address differently.
	peers map[netip.Addr][]string
	// groups holds the listen ranges, whose members the config does not name.
	groups map[string]struct{}
}

func heldRetentionOf(judging []*irrConfig) heldRetention {
	kept := heldRetention{
		peers:  make(map[netip.Addr][]string),
		groups: make(map[string]struct{}),
	}
	for _, cfg := range judging {
		for i := range cfg.Peers {
			peer := &cfg.Peers[i]
			if peer.filtered() && peer.RemoteIP.IsValid() {
				kept.peers[peer.RemoteIP] = append(kept.peers[peer.RemoteIP], peer.PeerAddr)
			}
		}
		for i := range cfg.Groups {
			kept.groups[cfg.Groups[i].Name] = struct{}{}
		}
	}
	return kept
}

func (k heldRetention) keeps(peer netip.Addr, from session) bool {
	if from.dynamic() {
		_, kept := k.groups[from.group]
		return kept
	}
	return slices.Contains(k.peers[peer], from.name)
}

// readmitter holds the prefixes the IRR filter rejected because the list did
// not authorize them yet, and asks their peer to send them again once it does.
//
// RFC 2918 Section 1: "When the inbound routing policy for a peer changes, all
// prefixes from that peer must be somehow made available and then re-examined
// against the new policy." An IRR list arriving or growing is such a change.
// The rejected route is not stored anywhere ze can replay it from: the import
// chain runs before bgp-adj-rib-in, which stores only accepted routes. So the
// route is made available again by asking the peer for it.
//
// Lifecycle: newReadmitter builds it, run is its one long-lived worker and
// returns when stop closes. track, forget, retain, prune, notify and notifyCompleted
// are safe for concurrent use with each other and with run.
type readmitter struct {
	engine   readmitEngine
	source   readmitSource
	issues   *issuequeue.Queue
	interval time.Duration

	// wake has depth 1: a burst of list changes collapses into one pass, and a
	// change that arrives during a pass leaves the next one queued.
	wake chan struct{}
	// completed has depth 1 too: a config transaction completed.
	completed chan struct{}
	// onWake and onCompleted notify the shared coordinator loop when set.
	onWake      func()
	onCompleted func()
	// watch is the worker's side of the members of listen ranges. Nil in tests that
	// have none, where a recorded member is never promoted.
	watch *memberWatch

	mu     sync.Mutex
	held   map[heldKey]hold
	seq    uint64 // the seq of the last hold made
	full   bool   // the cap refused a prefix and has not drained since
	warned map[netip.Addr]string

	// taking holds the keys take removed for a ROUTE-REFRESH in flight. A
	// verdict on a key while it is in flight settles it, so a failed request
	// does not hold again a prefix the filter accepted or a peer withdrew
	// meanwhile. The value is the hold, as it was in held.
	taking map[heldKey]hold

	// members is what the verdict path records of the members of listen ranges
	// (members.go).
	members memberQueue

	// count is len(held), written under mu after every change, so the filter's
	// per-UPDATE check that nothing is held takes no lock.
	count atomic.Int64
}

func newReadmitter(engine readmitEngine, source readmitSource, interval time.Duration) *readmitter {
	return &readmitter{
		engine:    engine,
		source:    source,
		interval:  interval,
		wake:      make(chan struct{}, 1),
		completed: make(chan struct{}, 1),
		held:      make(map[heldKey]hold),
		warned:    make(map[netip.Addr]string),
		taking:    make(map[heldKey]hold),
	}
}

// notifyCompleted asks the worker for a pass once the engine has ended the
// transaction that completed. It never blocks.
func (r *readmitter) notifyCompleted() {
	select {
	case r.completed <- struct{}{}:
	default:
	}
	if r.onCompleted != nil {
		r.onCompleted()
	}
}

// notify asks the worker for a pass. It never blocks.
func (r *readmitter) notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
	if r.onWake != nil {
		r.onWake()
	}
}

func (r *readmitter) drainWake() bool {
	select {
	case <-r.wake:
		return true
	default:
		return false
	}
}

func (r *readmitter) drainCompleted() bool {
	select {
	case <-r.completed:
		return true
	default:
		return false
	}
}

// track applies one NLRI block's verdict: a withdrawn or accepted prefix is no
// longer held, and a rejected one is held when a list may still admit it (holds).
func (r *readmitter) track(peer netip.Addr, from session, holds bool, block *familyNLRI) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, prefix := range block.prefixes {
		key := heldKey{peer: peer, family: block.family, prefix: prefix}
		delete(r.taking, key)
		if block.withdraw {
			delete(r.held, key)
			continue
		}
		if block.admitted[i] {
			delete(r.held, key)
			continue
		}
		if holds {
			r.insert(key, from)
			continue
		}
		delete(r.held, key)
	}
	r.changed()
}

// insert holds one key a verdict refused now, within the cap. Caller MUST hold r.mu
// and MUST call changed after.
func (r *readmitter) insert(key heldKey, from session) {
	r.seq++
	r.place(key, hold{from: from, seq: r.seq})
}

// mark answers the seq of the last hold made. The caller takes it before it reads the
// engine's peers, and drops nothing held after it.
func (r *readmitter) mark() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// place puts one hold in the set, within the cap. Caller MUST hold r.mu and MUST
// call changed after.
func (r *readmitter) place(key heldKey, kept hold) {
	if _, ok := r.held[key]; ok {
		r.held[key] = kept
		return
	}
	if len(r.held) >= heldPrefixMax {
		if !r.full {
			r.full = true
			logger().Warn("irr: too many rejected prefixes held for re-evaluation, holding no more",
				"code", codeIRRReadmitFull,
				"limit", heldPrefixMax, "peer", key.peer, "prefix", key.prefix,
				"effect", "a prefix rejected now is evaluated again only when its peer sends it again",
				"fix", fixShowBGPIRR)
		}
		return
	}
	r.held[key] = kept
}

// forget drops prefixes the peer withdrew, or that the filter has accepted.
func (r *readmitter) forget(peer netip.Addr, family string, prefixes []netip.Prefix) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, prefix := range prefixes {
		key := heldKey{peer: peer, family: family, prefix: prefix}
		delete(r.held, key)
		delete(r.taking, key)
	}
	r.changed()
}

// retain drops what a session holds once the new config has no IRR reference for
// it: a removed peer, or a chain that names the filter no more. A session that
// moved to another reference keeps everything, and due judges it by the new one.
func (r *readmitter) retain(kept heldRetention) {
	r.mu.Lock()
	defer r.mu.Unlock()
	holding := r.keepLocked(kept)
	for peer := range r.warned {
		if _, configured := kept.peers[peer]; configured {
			continue
		}
		if _, holds := holding[peer]; !holds {
			delete(r.warned, peer)
		}
	}
	r.changed()
}

// prune is retain for the worker's timer, with no commit behind it. It keeps every
// warning: one about a member that holds nothing now would otherwise be logged again
// each time the member holds something.
func (r *readmitter) prune(kept heldRetention) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keepLocked(kept)
	r.changed()
}

// keepLocked drops every hold kept does not keep, and answers the peers that still
// have one. Caller MUST hold r.mu and MUST call changed after.
func (r *readmitter) keepLocked(kept heldRetention) map[netip.Addr]struct{} {
	holding := make(map[netip.Addr]struct{})
	for _, keys := range []map[heldKey]hold{r.held, r.taking} {
		for key, held := range keys {
			if kept.keeps(key.peer, held.from) {
				holding[key.peer] = struct{}{}
				continue
			}
			delete(keys, key)
		}
	}
	return holding
}

// changed publishes the held count and re-arms the cap warning once the set is
// below its limit. Caller MUST hold r.mu, after every change to held.
func (r *readmitter) changed() {
	r.count.Store(int64(len(r.held)))
	if len(r.held) < heldPrefixMax {
		r.full = false
	}
}

// heldCount reports how many prefixes are held. It takes no lock.
func (r *readmitter) heldCount() int {
	return int(r.count.Load())
}

// fullState reports whether the cap has been reached without draining below
// heldPrefixMax, and the current count of held prefixes. Safe for concurrent use.
func (r *readmitter) fullState() (bool, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.full, len(r.held)
}

// run is the worker. It returns when stop closes. This loop has no other end
// by design: it lives as long as the filter.
func (r *readmitter) run(stop <-chan struct{}) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	retry := newReadmitRetry()
	defer retry.timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-r.wake:
			r.promoteMembers()
			if retry.waiting {
				continue // the engine refuses its peer rows now: the retry serves this too
			}
		case <-r.completed:
			retry.end()
			retry.again()
			continue
		case <-retry.timer.C:
			retry.waiting = false
		case <-ticker.C:
			r.tick(stop)
		}
		refused := r.pass(stop)
		if refused == nil {
			retry.end()
			continue
		}
		if !retry.again() {
			r.warnUnreadSession(refused.pf, refused.err)
		}
	}
}

// tick releases what no session can be asked for any more: what no configuration
// filters, what a configured peer that is down held, and the members that left. The
// pass that follows it asks for the rest.
func (r *readmitter) tick(stop <-chan struct{}) {
	if r.watch != nil {
		r.watch.prune()
	}
	r.dropIdlePeers(stop)
	if r.watch != nil {
		r.watch.sweep()
	}
	r.promoteMembers()
}

func (r *readmitter) promoteMembers() {
	if r.watch != nil {
		r.watch.promote()
	}
}

// readmitRetry is when the worker tries again a pass the engine refused. NOT safe
// for concurrent use: only the worker uses it.
type readmitRetry struct {
	timer   *time.Timer
	waiting bool // the timer is armed
	wait    time.Duration
	left    int
}

func newReadmitRetry() *readmitRetry {
	retry := &readmitRetry{timer: time.NewTimer(readmitRetryMin)}
	retry.end()
	return retry
}

// end stops the timer, and gives the next refusal every try.
func (t *readmitRetry) end() {
	t.timer.Stop()
	t.waiting, t.wait, t.left = false, readmitRetryMin, readmitRetries
}

// again arms the timer for the next try. With none left it reports false, and
// gives the next refusal every try.
func (t *readmitRetry) again() bool {
	if t.left == 0 {
		t.end()
		return false
	}
	t.left--
	t.waiting = true
	t.timer.Reset(t.wait)
	t.wait = min(2*t.wait, readmitRetryMax)
	return true
}

// refusedRead is a session the engine does not show for now.
type refusedRead struct {
	pf  peerFamily
	err error
}

// pass asks every peer holding a prefix its session's lists now authorize to send
// that family again. The held prefixes of a refreshed family are dropped: the
// peer sends them again, and the filter holds again any it still rejects. It stops
// at a read the engine refuses for now and answers it, nil when there was none: the
// engine refuses every other peer for the same reason, and what is held stays.
func (r *readmitter) pass(stop <-chan struct{}) *refusedRead {
	for pf, keys := range r.due() {
		if isStopped(stop) {
			return nil
		}
		if err := r.readmit(pf, keys); err != nil {
			return &refusedRead{pf: pf, err: err}
		}
	}
	return nil
}

// due groups by peer and family the held prefixes their session's lists now
// admit. A chain runs every reference, so each of them must admit the prefix.
func (r *readmitter) due() map[peerFamily][]heldKey {
	r.mu.Lock()
	snapshot := make(map[heldKey]hold, len(r.held))
	maps.Copy(snapshot, r.held)
	r.mu.Unlock()

	type answer struct {
		lists []*irrPrefixList
		ready bool
	}
	answers := make(map[session]answer)
	due := make(map[peerFamily][]heldKey)
	for key, held := range snapshot {
		now, asked := answers[held.from]
		if !asked {
			now.lists, now.ready = r.source.heldLists(held.from)
			answers[held.from] = now
		}
		if !now.ready {
			continue
		}
		if !admittedByEvery(now.lists, key.prefix) {
			continue
		}
		pf := peerFamily{peer: key.peer, family: key.family}
		due[pf] = append(due[pf], key)
	}
	return due
}

func admittedByEvery(lists []*irrPrefixList, prefix netip.Prefix) bool {
	for _, list := range lists {
		if !evaluatePrefix(list.entries, prefix) {
			return false
		}
	}
	return true
}

// warnUnreadSession says that a peer's held prefixes wait for a session ze cannot
// read.
func (r *readmitter) warnUnreadSession(pf peerFamily, err error) {
	r.warnOnce(pf.peer, "session", "irr: a route the IRR list now authorizes stays rejected for now: ze cannot read the peer's session",
		"code", codeIRRReadmitConfirmFailed,
		"peer", pf.peer, "family", pf.family, "error", err,
		"effect", "the filter tries again every minute",
		"fix", fixShowBGPPeerDetail(pf.peer.String()))
}

// readmit asks one peer to send one family again, for the keys now admitted. It
// answers an error only when the engine does not show the peer for now
// (errReadmitUnsettled), and then nothing changed. It handles and reports every
// other outcome itself.
func (r *readmitter) readmit(pf peerFamily, keys []heldKey) error {
	ctx, cancel := context.WithTimeout(context.Background(), readmitCommandTimeout)
	defer cancel()

	mark := r.mark()
	sess, err := r.engine.session(ctx, pf.peer)
	if errors.Is(err, errReadmitPeerAbsent) {
		// The engine shows no such peer, so nobody can ask it for anything.
		r.dropPeer(pf.peer, mark)
		return nil
	}
	if errors.Is(err, errReadmitUnsettled) {
		return err
	}
	// refuse-by-default: guards pass -- any other failed read is this peer's own: it is warned about here, its prefixes stay held, and the pass goes on to the next peer
	if err != nil {
		r.warnUnreadSession(pf, err)
		return nil
	}
	if !sess.established {
		// A peer that comes back up sends every route again, through the import
		// chain, so nothing it held needs asking for.
		r.dropPeer(pf.peer, mark)
		return nil
	}
	r.ask(ctx, pf, keys, sess)
	return nil
}

// ask sends the ROUTE-REFRESH of readmit to an established peer, and confirms that
// the session it went to is still up.
func (r *readmitter) ask(ctx context.Context, pf peerFamily, keys []heldKey, sess peerSession) {
	from, held := r.holderOf(keys)
	if !held {
		return // a verdict settled every key since the pass read them
	}
	if !sess.routeRefresh {
		// RFC 2918 Section 4: "A BGP speaker may send a ROUTE-REFRESH message to
		// its peer only if it has received the Route Refresh Capability from its
		// peer."
		// The detail answer reports the negotiated capability: ze advertises
		// Route Refresh only when the config enables it, and the peer must
		// advertise it too (reactor config_capabilities.go).
		r.warnOnce(pf.peer, "capability", "irr: a route the IRR list now authorizes stays rejected: Route Refresh is not negotiated with this peer (ze advertises it only with `session { capability { route-refresh enable } }`, and the peer must advertise it too), so ze cannot ask the peer to send the route again",
			"code", codeIRRNoRefresh,
			"peer", pf.peer, "family", pf.family, "prefixes", len(keys),
			"fix", r.capabilityFix(pf.peer, from))
		r.dropKeys(keys)
		return
	}
	// The keys go BEFORE the request: the peer's reply runs through the filter,
	// which holds again any prefix it still rejects, and a drop after the reply
	// would delete that new hold.
	taken := r.take(keys)
	defer r.settle(taken)
	// RFC 2918 Section 4: the capability was checked above, and the engine
	// checks it again before it writes the message.
	if err := r.engine.refresh(ctx, pf.peer, pf.family); err != nil {
		if strings.Contains(err.Error(), sendNotPermittedText) {
			// Asking again cannot work until the operator changes the config.
			r.warnOnce(pf.peer, "permission", "irr: a route the IRR list now authorizes stays rejected: the bus configuration does not let bgp-filter-irr ask the peer to send the route again",
				"code", codeIRRNoRefresh,
				"peer", pf.peer, "family", pf.family, "prefixes", len(keys), "error", err,
				"fix", r.permissionFix(pf.peer, from))
			return
		}
		if strings.Contains(err.Error(), familyNotNegotiatedText) {
			// The keys are left from a session that carried the family. This one
			// does not, so the peer holds no such route here, and the next session
			// that carries it sends every route again.
			logger().Debug("irr: dropped held prefixes of a family the session no longer carries",
				"peer", pf.peer, "family", pf.family, "prefixes", len(keys))
			return
		}
		r.restore(taken)
		r.warnOnce(pf.peer, "refresh", "irr: a route the IRR list now authorizes stays rejected for now: ze could not ask the peer to send it again",
			"code", codeIRRNoRefresh,
			"peer", pf.peer, "family", pf.family, "prefixes", len(keys), "error", err,
			"effect", "the filter asks again on the next pass, at most a minute later",
			"fix", fixShowBGPPeerDetail(pf.peer.String()))
		return
	}
	// The engine answers success for a peer it skipped because the session went
	// down meanwhile, so the request is reported only once the session reads up.
	mark := r.mark()
	sess, err := r.engine.session(ctx, pf.peer)
	if errors.Is(err, errReadmitPeerAbsent) {
		r.dropPeer(pf.peer, mark)
		return
	}
	if errors.Is(err, errReadmitUnsettled) {
		// A commit began after the request went out, so whether the session is up
		// waits for the next tick (run). Nothing is lost either way: a
		// session that ended sends every route again when it comes back.
		logger().Info("irr: asked the peer to send again routes the IRR list now authorizes, as a commit began",
			"peer", pf.peer, "family", pf.family, "prefixes", len(keys))
		return
	}
	if err != nil {
		// The request went out and only its confirmation failed. What the peer
		// sends back runs through the filter, which holds again what it still
		// rejects, so nothing the peer holds is dropped on a guess.
		r.reportReadmitConfirmFailed(pf, len(keys), err)
		return
	}
	if !sess.established {
		r.dropPeer(pf.peer, mark)
		return
	}
	r.clearWarning(pf.peer)
	logger().Info("irr: asked the peer to send again routes the IRR list now authorizes",
		"peer", pf.peer, "family", pf.family, "prefixes", len(keys))
}

// capabilityFix is the command for an established peer with no Route Refresh. When
// ze advertises it to from already, the peer is the side that does not, and when no
// configuration names from any more there is nothing to set: the command then shows
// the peer.
func (r *readmitter) capabilityFix(peer netip.Addr, from session) string {
	states, configured := r.source.readmissionOf(from)
	if !configured {
		return fixShowBGPPeerDetail(peer.String())
	}
	if states.refresh {
		return fixShowBGPPeerDetail(peer.String())
	}
	return states.refreshFix
}

// permissionFix is the command for a ROUTE-REFRESH the engine refused. When from's
// own configuration permits it, another bus block refuses it, and when none names
// from any more there is nothing to set: the command then shows the peer.
func (r *readmitter) permissionFix(peer netip.Addr, from session) string {
	states, configured := r.source.readmissionOf(from)
	if !configured {
		return fixShowBGPPeerDetail(peer.String())
	}
	if states.grant {
		return fixShowBGPPeerDetail(peer.String())
	}
	return states.grantFix
}

// dropIdlePeers drops what a configured peer that is no longer established holds. The
// members of listen ranges are the sweep's (memberWatch.sweep).
func (r *readmitter) dropIdlePeers(stop <-chan struct{}) {
	for _, peer := range r.heldPeers() {
		if isStopped(stop) {
			return
		}
		mark := r.mark()
		ctx, cancel := context.WithTimeout(context.Background(), readmitCommandTimeout)
		sess, err := r.engine.session(ctx, peer)
		cancel()
		if errors.Is(err, errReadmitPeerAbsent) {
			r.dropPeer(peer, mark)
			continue
		}
		if err != nil {
			continue
		}
		if !sess.established {
			r.dropPeer(peer, mark)
		}
	}
}

// heldPeers answers the address of each configured peer that holds a prefix.
func (r *readmitter) heldPeers() []netip.Addr {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[netip.Addr]struct{})
	peers := make([]netip.Addr, 0, 4)
	for key, held := range r.held {
		if held.from.dynamic() {
			continue
		}
		if _, ok := seen[key.peer]; ok {
			continue
		}
		seen[key.peer] = struct{}{}
		peers = append(peers, key.peer)
	}
	return peers
}

func (r *readmitter) dropKeys(keys []heldKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, key := range keys {
		delete(r.held, key)
	}
	r.changed()
}

// holderOf answers the session that the first of keys still held came from, and false
// when none is held.
func (r *readmitter) holderOf(keys []heldKey) (session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, key := range keys {
		if held, ok := r.held[key]; ok {
			return held.from, true
		}
	}
	return session{}, false
}

// take drops keys, marks them in flight, and returns the hold of each one that was
// still held. The caller MUST call settle once the request is over, and restore
// before it when the request failed.
func (r *readmitter) take(keys []heldKey) map[heldKey]hold {
	r.mu.Lock()
	defer r.mu.Unlock()
	taken := make(map[heldKey]hold, len(keys))
	for _, key := range keys {
		held, ok := r.held[key]
		if !ok {
			continue
		}
		taken[key] = held
		delete(r.held, key)
		r.taking[key] = held
	}
	r.changed()
	return taken
}

// restore holds again what take returned and is still in flight. A key an
// UPDATE judged meanwhile is not: an accept or a withdrawal settled it, and a
// reject held it again.
func (r *readmitter) restore(taken map[heldKey]hold) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range taken {
		held, inFlight := r.taking[key]
		if !inFlight {
			continue
		}
		delete(r.taking, key)
		r.place(key, held)
	}
	r.changed()
}

// settle ends the flight of what take returned. MUST be called once for each
// take, after restore when there is one.
func (r *readmitter) settle(taken map[heldKey]hold) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range taken {
		delete(r.taking, key)
	}
}

// dropPeer drops what peer held up to mark, which the caller MUST have taken before
// the read that showed no session of it.
func (r *readmitter) dropPeer(peer netip.Addr, mark uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, keys := range []map[heldKey]hold{r.held, r.taking} {
		maps.DeleteFunc(keys, func(key heldKey, held hold) bool {
			return key.peer == peer && held.seq <= mark
		})
	}
	delete(r.warned, peer)
	r.changed()
}

// dropEndedMembers drops what each listen-range member that live does not name held
// up to mark, which the caller MUST have taken before it read live. That session has
// ended, so nobody can be asked for its routes.
func (r *readmitter) dropEndedMembers(live map[session]netip.Addr, mark uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, keys := range []map[heldKey]hold{r.held, r.taking} {
		maps.DeleteFunc(keys, func(_ heldKey, held hold) bool {
			if !held.from.dynamic() {
				return false
			}
			if _, up := live[held.from]; up {
				return false
			}
			return held.seq <= mark
		})
	}
	r.changed()
}

// warnOnce logs msg the first time a peer meets reason, and again only after the
// reason changed, a refresh to the peer succeeded, or shouldWarn forgot the peer.
func (r *readmitter) warnOnce(peer netip.Addr, reason, msg string, args ...any) {
	if r.shouldWarn(peer, reason) {
		logger().Warn(msg, args...)
	}
}

func (r *readmitter) clearWarning(peers ...netip.Addr) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, peer := range peers {
		delete(r.warned, peer)
	}
}

// shouldWarn records reason for peer and reports true when this is a new or
// changed warning condition for that peer. The map is bounded to
// readmitWarnedMax entries and cleared by clearWarning, dropPeer, and retain.
func (r *readmitter) shouldWarn(peer netip.Addr, reason string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.warned == nil {
		r.warned = make(map[netip.Addr]string)
	}
	if r.warned[peer] == reason {
		return false
	}
	if _, exists := r.warned[peer]; !exists {
		if len(r.warned) >= readmitWarnedMax {
			for k := range r.warned {
				delete(r.warned, k)
				break
			}
		}
	}
	r.warned[peer] = reason
	return true
}

// reportReadmitConfirmFailed emits one deduplicated WARN and report-bus error
// event under codeIRRReadmitConfirmFailed when confirming a peer's session
// after a ROUTE-REFRESH fails.
func (r *readmitter) reportReadmitConfirmFailed(pf peerFamily, prefixCount int, err error) {
	if !r.shouldWarn(pf.peer, readmitWarnReasonConfirm) {
		return
	}
	peer := pf.peer.String()
	fix := fixShowBGPPeerDetail(peer)
	var msgBuf textbuf.Buffer
	msg := fitReportText(
		msgBuf.Str("irr: asked peer ").Str(peer).Str(" to re-send ").Str(pf.family).Str(" routes now authorized by IRR, but confirming peer session state failed: ").Err(err).Str("; held prefixes of other families were kept and any still-rejected prefix will be held again").String(),
		rpc.ReportMessageMax,
	)
	reportErr := r.issues.RaiseError(codeIRRReadmitConfirmFailed, fitReportText(peer, rpc.ReportSubjectMax), msg, fix, func(cbErr error) {
		logger().Warn("irr: failed to report readmission session confirmation failure to daemon",
			"code", codeIRRReadmitConfirmFailed,
			"fix", fix,
			"peer", pf.peer,
			"family", pf.family,
			"error", cbErr)
	})
	logger().Warn(msg,
		"code", codeIRRReadmitConfirmFailed,
		"fix", fix,
		"peer", pf.peer,
		"family", pf.family,
		"prefixes", prefixCount,
		"error", err,
		issuequeue.Outcome(reportErr))
}

// fixShowBGPPeerDetail returns the exact per-peer detail command alone on one line.
func fixShowBGPPeerDetail(peer string) string {
	var tb textbuf.Buffer
	return tb.Str("ze show bgp peer | limit ip ").Str(peer).String()
}

// isStopped reports whether stop has closed, without blocking.
func isStopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

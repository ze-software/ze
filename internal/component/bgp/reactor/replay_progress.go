// Design: docs/architecture/bgp/structural-forwarding.md -- "The limit of the fence", what counts as progress of a peer-up replay
// Related: peer.go -- raiseReplayFence, expireReplayFence, the timer that reads the progress
// Related: peer_up_delivery.go -- peerUpDelivery.finish, where the owners were told of the session
// Related: reactor_api_relay.go -- the rail of bgp-rs and bgp-rr
// Related: reactor_api_selected.go -- the rail of the selected output of bgp-rib
// Related: reactor_api_batch.go -- the rail of the Adj-RIB-Out replay of bgp-rib
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the End-of-RIB follows the complete initial update

package reactor

import (
	"hash/maphash"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayFenceMargin is how much longer the replay fence stays up without progress
// than an owner tries (ribevents.ReplayTimeBudget). So bgp-rs and bgp-rr have
// written a route, reported, or given up before the fence can fall.
const replayFenceMargin = 30 * time.Second

// defaultReplayFenceTimeout is how long the replay fence stays up without
// progress of the first routes. The fence has no other limit.
const defaultReplayFenceTimeout = ribevents.ReplayTimeBudget + replayFenceMargin

// replayKeySeed seeds the keys of every replayProgress in this process.
var replayKeySeed = maphash.MakeSeed()

// replayProgress is when the first routes of one session last made progress, for
// the timer of that session's replay fence. A first route is one that a fence owner
// owed when it was told of the session, and it marks the route as part of the initial
// update (InitialUpdate). It is progress once, when Ze wrote it or decided not to
// send it, in whatever version: a route that changed since the owner was told of the
// session is still owed, and the peer waits for its first answer.
//
// Two things are no progress, because each could keep the fence up for ever while
// one route keeps failing: a failed attempt, and a route this session already
// answered. An owner that repeats a failed page sends the start of it again, and a
// route that flaps comes again in a new version. The first routes are finite, so
// what counts is finite too.
//
// armReplayFenceTimerLocked makes one for each raised fence, and
// stopReplayFenceTimerLocked drops it. The rails read it only for an answer to an
// owner's request, so a live forward never touches it.
//
// mu is a leaf. The timer takes it under p.mu, so its holder MUST NOT take p.mu.
// Safe for concurrent use.
type replayProgress struct {
	owners []string    // The fence owners, never changed after construction.
	clock  clock.Clock // The clock of the peer, which the timer runs on.

	mu sync.Mutex
	// session is the initial-replay receipt of the session, which each bound
	// request names. A late answer to a request of an earlier session is refused.
	session uint64
	last    time.Time
	// answered holds one hash for each first route that was answered, without its
	// version. It is bounded by the first routes of the owners, and goes with the fence.
	answered map[uint64]struct{}
}

// newReplayProgress starts the progress of the session that p now holds. Caller
// MUST hold p.mu.
func newReplayProgress(p *Peer, clk clock.Clock) *replayProgress {
	progress := &replayProgress{owners: p.replayFence, clock: clk, last: clk.Now(), answered: make(map[uint64]struct{})}
	if p.session != nil {
		progress.session = p.session.initialReplay.Load()
	}
	return progress
}

// bind names the session by the receipt that its peer-up event carries.
func (progress *replayProgress) bind(session uint64) {
	if progress == nil {
		return
	}
	progress.mu.Lock()
	defer progress.mu.Unlock()
	progress.session = session
}

// restart starts the time without progress afresh: at the end of a startup hold, and
// when the owners were told of the session, because they start their replay there.
func (progress *replayProgress) restart() {
	if progress == nil {
		return
	}
	progress.mu.Lock()
	defer progress.mu.Unlock()
	progress.last = progress.clock.Now()
}

// idle is the time since the last progress.
func (progress *replayProgress) idle() time.Duration {
	progress.mu.Lock()
	defer progress.mu.Unlock()
	return progress.clock.Now().Sub(progress.last)
}

// ownedBy answers whether sender owes this session first routes.
func (progress *replayProgress) ownedBy(sender plugin.Sender) bool {
	name, named := sender.Issuer()
	if !named {
		return false
	}
	return slices.Contains(progress.owners, name)
}

// currentLocked answers whether a request that names session belongs to this one.
// A request that names no destination session carries zero. Caller MUST hold
// progress.mu.
func (progress *replayProgress) currentLocked(session uint64) bool {
	if session == 0 {
		return true
	}
	return session == progress.session
}

// answerLocked notes the answer to one first route. Only the first answer is
// progress. Caller MUST hold progress.mu.
func (progress *replayProgress) answerLocked(route uint64) {
	if _, repeated := progress.answered[route]; repeated {
		return
	}
	progress.answered[route] = struct{}{}
	progress.last = progress.clock.Now()
}

// noteRelayed notes routes that a stored-route relay of sender handed to p's writer,
// or that egress policy kept from p. A bound relay has written them by then. The
// caller MUST NOT pass a route whose relay failed.
func (p *Peer) noteRelayed(sender plugin.Sender, routes []rpc.StoredRoute) {
	progress := p.replayProgress.Load()
	if progress == nil {
		return
	}
	if !progress.ownedBy(sender) {
		return
	}
	_, session := sender.Destination()
	progress.mu.Lock()
	defer progress.mu.Unlock()
	if !progress.currentLocked(session) {
		return
	}
	for i := range routes {
		route := &routes[i]
		if !route.InitialUpdate {
			continue
		}
		if route.Withdraw {
			continue
		}
		progress.answerLocked(storedRouteKey(route))
	}
}

// noteSelected notes the final receipt of one selected route of sender. An absent
// selection is no route, and a stale revision is answered again under its new one.
func (p *Peer) noteSelected(sender plugin.Sender, session uint64, route *rpc.SelectedRoute, outcome rpc.SelectedRouteOutcome) {
	progress := p.replayProgress.Load()
	if progress == nil {
		return
	}
	if !progress.ownedBy(sender) {
		return
	}
	if outcome == rpc.SelectedStaleRevision {
		return
	}
	if route.Route == nil {
		return
	}
	if !route.Route.InitialUpdate {
		return
	}
	progress.mu.Lock()
	defer progress.mu.Unlock()
	if !progress.currentLocked(session) {
		return
	}
	progress.answerLocked(selectedRouteKey(route))
}

// noteAnnounced notes routes of a batch that replays what the peer was sent in an
// earlier session. That list is taken at the peer-up, so each of them is a first
// route. A batch without an initial-replay receipt holds none.
func (target announceTarget) noteAnnounced(batch *bgptypes.NLRIBatch, routes []nlri.NLRI) {
	if batch.InitialReplay == 0 {
		return
	}
	progress := target.peer.replayProgress.Load()
	if progress == nil {
		return
	}
	progress.mu.Lock()
	defer progress.mu.Unlock()
	if !progress.currentLocked(batch.InitialReplay) {
		return
	}
	for _, route := range routes {
		progress.answerLocked(announcedRouteKey(batch, route))
	}
}

// Each rail names a route in a form of its own, so its keys start with its own octet.
const (
	replayKeyStored byte = iota + 1
	replayKeySelected
	replayKeyAnnounced
)

func storedRouteKey(route *rpc.StoredRoute) uint64 {
	var key maphash.Hash
	key.SetSeed(replayKeySeed)
	writeKeyByte(&key, replayKeyStored)
	writeKeyText(&key, route.SourceNetworkInstance)
	writeKeyText(&key, route.SourcePeer)
	writeKeyText(&key, route.Family)
	writeKeyPathID(&key, route.PathID)
	writeKeyText(&key, route.NLRIHex)
	return key.Sum64()
}

func selectedRouteKey(route *rpc.SelectedRoute) uint64 {
	var key maphash.Hash
	key.SetSeed(replayKeySeed)
	writeKeyByte(&key, replayKeySelected)
	writeKeyText(&key, route.Family)
	writeKeyBytes(&key, route.KeyNLRI)
	return key.Sum64()
}

func announcedRouteKey(batch *bgptypes.NLRIBatch, route nlri.NLRI) uint64 {
	var key maphash.Hash
	key.SetSeed(replayKeySeed)
	writeKeyByte(&key, replayKeyAnnounced)
	writeKeyText(&key, batch.Family.String())
	writeKeyPathID(&key, route.PathID())
	writeKeyBytes(&key, route.Bytes())
	return key.Sum64()
}

func writeKeyByte(key *maphash.Hash, value byte) {
	key.WriteByte(value) //nolint:errcheck // maphash.Hash.WriteByte never fails
}

// writeKeyText ends the text with an octet that no family, address or hex text holds.
func writeKeyText(key *maphash.Hash, value string) {
	key.WriteString(value) //nolint:errcheck // maphash.Hash.WriteString never fails
	writeKeyByte(key, 0)
}

// writeKeyBytes writes the last field of a key, so the field needs no end.
func writeKeyBytes(key *maphash.Hash, value []byte) {
	key.Write(value) //nolint:errcheck // maphash.Hash.Write never fails
}

func writeKeyPathID(key *maphash.Hash, id uint32) {
	for shift := 0; shift < 32; shift += 8 {
		writeKeyByte(key, byte(id>>shift)) //nolint:gosec // one octet of the identifier at a time
	}
}

// replayFenceWarning says that the replay fence of a peer fell without the report of
// an owner, what leaves now, and what that can cost the peer. The log line names the
// owners. A peer with manualEOR gets no automatic End-of-RIB.
func replayFenceWarning(manualEOR bool) string {
	if manualEOR {
		return "a plugin did not finish sending this peer its first routes, so Ze stops waiting " +
			"and sends later changes now; the peer can miss routes until its session is reset"
	}
	return "a plugin did not finish sending this peer its first routes, so Ze stops waiting " +
		"and sends its End-of-RIB and later changes now; the peer can miss routes until its session is reset, " +
		"and can drop routes it kept over a restart of Ze"
}

// replayFenceFix is the command that has every owner send the first routes again: a
// reset of the session, in the network instance of the peer.
func replayFenceFix(instance, address string) string {
	return bgp.ResetPeerCommand(instance, address)
}

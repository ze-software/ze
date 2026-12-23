// Design: docs/architecture/api/process-protocol.md -- direct-path per-participant route ownership (E-2, AC-41).
// Related: origin_runtime.go -- selected-RIB originReceiptStore exit cleanup and EndOriginOwnerWithPolicy.
// Related: reactor_api_batch.go -- direct announce and withdraw rails.
// Related: origin_behind.go -- the walk behind a version that a peer was not sent.

package reactor

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// directOriginKey identifies one process-originated route slot on one concrete
// direct (no-bgp-rib) peer. Including peerOwner distinguishes a replaced peer
// at the same IP address.
type directOriginKey struct {
	peer      *Peer
	peerOwner uint64
	family    family.Family
	path      fwdPathKey
	pathID    uint32
	hasPathID bool
}

// directOriginContribution holds one participant's saved announce specification
// for a direct-path route slot. Immutable once recorded except for retained and
// withheld, which are read and written only under directOriginTable.mu.
type directOriginContribution struct {
	owner      plugin.SelectedOwner
	senderName string
	seq        uint64
	retained   bool // On-exit keep detached the route from its exited incarnation.
	// withheld is the mark of a version that the peer was not sent when it was last
	// offered, or lost since. A version without it holds the slot, or is on its way,
	// unless a newer one without it is recorded: the walk behind a withheld version
	// reads it so (directOriginTable.behind). A change of export policy offers a marked
	// version again (Peer.offerWithheldOrigins).
	withheld bool
	nlriItem nlri.NLRI
	build    *originBuildValue
}

func (c *directOriginContribution) announceBatch() bgptypes.NLRIBatch {
	batch := bgptypes.NLRIBatch{
		Family:     c.build.family,
		NLRIs:      []nlri.NLRI{c.nlriItem},
		NextHop:    c.build.nextHop,
		OriginAS:   c.build.originAS,
		AllowASSet: c.build.allowASSet,
	}
	if c.build.wire != nil {
		batch.Wire = c.build.wire
	}
	return batch
}

// directOriginAction describes one post-lock wire operation produced by
// removing an exited participant's direct-path contributions: either
// re-announce a surviving participant's contribution, or withdraw the NLRI
// (honoring restore-configured) when no survivor remains.
type directOriginAction struct {
	peer     *Peer
	family   family.Family
	nlriItem nlri.NLRI
	survivor *directOriginContribution
	keyBytes string
}

// directOriginTable tracks process-originated routes written directly to peers
// that bypass originReceiptStore / bgp-rib OriginIntake. Bounded by active
// peers and originated prefixes per participant; entries are removed on
// explicit withdraw, participant exit (when keep is false), peer removal, and
// reactor stop.
//
// Zero value is ready for use. mu is a leaf lock: callers MUST NOT hold it
// across peer locks, socket I/O, or reactor calls. It is taken under Peer.mu
// where a command is queued (queuedOrigins.record).
// Safe for concurrent use.
type directOriginTable struct {
	mu      sync.Mutex
	seq     uint64
	entries map[directOriginKey][]*directOriginContribution
	byOwner map[plugin.SelectedOwner]map[directOriginKey]struct{}
	byPeer  map[*Peer]map[directOriginKey]struct{}
}

func directKeyFor(peer *Peer, identity *originIdentity) directOriginKey {
	return directOriginKey{
		peer:      peer,
		peerOwner: peer.sourceOwner,
		family:    identity.family,
		path:      identity.key,
		pathID:    identity.pathID,
		hasPathID: identity.hasPathID,
	}
}

// record keeps build as owner's route for nlriItem on peer, without a mark
// (directOriginContribution.withheld). It returns the version it recorded, and the
// one of the same participant that this replaced, nil for none. A route that cannot be
// tracked is not recorded, and version is then nil.
func (t *directOriginTable) record(owner plugin.SelectedOwner, peer *Peer, nlriItem nlri.NLRI, build *originBuildValue) (version, earlier *directOriginContribution) {
	if peer == nil {
		return nil, nil
	}
	if build == nil {
		return nil, nil
	}
	if build.originIdentity == nil {
		return nil, nil
	}
	if owner.Done() == nil {
		return nil, nil
	}
	senderName, _ := owner.Sender().Process()
	key := directKeyFor(peer, build.originIdentity)

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.entries == nil {
		t.entries = make(map[directOriginKey][]*directOriginContribution)
		t.byOwner = make(map[plugin.SelectedOwner]map[directOriginKey]struct{})
		t.byPeer = make(map[*Peer]map[directOriginKey]struct{})
	}
	t.seq++
	contrib := &directOriginContribution{
		owner:      owner,
		senderName: senderName,
		seq:        t.seq,
		nlriItem:   nlriItem,
		build:      build,
	}

	list := t.entries[key]
	for i, existing := range list {
		if existing.owner.SameIncarnation(owner) {
			list[i], earlier = contrib, existing
			break
		}
		if existing.retained && senderName != "" && existing.senderName == senderName {
			// A restarted same-name successor replaces its predecessor's kept route.
			list[i], earlier = contrib, existing
			break
		}
	}
	if earlier == nil {
		list = append(list, contrib)
	}
	t.entries[key] = list

	ownerKeys := t.byOwner[owner]
	if ownerKeys == nil {
		ownerKeys = make(map[directOriginKey]struct{})
		t.byOwner[owner] = ownerKeys
	}
	ownerKeys[key] = struct{}{}

	peerKeys := t.byPeer[peer]
	if peerKeys == nil {
		peerKeys = make(map[directOriginKey]struct{})
		t.byPeer[peer] = peerKeys
	}
	peerKeys[key] = struct{}{}
	return contrib, earlier
}

func pickDirectSurvivor(list []*directOriginContribution) *directOriginContribution {
	var best *directOriginContribution
	for _, c := range list {
		if best == nil || c.seq > best.seq {
			best = c
		}
	}
	return best
}

func (t *directOriginTable) deleteKeyLocked(key directOriginKey) {
	delete(t.entries, key)
	if peerKeys := t.byPeer[key.peer]; peerKeys != nil {
		delete(peerKeys, key)
		if len(peerKeys) == 0 {
			delete(t.byPeer, key.peer)
		}
	}
}

func (t *directOriginTable) removeOwnerKeyLocked(owner plugin.SelectedOwner, key directOriginKey) {
	if ownerKeys := t.byOwner[owner]; ownerKeys != nil {
		delete(ownerKeys, key)
		if len(ownerKeys) == 0 {
			delete(t.byOwner, owner)
		}
	}
}

// removeForWithdraw removes owner's contribution (and any retained contribution
// from the same sender name) for (peer, identity). If another contributor still
// holds an entry for that key, returns that deterministic survivor so the caller
// re-announces it instead of withdrawing the route from the peer.
func (t *directOriginTable) removeForWithdraw(owner plugin.SelectedOwner, peer *Peer, identity *originIdentity) (*directOriginContribution, bool) {
	if peer == nil {
		return nil, false
	}
	if identity == nil {
		return nil, false
	}
	senderName, _ := owner.Sender().Process()
	key := directKeyFor(peer, identity)

	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.entries[key]
	if len(list) == 0 {
		return nil, false
	}
	kept := list[:0]
	removed := false
	for _, c := range list {
		matchIncarnation := owner.Done() != nil && c.owner.SameIncarnation(owner)
		matchRetained := c.retained && senderName != "" && c.senderName == senderName
		if matchIncarnation {
			removed = true
			if !c.retained {
				t.removeOwnerKeyLocked(c.owner, key)
			}
			continue
		}
		if matchRetained {
			removed = true
			continue
		}
		kept = append(kept, c)
	}
	if !removed {
		return nil, false
	}
	if len(kept) == 0 {
		t.deleteKeyLocked(key)
		return nil, true
	}
	t.entries[key] = kept
	return pickDirectSurvivor(kept), true
}

// clearRetainedForWithdraw removes retained (on-exit keep) contributions for
// (peer, identity) when an operator explicitly withdraws the route so a later
// unrelated participant exit cannot resurrect it.
func (t *directOriginTable) clearRetainedForWithdraw(peer *Peer, identity *originIdentity) {
	if peer == nil {
		return
	}
	if identity == nil {
		return
	}
	key := directKeyFor(peer, identity)

	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.entries[key]
	if len(list) == 0 {
		return
	}
	kept := list[:0]
	for _, c := range list {
		if c.retained {
			continue
		}
		kept = append(kept, c)
	}
	if len(kept) == 0 {
		t.deleteKeyLocked(key)
		return
	}
	t.entries[key] = kept
}

// endOwner reconciles direct-path contributions owned by an exited process
// incarnation. When keep is true, entries are detached as retained so routes
// remain advertised and survive unrelated exits. When keep is false, entries
// are removed and deterministic withdraw or survivor re-announce actions are
// returned for execution outside t.mu.
func (t *directOriginTable) endOwner(owner plugin.SelectedOwner, keep bool) []directOriginAction {
	if owner.Done() == nil {
		return nil
	}

	t.mu.Lock()
	ownerKeys := t.byOwner[owner]
	if len(ownerKeys) == 0 {
		t.mu.Unlock()
		return nil
	}
	delete(t.byOwner, owner)

	if keep {
		for key := range ownerKeys {
			for _, c := range t.entries[key] {
				if c.owner.SameIncarnation(owner) {
					c.retained = true
				}
			}
		}
		t.mu.Unlock()
		return nil
	}

	actions := make([]directOriginAction, 0, len(ownerKeys))
	for key := range ownerKeys {
		list := t.entries[key]
		if len(list) == 0 {
			continue
		}
		kept := list[:0]
		var removedItem nlri.NLRI
		var removedKeyBytes string
		for _, c := range list {
			if c.owner.SameIncarnation(owner) {
				removedItem = c.nlriItem
				removedKeyBytes = string(c.build.native)
				continue
			}
			kept = append(kept, c)
		}
		if removedItem == nil {
			continue
		}
		if len(kept) == 0 {
			t.deleteKeyLocked(key)
			actions = append(actions, directOriginAction{
				peer:     key.peer,
				family:   key.family,
				nlriItem: removedItem,
				keyBytes: removedKeyBytes,
			})
			continue
		}
		t.entries[key] = kept
		survivor := pickDirectSurvivor(kept)
		actions = append(actions, directOriginAction{
			peer:     key.peer,
			family:   key.family,
			survivor: survivor,
			keyBytes: string(survivor.build.native),
		})
	}
	t.mu.Unlock()

	slices.SortFunc(actions, func(a, b directOriginAction) int {
		if c := cmp.Compare(a.peer.addrString, b.peer.addrString); c != 0 {
			return c
		}
		if c := cmp.Compare(a.peer.sourceOwner, b.peer.sourceOwner); c != 0 {
			return c
		}
		if c := cmp.Compare(a.family.AFI, b.family.AFI); c != 0 {
			return c
		}
		if c := cmp.Compare(a.family.SAFI, b.family.SAFI); c != 0 {
			return c
		}
		return cmp.Compare(a.keyBytes, b.keyBytes)
	})
	return actions
}

// removePeer drops all direct-path entries belonging to peer on peer teardown.
func (t *directOriginTable) removePeer(peer *Peer) {
	if peer == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	peerKeys := t.byPeer[peer]
	if len(peerKeys) == 0 {
		return
	}
	delete(t.byPeer, peer)
	for key := range peerKeys {
		for _, c := range t.entries[key] {
			if !c.retained {
				t.removeOwnerKeyLocked(c.owner, key)
			}
		}
		delete(t.entries, key)
	}
}

// clear drops every direct-path entry on reactor shutdown.
func (t *directOriginTable) clear() {
	t.mu.Lock()
	clear(t.entries)
	clear(t.byOwner)
	clear(t.byPeer)
	t.mu.Unlock()
}

func directOriginOwner(ctx context.Context, batch *bgptypes.NLRIBatch, sender plugin.Sender) (plugin.SelectedOwner, bool) {
	if sender.IsOperator() {
		return plugin.SelectedOwner{}, false
	}
	if dest, _ := sender.Destination(); dest != 0 {
		return plugin.SelectedOwner{}, false
	}
	if !originBatchEligible(batch) {
		return plugin.SelectedOwner{}, false
	}
	if batch.OriginAdmissionID != 0 {
		return plugin.SelectedOwner{}, false
	}
	owner := batch.OriginOwner
	if !owner.Sender().IsSet() {
		var err error
		owner, err = plugin.OriginProducerFromContext(ctx)
		if err != nil {
			return plugin.SelectedOwner{}, false
		}
	}
	if !owner.Sender().SameIssuer(sender) {
		return plugin.SelectedOwner{}, false
	}
	if owner.Done() == nil {
		return plugin.SelectedOwner{}, false
	}
	if owner.Current() != nil {
		return plugin.SelectedOwner{}, false
	}
	return owner, true
}

func directOriginOwnerForWithdraw(ctx context.Context, batch *bgptypes.NLRIBatch, sender plugin.Sender) (plugin.SelectedOwner, bool) {
	if sender.IsOperator() {
		return plugin.SelectedOwner{}, false
	}
	if dest, _ := sender.Destination(); dest != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.OriginAdmissionID != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.SentOwnerMessage != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.InitialReplay != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.SourcePolicyEpoch != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.RecoverySource.IsValid() {
		return plugin.SelectedOwner{}, false
	}
	if batch.Stale != 0 {
		return plugin.SelectedOwner{}, false
	}
	if batch.Replay.IsReplay() {
		return plugin.SelectedOwner{}, false
	}
	owner := batch.OriginOwner
	if !owner.Sender().IsSet() {
		var err error
		owner, err = plugin.OriginProducerFromContext(ctx)
		if err != nil {
			return plugin.SelectedOwner{}, false
		}
	}
	if !owner.Sender().SameIssuer(sender) {
		return plugin.SelectedOwner{}, false
	}
	if owner.Done() == nil {
		return plugin.SelectedOwner{}, false
	}
	if owner.Current() != nil && !originRetirementOwner(ctx, owner) {
		return plugin.SelectedOwner{}, false
	}
	return owner, true
}

func captureDirectOriginBuilds(batch *bgptypes.NLRIBatch) []*originBuildValue {
	builds := make([]*originBuildValue, len(batch.NLRIs))
	for i, n := range batch.NLRIs {
		build, err := captureOriginBuild(batch, n)
		if err != nil {
			continue
		}
		builds[i] = build
	}
	return builds
}

func hasDirectOriginBuild(builds []*originBuildValue) bool {
	for _, b := range builds {
		if b != nil {
			return true
		}
	}
	return false
}

// queuedOrigins says what a queued direct command does with its slots and its
// participant's record. The zero value records nothing and allows any slot.
type queuedOrigins struct {
	// table takes one build for each NLRI of the command. Nil records nothing.
	table  *directOriginTable
	owner  plugin.SelectedOwner
	builds []*originBuildValue
	// slots limits which slots the routes may take when a drain writes them
	// (peerOp.Slots).
	slots slotLimit
}

// record keeps the builds of nlris, which the queue of peer took. The record
// holds the NLRI value of the queue entry, which names that announcement later
// (directOriginTable.passOver). Caller MUST hold peer.mu, so that no drain
// refuses the route, and no withdrawal ends it, before it is recorded.
func (q *queuedOrigins) record(peer *Peer, nlris []nlri.NLRI) {
	if q.table == nil {
		return
	}
	for i, n := range nlris {
		if i >= len(q.builds) {
			return
		}
		if q.builds[i] != nil {
			q.table.record(q.owner, peer, n, q.builds[i])
		}
	}
}

// participantEndKey is the context key of withParticipantEnd.
type participantEndKey struct{}

// withParticipantEnd marks the withdrawals made under ctx as those of a participant
// that ended (fwdItem.endsParticipant).
func withParticipantEnd(ctx context.Context) context.Context {
	return context.WithValue(ctx, participantEndKey{}, true)
}

// participantEndFrom reports whether withParticipantEnd marked ctx.
func participantEndFrom(ctx context.Context) bool {
	marked, ok := ctx.Value(participantEndKey{}).(bool)
	return ok && marked
}

// replacedParticipant reports whether an origin of kind k that is known not to be a
// participant holds the slot. originSlotOther does not tell: a participant's route
// that went to a peer in place of the RIB's rail is recorded under it.
func (k originSlotKind) replacedParticipant() bool {
	return k != originSlotOther && k != originSlotParticipant
}

// replacedOnWire reports whether another kind of origin has replaced the ended
// route of act on its peer. Then only its record goes, and neither a withdrawal nor
// a surviving participant's route may take the slot. While the peer's queue is
// closed the ended route can still wait in it, so the withdrawal is owed.
func (act *directOriginAction) replacedOnWire() bool {
	if act.peer.shouldQueue() {
		return false
	}
	item := act.nlriItem
	if act.survivor != nil {
		item = act.survivor.nlriItem
	}
	kind, _ := act.peer.heldSlot(act.peer.currentSession(), act.family, item)
	return kind.replacedParticipant()
}

func (a *reactorAPIAdapter) endDirectOriginOwner(ctx context.Context, owner plugin.SelectedOwner, keep bool) error {
	if owner.Done() == nil {
		return nil
	}
	actions := a.r.directOrigins.endOwner(owner, keep)
	if len(actions) == 0 {
		return nil
	}
	var failures []error
	for _, act := range actions {
		if act.peer == nil {
			continue
		}
		if act.peer.stopping.Load() {
			continue
		}
		if act.replacedOnWire() {
			continue
		}
		if act.survivor != nil {
			if _, err := a.replaceDirectOrigin(ctx, act.peer, owner, act.survivor, endedParticipantSlots); err != nil {
				failures = append(failures, err)
			}
			continue
		}
		kept, err := a.withdrawDirectOrigin(withParticipantEnd(ctx), act.peer, act.family, act.nlriItem)
		if kept || errors.Is(err, ErrOpQueueFull) {
			// No withdrawal waits behind an announcement of owner that is still queued.
			err = a.endPastQueue(ctx, act.peer, owner, act.family, act.nlriItem)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// endPastQueue is replacePastQueue for the route of the participant ended, which is gone.
func (a *reactorAPIAdapter) endPastQueue(ctx context.Context, peer *Peer, ended plugin.SelectedOwner, fam family.Family, item nlri.NLRI) error {
	identity, err := newOriginIdentity(fam, originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
	if err != nil {
		return err
	}
	_, err = a.replacePastQueue(ctx, peer, ended, identity, item, endedParticipantSlots)
	return err
}

// slotLimit bounds the slots that an announcement may take. Its rail reads the limit
// before it looks at the slot, and the final writer judges it under its lock
// (adjOutWrite.allow), so a route that another owner sent in between stays. The zero
// value allows any slot.
type slotLimit struct {
	// bounded leaves alone a slot whose route was recorded after newest. With newest
	// zero that is every slot that holds a route.
	bounded bool
	// newest is the last message ID allocated when the limit was read (currentMsgID).
	newest uint64
	// othersOnly narrows the limit to the routes of an origin that is known not to be
	// a participant (replacedParticipant). It serves a route that replaces a
	// participant's which can reach the writer after newest was read: that route would
	// otherwise count as a newer owner's, and stay.
	othersOnly bool
	// lost is the kind of origin whose route was withheld, and in whose place the
	// announcement goes out. When the announcement is withheld too, the peer can still
	// hold an older version of that origin, which is then owed a withdrawal
	// (Peer.settleQueuedRoutes). originSlotOther names none.
	lost originSlotKind
}

// stops reports whether the limit leaves the slot of entry to the route it holds. A
// nil entry is an empty slot, which every limit allows.
func (l slotLimit) stops(entry *adjRIBOutRoute) bool {
	if !l.bounded {
		return false
	}
	if entry == nil {
		return false
	}
	if entry.revision <= l.newest {
		return false
	}
	return !l.othersOnly || entry.originSlot().replacedParticipant()
}

// endedParticipantSlots is the limit of what is sent in place of the route of a
// participant that ended. It names no message ID, because an announcement of that
// participant can still be on its way to the writer, or wait in the queue.
var endedParticipantSlots = slotLimit{bounded: true, othersOnly: true}

// participantEndSlots returns the limit of a withdrawal made under ctx, and of the
// routes it gives back: endedParticipantSlots for that of a participant that ended,
// and any slot for a command.
func participantEndSlots(ctx context.Context) slotLimit {
	if participantEndFrom(ctx) {
		return endedParticipantSlots
	}
	return slotLimit{}
}

// directResend says whether a direct announcement offers a recorded version again
// (offerVersion), and which slots that version may take. The zero value is a command's
// own announcement.
type directResend struct {
	// outcome is where the offer says what it did. The rail then settles nothing.
	outcome *offerOutcome
	slots   slotLimit
}

// withdrawDirectOrigin withdraws the route of item from peer, or gives the configured
// one back, which kept says. It answers ErrOpQueueFull when the peer's queue is closed
// and could not take the withdrawal. The report alone tells either.
func (a *reactorAPIAdapter) withdrawDirectOrigin(ctx context.Context, peer *Peer, fam family.Family, item nlri.NLRI) (kept bool, err error) {
	batch := bgptypes.NLRIBatch{
		Family:            fam,
		NLRIs:             []nlri.NLRI{item},
		DestinationOwner:  peer.sourceOwner,
		RestoreConfigured: true,
		Report:            &bgptypes.PeerReport{},
	}
	row := batch.Report.Offer(peer.addrString, "", "", len(batch.NLRIs))
	var output rpc.UpdateRouteOutput
	err = a.writeWithdrawNLRIBatch(ctx, []*Peer{peer}, &batch, plugin.OperatorSender(), &output)
	kept = slices.Contains(row.Reasons, bgptypes.CommitReasonRouteKept)
	if slices.Contains(row.Reasons, bgptypes.CommitReasonQueueFull) {
		return kept, ErrOpQueueFull
	}
	if errors.Is(err, route.ErrWithdrawWithheld) {
		return kept, nil
	}
	if errors.Is(err, route.ErrWithdrawHeldForRIB) {
		return kept, nil
	}
	if errors.Is(err, route.ErrNoPeersAcceptedFamily) {
		return kept, nil
	}
	return kept, err
}

// withdrawDirectWithOwnership updates directOrigins for direct-path withdrawals.
// If another participant still owns a route on a peer, that survivor is
// re-announced instead of withdrawing the route from the peer, which happens only
// when no survivor can be sent (replaceDirectOrigin).
func (a *reactorAPIAdapter) withdrawDirectWithOwnership(ctx context.Context, peers []*Peer, batch *bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error {
	if sender.IsOperator() {
		if policyWithdrawalFrom(ctx) {
			return a.writeWithdrawNLRIBatch(ctx, peers, batch, sender, output)
		}
		for _, n := range batch.NLRIs {
			if n == nil {
				continue
			}
			identity, err := newOriginIdentity(batch.Family, originNativeBytes(n), n.PathID(), nlri.HasPathID(n))
			if err != nil {
				continue
			}
			for _, peer := range peers {
				a.r.directOrigins.clearRetainedForWithdraw(peer, identity)
			}
		}
		return a.writeWithdrawNLRIBatch(ctx, peers, batch, sender, output)
	}

	owner, tracked := directOriginOwnerForWithdraw(ctx, batch, sender)
	if !tracked {
		return a.writeWithdrawNLRIBatch(ctx, peers, batch, sender, output)
	}

	type peerWithdrawPlan struct {
		peer       *Peer
		toWithdraw []nlri.NLRI
		survivors  []*directOriginContribution
	}

	// Read before the record changes, so that a route another owner sends from here on
	// stays.
	unchanged := slotLimit{bounded: true, newest: currentMsgID()}
	anySurvivor := false
	plans := make([]peerWithdrawPlan, len(peers))
	for pi, peer := range peers {
		plans[pi].peer = peer
		for _, n := range batch.NLRIs {
			if n == nil {
				plans[pi].toWithdraw = append(plans[pi].toWithdraw, n)
				continue
			}
			identity, err := newOriginIdentity(batch.Family, originNativeBytes(n), n.PathID(), nlri.HasPathID(n))
			if err != nil {
				plans[pi].toWithdraw = append(plans[pi].toWithdraw, n)
				continue
			}
			survivor, _ := a.r.directOrigins.removeForWithdraw(owner, peer, identity)
			if survivor != nil {
				anySurvivor = true
				plans[pi].survivors = append(plans[pi].survivors, survivor)
				continue
			}
			plans[pi].toWithdraw = append(plans[pi].toWithdraw, n)
		}
	}

	// The record is gone already, so the end of the command does not stop the withdrawal
	// (settleContext): nothing takes the route back later.
	if !anySurvivor {
		last, done := settleContext(ctx)
		defer done()
		return a.writeWithdrawNLRIBatch(last, peers, batch, sender, output)
	}

	var failures []error
	for _, plan := range plans {
		slots := unchanged
		// The withdrawn route can wait in the queue itself, and be written later.
		slots.othersOnly = plan.peer.shouldQueue()
		withdrawn := 0
		for _, survivor := range plan.survivors {
			gone, err := a.replaceDirectOrigin(ctx, plan.peer, owner, survivor, slots)
			if err != nil {
				failures = append(failures, err)
			}
			if gone {
				withdrawn++
			}
		}
		row := batch.Report.Row(plan.peer.addrString)
		row.Wrote(withdrawn, 0, withdrawn) // One UPDATE for each (replaceDirectOrigin).
		row.Sent(withdrawn, withdrawn)
		row.Skip(len(plan.survivors)-withdrawn, bgptypes.CommitReasonRouteKept)
		if len(plan.toWithdraw) > 0 {
			peerBatch := *batch
			peerBatch.NLRIs = plan.toWithdraw
			var subOut rpc.UpdateRouteOutput
			last, done := settleContext(ctx) // One for each peer: the offers above take time.
			if err := a.writeWithdrawNLRIBatch(last, []*Peer{plan.peer}, &peerBatch, sender, &subOut); err != nil {
				failures = append(failures, err)
			}
			done()
			output.Warnings = append(output.Warnings, subOut.Warnings...)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	output.Withdrawn = uint32(len(batch.NLRIs)) //nolint:gosec // bounded parsed native batch
	return nil
}

// isContributionCurrent reports whether a live direct-origin contribution
// exists for (peer, fam, keyNLRI, pathID) and, when expectedSeq is nonzero,
// whether the current winning contribution still carries expectedSeq.
func (t *directOriginTable) isContributionCurrent(peer *Peer, fam family.Family, keyNLRI []byte, pathID uint32, hasPathID bool, expectedSeq uint64) (uint64, bool) {
	if t == nil {
		return 0, false
	}
	if peer == nil {
		return 0, false
	}
	if peer.sourceOwner == 0 {
		return 0, false
	}
	if len(keyNLRI) == 0 {
		return 0, false
	}
	identity, err := newOriginIdentity(fam, keyNLRI, pathID, hasPathID)
	if err != nil {
		return 0, false
	}
	key := directKeyFor(peer, identity)

	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.entries[key]
	if len(list) == 0 {
		return 0, false
	}
	best := pickDirectSurvivor(list)
	if best == nil {
		return 0, false
	}
	if expectedSeq != 0 && best.seq != expectedSeq {
		return 0, false
	}
	return best.seq, true
}

// directOriginSnapshotEntry is one standing direct-origin route for a peer,
// representing the current winning participant contribution for its prefix.
type directOriginSnapshotEntry struct {
	family    family.Family
	key       fwdPathKey
	pathID    uint32
	hasPathID bool
	nlriItem  nlri.NLRI
	build     *originBuildValue
	seq       uint64
	record    *directOriginContribution // The recorded version the entry was read from.
	withheld  bool                      // directOriginContribution.withheld at the time.
}

// directOriginReplayGroup holds a batch of standing direct routes sharing
// identical build attributes, next-hop policy, allowASSet, and optional sent
// slot revision.
type directOriginReplayGroup struct {
	batch    bgptypes.NLRIBatch
	revision uint64
	// entries are the routes of batch.NLRIs, in the same order.
	entries []directOriginSnapshotEntry
}

// snapshotPeer returns the standing winning direct routes for peer, optionally
// filtered to filterFamily (zero means all families). Entries are sorted
// deterministically by family, sequence, and native NLRI key. Safe for
// concurrent use.
func (t *directOriginTable) snapshotPeer(peer *Peer, filterFamily family.Family) []directOriginSnapshotEntry {
	if t == nil {
		return nil
	}
	if peer == nil {
		return nil
	}
	peerOwner := peer.sourceOwner

	t.mu.Lock()
	peerKeys := t.byPeer[peer]
	if len(peerKeys) == 0 {
		t.mu.Unlock()
		return nil
	}
	entries := make([]directOriginSnapshotEntry, 0, len(peerKeys))
	for key := range peerKeys {
		if peerOwner != 0 && key.peerOwner != peerOwner {
			continue
		}
		if filterFamily != (family.Family{}) && key.family != filterFamily {
			continue
		}
		best := pickDirectSurvivor(t.entries[key])
		if best == nil {
			continue
		}
		if best.build == nil {
			continue
		}
		if best.nlriItem == nil {
			continue
		}
		entries = append(entries, directOriginSnapshotEntry{
			family:    key.family,
			key:       key.path,
			pathID:    key.pathID,
			hasPathID: key.hasPathID,
			nlriItem:  best.nlriItem,
			build:     best.build,
			seq:       best.seq,
			record:    best,
			withheld:  best.withheld,
		})
	}
	t.mu.Unlock()

	slices.SortFunc(entries, func(a, b directOriginSnapshotEntry) int {
		if c := cmp.Compare(a.family.AFI, b.family.AFI); c != 0 {
			return c
		}
		if c := cmp.Compare(a.family.SAFI, b.family.SAFI); c != 0 {
			return c
		}
		if c := cmp.Compare(a.seq, b.seq); c != 0 {
			return c
		}
		if c := cmp.Compare(string(a.build.native), string(b.build.native)); c != 0 {
			return c
		}
		if a.hasPathID != b.hasPathID {
			if a.hasPathID {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.pathID, b.pathID)
	})
	return entries
}

// directOriginBuildGroupKey builds a comparable grouping key for standing
// direct routes so routes sharing family, next-hop, originAS, allowASSet,
// attribute block, and slot revision share one UPDATE batch.
func directOriginBuildGroupKey(b *originBuildValue, revision uint64) string {
	var tb textbuf.Buffer
	tb.Uint(uint64(b.family.AFI)).Byte('/').Uint(uint64(b.family.SAFI))
	tb.Byte('|').Uint(uint64(b.nextHop.Policy)).Byte(':').Str(b.nextHop.Addr.String())
	tb.Byte('|').Uint(uint64(b.originAS))
	tb.Byte('|').Bool(b.allowASSet)
	tb.Byte('|').Bool(b.attributesExplicit)
	tb.Byte('|').Uint(uint64(b.attributeContext))
	tb.Byte('|').Uint(revision)
	tb.Byte('|').Str(hex.EncodeToString(b.attributes))
	return tb.String()
}

// groupDirectOriginEntries groups standing direct routes that share build
// attributes, next-hop policy, allowASSet, and optional sent slot revision.
func groupDirectOriginEntries(entries []directOriginSnapshotEntry, revisionFor func(directOriginSnapshotEntry) uint64) []directOriginReplayGroup {
	if len(entries) == 0 {
		return nil
	}
	index := make(map[string]int, len(entries))
	groups := make([]directOriginReplayGroup, 0, len(entries))
	for _, entry := range entries {
		var rev uint64
		if revisionFor != nil {
			rev = revisionFor(entry)
		}
		gk := directOriginBuildGroupKey(entry.build, rev)
		if idx, found := index[gk]; found {
			groups[idx].batch.NLRIs = append(groups[idx].batch.NLRIs, entry.nlriItem)
			groups[idx].entries = append(groups[idx].entries, entry)
			continue
		}
		batch := bgptypes.NLRIBatch{
			Family:           entry.family,
			NLRIs:            []nlri.NLRI{entry.nlriItem},
			NextHop:          entry.build.nextHop,
			OriginAS:         entry.build.originAS,
			AllowASSet:       entry.build.allowASSet,
			SentOwnerMessage: rev,
		}
		if entry.build.wire != nil {
			batch.Wire = entry.build.wire
		}
		index[gk] = len(groups)
		groups = append(groups, directOriginReplayGroup{batch: batch, revision: rev, entries: []directOriginSnapshotEntry{entry}})
	}
	return groups
}

// directWithdrawKeyFor computes the destination session's Adj-RIB-Out key for
// one direct-rail withdrawal NLRI.
func directWithdrawKeyFor(peer *Peer, fam family.Family, n nlri.NLRI) (adjOutKey, bool) {
	if peer == nil {
		return adjOutKey{}, false
	}
	if n == nil {
		return adjOutKey{}, false
	}
	raw := originNativeBytes(n)
	if len(raw) == 0 {
		return adjOutKey{}, false
	}
	addPath := peer.addPathFor(fam)
	id := uint32(0)
	if addPath {
		id = n.PathID()
	}
	key := adjOutKey{addPath: addPath}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	if err := fwdPathKeyFor(&key.path, fam, id, raw, true, scratch[:]); err != nil {
		return adjOutKey{}, false
	}
	return key, true
}

// refreshSelectedPrefixArg formats n as a prefix argument accepted by bgp-rib's
// `request bgp rib refresh-selected ... prefix <key>` command.
func refreshSelectedPrefixArg(fam family.Family, n nlri.NLRI) string {
	if inet, ok := n.(*nlri.INET); ok {
		if fam == family.IPv4Unicast {
			return inet.Prefix().Masked().String()
		}
		if fam == family.IPv6Unicast {
			return inet.Prefix().Masked().String()
		}
	}
	raw := originNativeBytes(n)
	if nlrisplit.CarriesCompatibility(fam) && len(raw) >= 4 {
		copied := slices.Clone(raw)
		oweAnnouncementFraming(fam, copied)
		raw = copied
	}
	return hex.EncodeToString(raw)
}

// sendDirectOriginEntries builds and writes standing direct-origin entries for
// peer on session directly through the session writer, grouping routes that
// share build attributes and (when carryReceipt is true) slot revision.
//
// When carryReceipt is false (session-up replay), writes carry
// adjOutUnspecified and ReplayNone so they take populated slots, mark
// directHeld, and record fresh SENT rows on the new session.
//
// When carryReceipt is true (ROUTE-REFRESH, clear bgp rib out, or
// condition-flip rebuild), each entry reads its current slot revision from
// p.adjOut under mu: populated slots carry adjOutExpected + expectedMessage +
// replayKind (ReplayRefresh keeps owner and revision; ReplayNone keeps owner
// and advances revision), while empty slots are announced fresh under
// adjOutUnspecified + ReplayNone.
//
// Only the routes the peer was not sent are settled (settleWithheldEntries). When
// one UPDATE of several routes is refused for a route, the writer names the routes
// that did not leave, and each of those alone is sent again. A route that export
// policy denied is counted neither as sent nor as refused. A refresh that left out a
// route the peer holds, because its export filter did not answer, answers
// errRefreshUnanswered beside any other error.
func (p *Peer) sendDirectOriginEntries(
	ctx context.Context,
	session *Session,
	nc *NegotiatedCapabilities,
	entries []directOriginSnapshotEntry,
	carryReceipt bool,
	replayKind bgptypes.ReplayKind,
) (sentRoutes, refusedRoutes int, err error) {
	return p.sendDirectOriginEntriesWithin(ctx, session, nc, entries, recordedSend{carryReceipt: carryReceipt, replay: replayKind})
}

// recordedSend says how one pass over recorded versions writes them.
type recordedSend struct {
	carryReceipt bool                // sendDirectOriginEntries
	replay       bgptypes.ReplayKind // The kind of a write that carries a receipt.
	slots        slotLimit           // Which slots the versions may take.
	// standsIn marks versions that are sent in place of a withheld one. The peer can
	// hold that one, so a filter that does not answer for a version that stands in
	// passes the turn to the next participant (offerBehind).
	standsIn bool
}

// sendDirectOriginEntriesWithin is sendDirectOriginEntries for the slots that how.slots
// allows. A route whose slot another owner has taken since is counted neither as sent
// nor as refused, and what the peer holds stays. The route of a participant that is
// sent in place of a withheld one has the same limit (settleWithheldEntries).
func (p *Peer) sendDirectOriginEntriesWithin(
	ctx context.Context,
	session *Session,
	nc *NegotiatedCapabilities,
	entries []directOriginSnapshotEntry,
	how recordedSend,
) (sentRoutes, refusedRoutes int, err error) {
	unanswered := false
	defer func() {
		if unanswered {
			err = errors.Join(err, errRefreshUnanswered)
		}
	}()
	if len(entries) == 0 {
		return 0, 0, nil
	}
	if session == nil {
		return 0, 0, nil
	}
	if nc == nil {
		return 0, 0, nil
	}
	if p.reactor == nil {
		return 0, 0, nil
	}

	var revisionFor func(directOriginSnapshotEntry) uint64
	if how.carryReceipt {
		revisionFor = func(entry directOriginSnapshotEntry) uint64 {
			rev, _ := p.adjOut.slotRevision(session, p.entrySlotKey(&entry))
			return rev
		}
	}

	groups := groupDirectOriginEntries(entries, revisionFor)
	if len(groups) == 0 {
		return 0, 0, nil
	}

	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	attrHandle := getBuildBuf()
	nlriHandle := getBuildBuf()
	defer putBuildBuf(attrHandle)
	defer putBuildBuf(nlriHandle)

	adapter := &reactorAPIAdapter{r: p.reactor}
	isIBGP := p.IsIBGP()
	destOwner := p.sourceOwner
	destSession := session.initialReplay.Load()
	bindDest := destOwner != 0 && destSession != 0 && p.establishedSession.Load() == session

	var lastErr error
	for i := range groups {
		g := &groups[i]
		if ctxErr := ctx.Err(); ctxErr != nil {
			return sentRoutes, refusedRoutes, ctxErr
		}
		if !nc.Has(g.batch.Family) {
			continue
		}
		scopeGen := p.scopeGeneration.Load()
		nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, g.batch.NextHop, g.batch.Family)
		// The owner of the group's writes, and of the withdrawal of a route that
		// cannot be sent: the entry's own receipt bounds it (refusalWithdrawalOwner).
		groupOwner := fwdItem{
			peer:            p,
			session:         session,
			originated:      true,
			allowASSet:      g.batch.AllowASSet,
			nextHopSelf:     nextHopSelf,
			directOrigin:    true,
			slotOrigin:      originSlotParticipant, // Also under the receipt of another origin's route.
			scopeGeneration: scopeGen,
			slots:           how.slots,
		}
		replay := bgptypes.ReplayNone
		if how.carryReceipt && g.revision != 0 {
			groupOwner.authority = adjOutExpected
			groupOwner.expectedMessage = g.revision
			if bindDest {
				groupOwner.destinationOwner = destOwner
				groupOwner.destinationSession = destSession
			}
			replay = how.replay
		}
		if nhErr != nil && g.batch.Family.NeedsNextHop() {
			p.recordRefusal(routeNextHopFailed, len(g.batch.NLRIs), refusalDetail{fix: staticNextHopFix})
			refusedRoutes += len(g.batch.NLRIs)
			lastErr = retainAnnounceError(lastErr, nhErr)
			stoodIn, settleErr := p.settleWithheldEntries(ctx, session, nc, g.entries, &groupOwner, currentMsgID(), how)
			sentRoutes += stoodIn
			if settleErr != nil {
				return sentRoutes, refusedRoutes, errors.Join(lastErr, settleErr)
			}
			continue
		}
		facts := announceFactsFor(p, g.batch.Family, nextHop, isIBGP, nc)
		// send builds and writes routes of the group. built is false where no UPDATE
		// was built, and err is then the builder's.
		send := func(routes []nlri.NLRI, again bool) (owner fwdItem, built bool, err error) {
			unit := g.batch
			unit.NLRIs = routes
			update, skippedPrepend, buildErr := adapter.buildBatchAnnounceOutcome(attrHandle.Buf, nlriHandle.Buf, unit, facts)
			if skippedPrepend && !again {
				p.recordRefusal(prependSkipped, len(routes), refusalDetail{})
			}
			if update == nil {
				return owner, false, buildErr
			}
			owner = groupOwner
			owner.settlesOwnNextHop, owner.withheld = true, &withheldRoutes{}
			err = session.sendUpdateOwnedWithSplit(ctx, update, maxMsgSize, facts.addPath, replay, &owner, (*Session).writeUpdate)
			return owner, true, err
		}
		var unsent []directOriginSnapshotEntry
		refuse := func(entries []directOriginSnapshotEntry, cause error) {
			refusedRoutes += len(entries)
			lastErr = retainAnnounceError(lastErr, cause)
			unsent = append(unsent, entries...)
		}
		// account counts what a send did with entries, none of which it refused.
		account := func(entries []directOriginSnapshotEntry, owner *fwdItem) {
			for j := range entries {
				switch owner.withheld.cause(p.entrySlotKey(&entries[j])) {
				case withheldNextHop: // The writer has counted this refusal.
					refuse(entries[j:j+1], errNextHopPeerOwn)
				case withheldDenied:
					unsent = append(unsent, entries[j])
				case withheldRefused: // Named beside an error alone, whose routes do not come here.
					refuse(entries[j:j+1], errBuildRejected)
				case withheldUnanswered:
					if how.standsIn {
						unsent = append(unsent, entries[j])
						continue
					}
					// Nothing was decided: the peer keeps what it holds, and the route
					// keeps the mark it had. Only a held route has ReplayRefresh here. A
					// peer that holds nothing was not sent the route, so it gets a mark.
					unanswered = unanswered || replay == bgptypes.ReplayRefresh
					_, held := p.heldSlot(session, g.batch.Family, entries[j].nlriItem)
					if entries[j].withheld || held == 0 {
						p.reactor.directOrigins.noteWithheld(entries[j].record, true)
					}
				case withheldTaken: // The peer keeps the route of the slot's new owner.
					p.noteTaken(session, g.batch.Family, entries[j].nlriItem, entries[j].record)
				case withheldNot:
					sentRoutes++
				}
			}
		}
		// abandon puts marks back where the pass ends early, because ctx or the session
		// ended: on the routes that wait for settleWithheldEntries, and on those of
		// rest, which did not leave, that had one.
		abandon := func(rest []directOriginSnapshotEntry) {
			for j := range unsent {
				p.reactor.directOrigins.noteWithheld(unsent[j].record, true)
			}
			for j := range rest {
				if rest[j].withheld {
					p.reactor.directOrigins.noteWithheld(rest[j].record, true)
				}
			}
		}
		unitLen := nlriUnitLen(len(g.batch.NLRIs), facts.groupUpdates)
		for off := 0; ; off += unitLen {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return sentRoutes, refusedRoutes, ctxErr
			}
			end := min(off+unitLen, len(g.batch.NLRIs))
			newest := currentMsgID()
			unsent = nil
			// Before the send, so that a withdrawal of the route that follows it at once
			// can set the mark again (noteGiveBack).
			p.reactor.directOrigins.clearWithheld(g.entries[off:end])

			owner, built, sendErr := send(g.batch.NLRIs[off:end], false)
			if !built {
				p.recordOriginFailure(sendErr, len(g.batch.NLRIs)-off)
				refuse(g.entries[off:], sendErr)
				stoodIn, settleErr := p.settleWithheldEntries(ctx, session, nc, unsent, &groupOwner, newest, how)
				sentRoutes += stoodIn
				if settleErr != nil {
					return sentRoutes, refusedRoutes, errors.Join(lastErr, settleErr)
				}
				break
			}
			switch {
			case sendErr == nil:
				account(g.entries[off:end], &owner)
			case end-off > 1 && isRouteScopedSendError(sendErr):
				// One route can stop the others of its message, so each route that did
				// not leave is sent alone. One the writer did not name did leave.
				named := owner.withheld.has(withheldRefused)
				for j := off; j < end; j++ {
					if named && owner.withheld.cause(p.entrySlotKey(&g.entries[j])) != withheldRefused {
						account(g.entries[j:j+1], &owner)
						continue
					}
					one, oneBuilt, oneErr := send(g.batch.NLRIs[j:j+1], true)
					switch {
					case !oneBuilt:
						p.recordOriginFailure(oneErr, 1)
						refuse(g.entries[j:j+1], oneErr)
					case oneErr != nil:
						p.recordOriginRefusal(oneErr, 1, routeWriteFailed)
						if !isRouteScopedSendError(oneErr) {
							abandon(g.entries[j:end])
							return sentRoutes, refusedRoutes + 1, retainAnnounceError(lastErr, oneErr)
						}
						refuse(g.entries[j:j+1], oneErr)
					default:
						account(g.entries[j:j+1], &one)
					}
				}
			default:
				p.recordOriginRefusal(sendErr, end-off, routeWriteFailed)
				if !isRouteScopedSendError(sendErr) {
					abandon(g.entries[off:end])
					return sentRoutes, refusedRoutes + end - off, retainAnnounceError(lastErr, sendErr)
				}
				refuse(g.entries[off:end], sendErr)
			}
			stoodIn, settleErr := p.settleWithheldEntries(ctx, session, nc, unsent, &groupOwner, newest, how)
			sentRoutes += stoodIn
			if settleErr != nil {
				return sentRoutes, refusedRoutes, errors.Join(lastErr, settleErr)
			}
			if end >= len(g.batch.NLRIs) {
				break
			}
		}
	}
	return sentRoutes, refusedRoutes, lastErr
}

// entrySlotKey returns the Adj-RIB-Out key of the slot of entry's route on p.
func (p *Peer) entrySlotKey(entry *directOriginSnapshotEntry) adjOutKey {
	key := adjOutKey{path: entry.key, addPath: p.addPathFor(entry.family)}
	if key.addPath {
		key.path.received = entry.pathID
	}
	return key
}

// settleWithheldEntries settles entries, recorded routes of one family that could
// not be sent or that export policy denied, and returns how many of their prefixes
// the peer was sent in another participant's version. The refused version stays
// recorded and is marked, because its next hop can become usable again and the policy
// can change. The participant behind it is asked, in the order of offerBehind, and
// nothing is owed where a newer version owns the slot (directOriginTable.behind). It
// ends: each one is older than the one before. The slot of another kind of origin, and
// the prefix no participant is left for, go to settleWithheldRoutes.
//
// how is that of the pass that was refused. The peer can hold the other participant's
// version since an earlier refresh, and the writer suppresses a repeat that names no
// receipt, so a second refresh would leave the peer without the route when it drops
// what was not sent again (RFC 7313 Section 4). A pass that may take any slot leaves
// here a route that was sent after newest.
//
// The refusal of a version that stands in is logged. An error is answered only when
// the session or ctx ended, and then nothing after it can be sent either. MUST be
// called without p.mu, p.staticMu, writeMu or the adjOut lock held.
func (p *Peer) settleWithheldEntries(ctx context.Context, session *Session, nc *NegotiatedCapabilities, entries []directOriginSnapshotEntry, owner *fwdItem, newest uint64, how recordedSend) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	fam := entries[0].family
	table := &p.reactor.directOrigins
	routes := make([]nlri.NLRI, 0, len(entries))
	var standing []directOriginSnapshotEntry
	for i := range entries {
		table.noteWithheld(entries[i].record, true)
		held, revision := p.heldSlot(session, fam, entries[i].nlriItem)
		if held.givesWayTo(originSlotParticipant, revision) && revision <= newest {
			behind, owned := table.behind(p, entries[i].build.originIdentity, entries[i].seq)
			if owned {
				continue
			}
			if behind != nil {
				next := entries[i]
				next.nlriItem, next.build, next.seq = behind.nlriItem, behind.build, behind.seq
				next.record, next.withheld = behind, true // A mark it does not have costs one lock.
				standing = append(standing, next)
				continue
			}
		}
		routes = append(routes, entries[i].nlriItem)
	}
	if len(routes) > 0 {
		last := *owner
		last.participantsAsked = true
		p.settleWithheldRoutes(ctx, session, fam, routes, &last, newest)
	}
	how.standsIn = true
	if !how.slots.bounded {
		how.slots = slotLimit{bounded: true, newest: newest}
	}
	sent, refused, err := p.sendDirectOriginEntriesWithin(ctx, session, nc, standing, how)
	if err == nil {
		return sent, nil
	}
	if ctx.Err() != nil {
		return sent, err
	}
	if isSessionFatalStaticSendError(session, err) {
		return sent, err
	}
	routesLogger().Warn("the route of another participant was not sent after a recorded route was refused",
		"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "routes", refused, "error", err)
	return sent, nil
}

// givesWayTo reports whether a slot that holds a route of kind k, recorded under
// revision, gives way to a participant's route when a version of a participant that is
// recorded in a slot as own was withheld. An empty slot does. So does a configured
// route, which stands behind every participant's.
func (k originSlotKind) givesWayTo(own originSlotKind, revision uint64) bool {
	if revision == 0 {
		return true
	}
	return k == own || k.configured()
}

// offerWithheldOrigins offers the peer again each recorded route of a participant
// that it was not sent, after its export policy changed. Such a route is in no
// Adj-RIB-Out, so no replay of one offers it, and a route that was given back in
// its place can hold the slot by now. It takes the slot of a route that stands
// behind a participant's: another participant's, a configured one, or one the RIB
// selected. A route the policy still denies is settled as in a refresh. A route sent
// after the record was read stays: it can be the operator's, or a newer version of
// the same participant. MUST be called without p.mu, p.staticMu, writeMu or the
// adjOut lock held.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (p *Peer) offerWithheldOrigins(ctx context.Context, session *Session) {
	if p.reactor == nil {
		return
	}
	// Read before the record and the slots, so that no route sent since is replaced.
	unchanged := slotLimit{bounded: true, newest: currentMsgID()}
	entries := p.reactor.directOrigins.snapshotPeer(p, family.Family{})
	owed := entries[:0]
	for i := range entries {
		if !entries[i].withheld {
			continue
		}
		kind, revision := p.heldSlot(session, entries[i].family, entries[i].nlriItem)
		behind := revision == 0 || kind == originSlotParticipant || kind.configured()
		if behind || p.selectedHoldsSlot(session, entries[i].family, entries[i].nlriItem) {
			owed = append(owed, entries[i])
		}
	}
	if len(owed) == 0 {
		return
	}
	if _, _, err := p.sendDirectOriginEntriesWithin(ctx, session, p.negotiated.Load(), owed, recordedSend{replay: bgptypes.ReplayNone, slots: unchanged}); err != nil {
		routesLogger().Warn("a recorded route was not sent after the export policy changed",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "error", err)
	}
}

// Design: docs/architecture/bgp/filter-irr.md -- the members of listen ranges the filter follows
// Related: snapshot.go -- memberOf, what the snapshot knows of a member
// Related: state.go -- followLocked, which gives each member's AS number its list
// Related: readmit.go -- the worker that promotes a recorded member and drops an ended one
// Related: readmit_engine.go -- the peer rows the sweep reads
// Related: rows.go -- the rows `show bgp irr` gives the members

package filter_irr

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// memberMax bounds the members of listen ranges the filter follows. A remote peer
// picks its own AS number, and each new one costs a PeeringDB question and a
// fetch, so this bounds what a listen range can make ze ask for. Past it a member
// whose AS number has no list waits, and one with a session has every route
// rejected, and none held.
const memberMax = 4096

// memberUnusedMax is how long a member stays followed after the engine last asked
// whether it may start (readiness.go), while it has no session. A member that waits
// for its list has none, and its AS number must stay in the interest key until the
// list is fetched.
const memberUnusedMax = 10 * time.Minute

// recordedMember is a member a verdict met, or a question named, until the worker
// promotes it.
type recordedMember struct {
	session session
	address netip.Addr
	// naming: the member's own AS number names one of its lists.
	naming bool
	// askedAt is memberMark.askedAt, 0 for a member only a verdict met.
	askedAt int64
}

// memberQueue is what the verdict path writes about members. readmitter.mu, which
// already guards the held prefixes, guards every field but crowded. Its zero value
// is ready to use.
type memberQueue struct {
	// recorded holds the members to promote by name. A name is the member's address,
	// so it has one session at a time, and the last one met is the live one.
	recorded map[string]recordedMember
	// awaiting counts the recorded members with naming set.
	awaiting int
	// followed counts irrPlugin.members, and following those of them whose AS number
	// names a list.
	followed  int
	following int
	// refused holds the members the cap refused since there was last room, at most
	// memberMax of them, so irrPlugin.memberRefused counts members, not UPDATEs.
	refused map[session]struct{}
	// crowded is true while memberMax members are followed or recorded. A verdict on
	// a member whose list is known reads it, and takes no lock to be refused a record.
	crowded atomic.Bool
}

// room reports whether a member can be recorded. One that waits for a list
// competes only with the members whose AS number names a list: the others are
// followed to be shown, and make room for it (keepMembersLocked).
func (q *memberQueue) room(waits bool) bool {
	if waits {
		return q.following+q.awaiting < memberMax
	}
	return q.followed+len(q.recorded) < memberMax
}

// memberStanding is what meeting a member says about holding its rejected prefixes.
type memberStanding uint8

const (
	memberStandingUnspecified memberStanding = iota
	// memberKnown: the snapshot says whether a list may admit them (mayAdmit).
	memberKnown
	// memberAwaited: the member was recorded just now, and its list will come.
	memberAwaited
	// memberRefused: no list will come, because the cap refused the member.
	memberRefused
)

// mayHold reports whether a list may still admit what from was refused, so that
// the readmitter holds it. A member the cap refused holds nothing, whatever other
// reference its group has: the reference without a list would never release it.
func (snap *irrSnapshot) mayHold(from session, asn uint32, standing memberStanding) bool {
	switch standing {
	case memberAwaited:
		return true
	case memberRefused:
		return false
	case memberKnown:
		return snap.mayAdmit(from, asn)
	case memberStandingUnspecified:
	}
	panic("BUG: filter_irr: a verdict met a session and gave it no standing")
}

// memberMark says whether a verdict met a followed member since the last sweep began,
// so that the sweep drops no session that came back after its read. The verdict path
// takes no lock for it. Every snapshot that holds the member shares its mark. Safe
// for concurrent use.
type memberMark struct {
	state atomic.Uint32
	// askedAt is when the engine last asked whether the member may start, in Unix
	// nanoseconds, and 0 when it never did.
	askedAt atomic.Int64
}

// askedWithin reports whether the engine asked about the member less than age ago.
func (m *memberMark) askedWithin(age time.Duration) bool {
	asked := m.askedAt.Load()
	if asked == 0 {
		return false
	}
	return time.Since(time.Unix(0, asked)) < age
}

const (
	// memberUnmet is the zero value on purpose: no verdict met a member just followed.
	memberUnmet uint32 = iota
	memberMet
	// memberEnded: the sweep dropped the member, and the mark never changes again.
	memberEnded
)

// meet marks the member met, and reports false when the sweep has dropped it. Almost
// every UPDATE finds it met and writes nothing.
func (m *memberMark) meet() bool {
	if m.state.Load() == memberMet {
		return true
	}
	if m.state.CompareAndSwap(memberUnmet, memberMet) {
		return true
	}
	return m.state.Load() != memberEnded
}

// unmeet makes the member unmet until its next verdict.
func (m *memberMark) unmeet() { m.state.CompareAndSwap(memberMet, memberUnmet) }

// end marks the member dropped, and reports false when a verdict met it since unmeet.
func (m *memberMark) end() bool { return m.state.CompareAndSwap(memberUnmet, memberEnded) }

// memberMarksLocked answers the mark of each followed member for the next snapshot:
// the one the last snapshot has, else a new one. The caller MUST hold plug.mu for
// writing.
func (plug *irrPlugin) memberMarksLocked() map[session]*memberMark {
	return plug.memberMarksForLocked(&plug.irrInstanceState)
}

func (plug *irrPlugin) memberMarksForLocked(inst *irrInstanceState) map[session]*memberMark {
	last := inst.snapshot.Load()
	marks := make(map[session]*memberMark, len(inst.members))
	for member := range inst.members {
		mark := last.markOf(member)
		if mark == nil {
			mark = &memberMark{}
		}
		marks[member] = mark
	}
	return marks
}

// meetSession records the session of an UPDATE when it is a listen-range member
// the snapshot does not hold, so that the filter follows the set of its AS number
// and `show bgp irr` shows it. It takes no lock for a configured session, for a
// member the snapshot holds, or for one whose list is known while the filter
// follows all it can.
func (plug *irrPlugin) meetSession(snap *irrSnapshot, from session, peer string) memberStanding {
	return plug.meetSessionInInstance(&plug.irrInstanceState, snap, from, peer)
}

func (plug *irrPlugin) meetSessionInInstance(inst *irrInstanceState, snap *irrSnapshot, from session, peer string) memberStanding {
	if inst == nil {
		return memberKnown
	}
	if !from.dynamic() {
		return memberKnown
	}
	r := inst.readmit
	if r == nil {
		return memberKnown
	}
	if mark := snap.markOf(from); mark != nil {
		if mark.meet() {
			return memberKnown
		}
		// The sweep dropped the last session of this member just now: record this one.
	}
	known := snap.memberOf(from)
	if !known.ranged {
		return memberKnown
	}
	if !known.waits && r.members.crowded.Load() {
		return memberKnown
	}
	return plug.recordMemberInInstance(inst, from, peer, known, 0)
}

// askMemberInInstance follows the AS number of the listen-range member the
// engine asks about, so that its list is fetched before its session is up. A
// member whose group states its AS-SET needs none, and is followed from its
// first UPDATE (meetSession).
func (plug *irrPlugin) askMemberInInstance(inst *irrInstanceState, from session, peer string) memberStanding {
	if inst == nil {
		return memberKnown
	}
	if !from.dynamic() {
		return memberKnown
	}
	if inst.readmit == nil {
		return memberKnown
	}
	snap := inst.snapshot.Load()
	known := snap.memberOf(from)
	if !known.naming {
		return memberKnown
	}
	now := time.Now().UnixNano()
	if mark := snap.markOf(from); mark != nil {
		// The time goes in before the mark is met: a sweep either sees one of them
		// and keeps the member, or ended it already, and it is recorded again.
		mark.askedAt.Store(now)
		if mark.meet() {
			return memberKnown
		}
	}
	return plug.recordMemberInInstance(inst, from, peer, known, now)
}

// recordMemberInInstance queues a member for the worker to promote, and says what
// that means for its list. askedAt is 0 for a member a verdict met. The caller
// MUST have found inst.readmit set.
func (plug *irrPlugin) recordMemberInInstance(inst *irrInstanceState, from session, peer string, known snapshotMember, askedAt int64) memberStanding {
	r := inst.readmit
	address, err := netip.ParseAddr(peer)
	if err != nil {
		return memberKnown // trackVerdict parses the same text and reports it
	}
	met := recordedMember{session: from, address: address, naming: known.naming, askedAt: askedAt}
	if r.queueMember(met, known.waits) {
		r.notify()
		if known.waits {
			return memberAwaited
		}
		return memberKnown
	}
	if !known.waits {
		return memberKnown
	}
	// The worker may have promoted this member since the verdict read its snapshot.
	if !inst.snapshot.Load().memberOf(from).waits {
		return memberAwaited
	}
	plug.refuseMemberInInstance(inst, from, address)
	return memberRefused
}

// queueMember records a member, and reports false when there is no room for it.
func (r *readmitter) queueMember(met recordedMember, waits bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := &r.members
	before, again := q.recorded[met.session.name]
	if before.session == met.session {
		met.askedAt = max(met.askedAt, before.askedAt)
	}
	if again && before == met {
		return true
	}
	if !again && !q.room(waits) {
		return false
	}
	if q.recorded == nil {
		q.recorded = make(map[string]recordedMember)
	}
	q.recorded[met.session.name] = met
	if before.naming {
		q.awaiting--
	}
	if met.naming {
		q.awaiting++
	}
	q.crowded.Store(!q.room(false))
	return true
}

// refuseMemberInInstance counts a member the cap refused, and warns for the first
// since there was last room.
func (plug *irrPlugin) refuseMemberInInstance(inst *irrInstanceState, from session, address netip.Addr) {
	r := inst.readmit
	r.mu.Lock()
	first := len(r.members.refused) == 0
	if first {
		r.members.refused = make(map[session]struct{})
	}
	if len(r.members.refused) < memberMax {
		r.members.refused[from] = struct{}{}
	}
	inst.memberRefused.Store(uint64(len(r.members.refused)))
	r.mu.Unlock()
	if !first {
		return
	}
	logger().Warn("irr: too many members of listen ranges to filter each by the AS-SET of its own AS number, so a new member waits, or has every route rejected when its session is up",
		"code", codeIRRMembersFull,
		"limit", memberMax, "peer", address, "group", from.group, "as", from.asn,
		"effect", "a member that waits starts once another member has left, and one with a session is judged again when it sends a route after that",
		"fix", fixGroupASSet(from.group))
}

// fixGroupASSet is the config command that gives every member of a listen range one
// AS-SET, so that no list depends on a member's AS number.
func fixGroupASSet(group string) string {
	var fix textbuf.Buffer
	return fix.Str("set bgp group ").Str(group).Str(" session irr as-set <as-set>").String()
}

// rangesOf names the listen ranges of configs, and says for each whether a
// member's own AS number names one of its lists.
func rangesOf(configs []*irrConfig) map[string]bool {
	ranges := make(map[string]bool)
	for _, cfg := range configs {
		for i := range cfg.Groups {
			group := &cfg.Groups[i]
			naming := ranges[group.Name]
			for _, policy := range group.Policies {
				naming = naming || policy.selected == selectionDiscovered
			}
			ranges[group.Name] = naming
		}
	}
	return ranges
}

// keepMembersLocked drops the members of a listen range no judging configuration
// has, or whose chains name the filter no more, and answers those whose AS number
// names a list. Past memberMax the others go: no list depends on their record.
// The caller MUST hold plug.mu for writing.
func (plug *irrPlugin) keepMembersLocked(judging []*irrConfig) []session {
	return plug.keepMembersForLocked(&plug.irrInstanceState, judging)
}

func (plug *irrPlugin) keepMembersForLocked(inst *irrInstanceState, judging []*irrConfig) []session {
	if len(inst.members) == 0 {
		return nil
	}
	ranges := rangesOf(judging)
	var following []session
	for member := range inst.members {
		naming, ranged := ranges[member.group]
		if !ranged {
			delete(inst.members, member)
			continue
		}
		if naming {
			following = append(following, member)
		}
	}
	for member := range inst.members {
		if len(inst.members) <= memberMax {
			break
		}
		if !ranges[member.group] {
			delete(inst.members, member)
		}
	}
	return following
}

// countMembersForLocked tells the verdict path how many members the filter
// follows, and forgets the refused ones once there is room. The caller MUST
// hold plug.mu: the order is plug.mu, then the readmitter's mu, and no path
// takes them the other way round.
func (plug *irrPlugin) countMembersForLocked(inst *irrInstanceState, following int) {
	if inst.readmit == nil {
		return
	}
	r := inst.readmit
	r.mu.Lock()
	defer r.mu.Unlock()
	q := &r.members
	q.followed, q.following = len(inst.members), following
	q.crowded.Store(!q.room(false))
	if q.room(true) {
		q.refused = nil
		inst.memberRefused.Store(0)
	}
}

// memberEngine is the part of the engine the sweep reaches. The production
// implementation is dispatchEngine (readmit_engine.go).
type memberEngine interface {
	// members answers the established members of listen ranges, with their address,
	// from one read of the peer rows.
	members(ctx context.Context) (map[session]netip.Addr, error)
}

// memberWatch is the re-admission worker's side of the members. NOT safe for
// concurrent use: only the worker calls it.
type memberWatch struct {
	plug   *irrPlugin
	inst   *irrInstanceState
	engine memberEngine
	// unread is true since a read of the peer rows failed, so one outage logs once.
	unread bool
}

func (w *memberWatch) instance() *irrInstanceState {
	if w.inst != nil {
		return w.inst
	}
	return &w.plug.irrInstanceState
}

// promote makes the filter follow the members recorded since the last call: the AS
// numbers that name a list enter the lists and the interest key. A member replaces
// the one of its name, whose session ended before this one could send a route, so
// inst.members never holds two sessions of one address.
func (w *memberWatch) promote() {
	plug, inst := w.plug, w.instance()
	r := inst.readmit
	r.mu.Lock()
	q := &r.members
	recorded := q.recorded
	// Counted as followed until followLocked counts them, so no verdict finds room
	// that is not there.
	q.followed += len(recorded)
	q.following += q.awaiting
	q.recorded, q.awaiting = nil, 0
	r.mu.Unlock()
	if len(recorded) == 0 {
		return
	}
	plug.mu.Lock()
	maps.DeleteFunc(inst.members, func(member session, _ netip.Addr) bool {
		_, met := recorded[member.name]
		return met
	})
	if inst.members == nil {
		inst.members = make(map[session]netip.Addr, len(recorded))
	}
	for _, met := range recorded {
		inst.members[met.session] = met.address
	}
	plug.followLocked()
	snap := inst.snapshot.Load()
	for _, met := range recorded {
		mark := snap.markOf(met.session)
		if mark == nil {
			continue // a commit removed the listen range since the member was recorded
		}
		mark.askedAt.Store(max(met.askedAt, mark.askedAt.Load()))
	}
	plug.mu.Unlock()
	plug.readAgain()
}

// prune drops what a session none of the judging configurations filters holds. A
// verdict that read the snapshot before a commit completed can hold a prefix after
// the retain of that completion, and no other commit has to come. While a restore
// holds the cutover it drops nothing: a refused restore puts back the configurations
// under it.
func (w *memberWatch) prune() {
	plug, inst := w.plug, w.instance()
	epoch, available := plug.restore.Generation()
	if !available {
		return
	}
	plug.restore.Publish(epoch, func() {
		// Under plug.mu throughout: a configuration installed after the read of them
		// could otherwise have its first holds dropped.
		plug.mu.RLock()
		defer plug.mu.RUnlock()
		inst.readmit.prune(heldRetentionOf(inst.judgingLocked()))
	})
}

// sweep reads the peer rows once and drops each member they do not show established,
// with what it held: its session ended, or it came back with another AS number, or a
// configured peer has its address. The member can come back after the read, so what a
// verdict did since the sweep began stays. A read that fails drops nothing.
func (w *memberWatch) sweep() {
	plug, inst := w.plug, w.instance()
	followed := plug.unmeetMembersInInstance(inst)
	mark := inst.readmit.mark()
	if followed+len(inst.readmit.memberHolders()) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), readmitCommandTimeout)
	defer cancel()
	live, err := w.engine.members(ctx)
	if errors.Is(err, errReadmitUnsettled) {
		return // a commit is applying, and the next sweep reads the rows
	}
	if err != nil {
		if !w.unread {
			logger().Warn("irr: ze cannot read the BGP sessions, so the AS-SETs of members that left a listen range stay followed for now",
				"code", codeIRRReadmitConfirmFailed, "error", err,
				"effect", "the filter tries again every minute", "fix", fixShowBGPPeerList)
		}
		w.unread = true
		return
	}
	w.unread = false
	inst.readmit.dropEndedMembers(live, mark)
	if plug.dropEndedInInstance(inst, live) {
		plug.readAgain()
	}
}

// unmeetMembersInInstance makes every followed member unmet, and answers how
// many there are.
func (plug *irrPlugin) unmeetMembersInInstance(inst *irrInstanceState) int {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	snap := inst.snapshot.Load()
	for member := range inst.members {
		snap.members[member].unmeet()
	}
	return len(inst.members)
}

// dropEndedInInstance drops the record of each member that live does not name,
// no verdict met since unmeetMembersInInstance and no question named for
// memberUnusedMax, with the warnings about it. It reports whether there was one.
func (plug *irrPlugin) dropEndedInInstance(inst *irrInstanceState, live map[session]netip.Addr) bool {
	plug.mu.Lock()
	defer plug.mu.Unlock()
	snap := inst.snapshot.Load()
	var ended []netip.Addr
	for member, address := range inst.members {
		if _, up := live[member]; up {
			continue
		}
		if snap.members[member].askedWithin(memberUnusedMax) {
			continue
		}
		if !snap.members[member].end() {
			continue
		}
		delete(inst.members, member)
		ended = append(ended, address)
	}
	if len(ended) == 0 {
		return false
	}
	inst.readmit.clearWarning(ended...)
	plug.followLocked()
	return true
}

// memberHolders answers each member of a listen range that holds a prefix, or has
// one asked for again, with its address.
func (r *readmitter) memberHolders() map[session]netip.Addr {
	r.mu.Lock()
	defer r.mu.Unlock()
	holders := make(map[session]netip.Addr)
	for _, keys := range []map[heldKey]hold{r.held, r.taking} {
		for key, held := range keys {
			if held.from.dynamic() {
				holders[held.from] = key.peer
			}
		}
	}
	return holders
}

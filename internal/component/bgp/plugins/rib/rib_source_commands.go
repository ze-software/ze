// Design: docs/guide/graceful-restart.md -- original-physical GR commands.
// Related: rib_source_mutation.go -- exact entry selection and output joins.
package rib

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ribPhysicalSource is an original received connection. Zero is invalid; only
// the command parser constructs one. Its immutable identifiers narrow existing
// rights and are never a peer selector or a replacement source of authority.
type ribPhysicalSource struct {
	owner      uint64
	connection uint64
}

func parseRIBPhysicalSource(args []string) (ribPhysicalSource, []string, error) {
	if len(args) < 4 {
		return ribPhysicalSource{}, nil, sourceCommandRefused("Both original owner and connection are required")
	}
	if args[0] != "owner" {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original owner keyword is missing")
	}
	if args[2] != "connection" {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original connection keyword is missing")
	}
	owner, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original owner is not an unsigned integer")
	}
	if owner == 0 {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original owner must be nonzero")
	}
	connection, err := strconv.ParseUint(args[3], 10, 64)
	if err != nil {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original connection is not an unsigned integer")
	}
	if connection == 0 {
		return ribPhysicalSource{}, nil, sourceCommandRefused("The original connection must be nonzero")
	}
	return ribPhysicalSource{owner: owner, connection: connection}, args[4:], nil
}

func sourceCommandRefused(problem string) error {
	return opererr.New(problem, "No other peer or physical connection may complete this GR operation", "ze request reload")
}

// errSourceNotHeld refuses a removal for a connection that has no route, no
// retained cycle and no source lease left.
var errSourceNotHeld = sourceCommandRefused("The original received connection has no current or pending lifetime")

// kwIfHeld is the last word of a purge that accepts such a connection.
const kwIfHeld = "if-held"

const (
	cmdRIBSourceRetainRoutes        = "request bgp rib source retain-routes"
	cmdRIBSourceReleaseRoutes       = "request bgp rib source release-routes"
	cmdRIBSourceMarkStale           = "request bgp rib source mark-stale"
	cmdRIBSourcePurgeStale          = "request bgp rib source purge-stale"
	cmdRIBSourceAttachCommunity     = "request bgp rib source attach-community"
	cmdRIBSourceDeleteWithCommunity = "request bgp rib source delete-with-community"
	cmdRIBSourceReadvertise         = "request bgp rib source readvertise"
)

type ribSourceCommandDefinition struct {
	name    string
	handler CommandHandler
}

// This one declaration feeds both actual dispatch and both startup inventories.
func ribSourceCommands() []ribSourceCommandDefinition {
	return []ribSourceCommandDefinition{
		{cmdRIBSourceRetainRoutes, (*RIBManager).retainPhysicalSourceCommand},
		{cmdRIBSourceReleaseRoutes, (*RIBManager).releasePhysicalSourceCommand},
		{cmdRIBSourceMarkStale, (*RIBManager).markPhysicalSourceCommand},
		{cmdRIBSourcePurgeStale, (*RIBManager).purgePhysicalSourceCommand},
		{cmdRIBSourceAttachCommunity, (*RIBManager).attachPhysicalSourceCommunityCommand},
		{cmdRIBSourceDeleteWithCommunity, (*RIBManager).deletePhysicalSourceCommunityCommand},
		{cmdRIBSourceReadvertise, (*RIBManager).readvertisePhysicalSourceCommand},
	}
}

func registerSourceCommands() {
	for _, definition := range ribSourceCommands() {
		if err := registerCommand(definition.name, definition.handler); err != nil {
			panic("BUG: original-source RIB command registered twice: " + err.Error())
		}
	}
}

// sourceCommandDecls declares the seven source commands. The ze:hidden of their
// request bgp rib source container (ze-rib-cmd.yang) hides them, and each
// one's node carries its summary.
//
// A command that begins the retention or removes routes runs after the UPDATEs
// that already wait for this plugin. mark-stale and attach-community remove
// nothing, and at a DOWN they follow a command that waited. readvertise waits
// too: a route that Ze sent just before has no row until its event is applied,
// and the client would keep that copy without LLGR_STALE.
func sourceCommandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the
		// TCP session for a BGP session with a peer that has advertised the Graceful
		// Restart Capability, it MUST retain the routes received from the peer for all
		// the address families that were previously received in the Graceful Restart
		// Capability and MUST mark them as stale routing information."
		// A route still in the queue was received from the peer too.
		{Name: cmdRIBSourceRetainRoutes, Shape: shapeMap, Instance: true, AfterQueuedEvents: true},
		{Name: cmdRIBSourceReleaseRoutes, Shape: shapeMap, Instance: true, AfterQueuedEvents: true},
		{Name: cmdRIBSourceMarkStale, Shape: shapeMap, Instance: true},
		// RFC 4724 Section 4.2: "The Receiving Speaker MUST replace the stale routes by
		// the routing updates received from the peer."
		{Name: cmdRIBSourcePurgeStale, Shape: shapeMap, Instance: true, AfterQueuedEvents: true},
		{Name: cmdRIBSourceAttachCommunity, Shape: shapeMap, Instance: true},
		{Name: cmdRIBSourceDeleteWithCommunity, Shape: shapeMap, Instance: true, AfterQueuedEvents: true},
		{Name: cmdRIBSourceReadvertise, Shape: shapeMap, Instance: true, AfterQueuedEvents: true},
	}
}

func physicalSourceAnswer(source ribPhysicalSource, key string, count int) (string, any, error) {
	return statusDone, map[string]any{jsonKeyPeerOwner: textbuf.StringUint(source.owner), "connection-id": textbuf.StringUint(source.connection), key: count}, nil
}

// retainPhysicalSourceCommand prepares only the captured source before DOWN.
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the
// TCP session for a BGP session with a peer that has advertised the Graceful
// Restart Capability, it MUST retain the routes received from the peer for all
// the address families that were previously received in the Graceful Restart
// Capability and MUST mark them as stale routing information."
func (r *RIBManager) retainPhysicalSourceCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	if len(rest) < 3 {
		return statusError, nil, sourceCommandRefused("Retention requires on-down and a nonempty family set")
	}
	if rest[0] != "on-down" {
		return statusError, nil, sourceCommandRefused("The source retention handoff must name on-down")
	}
	if rest[1] != "families" {
		return statusError, nil, sourceCommandRefused("The source retention handoff must name its families")
	}
	families := make([]family.Family, 0, len(rest)-2)
	for _, name := range rest[2:] {
		selected, known := family.LookupFamily(name)
		if !known {
			return statusError, nil, sourceCommandRefused("The retained address family is not registered: " + name)
		}
		families = append(families, selected)
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpc.CancellableRequestTimeout)
	defer cancel()
	if err := r.sourceLeases.retainPhysical(ctx, source); err != nil {
		return statusError, nil, err
	}
	aggregates := r.beginAggregatePurge()
	defer aggregates.end()
	r.peerMu.Lock()
	state, err := r.retainPhysicalStateLocked(source, families)
	if err != nil {
		r.peerMu.Unlock()
		return statusError, nil, err
	}
	earlier := slices.Clone(state.earlier)
	r.retainedPeers[source.owner] = true
	removed := r.removePhysicalEntriesLocked(source, func(fam family.Family) bool {
		return !slices.Contains(families, fam)
	}, func(*storage.RouteEntry) bool { return true })
	r.peerMu.Unlock()
	// The explicit on-down handoff leaves nonretained output to the forwarding
	// DOWN owner; the current keys are still reconciled for ordinary selection.
	r.reconcileSourceKeys(removed.keys)
	aggregates.end() // The settlement below can wait for a slow peer.
	r.settleSourceLeases(source.owner)
	return retainedSourceAnswer(source, earlier)
}

// answerKeyEarlierConnections names, in the retain-routes answer, the earlier
// connections of this peer whose routes stay retained beside the named one.
// The GR plugin reads it to address each of them at expiry and End-of-RIB.
const answerKeyEarlierConnections = "earlier-connections"

// retainedSourceAnswer always carries the earlier-connection list, empty for a
// first restart, so a reader tells "none" from an answer it could not read.
// The ids are decimal strings, as connection-id is, to keep the full 64 bits.
func retainedSourceAnswer(source ribPhysicalSource, earlier []uint64) (string, any, error) {
	connections := make([]string, 0, len(earlier))
	for _, connection := range earlier {
		connections = append(connections, textbuf.StringUint(connection))
	}
	return statusDone, map[string]any{
		jsonKeyPeerOwner:            textbuf.StringUint(source.owner),
		"connection-id":             textbuf.StringUint(source.connection),
		"retained-peers":            1,
		answerKeyEarlierConnections: connections,
	}, nil
}

func (r *RIBManager) releasePhysicalSourceCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	if len(rest) != 0 {
		return statusError, nil, sourceCommandRefused("Source release has an unbound argument")
	}
	count, err := r.removePhysicalSource(source, nil, func(*storage.RouteEntry) bool { return true }, removalCompleteCycle)
	if err != nil {
		return statusError, nil, err
	}
	return physicalSourceAnswer(source, "released-routes", count)
}

// markPhysicalSourceCommand replaces the timer's identity without changing
// the connections it covers or restarting another family's timer.
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the
// TCP session for a BGP session with a peer that has advertised the Graceful
// Restart Capability, it MUST retain the routes received from the peer for all
// the address families that were previously received in the Graceful Restart
// Capability and MUST mark them as stale routing information."
func (r *RIBManager) markPhysicalSourceCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	if len(rest) < 2 {
		return statusError, nil, sourceCommandRefused("Source stale marking requires restart-time")
	}
	if rest[0] != "restart-time" {
		return statusError, nil, sourceCommandRefused("The restart-time keyword is missing")
	}
	restart, err := strconv.ParseUint(rest[1], 10, 16)
	if err != nil {
		return statusError, nil, sourceCommandRefused("The restart time must be an unsigned 16-bit number of seconds")
	}
	rest = rest[2:]
	level := uint8(1)
	if len(rest) > 0 {
		if rest[0] == "stale-level" {
			if len(rest) < 2 {
				return statusError, nil, sourceCommandRefused("The stale level has no value")
			}
			value, parseErr := strconv.ParseUint(rest[1], 10, 8)
			if parseErr != nil {
				return statusError, nil, sourceCommandRefused("The stale level must be an unsigned octet")
			}
			if value == 0 {
				return statusError, nil, sourceCommandRefused("A stale level must be nonzero")
			}
			level = uint8(value)
			rest = rest[2:]
		}
	}
	var remaining time.Duration
	if len(rest) > 0 && rest[0] == "long-lived-remaining" {
		if len(rest) < 2 {
			return statusError, nil, sourceCommandRefused("The long-lived remaining duration has no value")
		}
		ns, parseErr := strconv.ParseInt(rest[1], 10, 64)
		if parseErr != nil {
			return statusError, nil, sourceCommandRefused("The long-lived remaining duration must be an integer in nanoseconds")
		}
		if ns <= 0 {
			return statusError, nil, sourceCommandRefused("The long-lived remaining duration must be a positive number of nanoseconds")
		}
		if level != 2 {
			return statusError, nil, sourceCommandRefused("A long-lived remaining duration requires stale level 2")
		}
		if restart != 0 {
			return statusError, nil, sourceCommandRefused("A long-lived remaining duration requires stale level 2 and zero Restart Time")
		}
		remaining = time.Duration(ns)
		rest = rest[2:]
	}
	selected, err := parsePhysicalSourceFamily(rest)
	if err != nil {
		return statusError, nil, err
	}
	if remaining > 0 {
		if selected == nil {
			return statusError, nil, sourceCommandRefused("A long-lived remaining duration requires an address family")
		}
	}
	r.peerMu.Lock()
	state := r.grState[source.owner]
	if !source.ownsState(state) {
		r.peerMu.Unlock()
		return statusError, nil, sourceCommandRefused("The original connection has no prepared retention state")
	}
	if r.stopping {
		r.peerMu.Unlock()
		return statusError, nil, sourceCommandRefused("The RIB is stopping")
	}
	marked := 0
	var families []family.Family
	if routes := r.bgpPeers[source.owner]; routes != nil {
		families = physicalSourceFamilies(routes, selected)
		for _, fam := range families {
			routes.ModifyFamilyAll(fam, func(entry *storage.RouteEntry) {
				if !source.matchesReceived(entry) {
					return
				}
				entry.StaleLevel = level
				marked++
			})
		}
	}
	filterFam := family.Family{}
	if selected != nil {
		filterFam = *selected
	}
	r.ribOut.UpdateAll(filterFam, func(_ uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if source.matchesSent(entry) {
			entry.StaleLevel = level
			return true, false
		}
		// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received."
		// The level of a copy is what withholds it. A copy behind source can carry the
		// marks of the long-lived period in which it was sent, so it is never lowered.
		if !r.sentBehindSourceLocked(source, fam, key, entry) {
			return false, false
		}
		if entry.StaleLevel >= level {
			return false, false
		}
		entry.StaleLevel = level
		return true, false
	})
	r.markPendingSourceStaleLocked(source, filterFam, level)
	r.stopGRExpiryLocked(state)
	now := time.Now()
	// The first mark records the loss of the session. The marks after it, at the
	// return of the peer or at the start of LLGR, only move a deadline.
	staleAt := now
	if state.marked {
		staleAt = state.StaleAt
	}
	replacement := &peerGRState{
		source: &source, earlier: state.earlier, familyExpiry: state.familyExpiry,
		// refuse-by-default: guards cmdRIBSourceMarkStale -- the next mark of the cycle reads it and keeps StaleAt, the time of the loss
		StaleAt: staleAt, marked: true, RestartTime: uint16(restart), ExpiresAt: state.ExpiresAt,
	}
	if replacement.familyExpiry == nil {
		replacement.familyExpiry = make(map[family.Family]time.Time)
	}
	hasLLGRRemaining := remaining > 0
	var deadline time.Time
	if hasLLGRRemaining {
		// RFC 9494 Section 4.2: "For each AFI/SAFI for which it has received a nonzero
		// Long-Lived Stale Time, the helper router MUST start a timer for that Long-
		// Lived Stale Time." This family alone has entered LLGR; anchor remaining to
		// now so the stored deadline keeps Go's monotonic clock reading.
		deadline = now.Add(remaining)
		replacement.familyExpiry[*selected] = deadline
	} else {
		deadline = now.Add(time.Duration(restart) * time.Second)
		for _, fam := range families {
			// An interrupted transition with zero Restart Time must still
			// expire. The LLGR mark replaces only its own family's deadline.
			replacement.familyExpiry[fam] = deadline.Add(grTimerMargin)
		}
	}
	if len(replacement.familyExpiry) > 0 {
		replacement.ExpiresAt = maxFamilyExpiry(replacement.familyExpiry)
	} else if deadline.After(replacement.ExpiresAt) {
		replacement.ExpiresAt = deadline
	}
	r.grState[source.owner] = replacement
	// For a first mark with zero Restart Time the DOWN arms any deadline
	// left over once the GR plugin has finished the immediate LLGR marks.
	if restart > 0 || state.expiryTimer != nil || hasLLGRRemaining {
		r.armPhysicalExpiryLocked(replacement)
	}
	r.peerMu.Unlock()
	// RFC 9494 Section 4.3: selection reads the newly marked retained entries.
	selectedFamily := family.Family{}
	if selected != nil {
		selectedFamily = *selected
	}
	r.reelectAdvertiseStale(source.owner, selectedFamily)
	r.reconcileFlowSpecs()
	return physicalSourceAnswer(source, "marked", marked)
}

// purgePhysicalSourceCommand purges the stale routes of one original connection.
// With if-held it answers zero for a connection the RIB no longer holds: a caller
// that repeats a purge whose output was refused has nothing left to remove.
func (r *RIBManager) purgePhysicalSourceCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	ifHeld := false
	if last := len(rest) - 1; last >= 0 && rest[last] == kwIfHeld {
		ifHeld = true
		rest = rest[:last]
	}
	selected, err := parsePhysicalSourceFamily(rest)
	if err != nil {
		return statusError, nil, err
	}
	// RFC 4724 Section 4.2: purge only stale original received routes.
	count, err := r.removePhysicalSource(source, selected, func(entry *storage.RouteEntry) bool { return entry.StaleLevel > storage.StaleLevelFresh }, removalPruneFamily)
	if ifHeld && errors.Is(err, errSourceNotHeld) {
		return physicalSourceAnswer(source, "purged", 0)
	}
	if err != nil {
		return statusError, nil, err
	}
	return physicalSourceAnswer(source, "purged", count)
}

// attachPhysicalSourceCommunityCommand attaches a community to the stale routes
// of one original connection and family, and to their stale sent copies.
// LLGR_STALE also raises the level of both to DepreferenceThreshold
// (isLLGRStaleCommunity); any other community leaves each level as it was.
func (r *RIBManager) attachPhysicalSourceCommunityCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	selected, community, err := parsePhysicalSourceCommunity(rest)
	if err != nil {
		return statusError, nil, err
	}
	leastPreferred := isLLGRStaleCommunity(community[:])
	r.peerMu.Lock()
	if !r.physicalSourceKnownLocked(source) {
		r.peerMu.Unlock()
		return statusError, nil, sourceCommandRefused("The original received connection is not retained")
	}
	if r.stopping {
		r.peerMu.Unlock()
		return statusError, nil, sourceCommandRefused("The RIB is stopping")
	}
	attached := 0
	var missed communityAttachMisses
	if routes := r.bgpPeers[source.owner]; routes != nil {
		routes.ModifyFamilyAll(selected, func(entry *storage.RouteEntry) {
			if !source.matchesReceived(entry) {
				return
			}
			if entry.StaleLevel == storage.StaleLevelFresh {
				return
			}
			if !r.attachCommunity(entry, community[:]) {
				missed.received++
				return
			}
			if leastPreferred {
				entry.StaleLevel = storage.DepreferenceThreshold
			}
			attached++
		})
	}
	// The sent inventory carries its own original physical provenance.
	r.ribOut.UpdateAll(selected, func(_ uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if !source.matchesSent(entry) {
			// RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE community to the stale routes being retained."
			// The copy stands for the route that source holds, in an earlier version.
			if !r.sentBehindSourceLocked(source, fam, key, entry) {
				return false, false
			}
		}
		if entry.StaleLevel == storage.StaleLevelFresh {
			return false, false
		}
		if !attachSentCommunity(entry, community[:]) {
			missed.sent++
			return false, false
		}
		if leastPreferred {
			entry.StaleLevel = storage.DepreferenceThreshold
		}
		return true, false
	})
	// A copy export policy withdrew is owed the community on its restore.
	missed.sent += r.attachPendingSourceCommunityLocked(source, selected, community[:], leastPreferred)
	subject := r.physicalSourceSubjectLocked(source)
	r.peerMu.Unlock()
	// RFC 9494 Section 4.3. The decorated copies are reelected whether or not
	// others were missed: each one is correct on its own.
	r.reelectAdvertiseStale(source.owner, selected)
	r.reconcileFlowSpecs()
	if missed.any() {
		// The purge of this one connection, never of every connection the
		// address had: an earlier connection's routes were not asked about.
		var fix textbuf.Buffer
		fix.Str("ze ").Str(cmdRIBSourcePurgeStale).Str(" owner ").Uint(source.owner).
			Str(" connection ").Uint(source.connection).Str(" family ").Str(selected.String())
		return statusError, nil, communityAttachIncomplete(subject, selected, community[:], missed, fix.String())
	}
	return physicalSourceAnswer(source, "attached", attached)
}

// physicalSourceSubjectLocked names an original connection for an operator:
// its address when the RIB observed one, and its connection identifier, which
// the address alone does not select. Caller MUST hold peerMu.
func (r *RIBManager) physicalSourceSubjectLocked(source ribPhysicalSource) string {
	var subject textbuf.Buffer
	subject.Str("peer ")
	if address, known := r.peerAddressLocked(source.owner); known {
		subject.Str(address.String())
	} else {
		subject.Str("owner ").Uint(source.owner)
	}
	subject.Str(" connection ").Uint(source.connection)
	return subject.String()
}

func (r *RIBManager) deletePhysicalSourceCommunityCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	selected, community, err := parsePhysicalSourceCommunity(rest)
	if err != nil {
		return statusError, nil, err
	}
	var unavailable error
	count, err := r.removePhysicalSource(source, &selected, func(entry *storage.RouteEntry) bool {
		if entry.StaleLevel == storage.StaleLevelFresh {
			return false
		}
		bundle := entry.GetBundle()
		if !bundle.HasCommunities() {
			return false
		}
		data, lookupErr := pool.Communities.Get(bundle.Communities)
		if lookupErr != nil {
			if unavailable == nil {
				unavailable = opererr.Wrap(lookupErr, "An original community attribute could not be read", "The cleanup cannot decide whether this route carries the requested community", "ze request reload")
			}
			return false
		}
		return containsCommunity(data, community[:])
	}, removalKeepState)
	if refused := errors.Join(err, unavailable); refused != nil {
		return statusError, nil, refused
	}
	return physicalSourceAnswer(source, "deleted", count)
}

func parsePhysicalSourceFamily(args []string) (*family.Family, error) {
	if len(args) == 0 {
		return nil, nil //nolint:nilnil // no family argument selects every family; callers branch on nil
	}
	if len(args) != 2 {
		return nil, sourceCommandRefused("The source family selection has an unbound argument")
	}
	if args[0] != kwBoundFamily {
		return nil, sourceCommandRefused("The source family keyword is missing")
	}
	selected, known := family.LookupFamily(args[1])
	if !known {
		return nil, sourceCommandRefused("The source address family is not registered: " + args[1])
	}
	return &selected, nil
}

func parsePhysicalSourceCommunity(args []string) (family.Family, [4]byte, error) {
	var community [4]byte
	if len(args) != 4 {
		return family.Family{}, community, sourceCommandRefused("Source community operations require family and community")
	}
	selected, err := parsePhysicalSourceFamily(args[:2])
	if err != nil {
		return family.Family{}, community, err
	}
	if args[2] != "community" {
		return family.Family{}, community, sourceCommandRefused("The source community keyword is missing")
	}
	raw, err := hex.DecodeString(args[3])
	if err != nil {
		return family.Family{}, community, sourceCommandRefused("A community must contain exactly eight hexadecimal digits")
	}
	if len(raw) != len(community) {
		return family.Family{}, community, sourceCommandRefused("A community must contain exactly eight hexadecimal digits")
	}
	copy(community[:], raw)
	return *selected, community, nil
}

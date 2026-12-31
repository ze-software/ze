// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib source readvertise
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the modified community is disseminated
// RFC: standards/rfc/short/rfc4271.md -- Section 9.2, an unchanged route is not sent again
// Related: rib_source_commands.go -- the other source commands, and the declaration
// Related: rib_resend_excluding_owner.go -- the operator's resend of a whole family
package rib

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// readvertiseRouteLimit bounds the offer of one route. A client that does not take
// it in that time is left, so that it leaves time for the other clients.
const readvertiseRouteLimit = 10 * time.Second

// readvertiseClient is one destination of the command. NOT safe for concurrent use.
type readvertiseClient struct {
	target replayDestination
	// owed holds the routes that are not settled yet.
	owed []ribOutKey
	// offers carries what one offer learned about the export filters to the next.
	offers  refreshOffers
	settled int
	failed  int
	// cause is the first failure, and waiting the last answer that left a route
	// for a later pass.
	cause, waiting error
}

// fail counts routes that the client was not sent.
func (c *readvertiseClient) fail(routes int, cause error) {
	c.failed += routes
	if c.cause == nil {
		c.cause = cause
	}
}

// readvertisePhysicalSourceCommand sends each client the routes of one original
// connection and family again, once, after they were marked long-lived stale. A
// client is every destination but the source itself and the ordinary ones, which
// the mark reached (reelectAdvertiseStale).
//
// RFC 9494 Section 4.2: "Note that this requirement implies that the routes would
// need to be readvertised in order to disseminate the modified community."
// RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP
// route from its Adj-RIB-Out if it would produce an UPDATE message containing the
// same BGP route as was previously advertised."
// So no route of another source is sent, and no BoRR or EoRR surrounds these.
func (r *RIBManager) readvertisePhysicalSourceCommand(_ string, args []string) (string, any, error) {
	source, rest, err := parseRIBPhysicalSource(args)
	if err != nil {
		return statusError, nil, err
	}
	selected, err := parsePhysicalSourceFamily(rest)
	if err != nil {
		return statusError, nil, err
	}
	if selected == nil {
		return statusError, nil, sourceCommandRefused("Source readvertisement requires a family")
	}
	clients, err := r.readvertiseClients(source, *selected)
	if err != nil {
		return statusError, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpc.CancellableRequestTimeout)
	defer cancel()
	r.readvertise(ctx, source, *selected, clients)
	if err := readvertiseRefusal(r.networkInstance, source, *selected, clients); err != nil {
		return statusError, nil, err
	}
	settled := 0
	for i := range clients {
		settled += clients[i].settled
	}
	return physicalSourceAnswer(source, "readvertised", settled)
}

// readvertiseClients captures the clients that hold a route of source in fam, and
// the keys of those routes, in the order of their owners.
func (r *RIBManager) readvertiseClients(source ribPhysicalSource, fam family.Family) ([]readvertiseClient, error) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	if !r.physicalSourceKnownLocked(source) {
		return nil, sourceCommandRefused("The original received connection is not retained")
	}
	if r.stopping {
		return nil, sourceCommandRefused("The RIB is stopping")
	}
	var clients []readvertiseClient
	for owner, up := range r.peerUp {
		if !up {
			continue
		}
		if owner == source.owner {
			continue
		}
		meta := r.peerMeta[owner]
		if meta == nil {
			continue // No session was captured, so Ze recorded nothing sent to it.
		}
		if meta.refreshOrdinary {
			continue
		}
		client := readvertiseClient{target: replayDestination{peer: meta.Address, owner: owner, session: meta.refreshSession}}
		r.ribOut.RangeFamily(owner, fam, func(key ribOutKey, entry ribOutEntry) bool {
			if r.sentForSourceLocked(source, fam, key, &entry) {
				client.owed = append(client.owed, key)
			}
			return true
		})
		if len(client.owed) != 0 {
			clients = append(clients, client)
		}
	}
	slices.SortFunc(clients, func(a, b readvertiseClient) int { return cmp.Compare(a.target.owner, b.target.owner) })
	return clients, nil
}

// sentForSourceLocked reports whether entry is a copy that the marks of source
// reach (markPhysicalSourceCommand): one that source delivered, or an older version
// of a route that source holds. Caller MUST hold peerMu.
func (r *RIBManager) sentForSourceLocked(source ribPhysicalSource, fam family.Family, key ribOutKey, entry *ribOutEntry) bool {
	if source.matchesSent(entry) {
		return true
	}
	return r.sentBehindSourceLocked(source, fam, key, entry)
}

// readvertise offers every route once, and then once a second those that the
// engine left alone, until each one is settled or failed, or ctx ends.
func (r *RIBManager) readvertise(ctx context.Context, source ribPhysicalSource, fam family.Family, clients []readvertiseClient) {
	// Bounded by ctx, the limit of the whole command.
	for {
		left := false
		for i := range clients {
			r.readvertiseTo(ctx, source, fam, &clients[i])
			if len(clients[i].owed) != 0 {
				left = true
			}
		}
		if !left {
			return
		}
		if err := r.waitExcludedReplayRetry(ctx); err != nil {
			for i := range clients {
				client := &clients[i]
				if len(client.owed) != 0 {
					client.fail(len(client.owed), fmt.Errorf("the route could not be sent within %s: %w", rpc.CancellableRequestTimeout, client.waiting))
					client.owed = nil
				}
			}
			return
		}
	}
}

// readvertiseTo offers each owed route of client once. The ones that the engine
// left alone stay owed.
func (r *RIBManager) readvertiseTo(ctx context.Context, source ribPhysicalSource, fam family.Family, client *readvertiseClient) {
	owed := client.owed
	client.owed = nil
	for i, key := range owed {
		err := r.readvertiseRoute(ctx, source, fam, client, key)
		switch {
		case err == nil:
			client.settled++
		case isExcludedSessionEnded(err):
			client.owed = nil // The initial routes of the next session carry the mark.
			return
		case isExcludedRowOwed(err):
			client.owed = append(client.owed, key)
			client.waiting = err
		case isReplayAnswerLost(ctx, nil, err):
			// The client, or the whole command, has no time left.
			client.fail(len(owed)-i+len(client.owed), err)
			client.owed = nil
			return
		default:
			client.fail(1, err)
		}
	}
}

// readvertiseRoute offers one route to client under a transaction. Nil says that
// it is settled: written, withdrawn because the client may not hold it, left to an
// election, or no longer held from source. Caller MUST NOT hold peerMu.
func (r *RIBManager) readvertiseRoute(ctx context.Context, source ribPhysicalSource, fam family.Family, client *readvertiseClient, key ribOutKey) error {
	target := client.target
	if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
		return errReplayDestinationEnded
	}
	send := r.refreshTransactions(target)
	if send == nil {
		return errReplayTransactionsUnsupported
	}
	r.peerMu.RLock()
	entry, exists := r.ribOut.Get(target.owner, fam, key)
	if exists {
		exists = r.sentForSourceLocked(source, fam, key, &entry)
	}
	// refuse-by-default: guards readvertiseTo -- a row that is gone, or that another route took, was withdrawn or replaced at the client, so it is settled
	if !exists {
		r.peerMu.RUnlock()
		return nil // Withdrawn, or another route took its place, since the capture.
	}
	stored := r.storedStaleLevelLocked(source, fam, key, &entry)
	route, sentLevel, held, _, err := r.rebuildExcludedRowLocked(target.owner, fam, key)
	r.peerMu.RUnlock()
	if err != nil {
		return err
	}
	defer held.release()
	// A row that was recorded after the mark still reads level 0.
	level := max(sentLevel, stored)
	route.StaleLevel = level

	work, cancel := context.WithTimeout(ctx, readvertiseRouteLimit)
	defer cancel()
	return r.executeReplayTransition(work, &replayTransitionRequest{
		target:          target,
		family:          fam,
		key:             key,
		addPath:         held.AddPath,
		staleLevel:      level,
		route:           route,
		held:            &held,
		offers:          &client.offers,
		leaveToElection: true,
	}, send)
}

// storedStaleLevelLocked answers the stale level of the received route that entry
// was sent from, fresh when source holds none. Caller MUST hold peerMu.
func (r *RIBManager) storedStaleLevelLocked(source ribPhysicalSource, fam family.Family, key ribOutKey, entry *ribOutEntry) uint8 {
	received := r.bgpPeers[source.owner]
	if received == nil {
		return storage.StaleLevelFresh
	}
	var inline [4]storage.PrefixPath
	paths, addPath, _ := sentSourcePaths(received, fam, key, entry, inline[:0])
	level := storage.StaleLevelFresh
	for i := range paths {
		path := &paths[i]
		if addPath == entry.SourceAddPath && path.PathID == entry.SourcePath && source.matchesReceived(&path.Entry) {
			level = max(level, path.Entry.StaleLevel)
		}
		path.Release()
	}
	return level
}

// readvertiseRefusal answers one error that names each client with a failed route,
// nil when there is none. instance is the network instance of source and clients.
func readvertiseRefusal(instance string, source ribPhysicalSource, fam family.Family, clients []readvertiseClient) error {
	var why textbuf.Buffer
	routes, neighbors := 0, 0
	var first replayDestination
	for i := range clients {
		client := &clients[i]
		if client.failed == 0 {
			continue
		}
		if neighbors == 0 {
			first = client.target
		} else {
			why.Byte('\n')
		}
		neighbors++
		routes += client.failed
		appendCounted(why.Str("- ").Str(client.target.peer.String()).Str(": "), client.failed, "route")
		why.Str(" can be left without the LLGR_STALE mark: ").Str(singleLineText(client.cause.Error()))
	}
	if neighbors == 0 {
		return nil
	}
	fix := bgp.ResendExcludingOwnerCommand(instance, source.owner, fam.String())
	if neighbors == 1 {
		fix = bgp.ResendCommand(instance, first.peer.String(), fam.String())
	}
	var problem textbuf.Buffer
	appendCounted(problem.Str("Ze could not send "), routes, "long-lived stale route")
	appendCounted(problem.Str(" (").Str(fam.String()).Str(") again to "), neighbors, "neighbor")
	return opererr.New(problem.String(), why.String(), fix)
}

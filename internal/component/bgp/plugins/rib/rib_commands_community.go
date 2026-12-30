// Design: docs/architecture/plugin/rib-storage-design.md -- Community attach/delete operations
// Related: rib_commands.go -- core command dispatch

package rib

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errBgpRibClearInRequiresA                     = errors.New("clear bgp rib in requires a selector (* for all peers)")
	errBgpRibClearOutRequiresA                    = errors.New("clear bgp rib out requires a selector (* for all peers)")
	errBgpRibClearOutFamilyGrammar                = errors.New("clear bgp rib out takes a selector and an optional family after its keyword: clear bgp rib out * family ipv4/unicast")
	errBgpRibRetainRoutesRequiresA                = errors.New("request bgp rib retain-routes requires a selector (* for all peers)")
	errBgpRibReleaseRoutesRequiresA               = errors.New("request bgp rib release-routes requires a selector (* for all peers)")
	errUsageRibInjectPeerFamilyPrefix             = errors.New("usage: request bgp rib inject <peer> <family> <prefix> [origin <val>] [nhop|nexthop <ip>] [aspath <asn,...>] [localpref <n>] [med <n>]")
	errUsageRibWithdrawPeerFamilyPrefix           = errors.New("usage: request bgp rib withdraw peer <peer> <family> <prefix>")
	errMarkStaleRequiresPeerRestartTime           = errors.New("mark-stale requires <peer> <restart-time> [level [family]]")
	errStaleLevelMustBe00                         = errors.New("stale level must be > 0 (0 means fresh)")
	errPurgeStaleRequiresPeer                     = errors.New("purge-stale requires <peer>")
	errAttachCommunityRequiresPeerFamilyCommunity = errors.New("attach-community requires <peer> <family> <community-hex>")
	errDeleteWithCommunityRequiresPeerFamily      = errors.New("delete-with-community requires <peer> <family> <community-hex>")
)

// registerCommunityCommands registers generic community manipulation commands.
// Plugins compose these to implement protocol-specific behavior.
func registerCommunityCommands() {
	cmds := []struct {
		name    string
		handler CommandHandler
	}{
		{"request bgp rib attach-community",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.attachCommunityCommand(args)
			}},
		{"request bgp rib delete-with-community",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.deleteWithCommunityCommand(args)
			}},
	}
	for _, c := range cmds {
		if err := registerCommand(c.name, c.handler); err != nil {
			panic("BUG: rib command " + c.name + " registered twice: " + err.Error())
		}
	}
}

// attachCommunityCommand handles "request bgp rib attach-community <peer> <family> <community-hex>".
// Attaches a 4-byte community to all stale routes for the specified peer and
// family, to the sent copies of those routes, and to the routes export policy
// withholds from a neighbor (the pending desired store). LLGR_STALE also raises
// their StaleLevel to DepreferenceThreshold (isLLGRStaleCommunity); any other
// community leaves the level as mark-stale wrote it. A route or sent copy that
// cannot take the community is counted, the rest are still decorated, and the
// answer is then communityAttachIncomplete, never done.
// Args: [0]=peer, [1]=family, [2]=community as 8-char hex (e.g., "ffff0006").
func (r *RIBManager) attachCommunityCommand(args []string) (string, any, error) {
	if len(args) < 3 {
		return statusError, "", errAttachCommunityRequiresPeerFamilyCommunity
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("attach-community: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	familyStr := args[1]
	commHex := args[2]

	fam, ok := parseFamily(familyStr)
	if !ok {
		return statusError, "", fmt.Errorf("invalid family %q", familyStr)
	}

	commBytes, err := hex.DecodeString(commHex)
	if err != nil || len(commBytes) != 4 {
		return statusError, "", fmt.Errorf("invalid community hex %q (must be 8 hex chars = 4 bytes)", commHex)
	}

	leastPreferred := isLLGRStaleCommunity(commBytes)

	r.peerMu.Lock()

	owners := r.sourceOwnersAtAddressLocked(peerAddr)

	type affectedNLRI struct {
		nlri    []byte
		addPath bool
	}
	var affected []affectedNLRI
	attached := 0
	var missed communityAttachMisses
	for _, owner := range owners {
		peerRIB := r.bgpPeers[owner]
		if peerRIB == nil {
			continue
		}
		ap := peerRIB.IsAddPath(fam)
		peerRIB.ModifyFamilyAllKeyed(fam, func(nlriBytes []byte, entry *storage.RouteEntry) {
			if entry.StaleLevel == storage.StaleLevelFresh {
				return
			}
			if !r.attachCommunity(entry, commBytes) {
				missed.received++
				return
			}
			if leastPreferred {
				entry.StaleLevel = storage.DepreferenceThreshold
			}
			attached++
			cp := make([]byte, len(nlriBytes))
			copy(cp, nlriBytes)
			affected = append(affected, affectedNLRI{nlri: cp, addPath: ap})
		})
		missed.sent += r.attachSentSourceCommunityLocked(owner, fam, commBytes)
		missed.sent += r.attachPendingOwnerCommunityLocked(owner, fam, commBytes, leastPreferred)
	}

	r.peerMu.Unlock()

	// The decorated routes are published whether or not others were missed:
	// each one is correct on its own.
	batch := r.beginForkedBatch()
	defer batch.end()
	for _, a := range affected {
		change, ok := r.checkBestPathChange(fam, a.nlri, a.addPath, nil)
		if ok {
			r.publishElected([]bestChangeEntry{change}, fam)
		}
	}

	logger().Debug("attach-community", "peer", peerAddr, "family", familyStr,
		"community", commHex, "attached", attached)

	if missed.any() {
		var fix textbuf.Buffer
		fix.Str("ze request bgp rib purge-stale ").Str(peerAddr.String()).Byte(' ').Str(fam.String())
		return statusError, nil, communityAttachIncomplete("peer "+peerAddr.String(), fam, commBytes, missed, fix.String())
	}
	return statusDone, map[string]any{"attached": attached}, nil
}

// communityAttachMisses counts the stale copies an attach-community command
// left without the community: received routes attachCommunity refused, and
// sent copies attachSentCommunity refused.
type communityAttachMisses struct {
	received int
	sent     int
}

func (m communityAttachMisses) any() bool {
	if m.received > 0 {
		return true
	}
	return m.sent > 0
}

// communityAttachIncompleteWhy says why a missed copy matters and why the fix
// is a purge: a missed copy keeps its stored attributes, so a second attach
// fails on it again, while a purge withdraws it from the stored key alone.
const communityAttachIncompleteWhy = "Their stored attributes could not take the community: the attribute copy is damaged, " +
	"or its COMMUNITIES attribute is at the 65535-octet limit. These routes are still advertised without it, " +
	"so for LLGR_STALE (ffff0006) neighbors keep preferring them as normal routes, against RFC 9494 Section 4.3. " +
	"Purging the stale routes of this family withdraws them"

// communityAttachIncomplete is the refusal both attach-community commands
// answer when some stale copies were missed. The command is not all or
// nothing: every other copy is decorated before this answer, because each
// decorated copy is correct on its own. subject names the source in the
// operator's terms, and fix is the exact purge of that source and family.
func communityAttachIncomplete(subject string, fam family.Family, community []byte, missed communityAttachMisses, fix string) error {
	var problem textbuf.Buffer
	problem.Str("Community ").Str(hex.EncodeToString(community)).Str(" could not be attached to stale routes of ").
		Str(subject).Str(", family ").Str(fam.String()).Str(": ").Int(int64(missed.received)).
		Str(" received, ").Int(int64(missed.sent)).Str(" sent to neighbors")
	return opererr.New(problem.String(), communityAttachIncompleteWhy, fix)
}

// deleteWithCommunityCommand handles "request bgp rib delete-with-community <peer> <family> <community-hex>".
// Deletes stale routes that contain the specified community.
// Args: [0]=peer, [1]=family, [2]=community as 8-char hex.
func (r *RIBManager) deleteWithCommunityCommand(args []string) (string, any, error) {
	if len(args) < 3 {
		return statusError, "", errDeleteWithCommunityRequiresPeerFamily
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("delete-with-community: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	familyStr := args[1]
	commHex := args[2]

	fam, ok := parseFamily(familyStr)
	if !ok {
		return statusError, "", fmt.Errorf("invalid family %q", familyStr)
	}

	commBytes, err := hex.DecodeString(commHex)
	if err != nil || len(commBytes) != 4 {
		return statusError, "", fmt.Errorf("invalid community hex %q (must be 8 hex chars = 4 bytes)", commHex)
	}

	// The answer follows the withdrawals, so the affected workers are captured
	// and the source rights held before the routes go (purgeStaleRoutes).
	receipts := r.sourceLeases.receiptsAtAddress(peerAddr)
	active, err := r.selectedDispatch.sourceDestinations(receipts)
	if err != nil {
		return statusError, nil, fmt.Errorf("delete-with-community removed nothing: %w", err)
	}
	var owners []uint64
	defer func() { r.settleSourceLeases(owners...) }()
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	defer release()
	aggregates := r.beginAggregatePurge()
	defer aggregates.end()
	r.peerMu.Lock()
	owners = r.sourceOwnersAtAddressLocked(peerAddr)

	type deletedNLRI struct {
		nlri    []byte
		addPath bool
	}
	var toDelete []deletedNLRI
	var writes []sentLifecycleWrite
	deleted := 0
	for _, owner := range owners {
		peerRIB := r.bgpPeers[owner]
		if peerRIB == nil {
			continue
		}
		var removed removedReceivedOwners
		deleted += peerRIB.RemoveFamilyMatching(fam, func(entry storage.RouteEntry) bool {
			if entry.StaleLevel == storage.StaleLevelFresh {
				return false
			}
			eb := entry.GetBundle()
			if eb.HasCommunities() {
				if data, getErr := pool.Communities.Get(eb.Communities); getErr == nil {
					return containsCommunity(data, commBytes)
				}
			}
			return false
		}, func(raw []byte, message uint64, addPath bool) {
			toDelete = append(toDelete, deletedNLRI{nlri: raw, addPath: addPath})
			removed.add(fam, raw, addPath, message)
		})
		writes = append(writes, r.withdrawRemovedSentLocked(owner, removed)...)
	}

	r.peerMu.Unlock()
	refused := r.dispatchSentLifecycle(writes)
	for _, owner := range owners {
		receipts = append(receipts, r.sourceLeases.receiptsForPeer(owner)...)
	}

	batch := r.beginForkedBatch()
	defer batch.end()
	for _, route := range toDelete {
		change, ok := r.checkBestPathChange(fam, route.nlri, route.addPath, nil)
		if ok {
			r.publishElected([]bestChangeEntry{change}, fam)
		}
	}
	batch.end()
	aggregates.end() // The settlement below can wait for a slow peer.
	unsettled := r.settlePurgedSource(active, receipts, release)
	if refused != nil {
		return statusError, nil, fmt.Errorf("delete-with-community removed %d paths of peer %s, but a destination "+
			"refused their withdrawal and still advertises them until its session restarts: %w; each destination's "+
			"bus filter must allow `bgp:update` from this RIB endpoint", deleted, peerAddr, errors.Join(refused, unsettled))
	}
	if unsettled != nil {
		return statusError, nil, removalUnsettled(unsettled)
	}

	logger().Debug("delete-with-community", "peer", peerAddr, "family", familyStr,
		"community", commHex, "deleted", deleted)

	return statusDone, map[string]any{"deleted": deleted}, nil
}

// isLLGRStaleCommunity reports whether comm, one community in wire form, is
// LLGR_STALE: the only community whose attachment makes a route least
// preferred. A route in its conventional GR period (stale level 1) that takes
// any other community keeps competing normally.
//
// RFC 9494 Section 4.3: "A BGP speaker that has advertised the Long-Lived
// Graceful Restart Capability to a neighbor MUST perform the following upon
// receiving a route from that neighbor with the LLGR_STALE community or upon
// attaching the LLGR_STALE community itself per Section 4.2:
// * Treat the route as the least preferred in route selection (see below)."
func isLLGRStaleCommunity(comm []byte) bool {
	if len(comm) != 4 {
		return false
	}
	return attribute.Community(binary.BigEndian.Uint32(comm)) == attribute.CommunityLLGRStale
}

// containsCommunity checks if a community wire blob contains a specific 4-byte community.
func containsCommunity(data, community []byte) bool {
	if len(data)%4 != 0 || len(community) != 4 {
		return false
	}
	for i := 0; i+4 <= len(data); i += 4 {
		if data[i] == community[0] && data[i+1] == community[1] &&
			data[i+2] == community[2] && data[i+3] == community[3] {
			return true
		}
	}
	return false
}

// attachCommunity appends a 4-byte community to a route's community attribute.
// If no community attribute exists, creates one. Idempotent: skips if already present.
// Pool handles are updated: old handle released, new handle interned.
// Returns true on success (or already present).
func (r *RIBManager) attachCommunity(entry *storage.RouteEntry, comm []byte) bool {
	b := entry.GetBundle()
	var newData []byte

	if b.HasCommunities() {
		oldData, err := pool.Communities.Get(b.Communities)
		if err != nil {
			return false
		}
		if containsCommunity(oldData, comm) {
			return true
		}
		newData = make([]byte, len(oldData)+4)
		copy(newData, oldData)
		copy(newData[len(oldData):], comm)
	} else {
		newData = make([]byte, 4)
		copy(newData, comm)
	}

	newCommHandle, err := pool.Communities.Intern(newData)
	// refuse-by-default: guards attachCommunityCommand -- false is a route it counts into the operator error it answers
	if err != nil {
		return false
	}

	// AddRef the old bundle's 12 handles (we need fresh refs for Bundles.Intern).
	// Communities gets AddRef'd here too, but we immediately release it since
	// newCommHandle already carries a fresh ref from the Intern above.
	// refuse-by-default: guards attachCommunityCommand -- false is a route it counts into the operator error it answers
	if err := b.AddRefInnerHandles(); err != nil {
		_ = pool.Communities.Release(newCommHandle)
		return false
	}
	if b.HasCommunities() {
		_ = pool.Communities.Release(b.Communities)
	}

	newBundle := b
	newBundle.Communities = newCommHandle

	newBundleHandle := storage.Bundles.Intern(newBundle)
	storage.Bundles.Release(entry.Bundle)
	entry.Bundle = newBundleHandle
	// Zero disables the original-wire fast path: this owned bundle no longer
	// describes those bytes, so a fresh identical UPDATE MUST replace it.
	entry.AttrFingerprint = 0
	return true
}

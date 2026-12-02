// Design: docs/architecture/plugin/rib-storage-design.md -- Community attach/delete operations
// Related: rib_commands.go -- core command dispatch

package rib

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

var (
	errBgpRibClearInRequiresA                     = errors.New("clear bgp rib in requires a selector (* for all peers)")
	errBgpRibClearOutRequiresA                    = errors.New("clear bgp rib out requires a selector (* for all peers)")
	errBgpRibRetainRoutesRequiresA                = errors.New("request bgp rib retain-routes requires a selector (* for all peers)")
	errBgpRibReleaseRoutesRequiresA               = errors.New("request bgp rib release-routes requires a selector (* for all peers)")
	errUsageRibInjectPeerFamilyPrefix             = errors.New("usage: request bgp rib inject <peer> <family> <prefix> [origin <val>] [nhop|nexthop <ip>] [aspath <asn,...>] [localpref <n>] [med <n>]")
	errUsageRibWithdrawPeerFamilyPrefix           = errors.New("usage: request bgp rib withdraw <peer> <family> <prefix>")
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
		help    string
		handler CommandHandler
	}{
		{"request bgp rib attach-community", "Attach a community to stale routes for a peer family",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.attachCommunityCommand(args)
			}},
		{"request bgp rib delete-with-community", "Delete stale routes that have a specific community",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				return r.deleteWithCommunityCommand(args)
			}},
	}
	for _, c := range cmds {
		if err := registerCommand(c.name, c.help, c.handler); err != nil {
			registry.RecordSetup("bgp-rib", registry.SetupFailedSoft,
				"community command registration failed ("+c.name+"): "+err.Error()+"; run ze show plugin list")
			logger().Warn("community command registration failed",
				"code", "doctor-plugin-setup-failed", "command", c.name, "error", err, "fix", "ze show plugin list")
		}
	}
}

// attachCommunityCommand handles "request bgp rib attach-community <peer> <family> <community-hex>".
// Attaches a 4-byte community to all stale routes for the specified peer and family.
// Also raises StaleLevel to DepreferenceThreshold for attached routes.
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

	r.peerMu.Lock()

	owners := r.sourceOwnersAtAddressLocked(peerAddr)

	type affectedNLRI struct {
		nlri    []byte
		addPath bool
	}
	var affected []affectedNLRI
	attached := 0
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
			if r.attachCommunity(entry, commBytes) {
				entry.StaleLevel = storage.DepreferenceThreshold
				attached++
				cp := make([]byte, len(nlriBytes))
				copy(cp, nlriBytes)
				affected = append(affected, affectedNLRI{nlri: cp, addPath: ap})
			}
		})
		r.attachSentSourceCommunityLocked(owner, fam, commBytes)
	}

	r.peerMu.Unlock()

	for _, a := range affected {
		change, ok := r.checkBestPathChange(fam, a.nlri, a.addPath, nil)
		if ok {
			publishBestChanges([]bestChangeEntry{change}, fam)
		}
	}

	logger().Debug("attach-community", "peer", peerAddr, "family", familyStr,
		"community", commHex, "attached", attached)

	return statusDone, map[string]any{"attached": attached}, nil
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

	r.peerMu.Lock()

	owners := r.sourceOwnersAtAddressLocked(peerAddr)
	defer func() { r.settleSourceLeases(owners...) }()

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

	for _, route := range toDelete {
		change, ok := r.checkBestPathChange(fam, route.nlri, route.addPath, nil)
		if ok {
			publishBestChanges([]bestChangeEntry{change}, fam)
		}
	}
	if refused != nil {
		return statusError, nil, fmt.Errorf("delete-with-community removed %d paths of peer %s, but a destination "+
			"refused their withdrawal and still advertises them until its session restarts: %w; each destination's "+
			"bus filter must allow `bgp:update` from this RIB endpoint", deleted, peerAddr, refused)
	}

	logger().Debug("delete-with-community", "peer", peerAddr, "family", familyStr,
		"community", commHex, "deleted", deleted)

	return statusDone, map[string]any{"deleted": deleted}, nil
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
	if err != nil {
		return false
	}

	// AddRef the old bundle's 12 handles (we need fresh refs for Bundles.Intern).
	// Communities gets AddRef'd here too, but we immediately release it since
	// newCommHandle already carries a fresh ref from the Intern above.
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

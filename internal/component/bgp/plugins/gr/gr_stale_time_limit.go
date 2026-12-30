// Design: docs/guide/graceful-restart.md -- max-stale-time, the limit on a received Long-Lived Stale Time
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, Session Resets
// Related: gr.go -- handleStructuredState, the one caller that lowers a received time
// Related: gr_capability.go -- refusePeerPhaseFamilies, which refuses a value out of range
// Related: gr_llgr_exchange.go -- exchangedLLGRLocked, the families the limits apply to
// Related: gr_end_of_rib_wait.go -- end-of-rib-wait, the other limit a peer's block holds
// Related: doctor_runtime.go -- grRuntimeConfig, the transaction value that holds the limits

package gr

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// maxStaleTimeLeaf is the leaf long-lived > family > max-stale-time
	// (ze-graceful-restart.yang).
	maxStaleTimeLeaf = "max-stale-time"

	// maxStaleTimeDefault is the limit in seconds, one day, of a family whose
	// entry states none. It matches the YANG default.
	maxStaleTimeDefault = 86400
)

// familyStaleLimits holds the max-stale-time of each family one peer lists under
// long-lived.
type familyStaleLimits map[family.Family]uint32

// of answers the limit of fam: a family with no value of its own has the default.
func (l familyStaleLimits) of(fam family.Family) uint32 {
	if limit, stated := l[fam]; stated {
		return limit
	}
	return maxStaleTimeDefault
}

// peerRetentionLimits is what the graceful-restart block that governs one peer says
// about how long its stale routes stay.
type peerRetentionLimits struct {
	staleTimes familyStaleLimits
	// endOfRIBWait is end-of-rib-wait in seconds (gr_end_of_rib_wait.go).
	endOfRIBWait uint16
}

// peerStaleLimits holds the limits of every peer of one network instance. A
// static peer is keyed by its name, a dynamic group by configjson.GroupKey.
//
// A static peer that lists no family keeps its entry: without it, a lookup would
// fall through to the entry of a dynamic group that also names the peer.
type peerStaleLimits map[configjson.PeerConfigKey]peerRetentionLimits

// staleLimitSettings holds the limits of each normalized network instance. It is
// immutable once published.
type staleLimitSettings map[string]peerStaleLimits

// grConfiguredPeer is how configuration names a running peer: its name, and its
// group, which answers for a member of a listen range.
type grConfiguredPeer struct {
	name, group string
}

// loweredStaleTime is one received Long-Lived Stale Time above the limit of its
// family, both in seconds.
type loweredStaleTime struct {
	family          family.Family
	received, limit uint32
}

// maxStaleTimeOf reads max-stale-time of one long-lived family entry, the default
// when the entry states none.
func maxStaleTimeOf(entry map[string]any) (uint32, error) {
	raw, stated := entry[maxStaleTimeLeaf]
	// refuse-by-default: guards limitedTo -- an entry that states no limit has the YANG default of one day, never an unlimited time
	if !stated {
		return maxStaleTimeDefault, nil
	}
	seconds, valid := configvalue.Int(raw)
	if !valid {
		return 0, fmt.Errorf("%s %v is not a whole number", maxStaleTimeLeaf, raw)
	}
	if seconds < 0 {
		return 0, fmt.Errorf("%s %d is negative", maxStaleTimeLeaf, seconds)
	}
	if seconds > llgrStaleTimeMax {
		return 0, fmt.Errorf("%s %d exceeds 24-bit max %d", maxStaleTimeLeaf, seconds, llgrStaleTimeMax)
	}
	return uint32(seconds), nil
}

// readStaleLimits reads the limits of one network instance's bgp subtree.
func readStaleLimits(bgpSubtree map[string]any) (peerStaleLimits, error) {
	peers := make(peerStaleLimits)
	var unreadable error
	configjson.ForEachPeer(bgpSubtree, func(name string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		limits, err := retentionLimitsIn(grCapabilityFor(peerMap, groupMap))
		if err != nil {
			unreadable = fmt.Errorf("peer %s: %w", name, err)
			return
		}
		key := configjson.PeerConfigKey{ID: name}
		if origin.Template {
			key = configjson.GroupKey(origin.Group)
		}
		peers[key] = limits
	})
	if unreadable != nil {
		return nil, unreadable
	}
	return peers, nil
}

// retentionLimitsIn reads the limits of the capability block that governs one peer.
// A peer without a graceful-restart block has the defaults.
func retentionLimitsIn(capMap map[string]any) (peerRetentionLimits, error) {
	grData, _ := capMap[grConfigName].(map[string]any)
	staleTimes, err := familyStaleLimitsOf(grData)
	if err != nil {
		return peerRetentionLimits{}, err
	}
	wait, err := endOfRIBWaitOf(grData)
	if err != nil {
		return peerRetentionLimits{}, fmt.Errorf("graceful-restart %w", err)
	}
	return peerRetentionLimits{staleTimes: staleTimes, endOfRIBWait: wait}, nil
}

// familyStaleLimitsOf reads the limits of one graceful-restart block. A block
// without long-lived families has none.
func familyStaleLimitsOf(grData map[string]any) (familyStaleLimits, error) {
	longData, _ := grData[grLongLivedNode].(map[string]any)
	limits := make(familyStaleLimits)
	for _, entry := range configvalue.ListEntries(longData[grFamilyNode]) {
		fam, known := family.LookupFamily(entry.Key)
		if !known {
			continue // code 71 omits the family too, and the capability builder says so
		}
		limit, err := maxStaleTimeOf(entry.Fields)
		if err != nil {
			return nil, fmt.Errorf("graceful-restart %s family %q %w", grLongLivedNode, entry.Key, err)
		}
		limits[fam] = limit
	}
	return limits, nil
}

// parseStaleLimits reads the limits one delivery holds over running
// (settingsByInstance).
func parseStaleLimits(running staleLimitSettings, sections []sdk.ConfigSection) (staleLimitSettings, error) {
	return settingsByInstance(running, sections, readStaleLimits)
}

// retentionLimitsOf answers the installed limits of one peer, and false before the
// first install and for a peer configuration does not name. Safe for concurrent use.
func (gp *grPlugin) retentionLimitsOf(instance string, peer grConfiguredPeer) (peerRetentionLimits, bool) {
	settings := gp.staleLimits.Load()
	// refuse-by-default: guards endOfRIBWaitFor -- false makes each caller take its default, and no limit is read from the empty value
	if settings == nil {
		return peerRetentionLimits{}, false
	}
	return configjson.LookupPeerConfig((*settings)[normalizeGRInstance(instance)], "", peer.name, peer.group)
}

// staleLimitsOf answers the installed max-stale-time limits of one peer. Before the
// first install, and for a peer configuration does not name, every family has the
// default. Safe for concurrent use.
func (gp *grPlugin) staleLimitsOf(instance string, peer grConfiguredPeer) familyStaleLimits {
	limits, _ := gp.retentionLimitsOf(instance, peer) // a miss is the nil map, which answers the default
	return limits.staleTimes
}

// recordConfiguredPeer keeps the configuration name and group the engine put in a
// state event of source. onPeerRemoved drops the record. Safe for concurrent use.
func (gp *grPlugin) recordConfiguredPeer(source grSource, name, group string) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.ensureStateForInstanceLocked(source.networkInstance)
	if st.configuredPeers == nil {
		st.configuredPeers = make(map[uint64]grConfiguredPeer)
	}
	st.configuredPeers[source.owner] = grConfiguredPeer{name: name, group: group}
}

// limitedTo answers c with each Long-Lived Stale Time above its limit lowered to
// it, and what was lowered. c, which holds what the OPEN stated, is unchanged. A
// time lowered to zero is what a peer that sent zero has: no long-lived period.
//
// RFC 9494 Section 4.2: "The value of a Long-Lived Stale Time in the capability
// received from a neighbor MAY be reduced by local configuration."
func (c *llgrPeerCap) limitedTo(limits familyStaleLimits) (*llgrPeerCap, []loweredStaleTime) {
	if c == nil {
		return nil, nil
	}
	limited := &llgrPeerCap{connectionID: c.connectionID, Families: slices.Clone(c.Families)}
	var lowered []loweredStaleTime
	for i, f := range limited.Families {
		limit := limits.of(f.Family)
		if f.LLST <= limit {
			continue
		}
		limited.Families[i].LLST = limit
		lowered = append(lowered, loweredStaleTime{family: f.Family, received: f.LLST, limit: limit})
	}
	return limited, lowered
}

// logLoweredStaleTimes names each family whose retention a limit shortens at the
// DOWN that plan describes. retained is what the DOWN left retained.
func logLoweredStaleTimes(source grSource, peer grConfiguredPeer, lowered []loweredStaleTime, plan *sessionDownPlan, retained []family.Family) {
	for _, l := range lowered {
		if slices.Contains(plan.preservedLLGRFams, l.family) {
			continue // its timer started at an earlier loss and goes on
		}
		if slices.Contains(plan.purgePreviousFams, l.family) {
			if !slices.Contains(retained, l.family) {
				continue // its timer ended before the peer synchronized, so no period follows
			}
		}
		logger().Info("long-lived stale time of the peer lowered to max-stale-time",
			"network-instance", source.networkInstance,
			"peer", source.peer(),
			"name", peer.name,
			"group", peer.group,
			"family", l.family.String(),
			"received-seconds", l.received,
			"limit-seconds", l.limit)
	}
}

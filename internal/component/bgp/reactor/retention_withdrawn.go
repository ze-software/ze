// Design: docs/architecture/behavior/peer-lifecycle.md -- a commit ends the retention it no longer permits
// Related: source_policy_reload.go -- endRetention, the steps every end of a retention takes
// Related: peer_settings_apply.go -- swapPeerJournaledWithGraphDiff, the caller of endWithdrawnRetention
// Related: instance.go -- replaceDynamicGroupsInInstance, the caller of keepsRetention
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3 and Section 5

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// withdrawnRetention answers what the running settings permit plugins to retain and
// the settings the swap publishes do not. Like importDecisionFalls it judges the
// fields copy delivers, never the raw next.
func (p *Peer) withdrawnRetention(next *PeerSettings, copy settingsCopier) []retention.Scope {
	current := p.settingsSnapshot()
	if current == nil {
		return nil
	}
	candidate := *current
	copy(&candidate, next)
	return retention.Withdrawn(current.RetentionScopes, candidate.RetentionScopes)
}

// endWithdrawnRetention ends the retention of peer's paths that its published
// configuration no longer permits, family by family. Paths below the stale level of
// the setting stay: they are in the ordinary restart time, which has its own
// configuration.
//
// It runs when the setting is taken away and not when a chain changes. A plugin's
// export step can leave the chains with the last peer that has the setting, and
// nothing then keeps those paths from a neighbor that must not have them. With
// another such peer the step stays, and the paths are no longer permitted all the
// same.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received."
// RFC 9494 Section 5: "They MUST require affirmative configuration per AFI/SAFI in
// order to enable them."
//
// As for purgeRetained, a rollback does not bring the paths back. The caller MUST
// hold neither r.mu nor peer.mu.
func (r *Reactor) endWithdrawnRetention(peer *Peer, withdrawn []retention.Scope) error {
	for _, scope := range withdrawn {
		purge := wholePurge(peer)
		purge.scope = scope
		payload, err := retention.EncodeWithdrawn(peer.sourceOwner, peer.addrString, scope)
		if fix, cause := r.endRetention(purge, payload, err); cause != nil {
			return withdrawnRetentionRefusal(purge, cause, fix)
		}
	}
	return nil
}

// withdrawnRetentionRefusal is the operator error of a failed purge that the removal
// of a setting owed the paths retained under it (retainedPurgeError).
func withdrawnRetentionRefusal(purge retainedPurge, cause error, fix string) *opererr.Error {
	var tb textbuf.Buffer
	tb.Str("peer ").Str(purge.address).Str(": `").Str(purge.scope.Setting).Str("` no longer lists ")
	for i, fam := range purge.scope.Families {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(fam.String())
	}
	tb.Str(", but the purge of the paths its previous session left retained under it did not complete")
	return retainedPurgeError(tb.String(), purge, cause, fix)
}

// keepsRetention reports whether g still permits every retention that member was
// built with, and every one that the version of g among previous permitted. The
// member's own settings do not tell the second: a member of a network instance keeps
// the settings it was built with, and its next OPEN carries what the group has then.
// previous is empty when a refused commit is undone (restoreDynamicGroupsInInstance).
func (g *DynamicGroupConfig) keepsRetention(member *PeerSettings, previous []*DynamicGroupConfig) bool {
	if g.Settings == nil {
		return true
	}
	if len(retention.Withdrawn(member.RetentionScopes, g.Settings.RetentionScopes)) != 0 {
		return false
	}
	for _, earlier := range previous {
		if earlier == nil {
			continue
		}
		if earlier.GroupName != g.GroupName {
			continue
		}
		if earlier.Settings == nil {
			continue
		}
		if len(retention.Withdrawn(earlier.Settings.RetentionScopes, g.Settings.RetentionScopes)) != 0 {
			return false
		}
	}
	return true
}

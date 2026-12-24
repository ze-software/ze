// Design: docs/architecture/plugin/rib-storage-design.md — RIB plugin structured delivery
// Related: rib.go — insertPoolNLRIs, the pool receive path
// Related: rib_structured.go — the structured receive path

package rib

import (
	"github.com/ze-software/ze/internal/core/family"
)

// unstorableFamilyKey names one peer's family that the RIB cannot store.
type unstorableFamilyKey struct {
	peer   string
	family family.Family
}

// reportUnstorableFamily says that routes of fam from peer reached the RIB
// with no nlrisplit splitter to store them, so they are not stored, selected
// or re-sent while the session stays up. A Debug line left that invisible at
// the default level. It warns once per session, peer and family: a line per
// UPDATE would flood the log.
//
// The set it records into is bounded by the configured peers times the
// registered families. forgetUnstorableFamilies drops a peer's entries when its
// session ends. Safe for concurrent use.
func (r *RIBManager) reportUnstorableFamily(peer string, fam family.Family) {
	key := unstorableFamilyKey{peer: peer, family: fam}
	if _, reported := r.unstorableFamilies.LoadOrStore(key, struct{}{}); reported {
		return
	}
	logger().Warn("bgp-rib: routes of a negotiated family are not stored: no NLRI splitter is "+
		"registered for it, so they are not selected, shown or re-sent; load the plugin that "+
		"decodes the family, or remove it from the peer's `family` list",
		"code", codeDoctorBGPFamilyUnstorable, "peer", peer, "family", fam.String(), "fix", fixUnstorableFamily)
}

// forgetUnstorableFamilies drops what reportUnstorableFamily recorded for peer,
// whose session has ended. The operator clears the fault by removing the family
// or the peer, or by loading the plugin that decodes the family, and each of
// them ends the session. A later session that still carries the family records
// it again with its first UPDATE. Safe for concurrent use.
func (r *RIBManager) forgetUnstorableFamilies(peer string) {
	r.unstorableFamilies.Range(func(k, _ any) bool {
		key, ok := k.(unstorableFamilyKey)
		if !ok {
			panic("BUG: RIBManager.unstorableFamilies holds a key that is not an unstorableFamilyKey")
		}
		if key.peer == peer {
			r.unstorableFamilies.Delete(key)
		}
		return true
	})
}

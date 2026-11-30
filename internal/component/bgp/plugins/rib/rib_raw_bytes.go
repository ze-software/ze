// Design: docs/architecture/plugin/rib-storage-design.md -- the RIB stores a JSON event's routes from its raw wire bytes
// Related: rib.go -- handleSent and handleReceivedPool, which read the raw bytes through these
// Related: ../../event.go -- Event.GetRawNLRIBytes, Event.GetRawWithdrawnBytes, which refuse hex that does not decode

package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
)

// rawStored reports whether handleSent stored fam's routes from the event's
// raw bytes, which get answers: they decode and hold at least one route. The
// parsed operations of that family are then skipped, so no route is stored
// twice.
func rawStored(get func(family.Family) ([]byte, error), fam family.Family) bool {
	raw, err := get(fam)
	// refuse-by-default: guards handleSent -- the raw loop reported the undecodable family, and its parsed operations store its routes instead
	if err != nil {
		return false
	}
	return len(raw) > 0
}

// warnSentRawUndecodable logs a sent event whose raw bytes of fam do not
// decode. Only a Ze delivery defect produces one; the family's routes are then
// recorded from the event's parsed operations, which carry the same routes.
func warnSentRawUndecodable(peer netip.Addr, fam family.Family, err error) {
	logger().Warn("sent routes recorded from the event's parsed operations: its raw wire bytes of the family do not decode",
		"code", codeDoctorBGPSelectedOutput, "peer", peer.String(), "family", fam.String(), "error", err,
		"fix", "ze show bgp rib status")
}

// warnReceivedRawUndecodable logs a received event whose raw bytes do not
// decode. Only a Ze delivery defect produces one; the routes those bytes carry
// are not stored, and the UPDATE is not counted as processed.
func warnReceivedRawUndecodable(peer netip.Addr, err error) {
	logger().Warn("received routes not stored: the event's raw wire bytes do not decode",
		"code", codeDoctorBGPReceivedUpdateDropped, "peer", peer.String(), "error", err, "fix", receivedDropFix)
}

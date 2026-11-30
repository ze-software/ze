// Design: docs/architecture/doctor-and-health-checks.md -- a complex-family NLRI Adj-RIB-In cannot key
// Related: rib.go -- the complex-family pass that reads the event's raw bytes
// Related: ../../event.go -- Event.GetRawNLRIBytes, Event.GetRawWithdrawnBytes, which refuse hex that does not decode

package adj_rib_in

import (
	"github.com/ze-software/ze/internal/core/family"
)

// warnComplexRawUndecodable logs a received event whose raw bytes of a complex
// family do not decode, so none of its NLRIs can be keyed: they are neither
// installed nor removed. Only a Ze delivery defect produces one.
func warnComplexRawUndecodable(source receivedPeer, fam family.Family, err error) {
	logger().Warn("received routes of the family not applied to Adj-RIB-In: the event's raw wire bytes do not decode, so no NLRI can be keyed",
		"code", codeDoctorBGPAdjRIBInNLRIKeyFailed, "peer", source.address, "peer-owner", source.owner,
		"family", fam.String(), "error", err, "fix", fixShowAdjRIBIn)
}

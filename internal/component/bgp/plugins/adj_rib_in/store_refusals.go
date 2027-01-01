// Design: docs/architecture/doctor-and-health-checks.md -- received routes the store has no room for
// RFC: standards/rfc/short/rfc4271.md -- Section 9, a refused replacement still withdraws the older route
// Overview: received_routes.go -- refuseRouteLocked, which calls these
// Related: doctor.go -- the runtime check that reports the findings
// Related: register_doctor_codes.go -- codeDoctorBGPAdjRIBInStoreFull

package adj_rib_in

import (
	"errors"
	"slices"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// nlriKeyOpStore is the operation under which refusals of the store are
// rate-limited (shouldWarnNLRIKeyLocked).
const nlriKeyOpStore = "store"

// storeRefusal counts the routes of one peer the store had no room for, until
// that peer resets or disconnects, because its routes are then received again.
// Guarded by AdjRIBInManager.mu.
type storeRefusal struct {
	routes   uint64
	replaced uint64 // refused routes that took an older one out of service
	reason   string // of the last one
}

// storeHasNoRoom reports whether err says that the store is full. Any other
// refusal is a defect of Ze, because no UPDATE that passed the session can cause
// it. The two causes are separate errors, and neither wraps the other.
func storeHasNoRoom(err error) bool {
	if errors.Is(err, attrtable.ErrFull) {
		return true
	}
	return errors.Is(err, errReceivedStoreFull)
}

// recordStoreRefusalLocked counts one refused route and reports it. A full table
// refuses many routes at once, so the log line and the report are limited to one
// a minute for each peer and family. Caller MUST hold mu.
func (r *AdjRIBInManager) recordStoreRefusalLocked(peer receivedPeer, key compactRouteKey, replaced bool, cause error) {
	r.countRefusedRouteLocked(peer)
	warn := r.shouldWarnNLRIKeyLocked(nlriKeyWarnKey{peer: peer, family: key.Fam, operation: nlriKeyOpStore}, r.now())
	address := peer.address.String()
	if !storeHasNoRoom(cause) {
		if !warn {
			return
		}
		logger().Error("received route not stored: the store refuses its form; this is a bgp-adj-rib-in defect, report it with this line",
			"code", diagnostic.CodeDoctorInternalDefect, "peer", address, "peer-owner", peer.owner, "family", key.Fam, "route", key.routeName(), "error", cause)
		r.reportInternalDefect("store-route/"+address, "a received route has a form that the store refuses", cause)
		return
	}
	if r.storeRefusals == nil {
		r.storeRefusals = make(map[receivedPeer]*storeRefusal)
	}
	refusal := r.storeRefusals[peer]
	if refusal == nil {
		refusal = &storeRefusal{}
		r.storeRefusals[peer] = refusal
	}
	refusal.routes++
	if replaced {
		refusal.replaced++
	}
	refusal.reason = cause.Error()
	if !warn {
		return
	}
	message := r.storeRefusalMessage(peer, refusal)
	fix := bgp.ResetPeerCommand(r.networkInstance, address)
	reportErr := r.issues.RaiseError(codeDoctorBGPAdjRIBInStoreFull, fitReportText(address, rpc.ReportSubjectMax), fitReportText(message, rpc.ReportMessageMax), fix, func(cbErr error) {
		logger().Warn("adj-rib-in: failed to report refused received routes to daemon",
			"code", codeDoctorBGPAdjRIBInStoreFull, "fix", fix, "peer", address, "error", cbErr)
	})
	logger().Error(message,
		"code", codeDoctorBGPAdjRIBInStoreFull, "fix", fix,
		"peer", address, "peer-owner", peer.owner, "family", key.Fam, "route", key.routeName(),
		issuequeue.Outcome(reportErr))
}

// storeRefusalMessage says what the store refused of peer, and what it costs.
func (r *AdjRIBInManager) storeRefusalMessage(peer receivedPeer, refusal *storeRefusal) string {
	var text textbuf.Buffer
	text.Str("Adj-RIB-In is full and did not store ").Uint(refusal.routes)
	if refusal.routes == 1 {
		text.Str(" received route")
	} else {
		text.Str(" received routes")
	}
	text.Str(" of peer ").Str(bgp.PeerInInstance(r.networkInstance, peer.address.String()))
	if refusal.replaced != 0 {
		text.Str(", and removed ").Uint(refusal.replaced).Str(" older that they replace")
	}
	text.Str(" (").Str(refusal.reason).Str("); other peers do not get these routes from a replay. ").
		Str("Make the peer send fewer routes, then reset its session so that it sends them again.")
	return text.String()
}

// storeRefusalFindings returns one doctor finding for each peer whose routes the
// store refused. Safe for concurrent use.
func (r *AdjRIBInManager) storeRefusalFindings() []rpc.DoctorCheckDiagnostic {
	type sample struct {
		peer    receivedPeer
		refusal storeRefusal
	}
	r.mu.RLock()
	samples := make([]sample, 0, len(r.storeRefusals))
	for peer, refusal := range r.storeRefusals {
		samples = append(samples, sample{peer: peer, refusal: *refusal})
	}
	r.mu.RUnlock()
	slices.SortFunc(samples, func(a, b sample) int { return compareReceivedPeer(a.peer, b.peer) })
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for i := range samples {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPAdjRIBInStoreFull,
			Severity: doctorSeverityError,
			Message:  r.storeRefusalMessage(samples[i].peer, &samples[i].refusal),
			Fix:      bgp.ResetPeerCommand(r.networkInstance, samples[i].peer.address.String()),
		})
	}
	return findings
}

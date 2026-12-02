// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/rib.
// Related: rib_structured.go -- handleReceivedStructured, the intake whose drops this file accounts for
// Related: rib_next_hop_doctor.go -- doctorCheck, which dispatches the check declared here

package rib

import (
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	codeDoctorBGPReceivedUpdateDropped = "doctor-bgp-received-update-dropped"
	receivedDropDoctorName             = "bgp-rib-received-update-dropped"
	// receivedDropFix is what an operator runs to see the dropped UPDATE's
	// effect: the routes it carried are absent from the RIB.
	receivedDropFix = "ze show bgp rib"
	// receivedDropLogInterval bounds the WARN to one line per reason per
	// interval: the drop can repeat once per UPDATE, and the count in the doctor
	// finding carries every occurrence.
	receivedDropLogInterval = 10 * time.Second
)

// receivedDropReason names why a received UPDATE delivered to this RIB was not
// stored. Zero is Unspecified and is never recorded.
type receivedDropReason uint8

const (
	receivedDropUnspecified receivedDropReason = iota
	// receivedDropNoWireUpdate: the event carries no parsed UPDATE, which only
	// a Ze delivery defect produces.
	receivedDropNoWireUpdate
	// receivedDropAttributes: the UPDATE's path attributes did not parse here,
	// although the session layer accepted them.
	receivedDropAttributes
	// receivedDropNoPeerAS: the event names no negotiated peer AS, so iBGP or
	// eBGP cannot be decided for its routes. An UPDATE arrives only in
	// Established, so only a Ze defect produces it.
	receivedDropNoPeerAS
	// receivedDropBadPeerAddress: the event carries an empty or unparseable peer address.
	receivedDropBadPeerAddress
	// receivedDropMissingRawFields: the JSON event carries no raw wire fields (requires format=full).
	receivedDropMissingRawFields
	// receivedDropInvalidNextHop: the received event's next hop could not be read into path attributes.
	receivedDropInvalidNextHop
	receivedDropReasons // the count of reasons; not a reason
)

// why is the operator-facing explanation of one reason.
func (d receivedDropReason) why() string {
	switch d {
	case receivedDropNoWireUpdate:
		return "the event carried no parsed UPDATE message"
	case receivedDropAttributes:
		return "its path attributes could not be read"
	case receivedDropNoPeerAS:
		return "the event named no negotiated peer AS"
	case receivedDropBadPeerAddress:
		return "the event carried an empty or invalid peer address"
	case receivedDropMissingRawFields:
		return "the event carried no raw wire fields"
	case receivedDropInvalidNextHop:
		return "its next hop could not be read"
	case receivedDropUnspecified, receivedDropReasons:
		return "an unknown reason"
	}
	return "an unknown reason" // the set is closed; a value past it is a Ze defect
}

// receivedDrops counts the received UPDATEs this RIB dropped, per reason, and
// rate-limits their WARN line. Safe for concurrent use.
type receivedDrops struct {
	count  [receivedDropReasons]atomic.Uint64
	logged [receivedDropReasons]atomic.Int64 // unix nanoseconds of the last WARN
}

// note counts one drop and reports whether its WARN line is due: the first
// drop of a reason, and the first after receivedDropLogInterval has passed.
func (d *receivedDrops) note(reason receivedDropReason, now time.Time) bool {
	if reason == receivedDropUnspecified {
		return false
	}
	if reason >= receivedDropReasons {
		return false
	}
	d.count[reason].Add(1)
	last := d.logged[reason].Load()
	if last != 0 && now.UnixNano()-last < int64(receivedDropLogInterval) {
		return false
	}
	return d.logged[reason].CompareAndSwap(last, now.UnixNano())
}

// noteReceivedDrop records that a received UPDATE from peer was not stored,
// and logs it at WARN under codeDoctorBGPReceivedUpdateDropped when due.
func (r *RIBManager) noteReceivedDrop(reason receivedDropReason, peer string, err error) {
	if !r.receivedDrops.note(reason, time.Now()) {
		return
	}
	cause := ""
	if err != nil {
		cause = err.Error()
	}
	logger().Warn("received BGP UPDATE dropped before reaching the RIB, so the routes it carried are missing from best-path selection",
		"peer", peer, "why", reason.why(), "error", cause,
		"dropped", r.receivedDrops.count[reason].Load(),
		"code", codeDoctorBGPReceivedUpdateDropped, "fix", receivedDropFix)
}

// receivedDropDoctorDeclaration declares the runtime doctor check that reports
// received UPDATEs this RIB dropped.
func receivedDropDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  receivedDropDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPReceivedUpdateDropped},
	}
}

// receivedDropDoctorCheck reports one warning per reason that dropped at least
// one received UPDATE since the plugin started.
func (r *RIBManager) receivedDropDoctorCheck() []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for reason := receivedDropNoWireUpdate; reason < receivedDropReasons; reason++ {
		dropped := r.receivedDrops.count[reason].Load()
		if dropped == 0 {
			continue
		}
		var message textbuf.Buffer
		message.Uint(dropped).Str(" received BGP UPDATEs were dropped before reaching the RIB because ").
			Str(reason.why()).Str("; the routes they carried are missing from best-path selection")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPReceivedUpdateDropped,
			Severity: "warning",
			Message:  message.String(),
			Fix:      receivedDropFix,
		})
	}
	return findings
}

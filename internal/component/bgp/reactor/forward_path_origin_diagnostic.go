// Design: docs/architecture/doctor-and-health-checks.md -- bounded historical forwarding refusals.
// Related: forward_path_origin.go -- original source mapping validation.
package reactor

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const codeForwardWriteRefused = "doctor-bgp-forward-write-refused"
const codeForwardPathRelease = "doctor-bgp-path-id-release"
const codeForwardPathOrigin = "doctor-bgp-forward-path-origin"
const forwardPathOriginFix = "ze request restart"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{Code: codeForwardWriteRefused, Title: "BGP forwarding worker could not write a batch",
		Description: "The forwarding worker failed to arm the socket write deadline or could not admit the pending write. Inspect the affected peer and the worker error.",
		Examples:    []string{exampleShowBGPPeer, "ze show diagnostic " + codeForwardWriteRefused}}); err != nil {
		panic("BUG: BGP forwarding write diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeForwardWriteRefused}); err != nil {
		panic("BUG: BGP forwarding write event registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{Code: codeForwardPathRelease, Title: "BGP could not release withdrawn path identifiers",
		Description: "BGP could not read an ADD-PATH withdrawal and may retain identifiers from that source. Inspect the named peer and its family codecs. Removing the source peer releases its mappings.",
		Examples:    []string{exampleShowBGPPeer, "ze show diagnostic " + codeForwardPathRelease}}); err != nil {
		panic("BUG: BGP path identifier release diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeForwardPathRelease}); err != nil {
		panic("BUG: BGP path identifier release event registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{Code: codeForwardPathOrigin, Title: "BGP forwarding lost original path identifier provenance",
		Description: "Ze refused path identifier work because the original source receipt, logical peer owner, physical connection or source identity could not be resolved. Inspect this event's cause and restart Ze to reestablish source session facts.",
		Examples:    []string{forwardPathOriginFix, "ze show diagnostic " + codeForwardPathOrigin}}); err != nil {
		panic("BUG: BGP path origin diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeForwardPathOrigin}); err != nil {
		panic("BUG: BGP path origin event registration failed: " + err.Error())
	}
}

// reportForwardPathOriginFailure records the actual refusal cause once per
// peer per second in the existing bounded event ring. Safe for concurrent use.
// The caller MUST refuse this operation after reporting; no source facts are guessed.
func reportForwardPathOriginFailure(peer string, cause error) {
	message := report.FitMessage("BGP path identifier work refused because its original source provenance is unavailable: " + cause.Error())
	if !report.RaiseErrorFixOnce(reportSourceBGP, codeForwardPathOrigin, peer, message, forwardPathOriginFix, time.Second) {
		return
	}
	fwdLogger().Warn(message, "peer", peer, "code", codeForwardPathOrigin, "fix", forwardPathOriginFix)
}

// The source receipt was usable, but one withdrawal section could not name
// the mappings to release. Keep the detailed decoder error in the log.
func reportForwardPathReleaseFailure(peer, section string, cause error) {
	fix := peerShowFix(peer)
	message := report.FitMessage("BGP could not read " + section + " from " + peer + " while releasing ADD-PATH identifiers. Some mappings may remain until the source peer is removed.")
	if report.RaiseErrorFixOnce(reportSourceBGP, codeForwardPathRelease, peer, message, fix, time.Second) {
		fwdLogger().Warn("forward path identifier release failed", "code", codeForwardPathRelease, "peer", peer, "section", section, "err", cause, "fix", fix)
	}
}

// The refusal preceded a transport failure, so it needs its own receipt even
// if this same connection later succeeds. Keep raw I/O errors in the log.
func reportForwardWriteRefusal(peer *Peer, operation string, cause error) {
	subject := peer.Settings().Address.String()
	fix := peerShowFix(subject)
	if report.RaiseErrorFixOnce(reportSourceBGP, codeForwardWriteRefused, subject,
		"BGP forwarding could not "+operation+" for the destination peer.", fix, time.Second) {
		fwdLogger().Warn("forward worker refused a batch", "code", codeForwardWriteRefused, "peer", subject, "operation", operation, "err", cause, "fix", fix)
	}
}

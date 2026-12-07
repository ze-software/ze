// Design: docs/architecture/doctor-and-health-checks.md -- runtime check for BGP IPv6 next-hop re-advertisement failures.
// Related: register_doctor_runtime.go -- registers bgp-next-hop-readvertise and CodeDoctorBGPNextHopReadvertise.
// Related: reactor_iface.go -- link-scope refreshes that schedule re-advertisement passes.
package reactor

import (
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	bgpNextHopReadvertiseCheckName = "bgp-next-hop-readvertise"
	// CodeDoctorBGPNextHopReadvertise identifies a failed RFC 2545 / RFC 4659
	// IPv6 next-hop condition-flip re-advertisement pass on a destination peer.
	CodeDoctorBGPNextHopReadvertise = "doctor-bgp-next-hop-readvertise"
	defaultReadvertiseDiagFix       = "ze show bgp peer | extensive"
)

// registerReadvertiseDiagnostic registers CodeDoctorBGPNextHopReadvertise and
// the runtime bgp-next-hop-readvertise doctor check. Called from
// register_doctor_runtime.go init().
func registerReadvertiseDiagnostic() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPNextHopReadvertise,
		Title: "BGP IPv6 link-local next-hop re-advertisement failed",
		Description: "Ze could not complete an in-place IPv6 next-hop re-advertisement pass after an interface address or neighbor table change, " +
			"for example because the receive store was absent, an applied-event or refresh barrier timed out, or a refeed command failed. " +
			"Some routes advertised to the named peer may still carry the previous link-local next hop until a subsequent pass succeeds or the session resets.",
		Examples: []string{defaultReadvertiseDiagFix, "ze show diagnostic " + CodeDoctorBGPNextHopReadvertise},
	}); err != nil {
		panic("BUG: bgp reactor: readvertise diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPNextHopReadvertise}); err != nil {
		panic("BUG: bgp reactor: readvertise event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         bgpNextHopReadvertiseCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        737,
		Component:    reportSourceBGP,
		Dependencies: []string{doctorDepBGPReactor},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorBGPNextHopReadvertise},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return readvertiseDiagnostics()
		},
	}); err != nil {
		panic("BUG: bgp reactor: bgp-next-hop-readvertise doctor registration failed: " + err.Error())
	}
}

// readvertiseDiagState tracks whether a destination peer currently holds an
// active doctor-bgp-next-hop-readvertise warning and its last logged cause/fix
// so repeated failures with the same cause emit one coded Warn log while
// keeping one active report-bus warning. Zero value is ready; safe for
// concurrent use.
type readvertiseDiagState struct {
	mu     sync.Mutex
	active bool
	cause  string
	fix    string
}

// readvertiseDiagnostics projects active doctor-bgp-next-hop-readvertise
// warnings from the report bus for `ze doctor` runtime checks.
func readvertiseDiagnostics() []diagnostic.Diagnostic {
	warnings := report.Warnings()
	var rows []diagnostic.Diagnostic
	for i := range warnings {
		w := &warnings[i]
		if w.Source != reportSourceBGP {
			continue
		}
		if w.Code != CodeDoctorBGPNextHopReadvertise {
			continue
		}
		rows = append(rows, diagnostic.Diagnostic{
			Code:     w.Code,
			Severity: diagnostic.SeverityWarning,
			Message:  w.Message,
			Fix:      w.Fix,
		})
	}
	return rows
}

// raiseReadvertiseWarning records one active runtime warning for peer on the
// report bus under CodeDoctorBGPNextHopReadvertise and logs one coded Warn
// when the failure begins or its cause/fix changes. Safe for concurrent use;
// takes only the peer's leaf readvertiseDiag mutex and the report bus mutex.
func (p *Peer) raiseReadvertiseWarning(cause, fix string) {
	if p == nil {
		return
	}
	subject := p.addrString
	if subject == "" && p.settings != nil {
		subject = p.settings.Address.String()
	}
	if fix == "" {
		if subject == "" {
			fix = defaultReadvertiseDiagFix
		} else {
			fix = peerShowFix(subject)
		}
	}

	p.readvertiseDiag.mu.Lock()
	sameCause := p.readvertiseDiag.active && p.readvertiseDiag.cause == cause && p.readvertiseDiag.fix == fix
	p.readvertiseDiag.active = true
	p.readvertiseDiag.cause = cause
	p.readvertiseDiag.fix = fix
	p.readvertiseDiag.mu.Unlock()

	msg := report.FitMessage("BGP IPv6 next-hop re-advertisement failed for peer " + subject + ": " + cause)
	report.RaiseWarningFix(reportSourceBGP, CodeDoctorBGPNextHopReadvertise, subject, msg, fix)
	if !sameCause {
		reactorLogger().Warn("BGP IPv6 next-hop re-advertisement failed: some routes to this peer may still carry the previous link-local next hop",
			"code", CodeDoctorBGPNextHopReadvertise,
			"peer", subject,
			"cause", cause,
			"fix", fix)
	}
}

// clearReadvertiseWarning clears peer's active doctor-bgp-next-hop-readvertise
// warning on subsequent pass success, session reset, or reactor stop. Safe for
// concurrent use.
func (p *Peer) clearReadvertiseWarning() {
	if p == nil {
		return
	}
	p.readvertiseDiag.mu.Lock()
	wasActive := p.readvertiseDiag.active
	p.readvertiseDiag.active = false
	p.readvertiseDiag.cause = ""
	p.readvertiseDiag.fix = ""
	p.readvertiseDiag.mu.Unlock()

	if !wasActive {
		return
	}
	subject := p.addrString
	if subject == "" && p.settings != nil {
		subject = p.settings.Address.String()
	}
	report.ClearWarning(reportSourceBGP, CodeDoctorBGPNextHopReadvertise, subject)
}

// raiseReadvertiseWarning delegates to peer.raiseReadvertiseWarning.
func (r *Reactor) raiseReadvertiseWarning(peer *Peer, cause string) {
	peer.raiseReadvertiseWarning(cause, "")
}

// clearReadvertiseWarning delegates to peer.clearReadvertiseWarning.
func (r *Reactor) clearReadvertiseWarning(peer *Peer) {
	peer.clearReadvertiseWarning()
}

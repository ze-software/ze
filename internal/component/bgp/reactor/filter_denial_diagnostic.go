// Design: docs/architecture/core-design.md -- Ingress Filter Pipeline, a denial withdraws the replaced route.
// Related: reactor_notify.go -- enqueueFilteredIngress, the one site every ingress denial passes through
// Related: filter_library.go -- buildDeniedAnnouncementPayload, the denied subset of a partial accept
// Related: register_diagnostic.go -- registers both codes at init
// Related: docs/architecture/doctor-and-health-checks.md -- bounded historical events.

package reactor

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	codeIngressDenialNotWithdrawn = "doctor-bgp-ingress-denial-not-withdrawn"
	ingressDenialNotWithdrawnFix  = "ze clear bgp rib in "
	// ingressDenialNotWithdrawnMessage states the problem, then why it matters;
	// the fix follows under its own key.
	ingressDenialNotWithdrawnMessage = "BGP import refused an UPDATE, and Ze could not turn the routes it announces into withdrawals. " +
		"The version of those routes this peer sent earlier can stay stored and selected. " +
		"Clear the routes Ze holds from this peer with the command in fix."
	codeIngressDeniedSubset    = "doctor-bgp-ingress-denied-subset"
	ingressDeniedSubsetFix     = "ze config edit"
	ingressDeniedSubsetMessage = "BGP import policy refused some of the routes of an UPDATE, and Ze could not separate them from the routes it accepted. " +
		"Ze refused the whole UPDATE and withdrew every route it names, so the routes the policy accepted are missing too. " +
		"Edit the import filter's NLRI changes for this peer, then commit."
)

// ingressDenialDiagnosticCodes is the explanation metadata of the two transient
// ingress denial problems. Each is history, not an active warning that
// outlives a repair, so each is also an event code of the recent-events check.
var ingressDenialDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeIngressDenialNotWithdrawn,
		Title:       "BGP import denial could not withdraw the routes the denied UPDATE replaced",
		Description: ingressDenialNotWithdrawnMessage,
		Examples:    []string{"ze clear bgp rib in 192.0.2.1", "ze show diagnostic " + codeIngressDenialNotWithdrawn},
	},
	{
		Code:        codeIngressDeniedSubset,
		Title:       "BGP import policy could not separate the routes it refused from an UPDATE",
		Description: ingressDeniedSubsetMessage,
		Examples:    []string{ingressDeniedSubsetFix, "ze show diagnostic " + codeIngressDeniedSubset},
	},
}

// registerIngressDenialCodes registers ingressDenialDiagnosticCodes and their
// event codes. Called once from the package init (register_diagnostic.go).
// Each event code is a literal naming its constant rather than a loop value:
// the recent-events check declares every registered event code, and
// `./le arch doctor-coverage` can match only a code the source spells.
func registerIngressDenialCodes() {
	for _, meta := range ingressDenialDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp reactor: ingress denial diagnostic registration failed: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeIngressDenialNotWithdrawn}); err != nil {
		panic("BUG: bgp reactor: ingress denial not withdrawn event registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeIngressDeniedSubset}); err != nil {
		panic("BUG: bgp reactor: ingress denied subset event registration failed: " + err.Error())
	}
}

// reportIngressDenialNotWithdrawn records, at most once per peer per second,
// that a denied UPDATE's announcements could not be converted into
// withdrawals (enqueueFilteredIngress). Safe for concurrent session readers;
// the shared event ring bounds repeated errors. The fix is built only here, on
// the failure path.
func reportIngressDenialNotWithdrawn(peerAddr netip.Addr, filterStep string) {
	peer := peerAddr.String()
	fix := ingressDenialNotWithdrawnFix + peer
	if !report.RaiseErrorFixOnce(reportSourceBGP, codeIngressDenialNotWithdrawn, peer,
		ingressDenialNotWithdrawnMessage, fix, time.Second) {
		return
	}
	sessionLogger().Warn(ingressDenialNotWithdrawnMessage,
		"peer", peer, "filter", filterStep, "fix", fix, "code", codeIngressDenialNotWithdrawn)
}

// reportIngressDeniedSubset records, at most once per peer per second, that a
// partial accept's refused routes could not be extracted, so the chain run
// failed closed (evaluateLibraryChain). reason is the modifyFailure the
// extraction answered. Safe for concurrent chain runs.
func reportIngressDeniedSubset(peer, site string, reason modifyFailure) {
	if !report.RaiseErrorFixOnce(reportSourceBGP, codeIngressDeniedSubset, peer,
		ingressDeniedSubsetMessage, ingressDeniedSubsetFix, time.Second) {
		return
	}
	fwdLogger().Warn(ingressDeniedSubsetMessage,
		"peer", peer, "site", site, "reason", reason.String(), "fix", ingressDeniedSubsetFix, "code", codeIngressDeniedSubset)
}

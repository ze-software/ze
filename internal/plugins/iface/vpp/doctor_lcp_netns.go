// Design: docs/architecture/doctor-and-health-checks.md -- a runtime check reads live state, never the configuration tree
// Overview: doctor.go -- vppDoctorChecks, and checkVPPLCPNetns for a configured name
// Related: lcp_taps.go -- lcpPairs, the read of every pair VPP holds
// Related: lcp_netns.go -- compareNetns

package ifacevpp

import (
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// activeVPPBackend answers the running interface backend, and false when it is
// not this one. A var so the unit tests give it a backend of their own.
var activeVPPBackend = func() (*vppBackendImpl, bool) {
	backend, ok := iface.GetBackend().(*vppBackendImpl)
	return backend, ok
}

// checkVPPLCPNetnsObserved warns when vpp.lcp.netns is empty and VPP holds a pair
// in a namespace Ze does not run in: something else gave VPP a namespace, and BGP
// cannot bind there. It gives one finding, which names every such TAP. A
// namespace Ze cannot compare with its own is in the finding with the reason, and
// pairs Ze cannot read are a finding of their own.
//
// It reads the settings the running VPP has, and not the configuration tree. An
// explicit name is checkVPPLCPNetns's to report. A pair with no namespace name is
// in VPP's own, which lcpNetnsProcessDiagnostic judges in a finding of its own.
func checkVPPLCPNetnsObserved(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	settings, running := getActiveLCPSettings()
	// refuse-by-default: guards vppDoctorChecks -- no VPP component runs, so there is no pair to judge
	if !running {
		return nil
	}
	if !settings.Enabled {
		return nil
	}
	if settings.Netns != "" {
		return nil
	}
	backend, active := activeVPPBackend()
	// refuse-by-default: guards vppDoctorChecks -- another interface backend runs, which has no pair
	if !active {
		return nil
	}
	pairs, err := backend.observedLCPPairs()
	if err != nil {
		return []diagnostic.Diagnostic{lcpNetnsUnreadDiagnostic(err)}
	}

	var outside, unsure textbuf.Buffer
	for i := range pairs {
		pair := &pairs[i]
		if pair.Namespace == "" {
			continue
		}
		relation, reason := compareNetns(pair.Namespace)
		switch relation {
		case netnsOwn:
		case netnsOther:
			appendPairPlace(&outside, pair)
		case netnsUnknown:
			appendPairPlace(&unsure, pair)
			unsure.Str(" (").Err(reason).Byte(')')
		}
	}
	var diags []diagnostic.Diagnostic
	if outside.Len()+unsure.Len() > 0 {
		diags = append(diags, lcpNetnsObservedDiagnostic(outside.String(), unsure.String()))
	}
	if elsewhere, ok := lcpNetnsProcessDiagnostic(backend.hostSides.currentPlace()); ok {
		diags = append(diags, elsewhere)
	}
	return diags
}

// lcpNetnsProcessDiagnostic reports a VPP that names no namespace and runs in
// another one than Ze, or of which Ze cannot tell where it runs. place is where
// the last apply found that a pair goes, and no apply is no finding.
func lcpNetnsProcessDiagnostic(place pairPlace) (diagnostic.Diagnostic, bool) {
	var tb textbuf.Buffer
	switch place.kind {
	case placeElsewhere:
		tb.Str("VPP runs in another network namespace than ze")
	case placeUnknown:
		tb.Str("ze cannot tell whether VPP runs in its network namespace (").Err(place.reason).Str("). If it does not")
	case placeUndecided, placeOwn, placeNamed, placeUnopened:
		return diagnostic.Diagnostic{}, false
	}
	tb.Str(", BGP cannot bind on the addresses of its interfaces. ze makes no Linux device for a port, a VLAN or a tunnel there, and they forward in VPP. " +
		"Run ze and VPP in one network namespace: remove PrivateNetwork= and NetworkNamespacePath= from the systemd unit of VPP; see ").Str(fixShowLCPNetns)
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPNetns,
		Fix:      fixShowLCPNetns,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
	}, true
}

// observedLCPPairs reads every pair of the VPP this backend is connected to. A
// VPP that is not connected is an error, and never "no pairs".
func (b *vppBackendImpl) observedLCPPairs() ([]iface.LCPPair, error) {
	if err := b.ensureChannel(); err != nil {
		return nil, err
	}
	return b.lcpPairs()
}

// appendPairPlace adds one TAP and its namespace to a comma separated list.
func appendPairPlace(list *textbuf.Buffer, pair *iface.LCPPair) {
	if list.Len() > 0 {
		list.Str(", ")
	}
	list.Quoted(pair.ControlDevice).Str(" in ").Quoted(pair.Namespace)
}

// lcpNetnsObservedDiagnostic names the TAPs that are outside Ze's namespace and
// those Ze cannot judge. At least one of the two lists MUST hold something.
func lcpNetnsObservedDiagnostic(outside, unsure string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	if outside != "" {
		tb.Str("VPP holds Linux TAPs in a network namespace ze does not run in: ").Str(outside).
			Str(". BGP cannot bind on their addresses. ")
	}
	if unsure != "" {
		tb.Str("ze cannot tell whether it runs in the network namespace of these Linux TAPs of VPP: ").Str(unsure).
			Str(". If it does not, BGP cannot bind on their addresses. ")
	}
	tb.Str("vpp.lcp.netns is empty, so ze named no namespace: a file VPP reads at its start gives VPP that default, or a pair was made by hand in it. " +
		"Remove `default netns` from the linux-cp section of VPP's startup.conf, or `lcp default netns` from the file `vpp startup-cli-file` names, and restart VPP. " +
		"The other remedy is to run ze in that namespace; see ").Str(fixShowLCPNetns)
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPNetns,
		Fix:      fixShowLCPNetns,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
	}
}

// lcpNetnsUnreadDiagnostic says that Ze could not read the pairs, so it does not
// know where the TAPs are.
func lcpNetnsUnreadDiagnostic(cause error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	msg := tb.Str("ze cannot tell in which network namespace VPP holds its Linux TAPs, because it could not read them from VPP. " +
		"BGP cannot bind on their addresses when that is not the namespace ze runs in. " +
		"Run `ze doctor` again when VPP answers, or see ").Str(fixShowLCPNetns).Str(" (").Err(cause).Byte(')').String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPNetns,
		Fix:      fixShowLCPNetns,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
	}
}

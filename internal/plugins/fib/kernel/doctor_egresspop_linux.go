//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- strict reverse path filtering drops an egress pop
// Related: register_linux.go -- the init() that installs the registration below
// Related: mplsentry_linux.go -- the pop with no next hop, whose route leaves through lo
// Related: doctor_mplsttl_linux.go -- the other sysctl this plugin's MPLS forwarding depends on
//
// The question is this plugin's because the choice of lo is: another data plane
// disposes of the packet itself and never meets the filter. Ze reports the value
// and does not write it, because reverse path filtering is the operator's
// security setting.

package fibkernel

import (
	"errors"
	"io/fs"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/sysctl"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two keys that decide the filter on lo. Linux uses the higher one
// (docs/architecture/linux-limitations.md, LL-IPV4-CONF-ALL-WINS).
const (
	reversePathAllKey = "net.ipv4.conf.all.rp_filter"
	reversePathLoKey  = "net.ipv4.conf.lo.rp_filter"
)

// egressPopFilterFix makes lo loose whichever key holds 1. 2 is the highest
// value, so it wins over all, and no other interface changes. A 0 on lo would
// lose to a 1 on all.
const egressPopFilterFix = "sysctl -w net.ipv4.conf.lo.rp_filter=2"

// egressPopFilterUnsure opens each message of a check that has no answer.
const egressPopFilterUnsure = "cannot tell whether Linux drops the IPv4 packets whose MPLS label this router removes " +
	"as the last router of a label path (it does under strict reverse path filtering on lo): "

// reversePathMode is one rp_filter value. The order is the kernel's, so max
// answers the mode in force.
type reversePathMode uint8

const (
	reversePathUnspecified reversePathMode = iota
	reversePathOff
	reversePathStrict
	reversePathLoose
)

// parseReversePathMode reads the kernel's text of one rp_filter key. A value
// outside 0, 1 and 2 answers false: the check has no meaning for it.
func parseReversePathMode(value string) (reversePathMode, bool) {
	switch value {
	case "0":
		return reversePathOff, true
	case "1":
		return reversePathStrict, true
	case "2":
		return reversePathLoose, true
	}
	return reversePathUnspecified, false
}

// egressPopFilterRead is the read checkEgressPopFilter runs. It is a variable
// so a test stands in the kernel's answer; nothing else assigns it.
var egressPopFilterRead = sysctl.Read

// egressPopFilterDoctorCheck is the registration register_linux.go installs.
// Order 736 places it between the MPLS table capability (735) and the pushed
// TTL check (737), the other kernel MPLS questions this plugin owns.
var egressPopFilterDoctorCheck = diagnostic.DoctorCheck{
	Name:         "mpls-egress-pop-filter",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        736,
	Component:    pluginName,
	Dependencies: []string{kernelPlaneName, depSysctl},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes: []string{
		codeDoctorMPLSEgressPopFiltered,
		codeDoctorMPLSEgressPopFilterUnknown,
	},
	Check: checkEgressPopFilter,
}

// checkEgressPopFilter reports a kernel that would drop the IPv4 packets this
// router receives at the end of a label path. A pop with no next hop leaves
// through lo and comes back in through lo, and the route to its source is never
// through lo, which is what strict filtering refuses.
//
// kernelcap.MPLSInUse is wider than the pops: it is also true for a
// configuration that only pushes, such as a labeled BGP family alone. The
// finding is therefore a warning, and its message says what loses nothing.
func checkEgressPopFilter(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// The runner hands a parsed *config.Tree or nil. MPLSInUse answers false
	// for nil, which is right: with no config, no label is popped.
	tree, _ := ctx.Tree.(*config.Tree)
	if !kernelcap.MPLSInUse(tree) {
		return nil
	}
	allValue, err := egressPopFilterRead(reversePathAllKey)
	if err != nil {
		return []diagnostic.Diagnostic{egressPopFilterUnreadable(reversePathAllKey, err)}
	}
	loValue, err := egressPopFilterRead(reversePathLoKey)
	if err != nil {
		return []diagnostic.Diagnostic{egressPopFilterUnreadable(reversePathLoKey, err)}
	}
	allMode, known := parseReversePathMode(allValue)
	if !known {
		return []diagnostic.Diagnostic{egressPopFilterUnexpected(reversePathAllKey, allValue)}
	}
	loMode, known := parseReversePathMode(loValue)
	if !known {
		return []diagnostic.Diagnostic{egressPopFilterUnexpected(reversePathLoKey, loValue)}
	}
	if max(allMode, loMode) == reversePathStrict {
		return []diagnostic.Diagnostic{egressPopFiltered(allValue, loValue)}
	}
	return nil
}

// egressPopFiltered is the finding for strict filtering in force on lo.
func egressPopFiltered(allValue, loValue string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("Linux drops every IPv4 packet whose MPLS label this router removes as the last router of a label path, " +
		"because strict reverse path filtering is on for lo: the packet comes back in through lo, " +
		"and the route to its source is never through lo. ").
		Str(reversePathAllKey).Str(" is ").Str(allValue).Str(", ").
		Str(reversePathLoKey).Str(" is ").Str(loValue).
		Str(", and Linux uses the higher. A label path that does not end on this router loses nothing")
	return diagnostic.Diagnostic{
		Code:     codeDoctorMPLSEgressPopFiltered,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      egressPopFilterFix,
	}
}

// egressPopFilterUnreadable is the finding for a key the check could not read.
// A kernel with IPv4 holds both keys, so an absent one means procfs is not
// mounted; any other error is a read the host refused.
func egressPopFilterUnreadable(key string, err error) diagnostic.Diagnostic {
	fix := "sudo ze doctor"
	if errors.Is(err, fs.ErrNotExist) {
		fix = "sudo mount -t proc proc /proc"
	}
	var tb textbuf.Buffer
	tb.Str(egressPopFilterUnsure).Str(key).Str(" could not be read: ").Err(err)
	return diagnostic.Diagnostic{
		Code:     codeDoctorMPLSEgressPopFilterUnknown,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}
}

// egressPopFilterUnexpected is the finding for a value outside 0, 1 and 2. Its
// fix writes the key that holds the value, because a write of the other key
// leaves this one with no meaning.
func egressPopFilterUnexpected(key, value string) diagnostic.Diagnostic {
	var message, fix textbuf.Buffer
	message.Str(egressPopFilterUnsure).Str(key).Str(" holds ").Quoted(value).Str(", not 0, 1 or 2")
	fix.Str("sysctl -w ").Str(key).Str("=2")
	return diagnostic.Diagnostic{
		Code:     codeDoctorMPLSEgressPopFilterUnknown,
		Severity: diagnostic.SeverityWarning,
		Message:  message.String(),
		Fix:      fix.String(),
	}
}

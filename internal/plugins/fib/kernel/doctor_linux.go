//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the readiness check this plugin owns
// Related: register_linux.go -- the init() that installs the registration below
// Related: kernelcap_linux.go -- the kernel capability this plugin enrolls beside it
// Related: nexthop_linux.go -- the multipath routes the kernel programs without nexthop objects
//
// The check lived in internal/component/doctor and the runner reached it by
// writing its name out. This plugin is the one that programs ECMP routes into
// the kernel, so the kernel's nexthop-object support is its question
// (ai/patterns/registration.md, "Doctor Check Registry"): it is owned here now
// and dropping this plugin drops its check with it. A VPP backend does its own
// forwarding and never reaches this registration.
//
// It is a plain doctor check rather than an enrolled capability, because a kernel
// without nexthop objects still installs every route with one next hop. The
// answer is a warning about the routes with several, never a refusal to start.

package fibkernel

import (
	"errors"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// askKernelNexthops dumps the nexthop objects of the kernel (RTM_GETNEXTHOP). It is
// a variable so a test answers for the kernel.
var askKernelNexthops = func() error {
	// The zero value opens a socket for the request and closes it.
	_, err := (&rawNexthopNetlinkOps{}).DumpNexthops()
	return err
}

// kernelNexthopDoctorCheck is the registration register_linux.go installs.
//
// Order 170 reproduces the sequence the doctor runner printed before the check
// moved onto the registry: it ran before the runner's registry dispatch, after
// the nftables check (160, internal/plugins/firewall/nft) and before the TLS
// checks that followed it.
var kernelNexthopDoctorCheck = diagnostic.DoctorCheck{
	Name:         "kernel-nexthop",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        170,
	Component:    pluginName,
	Dependencies: []string{kernelPlaneName},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeKernelNexthop},
	Check:        checkKernelNexthop,
}

// checkKernelNexthop warns when the kernel answers that it has no nexthop
// objects. Linux names no file for them, so the check asks the question the plugin
// itself asks: a kernel without them (before Linux 5.3) knows no RTM_GETNEXTHOP,
// and rtnetlink_rcv_msg (net/core/rtnetlink.c) answers EOPNOTSUPP. Any other
// failure says nothing about the kernel, so it reads as a question not answered.
//
// It reads no config: the plugin programs routes on every configuration it runs
// under, so the kernel question is asked whenever the plugin is present.
func checkKernelNexthop(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	err := askKernelNexthops()
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		return []diagnostic.Diagnostic{{
			Code:     codeKernelNexthop,
			Severity: diagnostic.SeverityWarning,
			Message:  "this kernel has no nexthop objects, so Ze cannot install a route with several next hops (ECMP) in it",
			Fix:      "run Ze on Linux 5.3 or later",
		}}
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeKernelNexthop,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("could not check whether the kernel has nexthop objects: ").Err(err).String(),
		Fix:      "ze doctor",
	}}
}

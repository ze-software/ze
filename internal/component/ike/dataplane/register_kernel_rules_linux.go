// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Rules that no IPsec of this ze uses"
// Related: kernel_rules_linux.go -- the check
// Related: register_vpp_leftovers.go -- the same check for VPP

//go:build linux

package dataplane

import "github.com/ze-software/ze/internal/core/diagnostic"

// The check is here and not with those of the engine, which does not run when nobody
// configures IPsec. It runs before the configuration is read, and not with the runtime checks:
// those run in the daemon alone, and the host that needs this one has no daemon.
func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "ipsec-old-kernel-rules",
		Phase:        diagnostic.DoctorPhasePreConfig,
		Order:        90,
		Component:    "ike",
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Dependencies: []string{"kernel"},
		Codes:        []string{codeDoctorIPsecOldRulesKept},
		Check: func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return checkOldKernelRules(ctx.DaemonConfig)
		},
	}); err != nil {
		panic("BUG: dataplane: doctor check registration for the old IPsec rules of the kernel refused: " + err.Error())
	}
}

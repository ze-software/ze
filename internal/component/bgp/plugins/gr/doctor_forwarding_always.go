// Design: docs/architecture/doctor-and-health-checks.md -- bgp-gr-forwarding-state-always
// Related: gr_forwarding_always.go -- forwardingClaims, the peers that have the setting
// Related: doctor.go -- the description of the code, and activeConfig
// Related: register.go -- the DoctorChecks entry that installs checkForwardingAlways

package gr

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// codeDoctorBGPGRForwardingAlways fires when forwarding-state-always names a
// family whose routes a FIB writer of this router declares that it programs.
const codeDoctorBGPGRForwardingAlways = "doctor-bgp-gr-forwarding-state-always"

// The leaf-list rib > fib-withhold (ze-rib-conf.yang) keeps the routes of each
// protocol it names out of every FIB writer.
const (
	ribRoot          = "rib"
	ribWithholdLeaf  = "fib-withhold"
	withheldProtocol = "bgp"
)

// checkForwardingAlways warns when a peer has forwarding-state-always for a family
// that a FIB writer of this configuration programs: the router then forwards, and
// RFC 9494 Section 5 wants the bit set "scrupulously" there. A writer declares the
// families it programs in its registration (ForwardingStateFamilies), also when it
// keeps none of them over a restart. One that declares none gives no warning.
func checkForwardingAlways(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return forwardingAlwaysFinding("bgp-gr: could not read forwarding-state-always because the doctor runner passed an unexpected config tree type.", grDoctorFix)
	}
	if tree == nil {
		return nil
	}
	active, err := activeConfig(tree)
	if err != nil {
		return forwardingAlwaysFinding("bgp-gr: could not read forwarding-state-always because the configuration schema could not be read: "+err.Error(), grDoctorFix)
	}
	var claims []forwardingClaim
	for _, block := range config.BGPBlocks(active) {
		if block.Tree != nil {
			claims = append(claims, forwardingClaims(block.Instance, block.Tree.ToPluginMap())...)
		}
	}
	if len(claims) == 0 {
		return nil
	}
	if withholdsBGP(active) {
		return nil // Ze forwards by none of the routes of BGP
	}
	writers, err := config.FIBWritersThatWillRun(active)
	if err != nil {
		return forwardingAlwaysFinding("bgp-gr: could not tell whether this router forwards for the families under forwarding-state-always, because the FIB writer is not known: "+err.Error(), grDoctorFix)
	}
	return judgeForwardingAlways(claims, writers)
}

func withholdsBGP(tree *config.Tree) bool {
	rib := tree.GetContainer(ribRoot)
	// refuse-by-default: guards checkForwardingAlways -- no rib block withholds nothing, so the check goes on to the writers
	if rib == nil {
		return false
	}
	return slices.Contains(configvalue.LeafList(rib.ToPluginMap()[ribWithholdLeaf]), withheldProtocol)
}

// judgeForwardingAlways answers one finding for every claim about a family whose
// routes go to a table that one of writers declares, and none when there is no such
// claim.
func judgeForwardingAlways(claims []forwardingClaim, writers []string) []rpc.DoctorCheckDiagnostic {
	var claimed, removals, programs []string
	for i := range claims {
		claim := &claims[i]
		for _, name := range claim.always {
			fam, known := family.LookupFamily(name)
			if !known {
				continue // no writer declares a family that this process does not know
			}
			// Labeled unicast goes to the forwarding table of unicast.
			tableFamily, _ := ribevents.LocRIBTarget(fam)
			declaring := registry.WritersDeclaringFamily(writers, tableFamily)
			if len(declaring) == 0 {
				continue
			}
			claimed = append(claimed, instanceErrorPrefix(claim.instance)+claim.who()+" "+name)
			programs = append(programs, declaring...)
			// The members of a group share one block, and so one command.
			if removal := claim.removal(name); !slices.Contains(removals, removal) {
				removals = append(removals, removal)
			}
		}
	}
	if len(claimed) == 0 {
		return nil
	}
	slices.Sort(programs)
	// A command to paste stands on a line of its own, with nothing after it.
	var tb textbuf.Buffer
	tb.Str("bgp-gr: graceful-restart ").Str(forwardingAlwaysLeaf).Str(" is set (").Join(claimed, "; ").
		Str("), and ").Join(slices.Compact(programs), ", ").
		Str(" writes routes of that address family to a forwarding table. ").
		Str("After a reboot or a crash, these peers can send traffic to routes this router no longer has.\n").
		Str("If the router forwards traffic for the family, run in the configuration editor:\n").Join(removals, "\n").
		Str("\nIf it forwards nothing, and needs no route of Ze in that table: write fib { dummy { } } in place of every other fib block").
		Str("\nIf it forwards nothing for BGP, and needs other routes in that table: write rib { fib-withhold [ bgp ] }")
	// Which of the three is right depends on the router, so the fix is the command
	// that explains them.
	return forwardingAlwaysFinding(tb.String(), exampleShowDiagPrefix+codeDoctorBGPGRForwardingAlways)
}

func forwardingAlwaysFinding(message, fix string) []rpc.DoctorCheckDiagnostic {
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBGPGRForwardingAlways,
		Severity: string(diagnostic.SeverityWarning),
		Message:  message,
		Fix:      fix,
	}}
}

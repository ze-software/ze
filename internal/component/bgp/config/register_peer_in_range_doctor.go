// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Overview: resolve_left_out.go -- peersInRangesOf, the walk this doctor check shares with startup and commit
// Related: register_name_collision_doctor.go -- the check for the other claim two entries cannot share

package bgpconfig

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// CodeDoctorBGPPeerInDynamicRange identifies a single BGP peer whose address is
// inside the range of a dynamic group. Commit, reload and `ze config validate`
// refuse it, and `ze start` stops with the same refusal.
const CodeDoctorBGPPeerInDynamicRange = "doctor-bgp-peer-in-dynamic-range"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPPeerInDynamicRange,
		Title: "BGP peer inside the range of a dynamic group",
		Description: "The address of a single BGP peer is inside the range of a dynamic group. An address belongs to the peer or to the group, never to both: the group would otherwise admit the neighbor without the peer's own password and filters. " +
			"Commit, reload, and `ze config validate` refuse the configuration, and `ze start` stops with the refusal. " +
			"Delete the peer, or write the group's range without its address, and commit.",
		Examples: []string{
			exampleDoctorJSON,
			"ze config validate",
			"ze show diagnostic " + CodeDoctorBGPPeerInDynamicRange,
		},
	}); err != nil {
		doctorRegistrationFailed("peer-in-dynamic-range code", err)
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPPeerInDynamicRange}); err != nil {
		doctorRegistrationFailed("peer-in-dynamic-range event code", err)
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "bgp-peer-in-dynamic-range",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        113,
		Component:    doctorComponentBGP,
		Dependencies: []string{doctorDependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorBGPPeerInDynamicRange},
		Check:        doctorCheckBGPPeerInDynamicRange,
	}); err != nil {
		doctorRegistrationFailed("bgp-peer-in-dynamic-range", err)
	}
}

// doctorCheckBGPPeerInDynamicRange reports every single peer whose address is
// inside a dynamic group's range in the active configuration tree.
func doctorCheckBGPPeerInDynamicRange(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	cloned := tree.Clone()
	if schema, err := config.YANGSchema(); err == nil {
		config.PruneInactive(cloned, schema)
	}
	var diags []diagnostic.Diagnostic
	for _, p := range peersInRangesOf(cloned) {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     CodeDoctorBGPPeerInDynamicRange,
			Severity: diagnostic.SeverityError,
			Message:  p.Problem() + ", so `ze start` refuses the configuration. " + p.Why(),
			Fix:      p.Fix(),
		})
	}
	return diags
}

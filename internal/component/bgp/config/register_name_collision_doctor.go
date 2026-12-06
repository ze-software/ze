// Design: docs/architecture/core-design.md -- 2026-12-01 BGP peer failure ruling and commit retry
// Overview: resolve.go -- peerGroupNameCollisions, the walk this doctor check shares with startup and commit
// Related: doctor_checks.go -- bgpDoctorChecks and doctorTree

package bgpconfig

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// CodeDoctorBGPPeerGroupNameCollision identifies a BGP peer and group that
// share the same name. Commit, reload, and `ze config validate` refuse the
// collision; at `ze start`, only the colliding peer and colliding dynamic group
// remain unstarted while Ze stays in service.
const CodeDoctorBGPPeerGroupNameCollision = "doctor-bgp-peer-group-name-collision"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPPeerGroupNameCollision,
		Title: "BGP peer and group share the same name",
		Description: "A BGP peer and a BGP group carry the same name. Per-peer plugin indices key both peers and group templates in one lookup namespace, so a peer and group cannot share a name. " +
			"At daemon start, only the colliding peer and colliding dynamic group remain unstarted while Ze stays in service; commit, reload, and `ze config validate` refuse the collision. " +
			"Rename either the peer or the group and commit; Ze starts the corrected neighbor without restarting established peers.",
		Examples: []string{
			exampleDoctorJSON,
			"ze config validate",
			"ze show diagnostic " + CodeDoctorBGPPeerGroupNameCollision,
		},
	}); err != nil {
		doctorRegistrationFailed("peer-group-name-collision code", err)
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPPeerGroupNameCollision}); err != nil {
		doctorRegistrationFailed("peer-group-name-collision event code", err)
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "bgp-peer-group-name-collision",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        111,
		Component:    doctorComponentBGP,
		Dependencies: []string{doctorDependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorBGPPeerGroupNameCollision},
		Check:        doctorCheckBGPPeerGroupNameCollision,
	}); err != nil {
		doctorRegistrationFailed("bgp-peer-group-name-collision", err)
	}
}

// doctorCheckBGPPeerGroupNameCollision reports every BGP peer whose name
// collides with a BGP group name in the active configuration tree.
func doctorCheckBGPPeerGroupNameCollision(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	if tree.GetContainer("bgp") == nil {
		return nil
	}
	cloned := tree.Clone()
	if schema, err := config.YANGSchema(); err == nil {
		config.PruneInactive(cloned, schema)
	}
	collisions := peerGroupNameCollisions(cloned)
	if len(collisions) == 0 {
		return nil
	}
	diags := make([]diagnostic.Diagnostic, 0, len(collisions))
	for _, c := range collisions {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     CodeDoctorBGPPeerGroupNameCollision,
			Severity: diagnostic.SeverityError,
			Message:  c.doctorMessage(),
			Fix:      c.fix(),
		})
	}
	return diags
}

// Design: docs/architecture/config/yang-config-design.md -- bus participant schema grafts.

package yangglue

import (
	"slices"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/bgp/busparticipant"
)

// BuiltinBusParticipantTargets returns the normalized participant paths whose
// owner modules are in the build's YANG source set.
func BuiltinBusParticipantTargets(hasModule func(string) bool) []string {
	var targets []string
	for _, declaration := range append(busparticipant.Peers(), busparticipant.RouteServer()...) {
		if hasModule(declaration.Module) {
			targets = append(targets, configyang.NormalizeBusParticipantTarget(declaration.SchemaPath))
		}
	}
	slices.Sort(targets)
	return slices.Compact(targets)
}

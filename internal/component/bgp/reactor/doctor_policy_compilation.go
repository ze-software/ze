// Design: docs/architecture/doctor-and-health-checks.md -- effective policy attachments in the BGP runtime snapshot.
// Related: reactor_dynamic.go -- resolveDynamicPolicy installs a fail-closed library on compilation failure.

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// policyCompilationFindings reads the installed policies and group templates from
// the same settings generation. An unresolved template waits for the first OPEN.
func (p *Peer) policyCompilationFindings(settings *PeerSettings, importTemplate, exportTemplate filterapi.Policy, rows []diagnostic.Diagnostic) []diagnostic.Diagnostic {
	attachments := [...]struct {
		direction        string
		policy, template filterapi.Policy
	}{
		{directionImport, settings.ImportPolicy, importTemplate},
		{directionExport, settings.ExportPolicy, exportTemplate},
	}
	for i := range attachments {
		attachment := &attachments[i]
		policy := attachment.policy
		if policy.Templated() {
			continue
		}
		failed := policy.FailedMember()
		if failed == "" {
			if policy.Library() != nil {
				continue
			}
			if !hasActiveFilter(policy, attachment.direction) {
				continue
			}
		}
		for i, ref := range policy.Filters() {
			if ref.Inactive {
				continue
			}
			if attachment.direction == directionImport && policy.InProcess(i) {
				continue
			}
			if failed != "" && failed != ref.Name {
				continue
			}
			source := ref.Name
			if settings.IsDynamic {
				template := attachment.template.Filters()
				for j, resolved := range resolveFilterVars(template, settings.LocalAS, settings.PeerAS, p.addrString) {
					if resolved.Name == ref.Name {
						source = template[j].Name
						break
					}
				}
			}
			rows = append(rows, liveDiagnostic(codeDoctorBGPFilterNotCompiled, diagnostic.SeverityError,
				"BGP peer "+p.addrString+" could not compile its "+attachment.direction+" filter "+ref.Name+".",
				"delete "+peerListenOwner(settings)+" filter "+attachment.direction+" filters "+source))
		}
	}
	return rows
}

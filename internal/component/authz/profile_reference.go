// Design: docs/architecture/aaa-tacacs.md -- authorization profile reference source
// Design: docs/architecture/core-design.md -- built-in authorization profile decision
// Related: authz.go -- builtinProfiles, the names the source adds to the configured ones
// Related: register.go -- registers profileReference as the authz-profile source

package authz

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// ProfileReferenceSource names the ze:reference source every leaf that names an
// authorization profile declares: a local user's profile, a TACACS+ privilege
// level's profile and the RADIUS default-profile. The modules that declare
// those leaves name this source, never the profile list, because a leafref can
// only reach the profiles the configuration defines and not the built-in ones.
const ProfileReferenceSource = "authz-profile"

// The config path of the profile list in the data tree Tree.ToPluginMap lowers.
const (
	profileSection   = "system"
	profileContainer = "authorization"
	profileList      = "profile"
)

// profileReference answers the profile names a reference may hold: every
// profile the configuration defines under system authorization, and every
// built-in profile, defined or not. Safe for concurrent use: it reads root
// and never writes it.
func profileReference(root map[string]any, _ []string) yang.ReferenceAnswer {
	system, _ := root[profileSection].(map[string]any)            // no system section: no profile is defined
	authorization, _ := system[profileContainer].(map[string]any) // no authorization block: no profile is defined
	profiles, _ := authorization[profileList].(map[string]any)    // no profile list: no profile is defined
	names := builtinProfileNames()
	for name, raw := range profiles {
		if _, isEntry := raw.(map[string]any); !isEntry {
			continue // not a list entry, so it defines no profile
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return yang.ReferenceAnswer{Names: slices.Compact(names)}
}

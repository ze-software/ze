// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: loader_extract.go -- environment service and bus hub extractors consuming SourceAccessMembers

package config

import "github.com/ze-software/ze/internal/core/policygroup"

const (
	sourceAccessAllowLeaf = "allow-from"
	sourceAccessDenyLeaf  = "deny-from"
)

// SourceAccessMembers reads one service source-access leaf-list ("allow-from"
// or "deny-from") from container t. Returns nil when t is nil, the leaf is
// absent, or every stored member is deactivated; returns a non-nil empty slice
// when the leaf was written empty (KeepEmptyList) so sourceaccess.Build
// refuses it; and returns the active members in written order otherwise.
func SourceAccessMembers(t *Tree, leaf string) []string {
	// Nil marks an absent list; a written empty list stays non-nil so callers
	// can distinguish unrestricted (absent) from invalid (written empty).
	if t == nil {
		return nil
	}
	if t.IsLeafInactive(leaf) {
		return nil
	}
	if members := t.GetSlice(leaf); members != nil {
		return members
	}
	if len(t.GetMultiValuesState(leaf)) > 0 {
		// Every stored member is deactivated: treat as absent, matching Tree.ToMap.
		return nil
	}
	if v, ok := t.Get(leaf); ok {
		return []string{v}
	}
	return nil
}

// PolicyLookup returns a policygroup.Lookup over tree's policy section. An
// absent policy container yields an empty delivered section (never missing
// delivery) so unknown @name references report unknown-group errors.
func PolicyLookup(tree *Tree) policygroup.Lookup {
	if tree == nil {
		return policygroup.FromSection(map[string]any{})
	}
	policy := tree.GetContainer("policy")
	if policy == nil {
		return policygroup.FromSection(map[string]any{})
	}
	section := policy.ToMap()
	if section == nil {
		section = map[string]any{}
	}
	return policygroup.FromSection(section)
}

// ExtractHubSourceAccess returns the allow-from and deny-from lists configured
// under bus hub, preserving nil for an absent list and a non-nil empty slice
// for a written empty list.
func ExtractHubSourceAccess(tree *Tree) (allow, deny []string) {
	if tree == nil {
		return nil, nil
	}
	busContainer := tree.GetContainer("bus")
	if busContainer == nil {
		return nil, nil
	}
	hubContainer := busContainer.GetContainer("hub")
	if hubContainer == nil {
		return nil, nil
	}
	return SourceAccessMembers(hubContainer, sourceAccessAllowLeaf), SourceAccessMembers(hubContainer, sourceAccessDenyLeaf)
}

// ExtractPrometheusSourceAccess returns the allow-from and deny-from lists
// configured under telemetry prometheus regardless of whether enabled is set.
func ExtractPrometheusSourceAccess(tree *Tree) (allow, deny []string) {
	if tree == nil {
		return nil, nil
	}
	telemetry := tree.GetContainer("telemetry")
	if telemetry == nil {
		return nil, nil
	}
	prom := telemetry.GetContainer("prometheus")
	if prom == nil {
		return nil, nil
	}
	return SourceAccessMembers(prom, sourceAccessAllowLeaf), SourceAccessMembers(prom, sourceAccessDenyLeaf)
}

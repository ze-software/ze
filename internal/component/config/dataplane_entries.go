// Design: docs/architecture/core-design.md -- data-plane compatibility decisions
// Related: dataplane_verdict.go -- evaluateDataPlaneEntries expands each declared path with these functions
// Related: backend_gate.go -- walkBackendFeaturesTree dispatches the entries of a list with them
// Related: tree.go -- splitTreePath and parseTreePathSegment read the "list[key]" form written here

package config

import (
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// crossesList reports whether a declared path names the entries of a list
// ("network/instance/*/static"). A lone "*" is every root and no list.
func crossesList(declared string) bool {
	path := strings.TrimPrefix(declared, PathSep)
	if path == wildcardRoot {
		return false
	}
	return slices.Contains(SplitPath(path), registry.AnyEntry)
}

// namesEntry reports whether path holds a list entry ("instance[red]").
func namesEntry(path string) bool {
	return strings.Contains(path, "[")
}

// listEntryPath answers the path of one entry of the list at listPath, in the
// form Tree.RemovePath reads.
func listEntryPath(listPath, key string) string {
	return listPath + "[" + key + "]"
}

// declaredPathEntries answers where a declared path that crosses a list stands
// in tree: one path for each active entry that holds the rest of it, such as
// "network/instance[red]/static", in key order.
func declaredPathEntries(tree *Tree, declared string) []string {
	return appendPathEntries(nil, tree, "", SplitPath(strings.TrimPrefix(declared, PathSep)))
}

// appendPathEntries walks segments below cur, whose own path is prefix. Its
// recursion is bounded by the number of declared segments.
func appendPathEntries(out []string, cur *Tree, prefix string, segments []string) []string {
	if len(segments) == 0 {
		return append(out, prefix)
	}
	name, rest := segments[0], segments[1:]
	path := AppendPath(prefix, name)
	if len(rest) > 0 && rest[0] == registry.AnyEntry {
		entries := cur.GetList(name)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			entry := entries[key]
			if entry == nil {
				continue
			}
			if entry.IsInactive() {
				continue
			}
			out = appendPathEntries(out, entry, listEntryPath(path, key), rest[1:])
		}
		return out
	}
	child := cur.GetContainer(name)
	if child == nil {
		// A path can end at a list, as in CollectContainerPaths.
		if len(rest) == 0 && len(cur.GetList(name)) > 0 {
			out = append(out, path)
		}
		return out
	}
	if child.IsInactive() {
		return out
	}
	return appendPathEntries(out, child, path, rest)
}

// expandDeclaredRoots replaces each root that crosses a list by the paths it
// has in tree, and adds these paths to presentPaths. A root that crosses no
// list stays as it is, and one that no entry holds goes away, so a config with
// no such entry is judged on its plain roots alone.
func expandDeclaredRoots(tree *Tree, roots []string, presentPaths map[string]bool) []string {
	if !slices.ContainsFunc(roots, crossesList) {
		return roots
	}
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		if !crossesList(root) {
			out = append(out, root)
			continue
		}
		for _, path := range declaredPathEntries(tree, root) {
			presentPaths[path] = true
			out = append(out, path)
		}
	}
	return out
}

// expandDeclaredEntries gives every registration and selector the concrete
// paths of the list entries its roots stand in, and answers the secondary
// selectors: one for each entry when the selector leaf itself crosses a list.
// regs and the selectors MUST be the detached copies of the registry, because
// their roots are rewritten.
func expandDeclaredEntries(
	tree *Tree,
	regs []*registry.Registration,
	primary *registeredSelector,
	secondaries []*registeredSelector,
	presentPaths map[string]bool,
) []*registeredSelector {
	for _, reg := range regs {
		reg.ConfigRoots = expandDeclaredRoots(tree, reg.ConfigRoots, presentPaths)
	}
	primary.sel.Roots = expandDeclaredRoots(tree, primary.sel.Roots, presentPaths)
	out := make([]*registeredSelector, 0, len(secondaries))
	for _, sec := range secondaries {
		sec.sel.Roots = expandDeclaredRoots(tree, sec.sel.Roots, presentPaths)
		if !crossesList(sec.sel.LeafPath) {
			out = append(out, sec)
			continue
		}
		out = append(out, selectorOfEachEntry(tree, sec)...)
	}
	return out
}

// selectorOfEachEntry answers one selector for each entry of the list that the
// leaf of sec crosses, because each entry chooses its own backend. The selector
// of an entry governs the roots that stand in it and the roots outside any list.
func selectorOfEachEntry(tree *Tree, sec *registeredSelector) []*registeredSelector {
	const step = PathSep + registry.AnyEntry
	leafPath := strings.TrimPrefix(sec.sel.LeafPath, PathSep)
	end := strings.LastIndex(leafPath, step) + len(step)
	entries := declaredPathEntries(tree, leafPath[:end])
	out := make([]*registeredSelector, 0, len(entries))
	for _, entry := range entries {
		decl := *sec.sel
		decl.LeafPath = entry + leafPath[end:]
		decl.Roots = nil
		for _, root := range sec.sel.Roots {
			if namesEntry(root) && !pathUnderRoot(root, entry) {
				continue
			}
			decl.Roots = append(decl.Roots, root)
		}
		out = append(out, &registeredSelector{
			reg:     sec.reg,
			sel:     &decl,
			display: configPathCommand(decl.LeafPath),
			label:   decl.LeafPath,
			entry:   entry,
		})
	}
	return out
}

// selectorProducers answers the features that follow sec. For the selector of
// one list entry it answers those that stand in this entry, so a feature of
// `red` is not judged by the backend of `blue`. A feature that stands in no
// entry at all belongs to none of them, and each selector judges it rather than
// no selector.
func selectorProducers(sec *registeredSelector, producersBySelector map[string][]activeFeatureMatch) []activeFeatureMatch {
	matches := producersBySelector[sec.reg.Name]
	if sec.entry == "" {
		return matches
	}
	out := make([]activeFeatureMatch, 0, len(matches))
	for i := range matches {
		match := matches[i]
		if len(match.entries) > 0 {
			match.entries = slices.DeleteFunc(slices.Clone(match.entries), func(path string) bool {
				return !pathUnderRoot(path, sec.entry)
			})
			if len(match.entries) == 0 {
				continue
			}
			match.configPath = placesLabel("", match.entries)
		}
		out = append(out, match)
	}
	return out
}

// presentRootPlaces answers where roots stand: the first present root outside
// every list, and each present root inside a list entry.
func presentRootPlaces(roots []string, presentPaths map[string]bool) (plain string, entries []string) {
	for _, root := range roots {
		clean := strings.TrimPrefix(root, PathSep)
		if !presentPaths[clean] {
			continue
		}
		if namesEntry(clean) {
			entries = append(entries, clean)
			continue
		}
		if plain == "" {
			plain = clean
		}
	}
	return plain, entries
}

// presentRootsLabel names every place where roots stand, for a refusal. It
// reports false when none is present.
func presentRootsLabel(roots []string, presentPaths map[string]bool) (string, bool) {
	plain, entries := presentRootPlaces(roots, presentPaths)
	label := placesLabel(configPathDisplay(plain), entries)
	return label, label != ""
}

// placesLabel names one feature by every place where it stands, so it is
// reported once: "vpn ipsec (also at network/instance[red]/vpn/ipsec)". display
// is the place outside every list, and is empty when there is none.
func placesLabel(display string, entries []string) string {
	if len(entries) == 0 {
		return display
	}
	if display == "" {
		display, entries = entries[0], entries[1:]
	}
	if len(entries) == 0 {
		return display
	}
	var tb textbuf.Buffer
	return tb.Str(display).Str(" (also at ").Str(textbuf.Join(entries, ", ")).Byte(')').String()
}

// configPathCommand formats a path as a command writes it, a list entry
// included: "network/instance[red]/static" becomes "network instance red static".
func configPathCommand(path string) string {
	if !namesEntry(path) {
		return configPathDisplay(path)
	}
	var words []string
	for _, segment := range splitTreePath(strings.TrimPrefix(path, PathSep)) {
		name, key, isEntry, ok := parseTreePathSegment(segment)
		if !ok {
			return configPathDisplay(path)
		}
		words = append(words, name)
		if isEntry {
			words = append(words, key)
		}
	}
	return textbuf.Join(words, " ")
}

// declaredSegments answers path in the form a ConfigNeed declares: the names of
// its nodes, with registry.AnyEntry after a list whose entry path names.
func declaredSegments(path string) []string {
	clean := strings.TrimPrefix(path, PathSep)
	if !namesEntry(clean) {
		return SplitPath(clean)
	}
	var segments []string
	for _, segment := range splitTreePath(clean) {
		name, _, isEntry, _ := parseTreePathSegment(segment)
		segments = append(segments, name)
		if isEntry {
			segments = append(segments, registry.AnyEntry)
		}
	}
	return segments
}

// schemaPath answers path with no list entry in it, which is how Schema.Lookup
// addresses a node below a list.
func schemaPath(path string) string {
	if !namesEntry(path) {
		return path
	}
	names := slices.DeleteFunc(declaredSegments(path), func(segment string) bool {
		return segment == registry.AnyEntry
	})
	return textbuf.Join(names, PathSep)
}

// nestedPrefixes answers every path above root that the ze:backend walk has to
// descend through to reach it: each ancestor and, for an entry of a list, the
// list itself.
func nestedPrefixes(root string) []string {
	var prefixes []string
	prefix := ""
	segments := splitTreePath(root)
	for i, segment := range segments {
		name, _, isEntry, ok := parseTreePathSegment(segment)
		if !ok {
			return prefixes
		}
		if isEntry {
			prefixes = append(prefixes, AppendPath(prefix, name))
		}
		prefix = AppendPath(prefix, segment)
		if i < len(segments)-1 {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

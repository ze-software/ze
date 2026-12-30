// Design: docs/architecture/config/yang-config-design.md -- start-time data-plane exclusion during config loading
// Design: docs/architecture/core-design.md -- a data-plane-mismatched feature stays off at daemon start and is reported under doctor-dataplane-mismatch
// Related: dataplane_verdict.go -- evaluateDataPlaneEntries shared with strict commit/reload/validate refusal
// Related: loader.go -- LoadConfigForStart calling excludeDataPlaneMismatches

package config

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// ExcludedDataPlane records one data-plane-mismatched feature that
// LoadConfigForStart left off in memory so the daemon starts on its active
// data plane and reports the mismatch under doctor-dataplane-mismatch.
type ExcludedDataPlane struct {
	Problem string
	Why     string
	Fix     string
}

// excludeDataPlaneMismatches evaluates data-plane compatibility for daemon
// startup (LoadConfigForStart). Hard refusals — unreadable or unknown/retired
// backend selectors, fib dummy conflicts, empty-backend host verdicts, and any
// mismatch whose exclusion would leave out a plugin that holds the boot
// (registry.Registration.HoldsBoot) or prune a node under its config roots —
// still return the exact strict refusal error. Every excludable mismatch
// disables the mismatched feature in memory (pruning its tree roots/nodes,
// applying declarative disable paths/leaves, and stripping its bus endpoint
// and CLI plugin selector) and re-evaluates the verdict; if any finding
// survives, it fails closed by returning the original refusal error so a
// mismatched feature is never programmed.
func excludeDataPlaneMismatches(
	tree *Tree,
	schema *Schema,
	cliPlugins []string,
) (filteredCLI []string, selection []plugin.PluginConfig, excluded []ExcludedDataPlane, err error) {
	combinedCLI := mergeCommandLinePluginLists(CommandLinePlugins(), cliPlugins)
	selection, err = pluginSelectionWithCLI(tree, combinedCLI)
	if err != nil {
		return nil, nil, nil, err
	}

	entries := evaluateDataPlaneEntries(tree, schema, selection)
	if len(entries) == 0 {
		return cliPlugins, selection, nil, nil
	}

	originalErr := findingsToError(verdictFindings(entries))
	holders := bootHolders()
	for i := range entries {
		if entries[i].hardRefusal {
			return nil, nil, nil, originalErr
		}
		if leavesOutBootHolder(tree, &entries[i], holders) {
			return nil, nil, nil, originalErr
		}
	}

	filteredCLI = slices.Clone(cliPlugins)
	filteredCombined := slices.Clone(combinedCLI)
	excluded = make([]ExcludedDataPlane, 0, len(entries))
	for i := range entries {
		applyDataPlaneExclusion(tree, selection, &filteredCLI, &filteredCombined, &entries[i])
		excluded = append(excluded, ExcludedDataPlane{
			Problem: entries[i].finding.problem,
			Why:     entries[i].finding.why,
			Fix:     entries[i].finding.fix,
		})
	}

	selection, selErr := pluginSelectionWithCLI(tree, filteredCombined)
	if selErr != nil {
		return nil, nil, nil, originalErr
	}
	if remaining := evaluateDataPlaneEntries(tree, schema, selection); len(remaining) > 0 {
		return nil, nil, nil, originalErr
	}
	return filteredCLI, selection, excluded, nil
}

// bootHolder is a boot-holding declaration: either a full HoldsBoot plugin
// registration (with its plugin name and ConfigRoots) or narrow BootHoldRoots
// (with an empty name so only paths under those roots are protected and sibling
// subtrees remain prunable).
type bootHolder struct {
	name  string
	roots []string
}

// bootHolders answers every HoldsBoot registration and every BootHoldRoots
// declaration, read from the registry so no list here names a plugin.
func bootHolders() []bootHolder {
	var holders []bootHolder
	for _, reg := range registry.AllWithoutYANG() {
		if reg.HoldsBoot {
			holders = append(holders, bootHolder{name: reg.Name, roots: reg.ConfigRoots})
		}
		if len(reg.BootHoldRoots) > 0 {
			holders = append(holders, bootHolder{roots: reg.BootHoldRoots})
		}
	}
	return holders
}

// leavesOutBootHolder answers whether applying entry at start would strip a
// plugin that holds the boot, or remove, disable or rewrite a node under one
// of its boot-holding config roots: ze would then start without all of that
// configuration, which an essential service never does
// (plan/records/ruling-essential-services-hold-boot.md).
func leavesOutBootHolder(tree *Tree, entry *dataPlaneVerdictEntry, holders []bootHolder) bool {
	for _, holder := range holders {
		if holder.name != "" && entry.stripPlugin == holder.name {
			return true
		}
		for _, root := range holder.roots {
			if entryTouchesRoot(tree, entry, root) {
				return true
			}
		}
	}
	return false
}

// entryTouchesRoot answers whether any path entry would remove, disable or
// rewrite lies at or under root.
func entryTouchesRoot(tree *Tree, entry *dataPlaneVerdictEntry, root string) bool {
	for _, path := range entry.removeRoots {
		if pathUnderRoot(path, root) {
			return true
		}
	}
	if entry.removePath != "" {
		if pathUnderRoot(entry.removePath, root) {
			return true
		}
	}
	for _, path := range entry.disablePaths {
		if strings.Contains(path, "[*]") && tree != nil && !tree.hasWildcardPath(path) {
			continue
		}
		if pathUnderRoot(path, root) {
			return true
		}
	}
	for path := range entry.disableLeaves {
		if pathUnderRoot(path, root) {
			return true
		}
	}
	return false
}

// pathUnderRoot answers whether the slash-separated config path names root
// itself or a node inside it: a child (`root/...`) or a list entry
// (`root[key]...`). A leading separator on either side is ignored, since
// selector leaf paths carry one and config roots do not.
func pathUnderRoot(path, root string) bool {
	path = strings.TrimPrefix(path, PathSep)
	root = strings.TrimPrefix(root, PathSep)
	rest, found := strings.CutPrefix(path, root)
	if !found {
		return false
	}
	if rest == "" {
		return true
	}
	if strings.HasPrefix(rest, PathSep) {
		return true
	}
	return strings.HasPrefix(rest, "[")
}

// applyDataPlaneExclusion mutates tree and the start-time CLI plugin slices to
// turn off the single mismatched feature described by entry.
func applyDataPlaneExclusion(
	tree *Tree,
	selection []plugin.PluginConfig,
	filteredCLI, filteredCombined *[]string,
	entry *dataPlaneVerdictEntry,
) {
	for _, root := range entry.removeRoots {
		tree.RemovePath(strings.TrimPrefix(root, PathSep))
	}
	if entry.removePath != "" {
		tree.RemovePath(entry.removePath)
	}
	if entry.stripPlugin != "" {
		stripPluginFromTree(tree, selection, entry.stripPlugin)
		*filteredCLI = filterCLIPlugins(*filteredCLI, entry.stripPlugin)
		*filteredCombined = filterCLIPlugins(*filteredCombined, entry.stripPlugin)
	}
	for _, path := range entry.disablePaths {
		tree.RemoveWildcardPath(path)
	}
	if len(entry.disableLeaves) > 0 {
		leafPaths := make([]string, 0, len(entry.disableLeaves))
		for leafPath := range entry.disableLeaves {
			leafPaths = append(leafPaths, leafPath)
		}
		slices.Sort(leafPaths)
		for _, leafPath := range leafPaths {
			tree.SetLeafPath(leafPath, entry.disableLeaves[leafPath])
		}
	}
}

// stripPluginFromTree removes every active `bus endpoint <key>` entry in tree
// that selects the registered plugin regName.
func stripPluginFromTree(tree *Tree, selection []plugin.PluginConfig, regName string) {
	endpoints := activeBusEndpoints(tree)
	if len(endpoints) == 0 {
		return
	}
	for i := range selection {
		pc := &selection[i]
		if !selectedPluginMatches(*pc, regName) {
			continue
		}
		if _, isEndpoint := endpoints[pc.Name]; !isEndpoint {
			continue
		}
		tree.RemovePath(busContainerName + PathSep + busListEndpoint + "[" + pc.Name + "]")
	}
}

// filterCLIPlugins returns a copy of cliPlugins without any argument that
// resolves to the registered plugin regName.
func filterCLIPlugins(cliPlugins []string, regName string) []string {
	if len(cliPlugins) == 0 {
		return nil
	}
	out := make([]string, 0, len(cliPlugins))
	for _, arg := range cliPlugins {
		resolved, err := plugin.ResolvePlugin(arg)
		if err == nil && resolved.Name == regName {
			continue
		}
		out = append(out, arg)
	}
	return out
}

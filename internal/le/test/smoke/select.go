// Design: docs/functional-tests.md -- change-set dependency-closure plugin selection
// Related: types.go -- Selection, SelectionKind, SelectOptions, DepsFunc
// Related: select_test.go -- AC-12..AC-15 selection unit tests
package testsmoke

import (
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	pluginHostPrefix  = modulePath + "/internal/component/plugin"
	daemonEntryPrefix = modulePath + "/cmd/ze"

	emptySelectionMessage = "change set reaches no plugin; 0 smoke cases selected"
	goListDepsFormat      = "{{.ImportPath}}\t{{join .Deps \" \"}}"
)

// SelectPlugins chooses which registered plugins run for a smoke invocation.
//
// Explicit `plugin <name>` arguments take top priority. SelectPlugins matches
// them strictly against entries and never treats them as filesystem paths. Full
// population inputs (`all`, published `./...`, or a widened ScopeReport) come
// next and select every plugin with the combined case (AC-14).
//
// Changes under `internal/component/plugin/...` or `cmd/ze/...` come third and
// select every plugin individually without the combined case (AC-13). Next
// comes dependency-closure intersection between changed packages and each
// plugin's `go list -deps` closure under the DUT build tags (AC-12). An empty
// intersection returns SelectionEmpty so the caller skips the DUT build and
// exits 0 (AC-15).
func SelectPlugins(ctx context.Context, root string, entries []PluginEntry, opts SelectOptions) (Selection, error) {
	if opts.All {
		if len(opts.NamedPlugins) > 0 {
			return Selection{}, opererr.New(
				"cannot combine all with explicit plugin names",
				"le test smoke all runs the full shipped population, while le test smoke run plugin <name> runs named plugins",
				"run either ./le test smoke all or ./le test smoke run plugin <name>",
			)
		}
		return Selection{
			Kind:            SelectionAll,
			Plugins:         slices.Clone(entries),
			IncludeCombined: true,
			Reason:          "all shipped plugins requested",
		}, nil
	}

	if len(opts.NamedPlugins) > 0 {
		return selectNamedPlugins(entries, opts.NamedPlugins)
	}

	scope, err := resolveChangedScope(root, opts.Scope)
	if err != nil {
		return Selection{}, err
	}

	if scope.Widened {
		reason := "published scope widened to full population"
		if strings.TrimSpace(scope.Reason) != "" {
			reason = "scope widened (" + strings.TrimSpace(scope.Reason) + ")"
		}
		return Selection{
			Kind:            SelectionFullScope,
			Plugins:         slices.Clone(entries),
			IncludeCombined: true,
			Reason:          reason,
		}, nil
	}

	changedSet := make(map[string]bool, len(scope.Packages))
	hasWildcard := false
	hostTriggerPkg := ""
	for _, rawPkg := range scope.Packages {
		imp, isAll := normalizeChangedPackage(rawPkg)
		if isAll {
			hasWildcard = true
			continue
		}
		if imp == "" {
			continue
		}
		changedSet[imp] = true
		if hostTriggerPkg == "" {
			if isPluginHostOrDaemonPackage(imp) {
				hostTriggerPkg = imp
			}
		}
	}

	if hasWildcard {
		return Selection{
			Kind:            SelectionFullScope,
			Plugins:         slices.Clone(entries),
			IncludeCombined: true,
			Reason:          "published scope covers all packages (./...)",
		}, nil
	}

	if len(changedSet) == 0 {
		return Selection{
			Kind:            SelectionEmpty,
			IncludeCombined: false,
			Reason:          emptySelectionMessage,
		}, nil
	}

	if hostTriggerPkg != "" {
		return Selection{
			Kind:            SelectionPluginHost,
			Plugins:         slices.Clone(entries),
			IncludeCombined: false,
			Reason:          "changed package " + hostTriggerPkg + " affects plugin host or daemon entry",
		}, nil
	}

	if len(entries) == 0 {
		return Selection{
			Kind:            SelectionEmpty,
			IncludeCombined: false,
			Reason:          emptySelectionMessage,
		}, nil
	}

	return selectByDependencyClosure(ctx, root, entries, changedSet, opts.DepsFunc)
}

func selectNamedPlugins(entries []PluginEntry, requested []string) (Selection, error) {
	byName := make(map[string]PluginEntry, len(entries))
	for _, entry := range entries {
		byName[entry.Name] = entry
	}

	selected := make([]PluginEntry, 0, len(requested))
	seen := make(map[string]bool, len(requested))
	for _, rawName := range requested {
		name := strings.TrimSpace(rawName)
		entry, ok := byName[name]
		if !ok {
			var what textbuf.Buffer
			what.Str("unknown smoke plugin ").Quoted(rawName)
			return Selection{}, opererr.New(
				what.String(),
				"plugin names must match a registered shipped plugin from registry.All() and are never used as filesystem paths",
				"run ./le test smoke check",
			)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		selected = append(selected, entry)
	}

	var reason textbuf.Buffer
	reason.Str("explicit plugin selection (").Int(int64(len(selected))).Str(" named)")
	return Selection{
		Kind:            SelectionNamed,
		Plugins:         selected,
		IncludeCombined: false,
		Reason:          reason.String(),
	}, nil
}

func resolveChangedScope(root string, override *repochanged.ScopeReport) (repochanged.ScopeReport, error) {
	if override != nil {
		return *override, nil
	}
	if strings.TrimSpace(root) == "" {
		return repochanged.ScopeReport{}, opererr.New(
			"cannot determine changed packages with an empty checkout root",
			"smoke selection inspects changed packages relative to the Ze checkout root",
			"run ./le test smoke run from inside the Ze repository checkout",
		)
	}
	report, code := repochanged.Packages(root)
	if code != 0 {
		return repochanged.ScopeReport{}, opererr.New(
			"cannot determine changed packages for smoke selection",
			"the changed-package selector refused this checkout or its feature manifest",
			"run ./le repo changed scope print packages to inspect the refusal, or run ./le test smoke run plugin <name>",
		)
	}
	return report, nil
}

func selectByDependencyClosure(
	ctx context.Context,
	root string,
	entries []PluginEntry,
	changedSet map[string]bool,
	depsFn DepsFunc,
) (Selection, error) {
	pkgPaths := uniquePackagePaths(entries)
	var (
		depsMap map[string][]string
		err     error
	)
	if len(pkgPaths) > 0 {
		if depsFn != nil {
			depsMap, err = depsFn(pkgPaths)
		} else {
			depsMap, err = listPackageDeps(ctx, root, pkgPaths)
		}
		if err != nil {
			return Selection{}, err
		}
	}

	selected := make([]PluginEntry, 0, len(entries))
	for _, entry := range entries {
		if pluginMatchesChangedSet(entry.PackagePath, depsMap[entry.PackagePath], changedSet) {
			selected = append(selected, entry)
		}
	}

	if len(selected) == 0 {
		return Selection{
			Kind:            SelectionEmpty,
			IncludeCombined: false,
			Reason:          emptySelectionMessage,
		}, nil
	}

	var reason textbuf.Buffer
	reason.Str("dependency closure matched ").Int(int64(len(selected))).
		Str(" of ").Int(int64(len(entries))).Str(" registered plugins")
	return Selection{
		Kind:            SelectionDependencyClosure,
		Plugins:         selected,
		IncludeCombined: false,
		Reason:          reason.String(),
	}, nil
}

func uniquePackagePaths(entries []PluginEntry) []string {
	seen := make(map[string]bool, len(entries))
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.PackagePath == "" {
			continue
		}
		if seen[entry.PackagePath] {
			continue
		}
		seen[entry.PackagePath] = true
		out = append(out, entry.PackagePath)
	}
	return out
}

func pluginMatchesChangedSet(pkgPath string, deps []string, changedSet map[string]bool) bool {
	if pkgPath != "" {
		if changedSet[pkgPath] {
			return true
		}
	}
	for _, dep := range deps {
		if changedSet[dep] {
			return true
		}
	}
	return false
}

// normalizeChangedPackage converts a package spelling from repochanged.Packages
// (`./internal/...`, `./...`, or full import path) into a canonical Go import
// path, reporting isAll=true for `./...` wildcards.
func normalizeChangedPackage(raw string) (importPath string, isAll bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	switch trimmed {
	case "./...", "...", modulePath + "/...":
		return "", true
	case ".", "./", modulePath:
		return modulePath, false
	}
	if strings.HasPrefix(trimmed, modulePath+"/") {
		return strings.TrimSuffix(trimmed, "/"), false
	}
	rel := strings.TrimPrefix(trimmed, "./")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" {
		return modulePath, false
	}
	var tb textbuf.Buffer
	return tb.Str(modulePath).Byte('/').Str(rel).String(), false
}

func isPluginHostOrDaemonPackage(importPath string) bool {
	if matchesPackagePrefix(importPath, pluginHostPrefix) {
		return true
	}
	return matchesPackagePrefix(importPath, daemonEntryPrefix)
}

func matchesPackagePrefix(importPath, prefix string) bool {
	if importPath == prefix {
		return true
	}
	return strings.HasPrefix(importPath, prefix+"/")
}

// listPackageDeps invokes a single batched `go list` under the DUT build tags
// through le's pinned toolchain to resolve every plugin's transitive `.Deps`.
func listPackageDeps(ctx context.Context, root string, pkgPaths []string) (map[string][]string, error) {
	if len(pkgPaths) == 0 {
		return map[string][]string{}, nil
	}
	tc, err := gotoolchain.New(root)
	if err != nil {
		return nil, opererr.Wrap(err,
			"cannot initialize Go toolchain for smoke dependency selection",
			"smoke selection queries go list -deps through le's pinned toolchain",
			"run ./le setup tools and retry ./le test smoke run",
		)
	}

	args := make([]string, 0, len(pkgPaths)+5)
	args = append(args, "list", "-tags", smokeDUTTags(tc), "-f", goListDepsFormat)
	args = append(args, pkgPaths...)

	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // pkgPaths come from registry discovery and tags from gotoolchain
	cmd.Dir = root
	cmd.Env = append(tc.Environment(gotoolchain.EnvOptions{Procs: true}), "GOENV=off", "GOFLAGS=", "GOWORK=off")
	cmd.WaitDelay = buildWaitDrag

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	owner, startErr := runner.StartServerProcess(cmd)
	if startErr != nil {
		return nil, opererr.Wrap(startErr,
			"cannot start go list for smoke dependency selection",
			"smoke selection resolves plugin package dependency closures with go list",
			"verify go is installed or pass explicit ./le test smoke run plugin <name>",
		)
	}
	defer owner.Close() //nolint:errcheck // Wait captures command error; Close ensures process-group cleanup

	if waitErr := owner.Wait(); waitErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = waitErr.Error()
		}
		return nil, opererr.New(
			"go list failed while resolving smoke plugin dependencies: "+detail,
			"smoke selection refuses to silently select zero plugins when dependency resolution fails",
			"fix the compilation error above or pass explicit ./le test smoke run plugin <name>",
		)
	}

	return parseGoListDeps(stdout.String()), nil
}

// parseGoListDeps parses lines formatted as `<ImportPath>\t<dep1> <dep2> ...`.
func parseGoListDeps(output string) map[string][]string {
	result := make(map[string][]string)
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		imp, rest, found := strings.Cut(line, "\t")
		if !found {
			imp = line
			rest = ""
		}
		imp = strings.TrimSpace(imp)
		if imp == "" {
			continue
		}
		result[imp] = strings.Fields(rest)
	}
	return result
}

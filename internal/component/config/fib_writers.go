// Design: docs/architecture/plugin/plugin-system.md -- the FIB writer that runs for a configuration
// Related: dataplane_verdict.go -- ResolvePrimaryDataPlane, the data plane the added writer programs, and candidatePluginSelection
// Related: optional_provider.go -- ConfigNeedHolds, the needs that pull a producer

package config

import (
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// FIBWritersThatWillRun answers the FIB writers (registry.ProgramsFIB) a start on
// tree loads, by name, each once: the ones the configuration chooses, or else
// the one the engine adds for a route producer. That second answer is
// registry.JudgeDataPlaneWriter, the judgement boot makes. It is empty
// for a configuration with neither, and for one where an endpoint has the name of
// a FIB writer and runs another program: boot then adds none
// (Server.bootChosenFIB).
//
// It is for the start and for a command that runs offline. It does not say what a
// daemon runs after a reload, which keeps the writer that the engine added before,
// also when the data plane changes (Server.judgeReloadWriters). A caller in a
// running daemon MUST ask registry.LoadedPlugins.
//
// A plugin given on the command line (`--plugin`) counts as one the configuration
// chooses (PluginsThatWillRun), also when the start left it off because it does not
// fit the data plane (excludeDataPlaneMismatches). An error means that the writer is
// not known, and the caller MUST NOT read it as "no writer runs".
func FIBWritersThatWillRun(tree *Tree) ([]string, error) {
	willRun, endpoints, err := pluginsAndEndpoints(tree)
	if err != nil {
		return nil, err
	}
	var chosen []string
	for _, name := range willRun {
		if registry.ProgramsFIB(name) {
			chosen = append(chosen, name)
		}
	}
	if len(chosen) > 0 {
		slices.Sort(chosen)
		return slices.Compact(chosen), nil
	}
	// The name of an endpoint alone keeps boot from adding a writer, whatever runs there.
	if slices.ContainsFunc(endpoints, registry.ProgramsFIB) {
		return nil, nil
	}
	// With no producer the data plane does not matter, and a build that offers
	// none has no selector to read.
	if !slices.ContainsFunc(willRun, registry.NeedsDataPlane) {
		return nil, nil
	}
	schema, err := YANGSchema()
	if err != nil {
		return nil, err
	}
	dataPlane, err := ResolvePrimaryDataPlane(tree, schema)
	if err != nil {
		return nil, err
	}
	writer, err := registry.JudgeDataPlaneWriter(willRun, chosen, dataPlane)
	if err != nil {
		return nil, err
	}
	return []string{writer}, nil
}

// PluginsThatWillRun answers the compiled plugins boot counts when it judges
// the data-plane writer (Server.appendDataPlaneWriterWithReason): the ones the
// config sections select, the ones the bus endpoints and `--plugin` run, then the
// producers that own the config of a held need (registry.HeldNeedProducers). An
// endpoint that has the name of a compiled plugin replaces it, also when it runs a
// foreign program, and a foreign program is no compiled plugin.
//
// `--plugin` is that of this process (CommandLinePlugins). The daemon knows its own.
// A command that runs offline does not know the daemon's, and answers for its own.
func PluginsThatWillRun(tree *Tree) ([]string, error) {
	willRun, _, err := pluginsAndEndpoints(tree)
	return willRun, err
}

// pluginsAndEndpoints answers PluginsThatWillRun, and the names of the bus endpoints
// and of the `--plugin` entries, foreign programs included.
func pluginsAndEndpoints(tree *Tree) (willRun, endpoints []string, err error) {
	selection, err := candidatePluginSelection(tree, nil)
	if err != nil {
		return nil, nil, err
	}
	var compiled []string
	for i := range selection {
		endpoints = append(endpoints, selection[i].Name)
		compiled = append(compiled, plugin.RegistryNames(selection[i])...)
	}
	selected := registry.PluginsForConfigPaths(CollectContainerPaths(tree))
	selected = slices.DeleteFunc(selected, func(name string) bool { return slices.Contains(endpoints, name) })
	willRun = slices.Concat(selected, compiled)
	held, err := registry.HeldNeedProducers(willRun, ConfigNeedHolds(tree.ToMap()))
	if err != nil {
		return nil, nil, err
	}
	return append(willRun, held...), endpoints, nil
}

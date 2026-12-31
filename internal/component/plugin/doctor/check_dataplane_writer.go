// Design: docs/architecture/doctor-and-health-checks.md -- plugin lifecycle checks
// Related: register_reload_dataplane.go -- registers the check at the post-config phase
// Related: check_lifecycle_local.go -- autoloadSet, the selection boot makes
// Related: ../registry/dataplane_writer.go -- DataPlaneWriter, the refusal it repeats

package doctor

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	zeplugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// checkDataPlaneWriter reports the refusal boot and reload give when the
// config selects a plugin whose routes need a data-plane writer
// (Registration.NeedsDataPlane: static, bgp-epe and any later producer) and
// no plugin programs the data plane the config selects, or this build
// compiled that writer out, or the data plane could not be read
// (server.ConfigDataPlane). It keys on the registration, never on a list of
// producers, and asks registry.JudgeDataPlaneWriter, the judgement the daemon
// makes (Server.appendDataPlaneWriterWithReason).
func checkDataPlaneWriter(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// A context holding no *config.Tree, and a nil one, are both no parsed
	// config: one fact, one guard.
	tree, _ := ctx.Tree.(*config.Tree)
	if tree == nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPluginNoDataPlaneWriter,
			Severity: diagnostic.SeverityWarning,
			Message:  "the config was not parsed, so whether its routes have a data-plane writer was not checked",
			Fix:      "ze config validate",
		}}
	}
	var configured []string
	for i := range ctx.Plugins {
		configured = append(configured, zeplugin.RegistryNames(ctx.Plugins[i])...)
	}
	selected := autoloadSet(tree, ctx.Plugins)
	treeMap := tree.ToMap()
	// A set that does not resolve is the row of doctor-plugin-autoload-unresolved.
	if held, err := registry.HeldNeedProducers(slices.Concat(selected, configured), config.ConfigNeedHolds(treeMap)); err == nil {
		selected = append(selected, held...)
	}
	dataPlane, refusal := server.ConfigDataPlane(treeMap)
	rows := dataPlaneWriterRows(selected, configured, dataPlane)
	if refusal == nil {
		return rows
	}
	if len(rows) == 0 {
		return nil // No producer needs the data plane, so its reading does not matter.
	}
	// The judgement refused an empty data plane. The refusal says why the
	// selector was not read, as boot does (ServerConfig.DataPlaneRefusal).
	return []diagnostic.Diagnostic{dataPlaneWriterRow(slices.Concat(selected, configured), refusal)}
}

// dataPlaneWriterRows judges one selection through registry.JudgeDataPlaneWriter,
// the one judgement boot and reload share. The plugins that will run are the
// auto-load set (selected) and the compiled-in plugins the config declares
// (configured, a foreign `external { run }` program left out), as boot counts
// them: the first NeedsDataPlane producer among them needs a writer for
// dataPlane unless one of them ProgramsFIB (an explicit `fib { ... }` block,
// bus endpoint, or `--plugin` entry).
func dataPlaneWriterRows(selected, configured []string, dataPlane string) []diagnostic.Diagnostic {
	willRun := make([]string, 0, len(selected)+len(configured))
	willRun = append(willRun, selected...)
	willRun = append(willRun, configured...)
	_, err := registry.JudgeDataPlaneWriter(willRun, willRun, dataPlane)
	if err == nil {
		return nil
	}
	return []diagnostic.Diagnostic{dataPlaneWriterRow(willRun, err)}
}

// dataPlaneWriterRow is the row of err, the refusal of a data-plane writer for
// the first producer in willRun. willRun MUST hold a NeedsDataPlane producer.
func dataPlaneWriterRow(willRun []string, err error) diagnostic.Diagnostic {
	producerIndex := slices.IndexFunc(willRun, registry.NeedsDataPlane)
	producer := willRun[producerIndex]
	var message textbuf.Buffer
	message.Str("this config loads ").Str(producer).Str(", whose routes reach forwarding only through a data-plane writer, ").
		Str("so ze refuses to start or reload it: ").Err(err)
	fix := pluginSetupFixDefault
	if refusal, isOperator := errors.AsType[*opererr.Error](err); isOperator {
		fix = refusal.Fix()
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorPluginNoDataPlaneWriter,
		Severity: diagnostic.SeverityError,
		Message:  message.String(),
		Fix:      fix,
	}
}

// Design: docs/architecture/doctor-and-health-checks.md -- plugin external blocks the daemon cannot start
// Related: register_external.go -- registers the two checks below
// Related: ../ipc/plugin_name.go -- the one plugin name declaration the name check reads
// Related: ../registry/registry.go -- Registration.RunsInProcessOnly, the field the in-process check reads

package doctor

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	zeplugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// externalNameCheckName reports a `plugin external` name the connect-back
// refuses.
const externalNameCheckName = "plugin-external-name"

// externalInProcessCheckName reports a `plugin external` block that runs a
// plugin declared in-process only.
const externalInProcessCheckName = "plugin-external-in-process"

// checkExternalPluginNames reports each `plugin external` block whose name the
// connect-back refuses. The commit refuses such a name now, so the row is for
// a config written before that refusal: it fails its load, and the daemon
// never starts the plugin. It runs at the parsed-config phase, on the tree
// that ReadConfig's refusal does not hide.
func checkExternalPluginNames(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// The parsed-config phase hands every check the tree a successful parse
	// produced (internal/component/doctor runChecks), so a missing tree is a
	// defect in the runner. The check then says it could not look, rather than
	// answering "no refused name" for a config it never read.
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []diagnostic.Diagnostic{externalNameUnreadRow()}
	}
	if tree == nil {
		return []diagnostic.Diagnostic{externalNameUnreadRow()}
	}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return nil // No bus block, so no endpoint block to judge.
	}
	blocks := bus.GetList("endpoint")
	var rows []diagnostic.Diagnostic
	for _, name := range slices.Sorted(maps.Keys(blocks)) {
		if ipc.ValidPluginName(name) {
			continue
		}
		rows = append(rows, externalNameRow(name))
	}
	return rows
}

// externalNameUnreadRow is the answer when the check was given no parsed
// tree: it judged no external name, and says so.
func externalNameUnreadRow() diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     ipc.ConnectBackRefusedCode,
		Severity: diagnostic.SeverityError,
		Message: "plugin external names were not checked: the doctor run gave this check no parsed config tree, " +
			"so a name the connect-back refuses would go unreported",
		Fix: "ze config validate, which refuses an external name the connect-back refuses",
	}
}

// externalNameRow is the row for one refused external name.
func externalNameRow(name string) diagnostic.Diagnostic {
	var message, fix textbuf.Buffer
	message.Str("bus endpoint ").Quoted(name).
		Str(": the connect-back refuses this name, because the hub binds the plugin's token to it and a name is ").
		Str(ipc.PluginNameForm).Str("; ze refuses the config, and the plugin never attaches")
	fix.Str("rename the endpoint to a name of that form under bus { endpoint <name> { ... } }, then run ze config validate")
	return diagnostic.Diagnostic{
		Code:     ipc.ConnectBackRefusedCode,
		Severity: diagnostic.SeverityError,
		Message:  message.String(),
		Fix:      fix.String(),
	}
}

// checkExternalInProcess reports each separate-process block that runs a
// compiled-in plugin whose registration declares RunsInProcessOnly. Such a
// plugin reaches daemon state a forked process does not hold, so it refuses to
// start there (cli.Run, or the plugin's own engine). The check reads the field
// of the registration the block resolves to, never a list of plugin names.
func checkExternalInProcess(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	var rows []diagnostic.Diagnostic
	for i := range ctx.Plugins {
		block := &ctx.Plugins[i]
		if !block.RunsForked() {
			continue
		}
		if reg := inProcessOnlyRegistration(*block); reg != nil {
			rows = append(rows, externalInProcessRow(block.Name, reg.Name))
		}
	}
	return rows
}

// inProcessOnlyRegistration returns the in-process-only registration an
// external or separate-process block runs, or nil when the block runs none: a
// third-party binary, or a plugin that also works forked.
func inProcessOnlyRegistration(block zeplugin.PluginConfig) *registry.Registration {
	for _, name := range zeplugin.RegistryNames(block) {
		if reg := registry.Lookup(name); reg != nil && reg.RunsInProcessOnly {
			return reg
		}
	}
	if block.RunsExternalProgram() {
		if name := zePluginCommandName(block.Run); name != "" {
			if reg := registry.Lookup(name); reg != nil && reg.RunsInProcessOnly {
				return reg
			}
		}
	}
	return nil
}

// zePluginCommandName extracts <name> when a run command invokes `ze plugin <name> ...`.
func zePluginCommandName(run string) string {
	parts := strings.Fields(run)
	if len(parts) < 3 {
		return ""
	}
	if filepath.Base(parts[0]) != "ze" {
		return ""
	}
	if parts[1] != "plugin" {
		return ""
	}
	return parts[2]
}

// externalInProcessRow is the row for one separate-process endpoint running an
// in-process-only plugin.
func externalInProcessRow(block, plugin string) diagnostic.Diagnostic {
	var message, fix textbuf.Buffer
	message.Str("bus endpoint ").Quoted(block).Str(" runs ").Str(plugin).
		Str(" as a separate process, which works only inside the daemon: a forked process does not hold the daemon state it reaches, ").
		Str("so it refuses to start there and never runs")
	fix.Str("bus { endpoint ").Str(block).Str(" { internal ").Str(plugin).Str("; } }")
	return diagnostic.Diagnostic{
		Code:     diagnostic.CodeDoctorPluginExternalUnsupported,
		Severity: diagnostic.SeverityError,
		Message:  message.String(),
		Fix:      fix.String(),
	}
}

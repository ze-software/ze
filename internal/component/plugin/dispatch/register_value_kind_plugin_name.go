// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: runtime_inspect.go — InspectPlugin, which refuses a name no running process holds
// Related: ../ipc/plugin_name.go — ValidPluginName, the one declaration of a plugin name's form

package dispatch

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
)

// ValueKindPluginName names the value kind of a `| limit plugin <name>` key:
// the endpoint name of a plugin process, which InspectPlugin then looks up
// among the running processes.
const ValueKindPluginName = "plugin-name"

// The kind is judged by form, ipc.ValidPluginName, and enumerates nothing:
// the names it selects are the running processes, live state of the daemon's
// process manager. The dispatcher also judges a line in the CLI's own process
// (cmdutil's CanonicalLine before it sends, the surface formatter that renders
// the answer), where no process runs, so a check over the running set would
// refuse every name there. A well-formed name no process runs is refused by
// InspectPlugin, as before. The kind is registered here, not in plugin/ipc or
// plugin/process: this package answers every `| limit plugin` key
// (InspectPlugin) and already imports command.
func init() {
	command.RegisterValueKind(command.ValueKind{
		Name:    ValueKindPluginName,
		Check:   checkPluginName,
		Noun:    "plugin name",
		Plural:  "plugin names",
		Example: "bgp-rib",
		Form:    "A plugin name is the endpoint name of a running plugin, " + ipc.PluginNameForm,
	})
}

// checkPluginName accepts a name a plugin endpoint may carry, as typed.
func checkPluginName(value string) (string, command.ValueVerdict, string) {
	if !ipc.ValidPluginName(value) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// Design: docs/architecture/diagnostics/crash-capture.md -- show crashes RPC registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/plugins/crashes"
)

// cmdShowCrashes is the command path the display metadata below declares.
const cmdShowCrashes = "show crashes"

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-crashes:show-crashes",
			Handler: func(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				return handleShowCrashes(validated)
			},
		},
	)
	command.RegisterShape([]string{cmdShowCrashes}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowCrashes}, command.ColumnOrder{"crashes", "count", "dir", "readiness", "message", "content"})
	command.RegisterPipeFilters([]string{cmdShowCrashes},
		command.PipeFilter{Name: crashes.PipeOpLatest, Description: "Read the newest stored crash report", Argument: command.ArgNone},
		command.PipeFilter{
			Name: crashes.PipeOpLimit, Description: "Read one stored crash report by its file name", Argument: command.ArgText,
			Keys: []string{crashes.LimitKeyName}, KeyKinds: map[string]string{crashes.LimitKeyName: command.ValueKindName},
		},
	)
	// One word after `show crashes` is a report's file name: the dispatcher
	// rewrites `show crashes <file>` into `show crashes | limit name <file>`,
	// `show crashes latest` runs the `| latest` view, and a second word is
	// refused (command.CanonicalLine), so no handler reads a positional word.
	command.RegisterDefaultSelector([]string{cmdShowCrashes}, command.SelectByKey(crashes.LimitKeyName))
}

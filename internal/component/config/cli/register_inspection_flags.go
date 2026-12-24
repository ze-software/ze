// Design: docs/architecture/cli/command-completion.md -- offline inspection flags.
// Related: cmd_diff.go, cmd_dump.go, cmd_fmt.go, cmd_graph.go, cmd_validate.go -- parsers.
// Related: config_data.go, register.go -- the show config handlers that read the same flags.

package cli

import "github.com/ze-software/ze/internal/component/command/registry"

const inspectionAccountHelp = "account for requesting external plugin schemas from the running ze"

// The flags the `show config` local-data handlers read, each declared once.
// fmt and graph read the same flags as their root spelling (fmtAnswer and
// graphAnswer parse both), so one slice is keyed by both paths; `show config
// dump` reads only --strip-private (dataDump), which the root reads beside
// --user. Every other `show config` handler reads no flag, so its path
// declares none and a flag typed after it is refused by name
// (command.RefuseUndeclaredFlags).
var (
	inspectionAccountFlag = registry.FlagSpec{
		Name: flagTokenUser, Description: inspectionAccountHelp, ValueHint: registry.FlagValueText,
	}
	stripPrivateFlag = registry.FlagSpec{
		Name: flagStripPrivate, Description: "replace sensitive values with /* SECRET-DATA */", ValueHint: registry.FlagValueNone,
	}
	fmtFlags = []registry.FlagSpec{
		{Name: "-w", Description: "write result to source file", ValueHint: registry.FlagValueNone},
		{Name: "--check", Description: "check if formatting is needed", ValueHint: registry.FlagValueNone},
		{Name: "--diff", Description: "show unified diff of changes", ValueHint: registry.FlagValueNone},
		inspectionAccountFlag,
	}
	graphFlags = []registry.FlagSpec{inspectionAccountFlag}
)

func init() {
	registry.RegisterCommandFlags("config diff", []registry.FlagSpec{
		{Name: flagTokenBackup, Description: "compare configs inside a backup artifact", ValueHint: registry.FlagValueFile},
		inspectionAccountFlag,
	})
	registry.RegisterCommandFlags("config dump", []registry.FlagSpec{stripPrivateFlag, inspectionAccountFlag})
	registry.RegisterCommandFlags("show config dump", []registry.FlagSpec{stripPrivateFlag})
	registry.RegisterCommandFlags("config fmt", fmtFlags)
	registry.RegisterCommandFlags("show config fmt", fmtFlags)
	registry.RegisterCommandFlags("config graph", graphFlags)
	registry.RegisterCommandFlags("show config graph", graphFlags)
	registry.RegisterCommandFlags("config validate", []registry.FlagSpec{
		{Name: "-v", Description: "verbose output", ValueHint: registry.FlagValueNone},
		{Name: "-q", Description: "quiet mode (exit code only)", ValueHint: registry.FlagValueNone},
		{Name: "--pending", Description: "validate pending draft config", ValueHint: registry.FlagValueNone},
		{Name: "--local", Description: "validate locally without asking the running ze", ValueHint: registry.FlagValueNone},
		{Name: "--limit", Description: "limit validation to section (environment)", ValueHint: registry.FlagValueText},
		inspectionAccountFlag,
	})
}

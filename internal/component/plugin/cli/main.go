// Design: docs/architecture/api/process-protocol.md — plugin CLI dispatch
//
// Package plugin provides the ze plugin subcommand.
package cli

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pluginMutexProfileFraction = 10
	pluginBlockProfileRate     = 100_000
)

// Run executes the plugin subcommand with the given arguments.
// Returns exit code.
func Run(args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}

	switch args[0] {
	case "test":
		// Test is a debugging tool, not a real plugin.
		return cmdPluginTest(args[1:])
	case "help", "-h", "--help": //nolint:goconst // consistent with main.go
		usage()
		return 0
	}

	// Look up in registry.
	reg := registry.Lookup(args[0])
	if reg == nil {
		fmt.Fprintf(os.Stderr, "unknown plugin subcommand: %s\n", args[0])
		if s := suggest.Command(args[0], append(registry.Names(), "test", "help")); s != "" {
			fmt.Fprintf(os.Stderr, "hint: did you mean '%s'?\n", s)
		}
		usage()
		return 1
	}
	// Query mode is answered here, from the registration this process already
	// holds, and never by the plugin. No plugin code runs at all, so a query
	// cannot initialize data, open a connection, bind a socket, or start a
	// timer (docs/architecture/cli/plugin-modes.md).
	if sdk.QueryModeRequested() {
		return answerQuery(os.Stdout, reg)
	}
	// Only a plugin that declares RunsInProcessOnly registers no handler
	// (registry.Register).
	if reg.CLIHandler == nil {
		writeError(os.Stderr, "error: %v", inProcessOnlyError(reg.Name))
		return 1
	}
	configurePluginProfiling()
	return reg.CLIHandler(args[1:])
}

// inProcessOnlyError explains why `ze plugin <name>` cannot start a plugin that
// declares RunsInProcessOnly. The daemon gives a process it starts the name of
// its bus endpoint (ze.plugin.name), so the fix names the block to change. An
// operator who types the command has no such name, and the fix then names an
// endpoint after the plugin. `ze doctor` gives the same fix for the same block
// (externalInProcessRow, internal/component/plugin/doctor/check_external.go).
func inProcessOnlyError(plugin string) *opererr.Error {
	endpoint := env.Get("ze.plugin.name")
	if endpoint == "" {
		endpoint = plugin
	}
	return opererr.New(
		"plugin '"+plugin+"' cannot run as a process of its own",
		"it uses state that only the ze daemon holds, so it works only inside the daemon",
		"bus { endpoint "+endpoint+" { internal "+plugin+"; } }",
	)
}

// configurePluginProfiling enables mutex and block contention sampling for a
// compiled-in plugin running as a separate process, matching daemon startup.
// Callers MUST invoke it only after the query-mode fast path exits so declare
// queries never mutate runtime profiling globals.
func configurePluginProfiling() {
	runtime.SetMutexProfileFraction(pluginMutexProfileFraction)
	flightrec.SetBlockProfileRate(pluginBlockProfileRate)
}

// answerQuery writes the plugin's Stage 1 declaration to out as one
// newline-framed request line, and returns the exit code. The line itself is
// rpc.WriteDeclaration's, the same writer the SDK gives a plugin binary ze does
// not carry, so both answers are one message.
//
// Commands, pipes, claims and dissemination requirements are answered from
// their compiled-in values. Stage 1 fields with no compiled-in twin are not answered
// (spec-plugin-declaration-fields-on-registration).
func answerQuery(out io.Writer, reg *registry.Registration) int {
	declaration := rpc.DeclareRegistrationInput{
		ProtocolVersion:      rpc.ProtocolVersion,
		Commands:             reg.Commands,
		Pipes:                reg.Pipes,
		Claims:               reg.Claims,
		Dissemination:        reg.Dissemination,
		RoutingDistanceKey:   reg.RoutingDistance.Key,
		DeferRoutingActivate: reg.RoutingDistance.Key != "",
	}

	if err := rpc.WriteDeclaration(out, &declaration); err != nil {
		writeError(os.Stderr, "error: plugin '%s' declaration: %v", reg.Name, err)
		return 1
	}
	return 0
}

func usage() {
	// Build plugin entries dynamically from the registry.
	regs := registry.All()
	pluginEntries := make([]helpfmt.HelpEntry, 0, len(regs)+2)
	for _, reg := range regs {
		desc := reg.Description
		if len(reg.RFCs) > 0 {
			desc += " (RFC " + textbuf.Join(reg.RFCs, ", ") + ")"
		}
		pluginEntries = append(pluginEntries, helpfmt.HelpEntry{Name: reg.Name, Desc: desc})
	}
	pluginEntries = append(pluginEntries,
		helpfmt.HelpEntry{Name: "test", Desc: "Test plugin YANG schema and config delivery (debugging)"},
		helpfmt.HelpEntry{Name: "help", Desc: "Show this help"},
	)

	p := helpfmt.Page{
		Command:   "ze plugin",
		ShortHelp: "Plugin subcommands",
		Usage:     []string{"ze plugin <subcommand>"},
		Sections: []helpfmt.HelpSection{
			{Title: "Plugin Subcommands", Entries: pluginEntries},
		},
		Examples: []string{
			`ze plugin test --plugin ze.hostname --schema config.conf`,
			`ze plugin test --plugin ze.hostname --tree config.conf`,
			`ze plugin test --plugin ze.hostname --json config.conf`,
		},
		SeeAlso: []string{
			"Plugins run as API processes spawned by the router via plugin configuration.",
		},
	}
	p.WriteErr()
}

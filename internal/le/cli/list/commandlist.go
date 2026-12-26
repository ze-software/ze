// Design: docs/architecture/api/commands.md -- the command verb taxonomy
//
// Package clilist is the `ze-command-list` gate: every command ze
// registers, classified by verb, read from the live handlers and the YANG
// command tree rather than parsed out of source.
//
// It blank-imports the product's composition root, which is what makes the
// answer accurate: the RPCs and the streaming prefixes come from the same
// registrations the daemon runs. That import is allowed in exactly this
// direction (docs/architecture/core-design.md): le may link ze to
// introspect it, ze never links le, and le never RUNS a product command
// (internal/le/le/root/dispatch.go).
//
// The tool answers Commands (report.go) rather than printing one. That is what
// lets `| json` feed a script and `| match show` keep one verb's rows, and it
// is why nothing here writes a line of JSON, YAML or table code.

package clilist

import (
	"fmt"
	"os"
	"sort"
	"strings"

	// The blank import triggers every plugin and RPC registration, so the
	// inventory reports the product rather than a subset of it. plugin/all is
	// used rather than a hand-picked list so the import set matches the
	// runtime's exactly.
	_ "github.com/ze-software/ze/internal/component/plugin/all"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// dashboardPath is the one command reached through neither an RPC nor a
// streaming prefix: the BGP dashboard is a TUI the CLI owns. It is listed so
// the inventory covers what an operator can type, not only what the wire
// carries.
const dashboardPath = "monitor bgp"

// Collect answers every registered command, sorted by verb and then by path.
//
// The error is the YANG loader's. The script discarded it, and a discarded
// loader error is not a smaller answer: WireMethodToPath over a nil loader
// answers an empty map, so EVERY command's Path silently falls back to its wire
// method, under a header saying the output is always accurate. It is reported
// here instead.
func Collect() (Commands, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("load the YANG command tree: %w", err)
	}
	wireToPath := yang.WireMethodToPath(schema)

	var commands Commands

	// Builtin RPCs.
	for _, rpc := range plugindispatch.AllBuiltinRPCs() {
		path := wireToPath[rpc.WireMethod]
		if path == "" {
			// No YANG mapping, so the wire method is the only name this
			// command has.
			path = rpc.WireMethod
		}
		commands = append(commands, Command{
			Verb:       classifyVerb(path),
			Path:       path,
			WireMethod: rpc.WireMethod,
			Source:     "builtin",
		})
	}

	// Streaming handlers, minus the ones a builtin RPC already named.
	for _, prefix := range plugindispatch.StreamingPrefixes() {
		if hasPath(commands, prefix, strings.EqualFold) {
			continue
		}
		commands = append(commands, Command{
			Verb:   classifyVerb(prefix),
			Path:   prefix,
			Source: "streaming",
		})
	}

	// TUI-only commands, added only when nothing above already named them.
	if !hasPath(commands, dashboardPath, func(a, b string) bool { return a == b }) {
		commands = append(commands, Command{
			Verb:   "monitor",
			Path:   dashboardPath,
			Source: "cli",
		})
	}

	// Commands a plugin declares on its registration. A plugin's command is
	// dispatched through the plugin rather than through a builtin RPC or a
	// streaming prefix, so nothing above names one and the inventory reported
	// none of them.
	//
	// A command whose node carries ze:hidden is included. The inventory answers what ze
	// registers, and a hidden command is registered; it is kept out of
	// completion, which is a different question.
	for _, registration := range pluginregistry.All() {
		for index := range registration.Commands {
			path := registration.Commands[index].Name
			if path == "" || hasPath(commands, path, strings.EqualFold) {
				continue
			}
			commands = append(commands, Command{
				Verb:   classifyVerb(path),
				Path:   path,
				Source: "plugin",
			})
		}
	}

	// What each command DECLARES about its answer. One reader answers for both
	// declaration channels: the registries an in-tree package writes from
	// init(), and the registration a plugin carries
	// (internal/component/command, DeclaredForCommand). `ze help command
	// --json` and the wiki catalog read that same function, so the three
	// inventories cannot disagree about one command. One read of the plugin
	// declarations answers every command (command.Declarations): a read per
	// command deep-copies every registration once per row.
	declarations := command.ReadDeclarations()
	for index := range commands {
		entry := &commands[index]
		declared := declarations.ForCommand(entry.Path)
		if declared.ShapeDeclared {
			entry.Shape = declared.Shape.String()
		}
		entry.ColumnOrders = command.ColumnNames(declared.Columns)
		entry.AddressFields = declared.AddressFields
		entry.PipeOperations = command.PublishedPipeOperations(entry.Path, declared)
		entry.Failures = declared.Failures
	}

	sort.Slice(commands, func(i, j int) bool {
		if commands[i].Verb != commands[j].Verb {
			return commands[i].Verb < commands[j].Verb
		}
		return commands[i].Path < commands[j].Path
	})
	return commands, nil
}

// hasPath reports whether any collected command already carries path, compared
// with the caller's equality. The two callers differ: a streaming prefix is
// matched case-insensitively, and the dashboard path exactly.
func hasPath(commands Commands, path string, equal func(a, b string) bool) bool {
	for index := range commands {
		if equal(commands[index].Path, path) {
			return true
		}
	}
	return false
}

// classifyVerb answers the taxonomy verb of a CLI path, which is its first word
// when command.Verbs holds that word, and "-" when it does not.
//
// The set is the canonical vocabulary rather than a list written here. The five
// words this function held until 2026-09-14 left `./le cli list` reporting
// "-" for every request and clear command, which are two of the canonical verbs
// (docs/architecture/cli/command-verbs.md, T-9).
func classifyVerb(path string) string {
	first, _, _ := strings.Cut(path, " ")
	first = strings.ToLower(first)
	if command.IsVerb(first) {
		return first
	}
	return "-"
}

// Answer is the `le cli list` command. A bare line runs the report, as the
// `report` action does, so the line a reader copies keeps printing the table.
// Every other line is the table's, which refuses a word naming no action with 2.
func Answer(args []string) (any, int) {
	if len(args) == 0 {
		return table.Answer([]string{reportVerb})
	}
	return table.Answer(args)
}

// answerReport collects the commands. The table has already refused any word
// after the verb: the registry is the product's own, and the rendering is the
// operator's to choose with a pipe operator (ai/rules/cli.md).
func answerReport() (any, int) {
	commands, err := Collect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err) //nolint:errcheck // CLI output
		return nil, 1
	}
	return commands, 0
}

// Commands answers a rendering of itself, so the bare command prints the table
// the gate has always printed.
var _ leroot.Prose = Commands(nil)

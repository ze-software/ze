// Design: docs/architecture/config/syntax.md — config CLI commands
// Detail: cmd_edit.go — edit subcommand handler
// Detail: cmd_validate.go — validate subcommand handler
// Detail: cmd_migrate.go — migrate subcommand handler
// Detail: cmd_fmt.go — fmt subcommand handler
// Detail: cmd_dump.go — dump subcommand handler
// Detail: cmd_diff.go — diff subcommand handler
// Detail: cmd_completion.go — completion query handler
// Detail: cmd_history.go — history subcommand handler
// Detail: cmd_rollback.go — rollback subcommand handler
// Detail: cmd_set.go — set subcommand handler
// Detail: cmd_archive.go — archive subcommand handler
// Detail: cmd_import.go — import subcommand handler
// Detail: import_host_dns.go — import-host-dns subcommand handler
// Detail: cmd_rename.go — rename subcommand handler
//
// Package config provides the ze config subcommand.
package cli

import (
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/suggest"
)

// Exit codes for config commands.
const (
	exitOK      = 0 // Success
	exitInvalid = 1 // The configuration was read and is not usable
	exitError   = 2 // Error (file not found, parse error, etc.)
)

// Section titles and repeated entries of the help pages that every subcommand
// builds. One spelling for each keeps the pages consistent across subcommands.
const (
	helpSectionDescription = "Description"
	helpSectionOptions     = "Options"
	helpSectionExitCodes   = "Exit codes"

	helpFlagDryRun = "--dry-run"
	helpFlagBackup = "--backup <file>"
	helpFlagReload = "--reload"

	helpDescSuccess = "Success"

	cmdConfigEdit = "ze config edit"
)

// modeOffline marks a command that reads or writes config files without a
// running daemon. The help output groups commands by this tag.
const modeOffline = "offline"

const (
	configVerbActivate   = "activate"
	configVerbDeactivate = "deactivate"
	configVerbDiff       = "diff"
	configVerbHistory    = "history"
	flagTokenBackup      = "--backup"
	flagTokenUser        = "--user"
)

// storageHandlers maps subcommand names to handler functions that receive storage.
var storageHandlers = map[string]func(storage.Storage, []string) int{
	"edit":               cmdEditWithStorage,
	formSet:              cmdSetWithStorage,
	configVerbDeactivate: cmdDeactivateWithStorage,
	configVerbActivate:   cmdActivateWithStorage,
	configVerbHistory:    cmdHistoryWithStorage,
	"rollback":           cmdRollbackWithStorage,
	"archive":            cmdArchiveWithStorage,
	configVerbDiff:       cmdDiffWithStorage,
	"list":               cmdListWithStorage,
	"cat":                cmdCatWithStorage,
	"import":             cmdImportWithStorage,
	"rename":             cmdRenameWithStorage,
}

// subcommandHandlers maps subcommand names to their handler functions.
// Using a map avoids both if-else chains (gocritic lint) and switch default
// (hook false positive for /config/ path).
var subcommandHandlers = map[string]func([]string) int{
	"validate":        cmdValidate,
	"migrate":         cmdMigrate,
	"fmt":             cmdFmt,
	"dump":            cmdDump,
	"completion":      cmdCompletion,
	"fix":             cmdFix,
	"graph":           cmdGraph,
	"show":            cmdShow,
	"import-host-dns": cmdImportHostDNS,
}

// Run executes the config subcommand with filesystem storage (backward compat).
// Returns exit code.
func Run(args []string) int {
	return RunWithStorage(nil, args)
}

// RunWithStorage executes the config subcommand with the given storage backend.
// Returns exit code.
func RunWithStorage(store storage.Storage, args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}

	subcmd := args[0]
	subArgs := args[1:]

	// Check for help first
	if subcmd == "help" || subcmd == "-h" || subcmd == "--help" {
		usage()
		return 0
	}

	// Look up storage-aware handler first
	if handler, ok := storageHandlers[subcmd]; ok {
		return handler(store, subArgs)
	}

	// Look up plain handler
	if handler, ok := subcommandHandlers[subcmd]; ok {
		return handler(subArgs)
	}

	// Unknown subcommand
	fmt.Fprintf(os.Stderr, "unknown config subcommand: %s\n", subcmd)
	allCmds := make([]string, 0, len(storageHandlers)+len(subcommandHandlers))
	for k := range storageHandlers {
		allCmds = append(allCmds, k)
	}
	for k := range subcommandHandlers {
		allCmds = append(allCmds, k)
	}
	if s := suggest.Command(subcmd, allCmds); s != "" {
		fmt.Fprintf(os.Stderr, "hint: did you mean '%s'?\n", s)
	}
	usage()
	return 1
}

// printCommitWarnings writes one advisory line for each warning a save
// produced, before the command's own success line. A warning never changes the
// exit code: the value the operator asked for is already written, and this is
// the only place they learn ze thought it weak.
func printCommitWarnings(warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning) //nolint:errcheck // best-effort operator output
	}
}

func usage() {
	p := helpfmt.Page{
		Command:   "ze config",
		ShortHelp: "Create and manage Ze configurations",
		Usage:     []string{"ze config <command> [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Editing", Entries: []helpfmt.HelpEntry{
				{Name: "edit [file]", Desc: "Interactive editor (default: <identity>.conf)"},
				{Name: "set <file> <path> <val>", Desc: "Set a value by path"},
				{Name: "deactivate <file> <path>", Desc: "Mark a node inactive (kept in file, skipped at apply)"},
				{Name: "activate <file> <path>", Desc: "Clear the inactive flag on a node"},
				{Name: "import-host-dns [--dry-run]", Desc: "Import non-loopback DNS servers from /etc/resolv.conf into local ze.conf"},
			}},
			{Title: "Storage", Entries: []helpfmt.HelpEntry{
				{Name: "import [--dir folder] [--name n] [--yes] <file>...", Desc: "Import files into an initialized store; an existing config is replaced only when confirmed (--yes, or y on a terminal)"},
				{Name: "rename <old> <new>", Desc: "Rename a stored config"},
				{Name: "list [--backup <artifact>]", Desc: "List stored and loose configs, or an artifact's"},
				{Name: "cat <key>", Desc: "Print a stored entry"},
			}},
			{Title: "Inspection", Entries: []helpfmt.HelpEntry{
				{Name: "validate <file>", Desc: "Validate configuration file"},
				{Name: "fix --plan <file>", Desc: "Generate repair plan for diagnostics"},
				{Name: "show <file> [path...]", Desc: "Show the config tree at a path (one-shot)"},
				{Name: "dump <file>", Desc: "Parse and display config"},
				{Name: "diff <f1> <f2>", Desc: "Compare two configs"},
				{Name: "diff <N> <file>", Desc: "Compare rollback revision N against current"},
				{Name: "fmt <file>", Desc: "Format and normalize"},
				{Name: "graph <file>", Desc: "Show config dependency graph (JSON)"},
			}},
			{Title: "History", Entries: []helpfmt.HelpEntry{
				{Name: "history <file>", Desc: "List rollback revisions"},
				{Name: "rollback <N> <file>", Desc: "Restore from rollback revision N"},
				{Name: "archive <name>", Desc: "Archive to a named destination (via daemon)"},
			}},
			{Title: "Migration", Entries: []helpfmt.HelpEntry{
				{Name: "migrate <file>", Desc: "Rewrite a config in the set or hierarchical form"},
			}},
			{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
				{Name: "-f", Desc: "Bypass database, use filesystem directly"},
				{Name: helpFlagBackup, Desc: "edit, show, diff, set, list: work inside a backup artifact"},
			}},
		},
		Examples: []string{
			cmdConfigEdit,
			"ze config import router.conf",
			"ze config import --name production.conf /etc/ze/router.conf",
			"ze config import --yes --name router.conf candidate.conf",
			"ze config import --dir /etc/ze /tmp/router.conf",
			"ze config validate router.conf",
			"ze config show router.conf bgp peer edge1",
			"ze config set router.conf bgp local as 65000",
		},
	}
	p.WriteErr()
}

// Design: docs/architecture/api/commands.md -- indexed config rollback.
// Overview: main.go — dispatch and exit codes

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/storage/daemonroute"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func cmdRollbackWithStorage(store storage.Storage, args []string) int {
	return cmdRollbackImpl(store, args)
}

func cmdRollback(args []string) int {
	return cmdRollbackImpl(nil, args)
}

func cmdRollbackImpl(store storage.Storage, args []string) int {
	return cmdRollbackThrough(store, args, daemonroute.OverSSH)
}

func cmdRollbackThrough(store storage.Storage, args []string, ask daemonroute.Ask) int {
	fs := flag.NewFlagSet("config rollback", flag.ExitOnError)
	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   "ze config rollback",
			ShortHelp: "Restore a configuration file from rollback revision N",
			Usage:     []string{"ze config rollback <N> <file>"},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionDescription, Entries: []helpfmt.HelpEntry{
					{Name: "", Desc: "Use 'ze config history <file>' to list available revisions."},
				}},
				{Title: helpSectionExitCodes, Entries: []helpfmt.HelpEntry{
					{Name: "0", Desc: helpDescSuccess},
					{Name: "2", Desc: "Error (file not found, invalid revision, etc.)"},
				}},
			},
			SeeAlso: []string{"ze config history"},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	if fs.NArg() != 2 {
		fmt.Fprintf(os.Stderr, "error: requires exactly a revision number and config file\n")
		fs.Usage()
		return exitError
	}

	n, err := strconv.Atoi(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid revision number: %s\n", fs.Arg(0))
		return exitError
	}

	// Rollback restores from the rollback/ revision history keyed by the config
	// file's path; a config read from stdin ("-") has no such history.
	if cliio.IsStdin(fs.Arg(1)) {
		fmt.Fprintf(os.Stderr, "error: rollback needs on-disk revision history; a config read from stdin (\"-\") has none\n")
		return exitError
	}

	file := fs.Arg(1)
	if store == nil {
		owned, openErr := resolve.StorageFor(file)
		if errors.Is(openErr, storage.ErrBusy) {
			selected, routeErr := rollbackConfigThroughDaemon(resolve.StoreDir(file), file, n, openErr, ask)
			if routeErr != nil {
				fmt.Fprintln(os.Stderr, "error:", rollbackRouteRefusal(routeErr, file))
				return exitError
			}
			return printConfigRollback(n, selected)
		}
		if openErr != nil {
			var out textbuf.Buffer
			out.Str("error: config rollback: ").Err(openErr).Byte('\n').StdErr() //nolint:errcheck // terminal output
			return exitError
		}
		defer owned.Close() //nolint:errcheck // Offline ownership.
		store = owned
	}

	// A config the store holds is the one `ze config cat` prints and `ze start`
	// boots, so its rollback publishes a new active version, whether or not a
	// file of the same name sits in the folder: rewriting that file would leave
	// the stored config unchanged while reporting success.
	stored, err := fileNamesStoredConfig(store, file)
	if err != nil {
		var out textbuf.Buffer
		out.Str("error: config rollback: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // terminal output
		return exitError
	}
	if stored {
		return rollbackStoredConfig(store, file, n)
	}
	return rollbackLooseFile(store, file, n)
}

// fileNamesStoredConfig reports whether file names a config that store holds
// (storeHoldsConfig), judged by the stored name file selects. A file whose
// name no stored config can carry names none, so it answers false: that is the
// loose-file route, never a masked failure, and a store that cannot read the
// name's active pointer is an error.
func fileNamesStoredConfig(store storage.Storage, file string) (bool, error) {
	name, err := storage.StoredConfigName(store, file)
	if err != nil {
		// refuse-by-default: guards cmdRollbackThrough -- a name no stored config can carry keeps the loose-file route
		return false, nil //nolint:nilerr // The refused name is the answer, not a failure to read it.
	}
	return storeHoldsConfig(store, name)
}

// rollbackLooseFile restores revision n of a loose file in a folder whose
// store keeps that file's history and holds no config of its name. The file
// is rewritten and the content it replaces is recorded as a new revision.
func rollbackLooseFile(store storage.Storage, file string, n int) int {
	ed, err := cli.NewLooseFileEditor(store, file)
	if err != nil {
		// No stored config has this name, so the loose file is the only thing
		// it can name: one that does not read is a name the operator mistyped
		// or a file they cannot open, and the list shows what exists.
		fmt.Fprintln(os.Stderr, "error:", opererr.Wrap(err,
			"ze config rollback: cannot read "+file,
			"No stored config has this name, and rollback reads the file before it restores a revision over it",
			"ze config list"))
		return exitError
	}
	defer ed.Close() //nolint:errcheck // best effort cleanup

	backups, err := ed.ListBackups()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", opererr.Wrap(err,
			"ze config rollback: cannot read the revision history of "+file,
			"Rollback restores a revision from that history, so nothing was changed",
			configRollbackHistoryLine(file)))
		return exitError
	}

	if n < 1 {
		fmt.Fprintln(os.Stderr, "error:", revisionNotFound(file, n, len(backups)))
		return exitError
	}
	if n > len(backups) {
		fmt.Fprintln(os.Stderr, "error:", revisionNotFound(file, n, len(backups)))
		return exitError
	}

	// The owner lock cmdRollbackThrough took refuses a running daemon's store,
	// so a window record here was left by a daemon that stopped during a
	// window. Its next start reverts that window, which would wipe this write,
	// so the write is refused and the refusal says to start the daemon.
	err = confirm.WriteOutsideRecorded(store, file, func() error {
		return ed.Rollback(backups[n-1].Path)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", looseRollbackRefusal(file, err))
		return exitError
	}

	return printConfigRollback(n, backups[n-1].Timestamp)
}

// revisionNotFound is the operator error of a revision number outside the
// file's history: the history numbers its revisions from 1 to count.
func revisionNotFound(file string, n, count int) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("ze config rollback: revision ").Int(int64(n)).Str(" not found (have ").Int(int64(count)).Str(" revisions)")
	return opererr.New(problem.String(),
		"Rollback takes a revision number that the history of "+file+" lists, so nothing was changed",
		configRollbackHistoryLine(file))
}

// looseRollbackRefusal is the operator error of a loose-file rollback that
// did not finish. A window a stopped daemon left open is answered with its
// own refusal (windowRefusal), whose fix is the command that clears it.
func looseRollbackRefusal(file string, err error) *opererr.Error {
	if refusal, recorded := windowRefusal(err); recorded {
		return refusal
	}
	return opererr.Wrap(err,
		"ze config rollback: the rollback of "+file+" did not finish",
		"No successful rollback was confirmed. Inspect the history before retrying",
		configRollbackHistoryLine(file))
}

// windowRefusal answers the refusal WriteOutsideRecorded gives when a daemon
// stopped during a confirm window, and whether err is that refusal. Its
// boot recovery command stays on the final line.
func windowRefusal(err error) (*opererr.Error, bool) {
	stopped, recorded := err.(*confirm.StoppedWindowError) //nolint:errorlint // WriteOutsideRecorded returns this refusal directly, before apply.
	if !recorded {
		return nil, false
	}
	var refusal *opererr.Error = stopped.OperatorError() //nolint:modernize,staticcheck // inferdecl/ST1023: Pin the complete stopped-window refusal type at the stderr boundary.
	return refusal, true
}

// rollbackStoredConfig leaves selection and publication inside one owner
// transaction. Selecting first could let concurrent history change the index.
func rollbackStoredConfig(store storage.Storage, name string, revision int) int {
	var selected storage.VersionInfo
	err := confirm.WriteOutsideRecorded(store, name, func() error {
		var rollbackErr error
		selected, _, rollbackErr = storage.RollbackConfig(store, name, revision)
		return rollbackErr
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", storedRollbackRefusal(name, err))
		return exitError
	}
	return printConfigRollback(revision, selected.Date)
}

// storedRollbackRefusal is the operator error of a stored rollback that did
// not finish. An operator error the store gave (the freeze of a managed
// device, a key the freeze could not read) is answered as the store wrote it:
// wrapping it would end the message on another fix than its own.
func storedRollbackRefusal(name string, err error) *opererr.Error {
	if refusal, recorded := windowRefusal(err); recorded {
		return refusal
	}
	if refusal, given := storage.FreezeRefusal(err); given {
		return refusal
	}
	return opererr.Wrap(err,
		"ze config rollback: the stored rollback could not finish",
		"The requested publication was not confirmed. Inspect its history before retrying.",
		configRollbackHistoryLine(name))
}

func printConfigRollback(revision int, selected time.Time) int {
	fmt.Printf("Rolled back to revision %d (%s)\n", revision, selected.Format("2006-01-02 15:04:05"))
	return exitOK
}

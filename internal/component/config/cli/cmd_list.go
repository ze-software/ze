// Design: docs/architecture/config/syntax.md — config list/cat commands

package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowConfigCat = "show config cat"
	pipeOpLimit      = "limit"
	limitKeyID       = "id"

	// cmdShowConfigList lists the keys `show config cat` reads.
	cmdShowConfigList = "show config list"
	// heldKeysShownMax bounds the stored keys an unknown-key refusal names.
	heldKeysShownMax = 10
)

// cmdListWithStorage lists stored configurations and explicit loose files.
//
// `ze config list --backup <artifact>` lists the configs inside a backup
// artifact instead, and only those: the loose files beside the operator have
// nothing to do with what the artifact holds.
func cmdListWithStorage(store storage.Storage, args []string) int {
	fs := flag.NewFlagSet("config list", flag.ContinueOnError)
	backupPath := fs.String(flagBackup, "", "List the configs inside a backup artifact")
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "usage: ze config list [--backup <artifact>]")
		return exitError
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: ze config list [--backup <artifact>]")
		return exitError
	}
	if *backupPath != "" {
		backup, err := openBackup(*backupPath, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: config list: %v\n", err)
			return exitError
		}
		defer backup.Close() //nolint:errcheck // Read-only inspection.
		found, err := listStored(backup)
		if err != nil {
			fmt.Fprint(os.Stderr, command.LocalErrorLine(err))
			return exitError
		}
		if !found {
			fmt.Fprintf(os.Stderr, "No config found in %s.\n", *backupPath)
		}
		return exitOK
	}
	if store == nil {
		var err error
		store, err = storage.OpenReadOnly(resolve.StoreDir(""), resolve.StoreDir(""))
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: config list: %v\n", err)
			return exitError
		}
		defer store.Close() //nolint:errcheck // Read-only inspection.
	}
	rows, err := configListRows(store, true)
	if err != nil {
		fmt.Fprint(os.Stderr, command.LocalErrorLine(err))
		return exitError
	}
	for _, row := range rows {
		fmt.Printf("[%s] %s\n", row.Source, row.Path)
	}

	if len(rows) == 0 {
		fmt.Fprintln(os.Stderr, "No config files found. Use 'ze config edit' to create one.")
	}
	return exitOK
}

// listStored prints every active and draft config the store holds, one
// "[data] <key>" line each, and reports whether it printed any. A listing
// failure returns before printing, distinct from a genuinely empty store.
func listStored(store storage.Storage) (bool, error) {
	rows, err := configListRows(store, false)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		fmt.Printf("[%s] %s\n", row.Source, row.Path)
	}
	return len(rows) != 0, nil
}

// configSearchDirs returns directories to scan for .conf files: the XDG
// config directory and the working directory. A working directory that cannot
// be established refuses the search rather than silently losing that source.
func configSearchDirs() ([]string, error) {
	var dirs []string
	if dir := xdgConfigDir(); dir != "" {
		dirs = append(dirs, dir)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return append(dirs, cwd), nil
}

// xdgConfigDir answers ze's directory under the XDG config home
// (~/.config/ze/), or empty when neither XDG_CONFIG_HOME nor HOME is set.
func xdgConfigDir() string {
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		if home := os.Getenv("HOME"); home != "" {
			configHome = filepath.Join(home, ".config")
		}
	}
	if configHome == "" {
		return ""
	}
	return filepath.Join(configHome, "ze")
}

// cmdCatWithStorage prints the content of a stored key.
func cmdCatWithStorage(store storage.Storage, args []string) int {
	return command.PrintLocalAnswer(cmdShowConfigCat, catAnswer(store, args))
}

// showConfigCatFix answers the pipe form that reads one stored snapshot, as
// the dispatcher's own refusal of a second word after `show config cat` writes
// it (command.LimitFix): its value is the store-key kind's example, so the fix
// runs when pasted, and the handler's refusals and the dispatcher's name one
// line.
func showConfigCatFix() string {
	return command.LimitFix(cmdShowConfigCat, limitKeyID)
}

// dataCat answers `show config cat | limit id <id>` on both local and daemon
// routes by extracting the snapshot id from the declared `limit` pipe filter.
func dataCat(validated command.ValidatedArgs) command.LocalAnswer {
	return dataCatWithStore(nil, validated)
}

// dataCatWithStore validates the `| limit id <id>` pipe selection for
// `show config cat` and reads the selected snapshot from store (or the default
// store when store is nil). A word typed after the command reached the
// dispatcher first, which rewrites one word into `| limit id <word>` and
// refuses more, so the handler reads only pipes.
func dataCatWithStore(store storage.Storage, validated command.ValidatedArgs) command.LocalAnswer {
	ops := validated.PipeOperations()
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		return command.LocalRefusal(exitError, command.LocalErrorLine(opererr.New(
			cmdShowConfigCat+": unknown pipe operation "+op.Name,
			"the command supports only | limit id <id>",
			showConfigCatFix(),
		)))
	}
	ids := command.PipeKeyValues(ops, pipeOpLimit, limitKeyID)
	if len(ids) == 0 {
		return command.LocalRefusal(exitError, command.LocalErrorLine(opererr.New(
			cmdShowConfigCat+": a snapshot id is required",
			"show config cat prints one stored configuration snapshot; run show config list to list available ids",
			showConfigCatFix(),
		)))
	}
	selected := ids[0]
	for _, candidate := range ids[1:] {
		if candidate != selected {
			var what textbuf.Buffer
			what.Str(cmdShowConfigCat).Str(": conflicting snapshot ids ").Str(selected).Str(" and ").Str(candidate)
			return command.LocalRefusal(exitError, command.LocalErrorLine(opererr.New(
				what.String(),
				"show config cat prints one stored configuration snapshot",
				cmdShowConfigCat+" | "+pipeOpLimit+" "+limitKeyID+" "+candidate,
			)))
		}
	}
	return catAnswer(store, []string{selected})
}

// catAnswer answers `ze config cat <key>`: the stored file's bytes as a
// Blob, or the refusal in Diagnostic. A nil store opens the default store
// read-only. It writes nothing itself (command.LocalDataHandler).
func catAnswer(store storage.Storage, args []string) command.LocalAnswer {
	if len(args) != 1 {
		return command.LocalRefusal(1, "usage: ze config cat <key>\n")
	}
	if store == nil {
		var err error
		store, err = storage.OpenReadOnly(resolve.StoreDir(""), resolve.StoreDir(""))
		if err != nil {
			var tb textbuf.Buffer
			return command.LocalRefusal(exitError, tb.Str("error: config cat: ").Err(err).Byte('\n').String())
		}
		defer store.Close() //nolint:errcheck // Read-only inspection.
	}

	data, err := store.ReadFile(args[0])
	if errors.Is(err, fs.ErrNotExist) {
		return command.LocalRefusal(exitError, command.LocalErrorLine(unknownSnapshotRefusal(store, args[0])))
	}
	if err != nil {
		return command.LocalRefusal(exitError, command.LocalErrorLine(err))
	}
	return command.LocalAnswer{Payload: command.Blob(data), Code: exitOK}
}

// unknownSnapshotRefusal refuses a key the store does not hold, naming the
// keys `show config list` prints for the store (sorted, at most
// heldKeysShownMax), so an unknown key never reads as an empty snapshot. A
// store that cannot list its keys says so in the why rather than naming none.
func unknownSnapshotRefusal(store storage.Storage, key string) *opererr.Error {
	var what textbuf.Buffer
	what.Str(cmdShowConfigCat).Str(": no stored configuration ").Quoted(key)
	var why textbuf.Buffer
	rows, err := configListRows(store, false)
	switch {
	case err != nil:
		why.Str("the store does not hold it, and listing the keys it holds failed: ").Err(err)
	case len(rows) == 0:
		why.Str("the store holds no configuration")
	default:
		keys := make([]string, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, row.Path)
		}
		slices.Sort(keys)
		shown := keys[:min(len(keys), heldKeysShownMax)]
		why.Str("the store holds ").Str(textbuf.Join(shown, ", "))
		if hidden := len(keys) - len(shown); hidden > 0 {
			why.Str(", and ").Int(int64(hidden)).Str(" more")
		}
	}
	return opererr.New(what.String(), why.String(), cmdShowConfigList)
}

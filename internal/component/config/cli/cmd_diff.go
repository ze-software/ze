// Design: docs/architecture/config/syntax.md — config diff command
// Overview: main.go — dispatch and exit codes

package cli

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func cmdDiffWithStorage(store storage.Storage, args []string) int {
	return cmdDiffImpl(store, args)
}

func cmdDiff(args []string) int {
	return cmdDiffImpl(nil, args)
}

func cmdDiffImpl(store storage.Storage, args []string) int {
	fs := flag.NewFlagSet("config diff", flag.ExitOnError)
	backupPath := fs.String(flagBackup, "", "Compare configs inside a backup artifact")
	user := fs.String("user", "", "account that asks the running ze about a config that declares an external plugin")
	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   "ze config diff",
			ShortHelp: "Compare two configuration files and show differences",
			Description: "Compares every part of the config. The bgp block is compared resolved, after " +
				"template expansion, so a value a peer inherits shows on that peer.",
			Usage: []string{
				"ze config diff <file1> <file2>",
				"ze config diff <N> <file>",
				"ze config diff --backup <artifact> <name1> <name2>",
				"ze config diff --backup <artifact> <N> <name>",
			},
			Sections: []helpfmt.HelpSection{
				{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
					accountOptionHelp(),
				}},
				{Title: helpSectionExitCodes, Entries: []helpfmt.HelpEntry{
					{Name: "0", Desc: "Success (differences shown, or no differences)"},
					{Name: "2", Desc: "File not found or parse error"},
				}},
			},
		}
		p.WriteErr()
		fmt.Fprintf(os.Stderr, "\nWhen first argument is a number, compares current config against rollback revision N.\n")
		fmt.Fprintf(os.Stderr, "Use - for stdin (only one file can be stdin).\n")
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}

	if *backupPath != "" {
		backup, err := openBackup(*backupPath, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitError
		}
		defer backup.Close() //nolint:errcheck // Read-only comparison.
		store = backup
	}

	// typed is the operator's words after `ze config diff`, for the command a
	// failed ask of the running ze names (diffAsking).
	var typed textbuf.Buffer
	if *backupPath != "" {
		typed.Str("--").Str(flagBackup).Byte(' ').Str(*backupPath).Byte(' ')
	}
	typed.Str(strings.Join(fs.Args(), " "))

	var diag textbuf.Buffer
	diff, code := diffAsking(store, fs.Args(), typed.String(), command.RouteLocal, *user, routeAsk, &diag)
	diag.StdErr() //nolint:errcheck // CLI diagnostic, nothing to report a stderr failure to.
	if code != exitOK {
		if fs.NArg() < 2 {
			fs.Usage()
		}
		return code
	}
	return outputDiffText(diff)
}

// diffInputs is the two sides of one comparison, each read once.
type diffInputs struct {
	// first and second are the bytes of the two sides.
	first, second []byte
	// firstName and secondName name the sides in a refusal: the file as it
	// was given, or the history entry of a revision.
	firstName, secondName string
	// fromRevision is true when the first side is a rollback revision.
	fromRevision bool
	// secondErr is why the second side could not be read. compareDiffInputs
	// reports it after any refusal of the first side.
	secondErr error
}

// readDiffInputs reads the two sides args name, each once: two files, or a
// revision number and the file whose history holds it. It is the reading half
// of a comparison, apart from compareDiffInputs so the caller that asks the
// running ze about the two sides (diffAsking) reads them once and sends the
// same bytes the local comparison would parse; standard input cannot be read
// twice.
func readDiffInputs(store storage.Storage, args []string) (diffInputs, *opererr.Error) {
	if len(args) != 2 {
		return diffInputs{}, opererr.New("requires exactly two config files, or revision number and config file",
			"The comparison needs both a starting point and a target.", "ze config diff <file1> <file2>")
	}

	// Check if first arg is a revision number (diff against rollback)
	file1 := args[0]
	file2 := args[1]
	var revisionStore storage.Storage
	// fromRevision names the revision branch: an empty revision reads back
	// as zero bytes, so revisionData alone cannot say whether one was read.
	fromRevision := false
	var revisionData []byte
	if n, err := strconv.Atoi(file1); err == nil {
		if store == nil {
			revisionStore, err = storage.OpenReadOnly(resolve.StoreDir(file2), resolve.StoreDir(file2))
			if err != nil {
				return diffInputs{}, opererr.Wrap(err, "The configuration history could not be opened.",
					"The requested revision cannot be read", configRollbackHistoryLine(file2))
			}
			defer revisionStore.Close() //nolint:errcheck // Read-only history.
		} else {
			revisionStore = store
		}
		resolved, data, err := resolveRollbackVersion(revisionStore, file2, n)
		if err != nil {
			return diffInputs{}, opererr.Wrap(err, "The configuration revision could not be read.",
				"Choose an available revision", configRollbackHistoryLine(file2))
		}
		file1 = resolved
		revisionData = data
		fromRevision = true
	}

	firstStore := store
	if revisionStore != nil {
		firstStore = revisionStore
	}
	firstData := revisionData
	if !fromRevision {
		var readErr error
		firstData, readErr = readDiffSource(firstStore, file1)
		if readErr != nil {
			return diffInputs{}, configReadRefusal(file1, readErr)
		}
	}
	// A revision compares against the current config its history belongs to:
	// the stored config when the folder's store holds that name, whether or
	// not a file of the same name sits beside it, and the loose file otherwise.
	secondStore := store
	if secondStore == nil && fromRevision {
		stored, heldErr := fileNamesStoredConfig(revisionStore, file2)
		if heldErr != nil {
			return diffInputs{}, opererr.Wrap(heldErr, "The current configuration could not be located.",
				"The comparison needs a readable configuration", cmdShowConfigList)
		}
		if stored {
			secondStore = revisionStore
		}
	}
	// Read each source once before selecting the schema. A failed second read
	// contributes no declaration; compareDiffInputs reports it after any
	// refusal of the first source, preserving the existing precedence over a
	// later stdin error.
	secondData, secondReadErr := readDiffSource(secondStore, file2)
	return diffInputs{
		first:        firstData,
		second:       secondData,
		firstName:    file1,
		secondName:   file2,
		fromRevision: fromRevision,
		secondErr:    secondReadErr,
	}, nil
}

// compareDiffInputs compares the two sides readDiffInputs read, with every
// secret value masked. Each route renders the refusal at its own boundary.
func compareDiffInputs(inputs diffInputs) (*config.ConfigDiff, *opererr.Error) {
	file1, file2 := inputs.firstName, inputs.secondName
	firstData, secondData, secondReadErr := inputs.first, inputs.second, inputs.secondErr
	sources := make([]config.ConfigSource, 0, 2)
	sources = append(sources, config.ConfigSource{Text: string(firstData), Path: file1})
	if secondReadErr == nil {
		sources = append(sources, config.ConfigSource{Text: string(secondData), Path: file2})
	}
	schema, declared, err := config.SchemaWithDeclaredPlugins(sources...)
	if err != nil {
		if opErr, isOperErr := errors.AsType[*opererr.Error](err); isOperErr {
			return nil, opErr
		}
		return nil, opererr.Wrap(err, "The configuration schema could not be loaded.",
			"Both configurations must use the same schema", "ze show doctor")
	}

	tree1, err := parseAndResolve(schema, firstData)
	if err != nil {
		return nil, diffParseRefusal(file1, declared, err)
	}
	if secondReadErr != nil {
		return nil, configReadRefusal(file2, secondReadErr)
	}
	tree2, err := parseAndResolve(schema, secondData)
	if err != nil {
		return nil, diffParseRefusal(file2, declared, err)
	}
	diff, err := infra.DiffConfigs(schema, tree1, tree2)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return nil, refusal
		}
		return nil, opererr.Wrap(err, "The configurations could not be compared.",
			"No complete set of changes is available", "ze show doctor")
	}
	return diff, nil
}

func diffParseRefusal(path string, declared *config.DeclaredSchemas, cause error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](declared.Explain(cause)); ok {
		return opererr.Wrap(refusal.Unwrap(), path+": "+refusal.Problem(), refusal.Why(), refusal.Fix())
	}
	return opererr.Wrap(cause, path+": configuration could not be compared.",
		"Check the configuration syntax and dependencies", validateFix(path))
}

// resolveRollbackVersion resolves a revision number to its history entry key
// and its bytes, read through the entry's object with the hash verified.
func resolveRollbackVersion(store storage.Storage, configPath string, n int) (string, []byte, error) {
	backups, err := store.ListVersions(configPath)
	if err != nil {
		return "", nil, err
	}
	if n < 1 || n > len(backups) {
		return "", nil, fmt.Errorf("revision %d not found (have %d revisions)", n, len(backups))
	}
	data, err := store.ReadVersion(configPath, backups[n-1].Stamp)
	if err != nil {
		return "", nil, err
	}
	return backups[n-1].Path, data, nil
}

// readDiffSource reads one input exactly once, before selecting the schema.
// A nil store means an explicit path. Stdin remains a stream even when the
// other source comes from storage.
func readDiffSource(store storage.Storage, path string) ([]byte, error) {
	if store == nil {
		return cliio.ReadFile(path)
	}
	if cliio.IsStdin(path) {
		return cliio.ReadFile(path)
	}
	name, err := storage.StoredConfigName(store, path)
	if err != nil {
		return nil, err
	}
	return storage.ReadActiveConfig(store, name)
}

// parseAndResolve parses one side of a comparison and resolves its bgp block
// for infra.DiffConfigs, which compares the whole tree.
func parseAndResolve(schema *config.Schema, data []byte) (*infra.DiffSide, error) {
	p := config.NewParser(schema)
	tree, err := p.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	side, err := infra.NewDiffSide(tree)
	if err != nil {
		return nil, fmt.Errorf("resolve: %w", err)
	}
	return side, nil
}

// outputDiffText prints the comparison `ze config diff` answers, drawn as the
// text rendering of `show config diff` draws it (drawConfigDiff).
func outputDiffText(diff *config.ConfigDiff) int {
	fmt.Print(drawConfigDiff(diff))
	return exitOK
}

// drawConfigDiff draws a comparison as the lines an operator reads: one
// `+ path: value` per added leaf, then one `- path: value` per removed leaf,
// then one `~ path: old -> new` per changed leaf, each set in path order, or
// "No differences" when nothing differs. The line of a changed template ends
// with "(secret changed)" when its masked texts do not show the change of a
// secret. It is the one declaration of that
// format: `ze config diff` prints it (outputDiffText), and the text rendering
// of the `show config diff` and `show config supplied diff` answers draws it
// (renderConfigDiffText). It masks nothing itself: infra.DiffConfigs already
// put the secret placeholder in every value the schema marks.
func drawConfigDiff(diff *config.ConfigDiff) string {
	var tb textbuf.Buffer
	if infra.DiffChangeCount(diff) == 0 {
		return tb.Str("No differences\n").String()
	}
	for _, k := range sortedKeys(diff.Added) {
		tb.Str("+ ").Str(k).Str(": ").Str(fmt.Sprint(diff.Added[k])).Byte('\n')
	}
	for _, k := range sortedKeys(diff.Removed) {
		tb.Str("- ").Str(k).Str(": ").Str(fmt.Sprint(diff.Removed[k])).Byte('\n')
	}
	for _, k := range slices.Sorted(maps.Keys(diff.Changed)) {
		pair := diff.Changed[k]
		tb.Str("~ ").Str(k).Str(": ").Str(fmt.Sprint(pair.Old)).Str(" -> ").Str(fmt.Sprint(pair.New))
		if pair.SecretChanged {
			tb.Str(" (secret changed)")
		}
		tb.Byte('\n')
	}
	return tb.String()
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

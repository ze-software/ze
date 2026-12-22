// Design: docs/architecture/api/commands.md — where a command is served
// Related: docs/architecture/api/commands.md — the local-data path this serves
//
// config_data.go answers the config commands that HAVE an answer with
// structured data, so they reach the pipe layer. They printed text or JSON and
// returned an exit code, while YANG declared a wire method for some of them
// that no daemon handler implements.
//
// Each handler here is the payload half of the `ze config <sub>` command that
// prints for a reader, so one resolution feeds both spellings and they cannot
// drift. The rendering flag each of those commands carried is DELETED: `| json`,
// `| yaml` and `| table` render one payload (ai/rules/cli.md).
//
// THREE config answers are deliberately NOT here, and that is an answer rather
// than a gap:
//
//   - `show config cat` returns the configuration TEXT of one snapshot. The
//     text is the answer.
//   - `show config fmt` returns the config pretty-printed. The FORMATTING is
//     the answer, and a record of a formatting is a record of nothing.
//   - `ze config migrate` returns a configuration in the set or the
//     hierarchical form. Both are configuration TEXT, for the same reason, and
//     the form is grammar the operator types (parseOutputForm, cmd_migrate.go).

package cli

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Row keys of the answers below. register.go declares the column order with the
// same names, so a rename here that misses that file drops a column.
const (
	// flagStripPrivate and leafStripPrivate are the two spellings of the
	// secret mask on `show config dump`: the local flag, and the flag leaf the
	// model declares so the daemon route can be asked for it.
	flagStripPrivate = "--strip-private"
	leafStripPrivate = "strip-private"

	keyPath     = "path"
	keyRevision = "revision"
	keySource   = "source"
)

// warnedRefusal keeps advisory lines before the refusal, in emission order.
func warnedRefusal(code int, warnings string, refusal *opererr.Error) command.LocalAnswer {
	answer := command.LocalRefusal(code, refusal)
	answer.Diagnostic = warnings + answer.Diagnostic
	return answer
}

func configReadRefusal(path string, cause error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
		return refusal
	}
	return opererr.Wrap(cause, "Error reading config: "+path,
		"Check the source and its read permissions", validateFix(path))
}

func configStoreRefusal(cause error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
		return refusal
	}
	return opererr.Wrap(cause, "The configuration store could not be opened.",
		"The stored configurations are unavailable", "ze doctor")
}

// A plugin can supply its own recovery command. Keep it as the only fix.
func impliedConfigRefusal(cause error, help string) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
		return refusal
	}
	return opererr.Wrap(cause, "cannot display implied configuration",
		"offline implied evaluation failed", help)
}

// withRuntimeStore runs fn against the process's config storage.
//
// It opens the store the `ze config` subcommands open when no store is handed
// to RunWithStorage, so a data handler reaches the same storage the printing
// handler does.
//
// configPath is the file the store is opened beside, and named is that file
// as the caller spelled it. A refusal names the store beside named, as
// CallerPath's own refusals name the typed path: on the daemon route
// configPath is the resolved path, which the caller never typed, so naming it
// would make the two routes answer the same request with different words.
func withRuntimeStore(configPath, named string, fn func(storage.Storage) command.LocalAnswer) command.LocalAnswer {
	store, err := storage.OpenReadOnly(resolve.StoreDir(configPath), resolve.StoreDir(named))
	if err != nil {
		return command.LocalRefusal(exitError, configStoreRefusal(err))
	}
	defer func() {
		if err := store.Close(); err != nil {
			_ = err // best-effort cleanup before exit
		}
	}()
	return fn(store)
}

// dataDump answers `show config dump <file>`: the fully resolved configuration.
//
// It is ONE nested document rather than rows, and it declares that shape, so a
// row operator is refused over it by name instead of answering something
// plausible. The payload is the map `--json` emits, from the same
// resolveDump call, so the two spellings cannot disagree.
//
// The file is the model's `file` leaf, typed by position or by name
// (fileLeafTokens), so the dispatcher refuses any other word before this runs.
// Masking the secrets SELECTS what is answered, so the model declares it as
// the flag leaf `strip-private`, which every surface can send; the local
// `--strip-private` spelling reads the same.
func dataDump(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	stripPrivate := validated.Flag(leafStripPrivate)
	var configPath string
	for _, arg := range fileLeafTokens(validated) {
		if arg == flagStripPrivate || arg == leafStripPrivate {
			stripPrivate = true
			continue
		}
		if configPath != "" {
			continue
		}
		// `-` is the PATH that means stdin, not an option, so it is taken
		// before the leading-dash test below can drop it with the flags
		// (ai/rules/cli.md: "- means stdin or stdout"). Reading it as an
		// option left `show config dump -` reporting the path missing, and
		// the command had no way to be piped into at all.
		if cliio.IsStdin(arg) {
			configPath = arg
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		configPath = arg
	}
	// No file is no answer: this command parses the file it is given, in this
	// process, so it cannot say what a running daemon applied. The model makes
	// the file mandatory and refuses a line without it first, so what reaches
	// here is a line whose only word is an option. The refusal names the
	// daemon-side command that can answer.
	if configPath == "" {
		return command.LocalRefusal(1, opererr.New("show config dump needs a config file to read (use - for stdin).",
			"The running daemon can show the configuration it applied.", "show config running"))
	}

	readPath, pathRefusal := command.CallerPath(validated.Route(), "show config dump", args, configPath)
	if pathRefusal != nil {
		return command.LocalRefusal(exitError, pathRefusal)
	}

	outcome := routedDump(configPath, readPath, stripPrivate, validated.Route(), "", routeAsk)
	if outcome.answer.Code != exitOK {
		return outcome.answer
	}
	res, warnings := outcome.result, outcome.answer.Diagnostic
	// A config that resolved can still carry parse warnings: they travel
	// beside the payload, and the local route prints them before it.
	if !hasPipeOperation(validated.PipeOperations(), pipeOpImplied) {
		return command.LocalAnswer{Payload: res.dumpMap, Diagnostic: warnings}
	}

	cfgTree := res.tree
	if cfgTree == nil {
		var treeErr error
		cfgTree, treeErr = treeFromImpliedConfigMap(res.dumpMap)
		if treeErr != nil {
			return warnedRefusal(exitError, warnings, opererr.Wrap(
				treeErr,
				"cannot build configuration tree for implied view",
				"the resolved configuration could not be projected into a tree",
				"ze show config dump help"))
		}
	}
	report, err := config.BuildImpliedReport(cfgTree, config.ImpliedOptions{
		Offline:    true,
		ConfigFile: readPath,
	})
	if err != nil {
		return warnedRefusal(exitError, warnings, impliedConfigRefusal(err, "ze show config dump help"))
	}
	return command.LocalAnswer{
		Payload: config.ImpliedEnvelope{
			Config:  res.dumpMap,
			Implied: report,
		},
		Diagnostic: warnings,
	}
}

// dataList answers `show config list`: every configuration the daemon can see,
// from both places it looks.
//
// The printer wrote `[data] <key>` and `[fs] <path>` lines. The bracket prefix
// becomes a FIELD, which is what a row operator can select on: `| match data`
// used to match the prefix by accident of it being in the line.
func dataList(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) != 0 {
		return command.LocalUsage(exitError, "usage: show config list\n")
	}
	return withRuntimeStore("", "", func(store storage.Storage) command.LocalAnswer {
		rows, err := configListRows(store, true)
		if err != nil {
			return command.LocalRefusal(exitError, err)
		}
		return command.LocalAnswer{Payload: map[string]any{"configs": rows}}
	})
}

// dataHistory answers `show config history file <file>`: the rollback revisions
// stored beside a configuration, and the draft if one is open.
//
// The draft is a ROW like any other rather than a line printed above the table,
// so a caller sees one list and can select on it. The printer wrote
// `draft  (editing in progress)` before the numbered revisions, which no row
// operator could reach.
func dataHistory(validated command.ValidatedArgs) command.LocalAnswer {
	args := fileLeafTokens(validated)
	if len(args) != 1 {
		return command.LocalRefusal(exitError, opererr.New("requires exactly one config file",
			"History lists the revisions stored beside one configuration.", "ze config history <file>"))
	}
	if cliio.IsStdin(args[0]) {
		return command.LocalRefusal(exitError, opererr.New("history needs on-disk revision history",
			"A config read from stdin (\"-\") has none.", "ze config history <file>"))
	}

	// The store opened is the one beside the named file, so on the daemon
	// route the file must lie where the daemon reads configuration from. The
	// store is opened beside the path CallerPath answers, with every link
	// resolved: beside the typed spelling, a link placed anywhere that points
	// into a configuration directory would open a store the confinement never
	// judged. The revisions and the draft are named by that same path, since
	// the store refuses a name outside its own folder.
	storeBeside, pathRefusal := command.CallerPath(validated.Route(), "show config history", args, args[0])
	if pathRefusal != nil {
		return command.LocalRefusal(exitError, pathRefusal)
	}

	return withRuntimeStore(storeBeside, args[0], func(store storage.Storage) command.LocalAnswer {
		rows, err := configHistoryRows(store, storeBeside)
		if err != nil {
			return command.LocalRefusal(exitError, opererr.Wrap(err, "The configuration history could not be read.",
				"Check the stored configuration name", cmdShowConfigList))
		}

		return command.LocalAnswer{Payload: map[string]any{"revisions": rows}}
	})
}

// dataValidate answers `show config validation <file>`: whether the configuration is
// usable, and every diagnostic that says why not.
//
// The exit code is the verdict and the payload is the evidence, so a rejected
// configuration answers its diagnostics AND exits 1
// (command.LocalDataHandler).
func dataValidate(validated command.ValidatedArgs) command.LocalAnswer {
	args := fileLeafTokens(validated)
	if len(args) == 0 {
		return command.LocalRefusal(exitError, opererr.New("missing config file (use - for stdin)",
			"Validation needs a configuration source.", "ze config validate <file>"))
	}
	if len(args) > 1 {
		var reason textbuf.Buffer
		reason.Str("show config validation takes one config file, got ").Int(int64(len(args)))
		return command.LocalRefusal(exitError, opererr.New(reason.String(),
			"Validate each configuration separately.", "ze config validate <file>"))
	}

	data, selected, err := readValidationSource(validated.Route(), validated.Tokens(), args[0], validated.Flag("pending"))
	if err != nil {
		return command.LocalRefusal(exitError, err)
	}

	vctx := daemonOrDetachedValidationContext()
	if validated.Route().CallerLocal() {
		vctx = localSourceValidationContext(args[0])
	}
	return validationBytesAnswerWithContext(data, selected, vctx)
}

func validationBytesAnswerWithContext(data []byte, name string, vctx config.ValidationContext) command.LocalAnswer {
	result := runValidationWithContext(string(data), name, vctx)
	payload := diagnostic.NewValidateResult(result.Path, result.Valid, result.Diagnostics, result.Config)
	if result.Valid {
		return command.LocalAnswer{Payload: payload, Code: exitOK}
	}
	// The exit code is invisible on the daemon route (SSH session, web, MCP),
	// so the verdict also travels as one line beside the evidence: without it
	// the daemon reported a failure "with no reason" while the reasons sat in
	// the payload.
	var verdict textbuf.Buffer
	verdict.Str("error: ").Str(name).Str(" is not a valid configuration: ").
		Int(int64(len(result.Diagnostics))).Str(" diagnostic(s) in the answer say why\n")
	return command.LocalAnswer{Payload: payload, Code: exitInvalid, Diagnostic: verdict.String()}
}

// fileLeafTokens answers the words of a command whose model declares a `file`
// leaf (show config validation, show config graph, show config dump, show
// config fmt) with that leaf's value as
// a plain word: the file arrives positionally (`show config validation f`) or
// by name (`show config validation file f`, the form a generated MCP tool
// sends). Reading the raw tokens counted the keyword as a second file, so
// validation refused the keyed form and graph read a file named "file".
//
// The keyed value goes LAST, after any option word, because graph hands the
// words to a flag parser that stops at the first non-option.
func fileLeafTokens(validated command.ValidatedArgs) []string {
	words := validated.PositionalTokens()
	if file, keyed := validated.Keyed("file"); keyed {
		words = append(words, file)
	}
	return words
}

// dataDiff answers `show config diff <file1> <file2>` and
// `show config diff <N> <file>`: what the two resolved configurations do not
// agree about, with every secret value masked.
//
// It is ONE document holding three keyed sets rather than rows.
func dataDiff(validated command.ValidatedArgs) command.LocalAnswer {
	args, err := diffCallerPaths(validated)
	if err != nil {
		return command.LocalRefusal(exitError, err)
	}
	return routedDiff(nil, args, strings.Join(validated.Tokens(), " "), validated.Route(), "", routeAsk).answer()
}

// The three keys of the comparison document (diffAnswer). Together they are
// the exact key set its text drawing is registered under (renderConfigDiffText).
const (
	diffKeyAdded   = "added"
	diffKeyRemoved = "removed"
	diffKeyChanged = "changed"
)

// diffAnswer projects the shared comparison into the document both routes
// answer, keeping its three keyed sets independent of the input transport.
func diffAnswer(diff *config.ConfigDiff) command.LocalAnswer {
	return command.LocalAnswer{Payload: map[string]any{
		diffKeyAdded:   diff.Added,
		diffKeyRemoved: diff.Removed,
		diffKeyChanged: diff.Changed,
	}, Code: exitOK}
}

// renderConfigDiffText is the registered text drawing of the comparison
// document (diffAnswer), so the bare `show config diff` and
// `show config supplied diff` print each change with its values, as
// `ze config diff` does (drawConfigDiff). The generic text table would stop
// at its depth limit and print a changed pair as its field count. It reads
// the document as a daemon's answer is read (daemonDiff), which refuses any
// other shape rather than drawing nothing. `| json`, `| yaml` and `| table`
// keep the document. The values arrive masked, as diffAnswer was given them.
func renderConfigDiffText(answer json.RawMessage) (string, error) {
	diff, err := daemonDiff(answer)
	if err != nil {
		return "", err
	}
	return drawConfigDiff(diff), nil
}

// The two leaves of `show config diff`, older side first.
const (
	diffLeafFrom = "from"
	diffLeafTo   = "to"
)

// diffLeafTokens answers the two sides of `show config diff` in the order
// readDiffInputs reads them, older first. Each side is a leaf the model
// declares, typed by position (`show config diff a b`) or by name (`from a to
// b`, the form a generated MCP tool sends), so the keyed value is placed where
// its side goes: reading the raw tokens counted each keyword as a file.
func diffLeafTokens(validated command.ValidatedArgs) []string {
	words := make([]string, 0, 2)
	if from, keyed := validated.Keyed(diffLeafFrom); keyed {
		words = append(words, from)
	}
	words = append(words, validated.PositionalTokens()...)
	if to, keyed := validated.Keyed(diffLeafTo); keyed {
		words = append(words, to)
	}
	return words
}

// diffCallerPaths answers the two sides of `show config diff` (diffLeafTokens)
// with every file path confined to where the route may read
// (command.CallerPath). A leading revision number names no file, and
// readDiffInputs reads it as one; the file after it still names the store
// opened beside it, so it is confined too.
//
// A call with other than two words is answered unchanged: readDiffInputs refuses
// the count with its usage line, which says more than a path refusal would.
func diffCallerPaths(validated command.ValidatedArgs) ([]string, *opererr.Error) {
	tokens := diffLeafTokens(validated)
	if len(tokens) != 2 {
		return tokens, nil
	}
	words := make([]string, len(tokens))
	for i, word := range tokens {
		if i == 0 && isRevisionNumber(word) {
			words[i] = word
			continue
		}
		path, pathRefusal := command.CallerPath(validated.Route(), "show config diff", tokens, word)
		if pathRefusal != nil {
			return nil, pathRefusal
		}
		words[i] = path
	}
	return words, nil
}

// isRevisionNumber reports whether word is the revision readDiffInputs reads as a
// rollback point rather than a file: it uses strconv.Atoi, and so does this.
func isRevisionNumber(word string) bool {
	_, err := strconv.Atoi(word)
	return err == nil
}

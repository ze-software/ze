// Design: docs/architecture/config/syntax.md — config fmt command
// Overview: main.go — dispatch and exit codes

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrOldConfig is returned when fmt is called on an old config.
var ErrOldConfig = errors.New("config needs migration")

// configFmtBytes formats config bytes and returns formatted output and whether
// changes were made. It is the whole of `ze config fmt` between reading the
// input and acting on -w, --check or --diff, so the unit tests and the command
// run one path. source names the input in a refusal: the path, or "-" for stdin.
func configFmtBytes(source string, input []byte) (string, bool, error) {
	formatted, hasChanges, _, err := formatConfigBytes(source, input)
	return formatted, hasChanges, err
}

// formatConfigBytes is configFmtBytes with the advisory weakness of each
// password it hashed, which the command reports beside its answer. It writes
// nothing: the caller decides where the warnings go.
func formatConfigBytes(source string, input []byte) (string, bool, []string, error) {
	// The set and set-meta forms are flat command lists, the form the editor
	// stores. The hierarchical parser would refuse their first word as an
	// unknown keyword, which names neither the form nor the conversion.
	if form := config.DetectFormat(string(input)); form != config.FormatHierarchical {
		return "", false, nil, setFormRefusal(source, form)
	}

	// The schema of this process's module set: with no daemon, the compiled-in
	// one joined to what the program of each external plugin declares in
	// declare mode (config.SchemaWithDeclaredPlugins).
	schema, declared, err := config.SchemaWithDeclaredPlugins(config.ConfigSource{Text: string(input), Path: source})
	if err != nil {
		if _, isOperErr := errors.AsType[*opererr.Error](err); isOperErr {
			return "", false, nil, err
		}
		return "", false, nil, fmt.Errorf("YANG schema: %w", err)
	}
	p := config.NewParser(schema)
	tree, err := p.Parse(string(input))
	if err != nil {
		return "", false, nil, fmt.Errorf("parse error: %w", declared.Explain(err))
	}

	formatted, weaknesses, err := fmtTree(tree, schema)
	if err != nil {
		return "", false, nil, err
	}
	hasChanges := string(input) != formatted

	return formatted, hasChanges, weaknesses, nil
}

// fmtTree prints a parsed tree as fmt writes it, after the one transform
// every writer that persists a tree owes: a ze:bcrypt plaintext sibling
// (`plaintext-password`) is hashed into its canonical leaf. The plaintext leaf
// is ze:ephemeral, so Serialize never prints it: printing the tree unhashed
// would delete the operator's credential and lock the user out. The daemon's
// load path applies the same hash, so the credential reads back the same. It
// returns the advisory weakness of each password it hashed, which the caller
// shows, because this is the last point the plaintext is in hand.
func fmtTree(tree *config.Tree, schema *config.Schema) (string, []string, error) {
	weaknesses, err := hashPlaintextPasswords(tree, schema)
	if err != nil {
		return "", nil, err
	}
	if _, err := config.ExpandRouteTargetBoth(tree, schema); err != nil {
		return "", nil, err
	}
	// config.Serialize never prints a key in clear: it keeps the $9$ text a
	// key was read in, and encodes a key given in clear once.
	return config.Serialize(tree, schema), weaknesses, nil
}

// hashPlaintextPasswords is the transform every CLI writer that prints a whole
// tree to a file owes before it prints (fmt, migrate): each ze:bcrypt plaintext
// sibling (`plaintext-password`) is hashed into its canonical leaf. The
// plaintext leaf is ze:ephemeral, so both printers skip it, and a tree printed
// unhashed loses the credential. It returns the advisory weakness of each
// password it hashed, for the caller to show.
func hashPlaintextPasswords(tree *config.Tree, schema *config.Schema) ([]string, error) {
	hashed, err := config.ApplyPasswordHashing(tree, schema)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	return config.PasswordWeaknessWarnings(hashed), nil
}

// printPasswordWeaknesses shows on stderr each weakness hashPlaintextPasswords
// returned, the last point the writer still holds the plaintext.
func printPasswordWeaknesses(weaknesses []string) {
	var b textbuf.Buffer
	writePasswordWeaknesses(&b, weaknesses)
	b.StdErr() //nolint:errcheck // terminal output, advisory
}

// writePasswordWeaknesses writes one warning line for each weakness.
func writePasswordWeaknesses(diag *textbuf.Buffer, weaknesses []string) {
	for _, weakness := range weaknesses {
		diag.Str("warning: ").Str(weakness).Byte('\n')
	}
}

// setFormRefusal names the flat form fmt met, why fmt cannot format it, and
// the command that converts it to the hierarchical form fmt formats.
func setFormRefusal(source string, form config.ConfigFormat) *opererr.Error {
	formName := formSet
	if form == config.FormatSetMeta {
		formName = "set-meta"
	}
	var fix textbuf.Buffer
	fix.Str("ze config migrate ").Str(formKeyword).Byte(' ').Str(formHierarchical).Byte(' ')
	command.WriteInvocationValue(&fix, source)
	return opererr.New(source+" is written in the "+formName+" form.",
		"ze config fmt formats only the hierarchical form. Convert the configuration first.", fix.String())
}

// cmdFmt is `ze config fmt`: the answer of `show config fmt`, printed.
func cmdFmt(args []string) int {
	return command.PrintLocalAnswer("show config fmt", fmtAnswer(command.RouteLocal, args))
}

// fmtHelpPage is the help page of `ze config fmt`.
func fmtHelpPage() *helpfmt.Page {
	return &helpfmt.Page{
		Command:   "ze config fmt",
		ShortHelp: "Format and normalize configuration file",
		Usage:     []string{"ze config fmt [options] <config-file>"},
		Sections: []helpfmt.HelpSection{
			{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
				{Name: "-w", Desc: "Write result to source file"},
				{Name: "--check", Desc: "Check if formatting needed (exit 1 if changes)"},
				{Name: "--diff", Desc: "Show unified diff of changes"},
				accountOptionHelp(),
			}},
			{Title: helpSectionExitCodes, Entries: []helpfmt.HelpEntry{
				{Name: "0", Desc: "Success (or no changes needed with --check)"},
				{Name: "1", Desc: "Changes needed (with --check)"},
				{Name: "2", Desc: "Error (file not found, parse error, old config detected)"},
			}},
		},
		Examples: []string{
			"ze config fmt config.conf          Print formatted config to stdout",
			"ze config fmt -w config.conf       Write back to file",
			"ze config fmt --check config.conf  Check if formatting needed (for CI)",
			"ze config fmt --diff config.conf   Show what would change",
			"ze config fmt -                    Read from stdin, write to stdout",
		},
	}
}

// writeFmtUsage writes the help page and the note that follows it. The page is
// colored when stderr, where the local routes print it, is a terminal.
func writeFmtUsage(diag *textbuf.Buffer) {
	fmtHelpPage().WriteTo(diag, slogutil.UseColor(os.Stderr))
	diag.Str("\nFormats current config files only. For an ExaBGP config, run \"ze exabgp migrate\" first.\n")
}

// The leaves ze-config-cli-cmd.yang declares on show config fmt for the
// choices the local --check and --diff options make. A flag never reaches the
// daemon, so the leaves are how every other surface makes them.
var fmtLeafOptions = []string{"check", configVerbDiff}

// fmtLeafArgs answers the words fmtAnswer parses: each typed flag leaf becomes
// its option in front of the file leaf, typed by position or by name
// (fileLeafTokens), and the local flags typed beside it. A choice made both
// ways is refused rather than read once.
func fmtLeafArgs(validated command.ValidatedArgs) ([]string, *command.LocalAnswer) {
	words := fileLeafTokens(validated)
	var options []string
	for _, leaf := range fmtLeafOptions {
		if !validated.Flag(leaf) {
			continue
		}
		option := "--" + leaf
		if slices.Contains(words, option) {
			refusal := command.LocalRefusal(exitError, opererr.New(leaf+" and "+option+" make the same choice",
				"Give only one spelling of this option.", "ze config fmt "+option+" <file>"))
			return nil, &refusal
		}
		options = append(options, option)
	}
	return append(options, words...), nil
}

// fmtAnswer answers `show config fmt`: the formatted config as a Blob, and
// every line the command reports (the help page, a refusal, a password
// warning, the --check verdict, the --diff hunks) in Diagnostic. It writes
// nothing itself (command.LocalDataHandler); with -w it writes the config file
// it was given, which is what -w asks for.
func fmtAnswer(route command.Route, args []string) command.LocalAnswer {
	var diag textbuf.Buffer
	fs := flag.NewFlagSet("config fmt", flag.ContinueOnError)
	fs.SetOutput(&diag)
	write := fs.Bool("w", false, "write result to source file")
	check := fs.Bool("check", false, "check if formatting needed (exit 1 if changes)")
	diff := fs.Bool(configVerbDiff, false, "show unified diff of changes")
	user := fs.String("user", "", "account that asks the running ze about a config that declares an external plugin")
	fs.Usage = func() { writeFmtUsage(&diag) }

	// The flag package wrote the help page, or the flag error and the page,
	// into diag. `-h` asked for the page, so it succeeds as it always did.
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return command.LocalUsage(exitOK, diag.String())
		}
		return command.LocalUsage(exitError, diag.String())
	}

	if fs.NArg() < 1 {
		diag.Str("error: missing config file (use - for stdin)\n")
		writeFmtUsage(&diag)
		return command.LocalUsage(exitError, diag.String())
	}

	configPath := fs.Arg(0)

	// `-w` rewrites the file in place. On the daemon route that file is on
	// the daemon's host and the write would carry the daemon's identity, so
	// only the operator's own process rewrites a file. The dispatcher refuses
	// the flag before this handler runs; this is the handler's own answer.
	if *write && !route.CallerLocal() {
		var fix textbuf.Buffer
		fix.Str("run 'ze show config fmt -w ")
		command.WriteInvocationValue(&fix, configPath)
		fix.Str("' on the host that holds the file")
		return command.LocalRefusal(exitError, opererr.New("show config fmt -w rewrites a file",
			"Only the local ze process can write the formatted configuration.", fix.String()))
	}
	readPath, pathRefusal := command.CallerPath(route, "show config fmt", args, configPath)
	if pathRefusal != nil {
		return command.LocalRefusal(exitError, pathRefusal)
	}

	input, err := cliio.ReadFile(readPath)
	if err != nil {
		return command.LocalRefusal(exitError, configReadRefusal(configPath, err))
	}
	// The operator's own process asks the running ze to format a config that
	// declares an external plugin (fmtAsking). The daemon is the process that
	// answers on its own route, and asks nobody.
	if route.CallerLocal() {
		return fmtAsking(configPath, input, *check, *diff, *write, *user, routeAsk)
	}
	return fmtBytesAnswer(configPath, input, *check, *diff, *write)
}

// fmtBytesAnswer is the shared formatting answer after a source has been
// read. Only the local file route can ask for write; supplied commands always
// pass false and retain the same check/diff diagnostics and masked output.
func fmtBytesAnswer(configPath string, input []byte, check, diff, write bool) command.LocalAnswer {
	var diag textbuf.Buffer
	formatted, _, weaknesses, err := formatConfigBytes(configPath, input)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return command.LocalRefusal(exitError, refusal)
		}
		return command.LocalRefusal(exitError, opererr.Wrap(err, "The configuration could not be formatted.",
			"Check the source before formatting it", validateFix(configPath)))
	}
	writePasswordWeaknesses(&diag, weaknesses)
	return fmtFormattedAnswer(&diag, configPath, input, formatted, check, diff, write)
}

// fmtFormattedAnswer is the answer of fmt once input is formatted: the
// --check verdict, the --diff hunks, the -w write, or the formatted text. It
// is one step for a format made in this process (fmtBytesAnswer) and for one
// the running ze made (fmtAsking), so the two cannot answer differently. diag
// holds the lines already owed to the operator, the password warnings.
func fmtFormattedAnswer(diag *textbuf.Buffer, configPath string, input []byte, formatted string, check, diff, write bool) command.LocalAnswer {
	hasChanges := string(input) != formatted

	if check {
		if !hasChanges {
			return command.LocalAnswer{Code: exitOK, Diagnostic: diag.String()}
		}
		if configPath == "-" {
			diag.Str("stdin needs formatting\n")
		} else {
			diag.Str(configPath).Str(" needs formatting\n")
		}
		// Formatting was checked successfully. Exit 1 reports a changed
		// condition to CI, rather than an inability to answer the request.
		return command.LocalAnswer{Code: 1, Diagnostic: diag.String()}
	}

	if diff {
		if hasChanges {
			writeFmtDiff(diag, configPath, string(input), formatted)
		}
		return command.LocalAnswer{Code: exitOK, Diagnostic: diag.String()}
	}

	if write {
		return fmtWriteAnswer(diag, configPath, formatted, hasChanges)
	}

	return command.LocalAnswer{Payload: command.Blob(formatted), Code: exitOK, Diagnostic: diag.String()}
}

// fmtWriteAnswer answers `fmt -w`. `fmt -w -` answers the formatted config on
// stdout (a pipeline stage), always, even when the input was already
// formatted. A named file is rewritten only when formatting changed it.
func fmtWriteAnswer(diag *textbuf.Buffer, configPath, formatted string, hasChanges bool) command.LocalAnswer {
	if cliio.IsStdin(configPath) {
		return command.LocalAnswer{Payload: command.Blob(formatted), Code: exitOK, Diagnostic: diag.String()}
	}
	if !hasChanges {
		return command.LocalAnswer{Code: exitOK, Diagnostic: diag.String()}
	}
	if err := cliio.WriteFile(configPath, []byte(formatted), 0o600); err != nil {
		quotedPath := "'" + strings.ReplaceAll(configPath, "'", "'\\''") + "'"
		refusal := opererr.Wrap(err, "The formatted configuration could not be saved to "+configPath+".",
			"Check the destination's write access and free space before retrying; ze config fmt "+quotedPath+" prints the result without writing the file.",
			"ze config fmt -w "+quotedPath)
		return warnedRefusal(exitError, diag.String(), refusal)
	}
	diag.Str("Formatted: ").Str(configPath).Byte('\n')
	return command.LocalAnswer{Code: exitOK, Diagnostic: diag.String()}
}

// writeFmtDiff writes the hunks `fmt --diff` reports, which the local routes
// print on stderr as they always did.
func writeFmtDiff(diag *textbuf.Buffer, path, original, formatted string) {
	origLines := strings.Split(original, "\n")
	fmtLines := strings.Split(formatted, "\n")

	diag.Str("--- ").Str(path).Str(" (original)\n")
	diag.Str("+++ ").Str(path).Str(" (formatted)\n")

	maxLines := max(len(fmtLines), len(origLines))

	inHunk := false
	hunkStart := 0

	for i := range maxLines {
		origLine := ""
		fmtLine := ""
		if i < len(origLines) {
			origLine = origLines[i]
		}
		if i < len(fmtLines) {
			fmtLine = fmtLines[i]
		}

		if origLine != fmtLine {
			if !inHunk {
				inHunk = true
				hunkStart = i
				start := max(i-3, 0)
				diag.Str("@@ -").Int(int64(start + 1)).Byte(',').Int(int64(len(origLines) - start)).
					Str(" +").Int(int64(start + 1)).Byte(',').Int(int64(len(fmtLines) - start)).Str(" @@\n")
				for j := start; j < i; j++ {
					if j < len(origLines) {
						diag.Byte(' ').Str(origLines[j]).Byte('\n')
					}
				}
			}
			if i < len(origLines) && origLine != "" {
				diag.Byte('-').Str(origLine).Byte('\n')
			}
			if i < len(fmtLines) && fmtLine != "" {
				diag.Byte('+').Str(fmtLine).Byte('\n')
			}
		} else if inHunk {
			diag.Byte(' ').Str(origLine).Byte('\n')
			if i-hunkStart > 6 {
				inHunk = false
			}
		}
	}
}

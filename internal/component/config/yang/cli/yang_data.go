// Design: docs/architecture/api/commands.md — where a command is served
// Related: docs/architecture/api/commands.md — the operator model this serves
//
// yang_data.go answers `show yang tree` and `show yang completion` with
// structured data, so they reach the pipe layer. Both printed text and returned
// an exit code, while YANG declared a wire method for each that no daemon
// handler implements.
//
// The payload is produced by the JSON writer that sits beside each text
// formatter in format.go, then decoded. That costs a marshal and a parse on
// two offline introspection commands. It buys one definition of the answer's
// shape, rather than two somebody has to keep in step.
//
// `show yang doc` renders documentation PROSE for a reader, and the same facts
// already reach a machine as structured data through `ze help command '|' json`.
// Inventing a second record for them would be a second surface to keep true,
// so it answers the prose itself, as a command.Blob.

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The two filter flags `show yang tree` accepts, spelled as an operator types
// them. They SELECT which half of the tree is fetched, so they are the
// command's own grammar rather than a rendering option.
const (
	flagCommands = "--commands"
	flagConfig   = "--config"
)

// The leaves the model declares for the same choices (ze-yang-cli-cmd.yang),
// which every surface can send where a flag never reaches the daemon.
const (
	leafTreeCommands    = "commands"
	leafTreeConfig      = "config"
	leafCompletionDepth = "min-prefix"
	leafDocList         = "list"
	leafDocCommand      = "command"
)

// leafAndFlagRefusal answers a call that made one choice twice, once by the
// leaf and once by its local option spelling.
func leafAndFlagRefusal(leaf, option string) command.LocalAnswer {
	return command.LocalRefusal(1, opererr.New(leaf+" and "+option+" make the same choice",
		"Both forms select the same option.", "Keep "+leaf+" and remove "+option+"."))
}

// optionGiven reports whether args hold the local option name, in any
// spelling the flag package reads (-name, --name, --name=value).
func optionGiven(args []string, name string) bool {
	return slices.ContainsFunc(args, func(word string) bool {
		if !strings.HasPrefix(word, "-") {
			return false
		}
		bare, _, _ := strings.Cut(strings.TrimLeft(word, "-"), "=")
		return bare == name
	})
}

func yangRefusal(err error) command.LocalAnswer {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return command.LocalRefusal(1, refusal)
	}
	return command.LocalRefusal(1, opererr.Wrap(err, "The YANG description could not be produced.",
		"Check the modules available to this binary", "ze doctor"))
}

// optionRefusal is the answer to an option the parser refused. A help request
// is not a failure: it answers the command's help page with exit code 0, as
// writeOptionError does for the printing form.
//
// The page is colored when the local route's stderr is a terminal, so the
// operator reads what the printing form shows (helpColored).
func optionRefusal(err error, page *helpfmt.Page, route command.Route) command.LocalAnswer {
	if !errors.Is(err, flag.ErrHelp) {
		return command.LocalUsage(1, command.LocalErrorLine(err))
	}
	var help bytes.Buffer
	page.WriteTo(&help, helpColored(route))
	return command.LocalUsage(0, help.String())
}

// helpColored answers whether a help page is drawn with terminal colors: only
// on the local route, and only when its stderr is a terminal. The daemon's
// stderr says nothing about the remote caller's screen, so a page answered on
// the remote route is plain text.
func helpColored(route command.Route) bool {
	if !route.CallerLocal() {
		return false
	}
	return slogutil.UseColor(os.Stderr)
}

// decodeWritten runs a JSON writer and answers what it wrote, decoded.
func decodeWritten(write func(w *bytes.Buffer) error) command.LocalAnswer {
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		return yangRefusal(err)
	}
	var payload any
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		return yangRefusal(err)
	}
	return command.LocalAnswer{Payload: payload}
}

// dataTree answers `show yang tree [--commands|--config]`: the unified config
// and command tree.
//
// Its ROWS are the top-level nodes, each carrying its own children, because
// that is what formatTreeJSON emits. `| first 1` therefore answers one subtree
// whole, and `| match` keeps the roots holding the text.
func dataTree(validated command.ValidatedArgs) command.LocalAnswer {
	options, err := parseTreeOptions(validated.PositionalTokens())
	if err != nil {
		return optionRefusal(err, treeHelpPage(), validated.Route())
	}
	// Each leaf is one of the two halves the options select. Both leaves, or a
	// leaf beside an option, make the choice twice and are refused, naming the
	// earlier word.
	chosenBy := flagConfig
	if options.filter == FilterCommands {
		chosenBy = flagCommands
	}
	for _, leaf := range [...]struct{ name, filter string }{
		{leafTreeCommands, FilterCommands},
		{leafTreeConfig, SourceConfig},
	} {
		if !validated.Flag(leaf.name) {
			continue
		}
		if options.filter != "" {
			return leafAndFlagRefusal(leaf.name, chosenBy)
		}
		options.filter, chosenBy = leaf.filter, leaf.name
	}

	root, err := buildUnifiedTree()
	if err != nil {
		return yangRefusal(err)
	}
	return decodeWritten(
		func(w *bytes.Buffer) error { return formatTreeJSON(w, root, options.filter) })
}

// dataCompletion answers `show yang completion`: the prefix collisions in the
// config and command trees, as rows.
func dataCompletion(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.PositionalTokens()
	options, err := parseCompletionOptions(args)
	if err != nil {
		return optionRefusal(err, completionHelpPage(), validated.Route())
	}
	// The model has already judged the leaf's range (1..10).
	if depth, found := validated.Keyed(leafCompletionDepth); found {
		if optionGiven(args, leafCompletionDepth) {
			return leafAndFlagRefusal(leafCompletionDepth, "--"+leafCompletionDepth)
		}
		if options.minPrefix, err = strconv.Atoi(depth); err != nil {
			return yangRefusal(err)
		}
	}

	root, err := buildUnifiedTree()
	if err != nil {
		return yangRefusal(err)
	}
	groups := collectCollisions(root, options.minPrefix)
	return decodeWritten(func(w *bytes.Buffer) error { return formatCollisionsJSON(w, groups) })
}

// dataDoc answers `show yang doc`. The local option words ride in front of the
// command words, as the printing form reads them, and the `list` leaf is the
// --list option under the name every surface can send.
func dataDoc(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.PositionalTokens()
	if words, found := validated.Keyed(leafDocCommand); found {
		args = append(args, strings.Fields(words)...)
	}
	if validated.Flag(leafDocList) {
		if optionGiven(args, leafDocList) {
			return leafAndFlagRefusal(leafDocList, "--"+leafDocList)
		}
		args = append([]string{"--" + leafDocList}, args...)
	}
	return docAnswer(args, validated.Route())
}

// docAnswer answers `yang doc [--list] [<command>]`: the documentation text as
// a Blob, or the refusal in Diagnostic. It writes nothing itself
// (command.LocalDataHandler).
func docAnswer(args []string, route command.Route) command.LocalAnswer {
	var diag textbuf.Buffer
	fs := flag.NewFlagSet("yang doc", flag.ContinueOnError)
	fs.SetOutput(&diag)
	list := fs.Bool("list", false, "list all commands")
	fs.Usage = func() { docHelpPage().WriteTo(&diag, helpColored(route)) }

	// The flag package wrote the help page, or the flag error and the page,
	// into diag. `-h` asked for the page, so it succeeds as it always did, and
	// a refused flag exits 2 as the flag package's own exit did.
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return command.LocalUsage(0, diag.String())
		}
		return command.LocalUsage(2, diag.String())
	}

	var out bytes.Buffer
	if *list {
		if err := formatDocList(&out); err != nil {
			return yangRefusal(err)
		}
		return command.LocalAnswer{Payload: command.Blob(out.Bytes()), Code: 0}
	}

	if fs.NArg() < 1 {
		return command.LocalUsage(1, "Usage: ze yang doc <command> or ze yang doc --list\n")
	}

	if err := formatDocCommand(&out, textbuf.Join(fs.Args(), " ")); err != nil {
		return yangRefusal(err)
	}
	return command.LocalAnswer{Payload: command.Blob(out.Bytes()), Code: 0}
}

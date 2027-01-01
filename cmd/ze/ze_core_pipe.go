// Design: docs/architecture/api/commands.md -- ze pipe: offline pipe operators
//
// ze pipe applies the pipe operator language to JSON on stdin. The standalone
// address contract is explicit. Resolve and origin walk arbitrary JSON fields.
// Command paths transform only fields their command declares. `pipe` names the
// whole operator language (internal/component/command/pipe.go, knownPipeOps).
// `format` is only one operator kind.

//go:build ze_core

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pipeStdoutWidth returns the width in columns of the screen stdout reaches, a
// pager's included (cliio.ScreenWidth), or 0 when there is none. Tests replace it to verify width-aware rendering
// without opening a real PTY; tests replacing it MUST NOT call t.Parallel.
var pipeStdoutWidth = screenWidthOrZero

func screenWidthOrZero() int {
	width, known := cliio.ScreenWidth()
	// refuse-by-default: guards runPipe -- output with no screen keeps unbounded horizontal width (0).
	if !known {
		return 0
	}
	return width
}

// pipeWithoutNames is the way out of a refused `| resolve` that needs no DNS
// server. A pipe connects to no host, so the refusal's default, connecting by
// IP address, is no answer to it.
const pipeWithoutNames = "ze pipe json   (shows the addresses with no names)"

// pipeShellArg writes a pipe chain as the operator types it to a shell: plain
// when the shell passes every character through, else as one quoted argument,
// because an unquoted `|` would start another program.
func pipeShellArg(chain string) string {
	if !strings.ContainsAny(chain, "|&;<>()$`\\\"'*?[]#~{}!\n\t") {
		return chain
	}
	return "'" + strings.ReplaceAll(chain, "'", `'"'"'`) + "'"
}

func runPipe(args []string) int {
	if len(args) == 0 {
		pipeUsage()
		return 1
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" { //nolint:goconst // consistent pattern across cmd files
		if slices.Contains(args, "--json") {
			return printPipeCatalogJSON(os.Stdout)
		}
		pipeUsage()
		return 0
	}

	pipeStr := textbuf.Join(args, " ")
	opts := command.RenderOptions{Width: pipeStdoutWidth()}
	format, needsDNS, errMsg := command.ProcessStandalonePipesCheckedWithOptions(pipeStr, opts)
	if errMsg != "" {
		fmt.Fprintf(os.Stderr, "error: %s\n", errMsg)
		return 1
	}

	if needsDNS {
		cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
			OfflineCommand:        "pipe " + pipeShellArg(pipeStr),
			OfflineAddressCommand: pipeWithoutNames,
		})
		if dnsErr != nil {
			var tb textbuf.Buffer
			tb.Str("error: ").Err(dnsErr).Byte('\n').StdErr() //nolint:errcheck // CLI error
			return 1
		}
		defer cleanupDNS()
	}

	const maxStdin = 256 << 20 // 256 MB
	data, err := io.ReadAll(io.LimitReader(os.Stdin, maxStdin+1))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read stdin: %v\n", err)
		return 1
	}
	if len(data) > maxStdin {
		fmt.Fprintf(os.Stderr, "error: stdin exceeds 256 MB limit\n")
		return 1
	}

	result := format(string(data))
	// A chain can be refused AFTER the command's answer is in hand — an
	// operator the answer's shape cannot support is the usual reason — and the
	// refusal arrives as the formatted string. Printing it to stdout and
	// exiting 0 would leave a script parsing the refusal as data.
	if command.IsPipeError(result) {
		fmt.Fprintln(os.Stderr, result)
		return 1
	}
	os.Stdout.WriteString(result) //nolint:errcheck // CLI output
	if result != "" && !strings.HasSuffix(result, "\n") {
		os.Stdout.WriteString("\n") //nolint:errcheck // CLI output
	}
	return 0
}

// pipeOperatorJSON is the machine-readable form of one operator's contract.
// Before it, the only surface publishing all sixteen names to a machine was an
// authenticated web completion endpoint, and every CLI surface carried a
// hand-typed subset. A tool author reads this.
type pipeOperatorJSON struct {
	Name              string   `json:"name"`
	Class             string   `json:"class"`
	Arg               string   `json:"arg"`
	ArgHint           string   `json:"arg-hint,omitempty"`
	Repeat            string   `json:"repeat"`
	Shapes            []string `json:"shapes"`
	Description       string   `json:"description"`
	NeedsAddressField bool     `json:"needs-address-field,omitempty"`
	LocalOnly         bool     `json:"local-only,omitempty"`
}

// printPipeCatalogJSON writes the operator catalog for `ze pipe help --json`.
func printPipeCatalogJSON(w io.Writer) int {
	ops := command.PipeOperatorCatalog()
	out := make([]pipeOperatorJSON, 0, len(ops))
	for _, op := range ops {
		shapes := make([]string, 0, 3)
		for _, shape := range op.Shapes() {
			shapes = append(shapes, shape.String())
		}
		out = append(out, pipeOperatorJSON{
			Name:              op.Name,
			Class:             op.Class.String(),
			Arg:               op.Arg.String(),
			ArgHint:           op.ArgHint(),
			Repeat:            op.Repeat.String(),
			Shapes:            shapes,
			Description:       op.Description,
			NeedsAddressField: op.NeedsAddressField,
			LocalOnly:         op.LocalOnly,
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func pipeUsage() {
	// All three sections are derived from the operator catalog
	// (internal/component/command/pipe_catalog.go). This page used to hold its
	// own list of ten, one of five hand-copied lists that had drifted apart.
	var global, data, stream []helpfmt.HelpEntry
	for _, op := range command.PipeOperatorCatalog() {
		var nb textbuf.Buffer
		nb.Str(op.Name)
		if hint := op.ArgHint(); hint != "" {
			nb.Str(" ").Str(hint)
		}
		name := nb.String()
		description := op.Description
		if op.LocalOnly {
			description = nb.Reset().Str(op.Description).
				Str(" (local process only; daemon-expanded remote chains refuse it)").String()
		}
		entry := helpfmt.HelpEntry{Name: name, Desc: description}
		switch op.Class {
		case command.ClassGlobal:
			global = append(global, entry)
		case command.ClassStream:
			stream = append(stream, entry)
		case command.ClassData:
			data = append(data, entry)
		default:
			panic("BUG: unknown pipe operator class")
		}
	}

	p := helpfmt.Page{
		Command:   "ze pipe",
		ShortHelp: "Apply pipe operators to stdin",
		Usage:     []string{"<command> | ze pipe <operator> [args]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Global Operators (act on any answer)", Entries: global},
			{Title: "Row Operators (act where the answer has rows)", Entries: data},
			{Title: "Streaming Operators (act where the command keeps answering)", Entries: stream},
		},
		Examples: []string{
			"ze show bgp peer | ze pipe json compact",
			"ze show bgp peer | ze pipe yaml",
			"ze show bgp peer | ze pipe first 5",
			"ze show bgp peer | ze pipe select address state",
			"ze show bgp peer | ze pipe match established | ze pipe count",
		},
	}
	p.WriteErr()
}

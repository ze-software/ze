// Design: docs/architecture/core-design.md -- the documentation gates' answers
// Detail: drift.go -- what produces the drift answer
// Detail: contract.go -- what produces the contract answer
//
// report.go holds what `le doc yang-contract` ANSWERS, apart from what produced it.
// Each action has one payload, and each payload renders itself for a person
// (internal/le/le/root, Prose) while staying structured data for `| json`, `| yaml`
// and `| table`.
//
// The renderings reproduce what the scripts printed, line for line, because a
// port that changes the words changes every reader's habit and every grep in a
// rule file. The one thing they do not reproduce is the raw escape sequence: a
// compiled Ze package writes the semantic palette instead
// (docs/architecture/cli/color-system.md).

package docyangcontract

import "github.com/ze-software/ze/internal/core/textbuf"

// Issue is one documentation drift finding, and one ROW of the drift answer.
type Issue struct {
	// File is the path the claim lives in, relative to the tree.
	File string `json:"file"`
	// Line is the 1-based line, and it is ABSENT from the JSON when the
	// finding is about the file as a whole.
	Line int `json:"line,omitempty"`
	// Message says what the document claims and what the tree holds.
	Message string `json:"message"`
	// Detail carries what to write instead, when there is something to say.
	Detail string `json:"detail,omitempty"`
}

// DriftReport is the whole answer of one `le doc yang-contract doc-drift` run.
//
// Issues is the only row set in it, so the row operators act on the findings
// (internal/component/command/answer_shape.go, rowsIn).
type DriftReport struct {
	Issues []Issue `json:"issues"`
}

// Text renders the drift report as a clean line or a heading, one line per
// finding, and the native command to rerun. It ends in a newline.
func (r DriftReport) Text() string {
	if len(r.Issues) == 0 {
		return "No documentation drift detected.\n"
	}

	var tb textbuf.Buffer
	tb.SetColor(true)
	color := textbuf.C

	tb.Byte('\n').Colored(color.BrightYellow).Str("  Documentation drift detected (").
		Int(int64(len(r.Issues))).Str(" issues)").Colored(color.Reset).Str("\n\n")

	for _, iss := range r.Issues {
		tb.Str("  ").Colored(color.BoldRed).Byte('x').Colored(color.Reset).Byte(' ').
			Str(iss.File).Byte(':').Int(int64(iss.Line)).Str(": ").Str(iss.Message).Byte('\n')
		if iss.Detail != "" {
			tb.Str("    ").Colored(color.BrightYellow).Str("->").Colored(color.Reset).
				Byte(' ').Str(iss.Detail).Byte('\n')
		}
	}

	tb.Str("\n  Run: ./le doc yang-contract doc-drift\n\n")
	return tb.String()
}

// CommandEntry is one ze:command node found in the YANG tree.
type CommandEntry struct {
	WireMethod string `json:"wire-method"`
	YANGPath   string `json:"yang-path"`
	Module     string `json:"module"`
}

// RPCDeclaration is one YANG `rpc` statement in an `-api` module, under the
// wire method the help surfaces publish for it.
//
// Module and RPC name the file and the statement an author has to open, and
// WireMethod is the method `ze schema methods` and `ze help ai '|' json` print,
// which is the one a caller sends.
type RPCDeclaration struct {
	WireMethod string `json:"wire-method"`
	Module     string `json:"module"`
	RPC        string `json:"rpc"`
}

// ValidationResult holds the cross-check between the YANG command tree and the
// registered handlers.
//
// The JSON keys are the ones `./le doc yang-contract command-contract | json` publishes,
// so anything reading that output keeps reading it.
type ValidationResult struct {
	YANGCommands        []CommandEntry `json:"yang-commands"`
	Handlers            []string       `json:"handlers"`
	LocalHandlers       []string       `json:"local-handlers"`
	OrphanYANG          []CommandEntry `json:"orphan-yang"`
	OrphanHandlers      []string       `json:"orphan-handlers"`
	OrphanLocalHandlers []string       `json:"orphan-local-handlers"`
	// OrphanRPCs names every rpc declaration whose published wire method no
	// registered handler serves.
	OrphanRPCs []RPCDeclaration `json:"orphan-rpcs"`
	// ForeignPrefixes names every registered wire method whose prefix is not
	// the one OwnerPrefix derives from the package that registered it.
	ForeignPrefixes []string `json:"foreign-prefixes"`
	SkippedHandlers []string `json:"skipped-handlers"`
	Total           int      `json:"total-yang"`
	TotalHandlers   int      `json:"total-handlers"`
	TotalLocal      int      `json:"total-local-handlers"`
	// TotalRPCs counts the rpc declarations the help surfaces publish, so a
	// run that judged none of them is told from one that found no orphan.
	TotalRPCs int  `json:"total-rpcs"`
	Valid     bool `json:"valid"`
	// Warnings names a declared -cmd module the loader does not hold. The
	// script printed each one before its report and put none of them in its
	// JSON, so this field stays out of the JSON too.
	Warnings []string `json:"-"`
}

// Text renders the validation result the way the script printed it: the four
// counts, a section per orphan kind, the verdict, and the full command table.
// It ends in a newline.
func (r ValidationResult) Text() string {
	var tb textbuf.Buffer

	for _, warning := range r.Warnings {
		tb.Str("warning: module ").Str(warning).Str(" not found\n")
	}

	tb.Str("# Command Validation\n\n")
	tb.Str("YANG commands: ").Int(int64(r.Total)).Byte('\n')
	tb.Str("Registered handlers: ").Int(int64(r.TotalHandlers)).Byte('\n')
	tb.Str("Registered local handlers: ").Int(int64(r.TotalLocal)).Byte('\n')
	tb.Str("Skipped (editor-internal): ").Int(int64(len(r.SkippedHandlers))).Str("\n\n")

	if len(r.OrphanYANG) > 0 {
		tb.Str("## YANG commands with no handler (").Int(int64(len(r.OrphanYANG))).Str(")\n\n")
		for _, cmd := range r.OrphanYANG {
			tb.Str("  ").Str(cmd.WireMethod).Str("  (").Str(cmd.YANGPath).
				Str(" in ").Str(cmd.Module).Str(")\n")
		}
		tb.Byte('\n')
	}

	if len(r.OrphanHandlers) > 0 {
		tb.Str("## Handlers with no YANG command (").Int(int64(len(r.OrphanHandlers))).Str(")\n\n")
		for _, wm := range r.OrphanHandlers {
			tb.Str("  ").Str(wm).Byte('\n')
		}
		tb.Byte('\n')
	}

	if len(r.OrphanLocalHandlers) > 0 {
		tb.Str("## Local handlers with no YANG command (").Int(int64(len(r.OrphanLocalHandlers))).Str(")\n\n")
		for _, path := range r.OrphanLocalHandlers {
			tb.Str("  ").Str(path).Byte('\n')
		}
		tb.Byte('\n')
	}

	if len(r.OrphanRPCs) > 0 {
		tb.Str("## RPC declarations with no handler (").Int(int64(len(r.OrphanRPCs))).Str(")\n\n")
		for _, rpc := range r.OrphanRPCs {
			method := rpc.WireMethod
			if method == "" {
				method = "(no ze:command node points at it)"
			}
			tb.Str("  ").Str(method).Str("  (rpc ").Str(rpc.RPC).
				Str(" in ").Str(rpc.Module).Str(")\n")
		}
		tb.Byte('\n')
	}

	if len(r.ForeignPrefixes) > 0 {
		tb.Str("## Wire methods under a prefix their package does not own (").Int(int64(len(r.ForeignPrefixes))).Str(")\n\n")
		for _, violation := range r.ForeignPrefixes {
			tb.Str("  ").Str(violation).Byte('\n')
		}
		tb.Byte('\n')
	}

	if r.Valid {
		tb.Str("All commands validated.\n")
	} else {
		problems := len(r.OrphanYANG) + len(r.OrphanHandlers) + len(r.OrphanLocalHandlers) + len(r.OrphanRPCs) +
			len(r.ForeignPrefixes)
		tb.Str("FAILED: ").Int(int64(problems)).Str(" problem(s)\n")
	}

	tb.Str("\n## All YANG commands (").Int(int64(r.Total)).Str(")\n\n")
	tb.Str("| WireMethod | YANG Path | Module |\n")
	tb.Str("|------------|-----------|--------|\n")
	for _, cmd := range r.YANGCommands {
		tb.Str("| ").Str(cmd.WireMethod).Str(" | ").Str(cmd.YANGPath).
			Str(" | ").Str(cmd.Module).Str(" |\n")
	}

	if len(r.SkippedHandlers) > 0 {
		tb.Str("\n## Skipped handlers (editor-internal)\n\n")
		tb.Str("| WireMethod | Reason |\n")
		tb.Str("|------------|--------|\n")
		for _, wm := range r.SkippedHandlers {
			tb.Str("| ").Str(wm).Str(" | ").Str(skipReason(wm)).Str(" |\n")
		}
	}

	return tb.String()
}

// WriteReport is what the writing action answers: the generated files it rewrote.
type WriteReport struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths,omitempty"`
}

// Text renders the writing action: one line per generated file written.
func (w WriteReport) Text() string {
	var tb textbuf.Buffer
	if len(w.Paths) == 0 {
		return tb.Str("wrote ").Str(w.Path).Byte('\n').String()
	}
	for _, p := range w.Paths {
		tb.Str("wrote ").Str(p).Byte('\n')
	}
	return tb.String()
}

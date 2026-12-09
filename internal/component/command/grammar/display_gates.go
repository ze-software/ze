// Design: docs/architecture/cli/root-namespace-grammar.md -- display metadata, path purity, and pipe naming gates
// Related: checker.go -- path-level and R10 display-selector grammar rules
// Related: flags.go -- offline flag-register rules F1-F4

package grammar

import (
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Rule identifiers for Gates 1-3 (display metadata, display path purity, and
// pipe naming and alias field parity).
const (
	// RuleMissingAnswerShape is M1: a visible piped display command declares no answer-shape.
	RuleMissingAnswerShape = "M1"
	// RuleMissingColumnOrders is M2: a visible piped display command declaring tab or map declares no column-orders.
	RuleMissingColumnOrders = "M2"
	// RuleDisplayPathViewWord is P1: a visible non-computation display command bakes a view/modifier word into its path at token index >= 2.
	RuleDisplayPathViewWord = "P1"
	// RuleDisplayPathFilterArg is P2: a visible non-computation display command carries a filter, selector, or paging argument in its path.
	RuleDisplayPathFilterArg = "P2"
	// RulePipeAdHocName is N1: a command declares an ad-hoc single-key ArgText pipe outside `| limit <key> <value>` or a retired view synonym.
	RulePipeAdHocName = "N1"
	// RulePipeAliasField is N2: a pipe alias projects a non-kebab field or a field absent from the command's declared column-orders.
	RulePipeAliasField = "N2"
)

// Stable finding item names for Gate 1 metadata violations.
const (
	itemAnswerShape  = "answer-shape"
	itemColumnOrders = "column-orders"
)

// DisplayGateFinding is one violation from Gates 1-3 (M1/M2, P1/P2, N1/N2).
// Item identifies the exact offending token, argument leaf, pipe name, or alias
// field so debt ledgers key exact items rather than whole commands.
type DisplayGateFinding struct {
	Command string `json:"command"`
	Rule    string `json:"rule"`
	Item    string `json:"item,omitempty"`
	Message string `json:"message"`
}

// DisplayMetadataEntry is one visible display command's declared answer-shape
// and column-order metadata for Gate 1 (M1/M2).
type DisplayMetadataEntry struct {
	Command          string
	PipeLayerReached bool
	ShapeDeclared    bool
	Shape            command.AnswerShape
	ColumnOrders     int
}

// DisplayPathEntry is one visible display command path and its optional YANG
// command node for Gate 2 (P1/P2).
type DisplayPathEntry struct {
	Command string
	Node    *command.Node
}

// PipeNamingEntry is one command's declared command-owned pipe operations for
// Gate 3 (N1).
type PipeNamingEntry struct {
	Command    string
	Operations []command.PipeFilter
}

// PipeAliasEntry is one command's declared pipe aliases and column orders for
// Gate 3 (N2).
type PipeAliasEntry struct {
	Command      string
	Aliases      []command.Alias
	ColumnOrders []command.ColumnOrder
}

// displayPathViewWords are view/modifier segments that belong after `|` rather
// than in non-root segments (token index >= 2) of a display command path (P1).
var displayPathViewWords = map[string]bool{
	"detail":     true,
	"brief":      true,
	"summary":    true,
	"status":     true,
	"statistics": true,
	"stats":      true,
	"counters":   true,
	"all":        true,
	"errors":     true,
	"extended":   true,
	"scope":      true,
}

// displayPathFilterArgs are filter, selector, or paging argument leaf names
// forbidden on visible non-computation display commands (P2).
var displayPathFilterArgs = map[string]bool{
	leafName:         true,
	"id":             true,
	"address":        true,
	"peer":           true,
	"limit":          true,
	"count":          true,
	"full":           true,
	"mode":           true,
	"view":           true,
	"address-family": true,
}

// retiredPipeSynonyms are view and expansion pipe names replaced by the
// standard vocabulary (`status`, `summary`, `statistics`, `extensive`, `get`,
// `depth`, `recursive`) or `limit <key> <value>` (N1).
var retiredPipeSynonyms = map[string]bool{
	"brief":  true,
	"full":   true,
	"all":    true,
	"stats":  true,
	"detail": true,
}

// genericPipeOperators derives the generic operator names from the single
// pipe catalog so overrides of generic operators pass N1 without hand-copying.
var genericPipeOperators = func() map[string]bool {
	catalog := command.PipeOperatorCatalog()
	names := make(map[string]bool, len(catalog))
	for _, op := range catalog {
		names[op.Name] = true
	}
	return names
}()

// CheckDisplayMetadata applies Gate 1 (M1 missing answer-shape, M2 missing
// column-orders for tab/map shapes) to visible piped display commands.
func CheckDisplayMetadata(entries []DisplayMetadataEntry) []DisplayGateFinding {
	var out []DisplayGateFinding
	for _, entry := range entries {
		if !isDisplayCommandPath(entry.Command) {
			continue
		}
		if !entry.PipeLayerReached {
			continue
		}
		if !entry.ShapeDeclared {
			out = append(out, DisplayGateFinding{
				Command: entry.Command,
				Rule:    RuleMissingAnswerShape,
				Item:    itemAnswerShape,
				Message: "piped display command declares no answer-shape -- row operators cannot be validated before dispatch; declare shape with command.RegisterShape or Stage 1 CommandDecl.Shape",
			})
			continue
		}
		switch entry.Shape {
		case command.ShapeTab, command.ShapeMap:
			if entry.ColumnOrders <= 0 {
				out = append(out, DisplayGateFinding{
					Command: entry.Command,
					Rule:    RuleMissingColumnOrders,
					Item:    itemColumnOrders,
					Message: msg("piped display command declares shape ", entry.Shape.String(),
						" with no column-orders -- tables fall back to alphabetical order and pipe completion has no field list; declare human-first columns with command.RegisterColumns or Stage 1 CommandDecl.Columns"),
				})
			}
		case command.ShapeDoc, command.ShapeBlob:
			// Document and blob shapes carry no tabular row columns.
		default:
			panic("BUG: grammar.CheckDisplayMetadata: unknown answer shape")
		}
	}
	sortDisplayGateFindings(out)
	return out
}

// CheckDisplayPathPurity applies Gate 2 (P1 path-baked view/modifier words at
// token index >= 2, P2 path-baked filter/selector/paging arguments) to visible
// non-computation display commands.
func CheckDisplayPathPurity(entries []DisplayPathEntry) []DisplayGateFinding {
	var out []DisplayGateFinding
	for _, entry := range entries {
		if !isDisplayCommandPath(entry.Command) {
			continue
		}
		if entry.Node != nil {
			if entry.Node.Hidden {
				continue
			}
			if entry.Node.Modifier != command.ModifierNone {
				continue
			}
			if isComputationDisplayNode(entry.Node) {
				continue
			}
		}

		tokens := strings.Fields(entry.Command)
		seenWords := make(map[string]bool)
		for index := 2; index < len(tokens); index++ {
			tok := tokens[index]
			if !displayPathViewWords[tok] {
				continue
			}
			if seenWords[tok] {
				continue
			}
			seenWords[tok] = true
			out = append(out, DisplayGateFinding{
				Command: entry.Command,
				Rule:    RuleDisplayPathViewWord,
				Item:    tok,
				Message: msg("display command path carries view/modifier segment ", tok,
					" -- display commands stop at the subject so views compose after `|`; move ",
					tok, " to a pipe operator such as `| status`, `| summary`, `| statistics`, or `| extensive`"),
			})
		}

		if entry.Node == nil {
			continue
		}
		seenArgs := make(map[string]bool)
		for i := range entry.Node.ArgDefs {
			name := entry.Node.ArgDefs[i].Name()
			if !displayPathFilterArgs[name] {
				continue
			}
			if seenArgs[name] {
				continue
			}
			seenArgs[name] = true
			out = append(out, DisplayGateFinding{
				Command: entry.Command,
				Rule:    RuleDisplayPathFilterArg,
				Item:    name,
				Message: msg("display command declares path filter/selector/paging argument ", name,
					" -- narrowing and paging belong after `|` rather than in the command path; move ",
					name, " to `| limit ", name, " <value>` or generic row operators (`| first`, `| where`)"),
			})
		}
	}
	sortDisplayGateFindings(out)
	return out
}

// isComputationDisplayNode reports whether node is a Class A computation
// display command: it carries at least one mandatory non-flag subject leaf
// outside the filter, selector, and paging leaf set (matching R10).
func isComputationDisplayNode(node *command.Node) bool {
	if node == nil {
		return false
	}
	for i := range node.ArgDefs {
		def := &node.ArgDefs[i]
		if !def.Mandatory() {
			continue
		}
		if def.Kind() == command.ArgFlag {
			continue
		}
		name := def.Name()
		if name == displayPeerSelectorLeaf {
			continue
		}
		if displayKeySelectors[name] {
			continue
		}
		if displayPathFilterArgs[name] {
			continue
		}
		return true
	}
	return false
}

// CheckPipeNaming applies Gate 3 rule N1, rejecting ad-hoc single-key ArgText
// command pipes outside `| limit <key> <value>` and retired view synonyms.
func CheckPipeNaming(entries []PipeNamingEntry) []DisplayGateFinding {
	var out []DisplayGateFinding
	for _, entry := range entries {
		seen := make(map[string]bool, len(entry.Operations))
		for _, op := range entry.Operations {
			name := strings.ToLower(strings.TrimSpace(op.Name))
			if name == "" {
				continue
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			if genericPipeOperators[name] {
				continue
			}
			if retiredPipeSynonyms[name] {
				out = append(out, DisplayGateFinding{
					Command: entry.Command,
					Rule:    RulePipeAdHocName,
					Item:    name,
					Message: msg("command declares retired view/expansion pipe name `| ", name,
						"` -- use standard pipe vocabulary (`| status`, `| summary`, `| statistics`, `| extensive`, `| get`, `| depth`, `| recursive`) or `| limit <key> <value>`"),
				})
				continue
			}
			if op.Argument == command.ArgText && len(op.Keys) == 0 {
				out = append(out, DisplayGateFinding{
					Command: entry.Command,
					Rule:    RulePipeAdHocName,
					Item:    name,
					Message: msg("command declares ad-hoc ArgText pipe `| ", name,
						" <value>` with no declared Keys -- server-side narrowing must use uniform `| limit <key> <value>`; declare PipeFilter{Name: \"limit\", Argument: command.ArgText, Keys: []string{...}}"),
				})
			}
		}
	}
	sortDisplayGateFindings(out)
	return out
}

// CheckPipeAliasFields applies Gate 3 rule N2, verifying that pipe alias
// projections name lowercase kebab-case fields and that row-column projections
// (`select`, `hide`, `sort`) appear in declared column orders. `get <branch>`
// navigates top-level or nested tree branches (including lazy branches) rather
// than row columns, so it is checked for lowercase kebab-case syntax only.
func CheckPipeAliasFields(entries []PipeAliasEntry) []DisplayGateFinding {
	var out []DisplayGateFinding
	for _, entry := range entries {
		declaredCols := make(map[string]bool)
		for _, order := range entry.ColumnOrders {
			for _, col := range order {
				declaredCols[strings.ToLower(strings.TrimSpace(col))] = true
			}
		}
		hasColumns := len(declaredCols) > 0

		seen := make(map[string]bool)
		for _, alias := range entry.Aliases {
			aliasName := strings.ToLower(strings.TrimSpace(alias.Name))
			for _, ref := range projectedAliasFields(alias.Expansion) {
				field := ref.field
				item := aliasFieldItem(aliasName, field)
				if seen[item] {
					continue
				}
				seen[item] = true
				if !validFieldPath(field) {
					out = append(out, DisplayGateFinding{
						Command: entry.Command,
						Rule:    RulePipeAliasField,
						Item:    item,
						Message: msg("pipe alias `| ", aliasName, "` projects field ", field,
							" which is not lowercase kebab-case -- rename the field to lowercase ASCII kebab-case matching the command's JSON keys"),
					})
					continue
				}
				if !ref.checkColumns {
					continue
				}
				if !hasColumns {
					continue
				}
				if fieldInColumnOrders(field, declaredCols) {
					continue
				}
				out = append(out, DisplayGateFinding{
					Command: entry.Command,
					Rule:    RulePipeAliasField,
					Item:    item,
					Message: msg("pipe alias `| ", aliasName, "` projects field ", field,
						" which is absent from declared column-orders -- align the alias expansion or declare the field in command.RegisterColumns / Stage 1 CommandDecl.Columns"),
				})
			}
		}
	}
	sortDisplayGateFindings(out)
	return out
}

// aliasFieldItem formats the exact N2 finding item as "<alias>:<field>".
func aliasFieldItem(aliasName, field string) string {
	var tb textbuf.Buffer
	return tb.Str(aliasName).Byte(':').Str(field).String()
}

type aliasFieldRef struct {
	field        string
	checkColumns bool
}

// projectedAliasFields extracts every projected field name from an alias
// expansion chain (`select`, `hide`, `get`, `sort`).
func projectedAliasFields(expansion string) []aliasFieldRef {
	var fields []aliasFieldRef
	for _, words := range splitAliasPipeStages(expansion) {
		if len(words) < 2 {
			continue
		}
		switch strings.ToLower(words[0]) {
		case "select", "hide":
			for _, w := range words[1:] {
				fields = append(fields, aliasFieldRef{field: w, checkColumns: true})
			}
		case "sort":
			fields = append(fields, aliasFieldRef{field: words[1], checkColumns: true})
		case "get":
			fields = append(fields, aliasFieldRef{field: words[1], checkColumns: false})
		}
	}
	return fields
}

// splitAliasPipeStages splits a pipe alias expansion on unquoted `|` separators
// and tokenizes each stage on whitespace, respecting single and double quotes.
func splitAliasPipeStages(expansion string) [][]string {
	var stages [][]string
	var current []string
	var token textbuf.Buffer
	var quote byte
	inToken := false

	flushToken := func() {
		if !inToken {
			return
		}
		current = append(current, token.String())
		token.Reset()
		inToken = false
	}
	flushStage := func() {
		flushToken()
		if len(current) == 0 {
			return
		}
		stages = append(stages, current)
		current = nil
	}

	for i := 0; i < len(expansion); i++ {
		ch := expansion[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(expansion) {
				i++
				token.Byte(expansion[i])
				continue
			}
			if ch == quote {
				quote = 0
				continue
			}
			token.Byte(ch)
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
			inToken = true
		case '|':
			flushStage()
		case ' ', '\t', '\n', '\r':
			flushToken()
		default:
			token.Byte(ch)
			inToken = true
		}
	}
	flushStage()
	return stages
}

// validFieldPath reports whether field is one or more dot-separated lowercase
// kebab-case tokens (e.g. `address` or `attributes.as-path`).
func validFieldPath(field string) bool {
	if field == "" {
		return false
	}
	for segment := range strings.SplitSeq(field, ".") {
		if !validToken(segment) {
			return false
		}
	}
	return true
}

// fieldInColumnOrders reports whether field (or its top-level root segment for
// dotted nested paths like `attributes.as-path`) appears in declaredCols.
func fieldInColumnOrders(field string, declaredCols map[string]bool) bool {
	if declaredCols[field] {
		return true
	}
	root, _, hasDot := strings.Cut(field, ".")
	if !hasDot {
		return false
	}
	return declaredCols[root]
}

// sortDisplayGateFindings orders findings deterministically by Command, Rule,
// then Item.
func sortDisplayGateFindings(findings []DisplayGateFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Command != findings[j].Command {
			return findings[i].Command < findings[j].Command
		}
		if findings[i].Rule != findings[j].Rule {
			return findings[i].Rule < findings[j].Rule
		}
		return findings[i].Item < findings[j].Item
	})
}

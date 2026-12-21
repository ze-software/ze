// Design: docs/architecture/api/commands.md -- canonical Markdown rendering for command catalog

package clicatalog

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Render produces the command catalog's canonical Markdown bytes, including
// the final newline. Optional hidden entries (typically from
// CollectHiddenFailures) with declared failures are appended in a dedicated
// "## Hidden commands" section outside the operator verb tables and total.
func Render(entries []Entry, hidden ...HiddenFailureEntry) ([]byte, error) {
	groups := make(map[string][]Entry)
	for index := range entries {
		entry := entries[index]
		entry.ShortHelp = normalizeLineBreaks(entry.ShortHelp)
		entry.Description = normalizeLineBreaks(entry.Description)
		words := strings.Fields(entry.Path)
		verb := entry.Path
		if len(words) > 0 {
			verb = words[0]
		}
		groups[verb] = append(groups[verb], entry)
	}

	verbs := make([]string, 0, len(groups))
	for verb := range groups {
		verbs = append(verbs, verb)
	}
	slices.Sort(verbs)
	for _, verb := range verbs {
		slices.SortFunc(groups[verb], func(left, right Entry) int {
			return strings.Compare(left.Path, right.Path)
		})
	}
	anchors := catalogHeadingAnchors(verbs, groups)

	var out bytes.Buffer
	line(&out, "> **Pre-Alpha.** This page is auto-generated from `ze help command '|' json`.")
	line(&out, "")
	line(&out, "# Command Catalog")
	line(&out, "")
	line(&out, "## Contents")
	line(&out, "")
	for _, verb := range verbs {
		out.WriteString("- [")
		out.WriteString(markdownLiteralProse(verb))
		out.WriteString("](#")
		out.WriteString(anchors[verb])
		out.WriteString(") (")
		writeInt(&out, len(groups[verb]))
		line(&out, ")")
	}
	line(&out, "")
	renderPipeOperatorReference(&out)

	for _, verb := range verbs {
		group := groups[verb]

		out.WriteString("## ")
		line(&out, markdownLiteralProse(verb))
		line(&out, "")
		line(&out, "| Command | Mode | Description |")
		line(&out, "|---------|------|-------------|")
		for index := range group {
			entry := &group[index]
			out.WriteString("| ")
			writeCodeSpan(&out, tableCodeValue(Typed(entry.Path, entry.Usage)))
			out.WriteString(" | ")
			out.WriteString(entry.Mode)
			out.WriteString(" | ")
			out.WriteString(markdownLiteralProse(tableProse(entry.ShortHelp)))
			line(&out, " |")
		}
		line(&out, "")

		for index := range group {
			entry := &group[index]
			out.WriteString("### ")
			writeCodeSpan(&out, entry.Path)
			out.WriteByte('\n')
			if err := renderDetail(&out, entry); err != nil {
				return nil, err
			}
			line(&out, "")
		}
	}

	line(&out, "---")
	line(&out, "")
	out.WriteByte('*')
	writeInt(&out, len(entries))
	line(&out, " commands total.*")
	renderHiddenFailures(&out, hidden)
	return out.Bytes(), nil
}

// Typed returns the shortest invocation a reader can use. The registry path
// omits values even between keywords, as in "clear interface name <name>
// counters". A command without a usage line takes its spelling from the path.
// The command model's writeUsageToken encloses optional groups in square
// brackets, and a group can contain another group.
func Typed(path, usage string) string {
	var required strings.Builder
	depth := 0
	for _, letter := range usage {
		switch letter {
		case '[':
			depth++
		case ']':
			depth--
		default:
			if depth == 0 {
				required.WriteRune(letter)
			}
		}
	}
	typed := strings.Join(strings.Fields(required.String()), " ")
	if typed == "" {
		return path
	}
	return typed
}

func normalizeLineBreaks(value string) string {
	if !strings.ContainsRune(value, '\r') {
		return value
	}
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

// tableProse answers one prose value as a Markdown table cell.
//
// A cell cannot hold a line break, so a value that carries one is joined with a
// space. A declared summary never carries one -- `./le doc yang-contract help-shape`
// refuses it -- so this only ever fires for a description a plugin sent.
func tableProse(value string) string {
	if !strings.ContainsRune(value, '\n') {
		return value
	}
	return strings.ReplaceAll(value, "\n", " ")
}

// renderDetail writes one command's own section: the long form it declares,
// then everything the command model states about it.
//
// The summary is not repeated here. The table above carries it, and the two
// halves are separate declarations rather than one string cut in two.
func renderDetail(out *bytes.Buffer, entry *Entry) error {
	if entry.Description != "" {
		line(out, "")
		for helpLine := range strings.SplitSeq(entry.Description, "\n") {
			line(out, markdownLiteralProse(helpLine))
		}
	}

	line(out, "")
	out.WriteString("Mode: ")
	out.WriteString(entry.Mode)
	if entry.WireMethod != "" {
		out.WriteString(" | Wire: ")
		writeCodeSpan(out, entry.WireMethod)
	}
	out.WriteByte('\n')
	if entry.Usage != "" {
		out.WriteString("Usage: ")
		writeCodeSpan(out, entry.Usage)
		out.WriteByte('\n')
	}
	if entry.AnswerShape != "" {
		out.WriteString("Answer shape: ")
		writeCodeSpan(out, entry.AnswerShape)
		out.WriteByte('\n')
	}
	if len(entry.AddressFields) > 0 {
		out.WriteString("Address fields: ")
		writeCodeList(out, entry.AddressFields)
		out.WriteByte('\n')
	}
	if len(entry.ColumnOrders) > 0 {
		out.WriteString("Column orders: ")
		writeColumnOrders(out, entry.ColumnOrders)
		out.WriteByte('\n')
	}

	if len(entry.Backend) > 0 {
		line(out, "")
		out.WriteString("**Requires backend:** ")
		writeCodeList(out, entry.Backend)
		out.WriteByte('\n')
	}
	if entry.TaskSupport != "" {
		out.WriteString("**Task support:** ")
		line(out, markdownLiteralProse(entry.TaskSupport))
	}

	if len(entry.Args) > 0 {
		line(out, "")
		line(out, "**Arguments:**")
		line(out, "")
		line(out, "| Name | Type | Required | Values | Summary | Description |")
		line(out, "|------|------|----------|--------|---------|-------------|")
		for _, argument := range entry.Args {
			out.WriteString("| ")
			writeCodeSpan(out, tableCodeValue(argument.Name))
			out.WriteString(" | ")
			writeCodeSpan(out, tableCodeValue(argument.Type))
			out.WriteString(" | ")
			if argument.Mandatory {
				out.WriteString("yes")
			}
			out.WriteString(" | ")
			writeTableCodeList(out, argument.Values)
			// The two declared texts, each empty when undeclared. A cell cannot
			// hold a line break, so tableProse joins the lines.
			out.WriteString(" | ")
			out.WriteString(markdownLiteralProse(tableProse(argument.ShortHelp)))
			out.WriteString(" | ")
			out.WriteString(markdownLiteralProse(tableProse(argument.Description)))
			line(out, " |")
		}
	}

	if len(entry.PipeOperations) > 0 {
		if err := renderPipes(out, entry); err != nil {
			return err
		}
	} else {
		line(out, "")
		line(out, "**Pipes:** not available")
		if entry.Mode == modeOffline && entry.WireMethod == "" {
			line(out, "")
			line(out, "This command runs offline.")
		}
	}

	if len(entry.Failures) > 0 {
		renderFailuresTable(out, entry.Failures)
	}

	if len(entry.Examples) > 0 {
		renderExamples(out, entry.Examples)
	}

	if len(entry.Subcommands) > 0 {
		line(out, "")
		out.WriteString("**Subcommands:** ")
		writeCodeList(out, entry.Subcommands)
		out.WriteByte('\n')
	}
	return nil
}

// renderFailuresTable writes the "**Failures:**" Markdown table for one
// command's declared failure modes using Markdown prose escaping for Error and
// Why and dynamic table-safe code spans for Fix.
func renderFailuresTable(out *bytes.Buffer, failures []command.CommandFailure) {
	line(out, "")
	line(out, "**Failures:**")
	line(out, "")
	line(out, "| Error | Why | Fix |")
	line(out, "|-------|-----|-----|")
	for _, failure := range failures {
		out.WriteString("| ")
		out.WriteString(markdownLiteralProse(tableProse(normalizeLineBreaks(failure.Message))))
		out.WriteString(" | ")
		out.WriteString(markdownLiteralProse(tableProse(normalizeLineBreaks(failure.Why))))
		out.WriteString(" | ")
		writeCodeSpan(out, tableCodeValue(tableProse(normalizeLineBreaks(failure.Fix))))
		line(out, " |")
	}
}

// renderHiddenFailures appends the dedicated "## Hidden commands" section when
// at least one hidden command carries declared failures. Caller-owned entries
// are never mutated.
func renderHiddenFailures(out *bytes.Buffer, hidden []HiddenFailureEntry) {
	if len(hidden) == 0 {
		return
	}
	nonEmpty := make([]HiddenFailureEntry, 0, len(hidden))
	for index := range hidden {
		if len(hidden[index].Failures) == 0 {
			continue
		}
		nonEmpty = append(nonEmpty, hidden[index])
	}
	if len(nonEmpty) == 0 {
		return
	}
	slices.SortFunc(nonEmpty, func(left, right HiddenFailureEntry) int {
		return strings.Compare(left.Path, right.Path)
	})

	line(out, "")
	line(out, "## Hidden commands")
	for index := range nonEmpty {
		entry := &nonEmpty[index]
		line(out, "")
		out.WriteString("### ")
		writeCodeSpan(out, entry.Path)
		out.WriteByte('\n')
		if entry.ShortHelp != "" {
			line(out, "")
			line(out, markdownLiteralProse(tableProse(normalizeLineBreaks(entry.ShortHelp))))
		}
		line(out, "")
		out.WriteString("Owner: ")
		writeCodeSpan(out, entry.Owner)
		out.WriteByte('\n')
		renderFailuresTable(out, entry.Failures)
	}
}

// renderPipeOperatorReference writes the shared top-level Pipe operators table
// derived directly from command.PipeOperatorCatalog so per-command entries do
// not repeat global pipe prose or operator descriptions.
func renderPipeOperatorReference(out *bytes.Buffer) {
	line(out, "## Pipe operators")
	line(out, "")
	line(out, "Every piped command lists its accepted operators by availability qualifier (`always`, `with-rows`, `when-streaming`, `local-only`); an operator absent from a command's summary is refused by name.")
	line(out, "")
	line(out, "| Operator | Class | Surface | Argument | Repeated | Description |")
	line(out, "|----------|-------|---------|----------|----------|-------------|")
	for _, op := range command.PipeOperatorCatalog() {
		surface := "all"
		if op.LocalOnly {
			surface = "local-only"
		}
		out.WriteString("| ")
		writeCodeSpan(out, tableCodeValue(op.Name))
		out.WriteString(" | ")
		out.WriteString(op.Class.String())
		out.WriteString(" | ")
		out.WriteString(surface)
		out.WriteString(" | ")
		if hint := op.ArgHint(); hint == "" {
			out.WriteString("none")
		} else {
			writeCodeSpan(out, tableCodeValue(hint))
		}
		out.WriteString(" | ")
		out.WriteString(op.Repeat.String())
		out.WriteString(" | ")
		out.WriteString(markdownLiteralProse(tableProse(op.Description)))
		line(out, " |")
	}
	line(out, "")
}

// renderExamples writes the "**Examples:**" bullet list for one command's
// declared canonical examples using dynamic code spans and targeted prose
// escaping.
func renderExamples(out *bytes.Buffer, examples []command.CommandExample) {
	line(out, "")
	line(out, "**Examples:**")
	for _, example := range examples {
		out.WriteString("- ")
		writeCodeSpan(out, tableProse(normalizeLineBreaks(example.Command)))
		out.WriteString(" -- ")
		line(out, markdownLiteralProse(tableProse(normalizeLineBreaks(example.Summary))))
	}
}

// writeColumnOrders writes one or more declared column orders, separating
// column names by ", " and distinct record shapes by "; ".
func writeColumnOrders(out *bytes.Buffer, orders [][]string) {
	for index, order := range orders {
		if index > 0 {
			out.WriteString("; ")
		}
		writeCodeList(out, order)
	}
}

func renderPipes(out *bytes.Buffer, entry *Entry) error {
	var unknown []string
	for index := range entry.PipeOperations {
		operator := &entry.PipeOperations[index]
		switch operator.Available {
		case command.PipeAvailableAlways, command.PipeAvailableWithRows, command.PipeAvailableWhenStreaming:
		default:
			unknown = append(unknown, operatorName(operator.Name))
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown operator availability for %s", strings.Join(unknown, ", "))
	}

	type availabilityGroup struct {
		label string
		names []string
	}
	groups := []availabilityGroup{
		{label: command.PipeAvailableAlways, names: operatorNames(entry.PipeOperations, command.PipeAvailableAlways, false)},
		{label: command.PipeAvailableWithRows, names: operatorNames(entry.PipeOperations, command.PipeAvailableWithRows, false)},
		{label: command.PipeAvailableWhenStreaming, names: operatorNames(entry.PipeOperations, command.PipeAvailableWhenStreaming, false)},
		{label: "local-only", names: operatorNames(entry.PipeOperations, "", true)},
	}

	line(out, "")
	hasGroups := false
	for _, group := range groups {
		if len(group.names) > 0 {
			hasGroups = true
			break
		}
	}
	if hasGroups {
		out.WriteString("**Pipes:** ")
		written := 0
		for _, group := range groups {
			if len(group.names) == 0 {
				continue
			}
			if written > 0 {
				out.WriteString("; ")
			}
			out.WriteString(group.label)
			out.WriteString(": ")
			writeCodeList(out, group.names)
			written++
		}
		line(out, " ([Pipe operators](#pipe-operators))")
	} else {
		line(out, "**Pipes:**")
	}
	if aliases := operationsFrom(entry.PipeOperations, command.PipeSourceAlias); len(aliases) > 0 {
		line(out, "")
		line(out, "Named chains:")
		for index := range aliases {
			alias := &aliases[index]
			out.WriteString("- ")
			writeCodeSpan(out, alias.Name)
			out.WriteString(" -- ")
			out.WriteString(markdownLiteralProse(alias.Description))
			out.WriteString(" (")
			writeCodeSpan(out, alias.Expansion)
			line(out, ")")
		}
	}
	if own := operationsFrom(entry.PipeOperations, command.PipeSourceOverride, command.PipeSourceCommand); len(own) > 0 {
		line(out, "")
		line(out, "Command-specific:")
		for index := range own {
			writePipeBullet(out, &own[index])
			out.WriteString(" -- ")
			line(out, markdownLiteralProse(own[index].Description))
		}
	}
	// A protocol provider's operation is reached only on a line that selects
	// its protocol, so each bullet names the protocol beside the operation.
	if provided := operationsFrom(entry.PipeOperations, command.PipeSourceProvider); len(provided) > 0 {
		line(out, "")
		line(out, "Protocol-specific:")
		for index := range provided {
			writePipeBullet(out, &provided[index])
			out.WriteString(" (protocol ")
			writeCodeSpan(out, provided[index].Protocol)
			out.WriteString(") -- ")
			line(out, markdownLiteralProse(provided[index].Description))
		}
	}
	return nil
}

// writePipeBullet writes the head of one bullet for an operation a command or
// a protocol provider runs: its name, then its keys and value placeholder.
func writePipeBullet(out *bytes.Buffer, pipe *command.PipeOperationEntry) {
	out.WriteString("- ")
	writeCodeSpan(out, pipe.Name)
	switch len(pipe.Keys) {
	case 0:
		if pipe.Argument != command.ArgNone.String() {
			out.WriteByte(' ')
			writeCodeSpan(out, "<value>")
		}
	case 1:
		out.WriteByte(' ')
		writeCodeSpan(out, pipe.Keys[0])
		out.WriteByte(' ')
		writeCodeSpan(out, "<value>")
	default:
		out.WriteByte(' ')
		writeCodeSpan(out, "<"+strings.Join(pipe.Keys, "|")+">")
		out.WriteByte(' ')
		writeCodeSpan(out, "<value>")
	}
}

// operationsFrom answers the operations whose source is one of sources, in
// list order.
func operationsFrom(operations []command.PipeOperationEntry, sources ...string) []command.PipeOperationEntry {
	var out []command.PipeOperationEntry
	for index := range operations {
		if slices.Contains(sources, operations[index].Source) {
			out = append(out, operations[index])
		}
	}
	return out
}

// operatorNames answers the generics and overrides available as availability
// says, or the local-only ones when localOnly is set.
func operatorNames(operations []command.PipeOperationEntry, availability string, localOnly bool) []string {
	operators := operationsFrom(operations, command.PipeSourceGeneric, command.PipeSourceOverride)
	names := make([]string, 0, len(operators))
	for index := range operators {
		operator := &operators[index]
		if localOnly {
			if operator.LocalOnly {
				names = append(names, operator.Name)
			}
			continue
		}
		if operator.Available == availability {
			names = append(names, operator.Name)
		}
	}
	return names
}

func operatorName(name string) string {
	if name == "" {
		return "<unnamed>"
	}
	return name
}

func writeCodeList(out *bytes.Buffer, values []string) {
	for index, value := range values {
		if index > 0 {
			out.WriteString(", ")
		}
		writeCodeSpan(out, value)
	}
}

func writeTableCodeList(out *bytes.Buffer, values []string) {
	for index, value := range values {
		if index > 0 {
			out.WriteString(", ")
		}
		writeCodeSpan(out, tableCodeValue(value))
	}
}

func tableCodeValue(value string) string {
	var encoded textbuf.Buffer
	encoded.Grow(len(value))
	for index := range len(value) {
		switch value[index] {
		case '\\':
			encoded.Str(`\\`)
		case '|':
			encoded.Str(`\|`)
		default:
			encoded.Byte(value[index])
		}
	}
	return encoded.String()
}

func writeCodeSpan(out *bytes.Buffer, value string) {
	longestRun := 0
	for index := 0; index < len(value); {
		if value[index] != '`' {
			index++
			continue
		}
		end := index + 1
		for end < len(value) && value[end] == '`' {
			end++
		}
		longestRun = max(longestRun, end-index)
		index = end
	}
	delimiter := strings.Repeat("`", longestRun+1)
	padding := ""
	if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") ||
		strings.HasPrefix(value, " ") && strings.HasSuffix(value, " ") &&
			strings.Trim(value, " ") != "" {
		padding = " "
	}
	out.WriteString(delimiter)
	out.WriteString(padding)
	out.WriteString(value)
	out.WriteString(padding)
	out.WriteString(delimiter)
}

func catalogHeadingAnchors(
	verbs []string,
	groups map[string][]Entry,
) map[string]string {
	anchors := make(map[string]string, len(verbs))
	used := make(map[string]bool)
	suffixes := make(map[string]int)
	next := func(heading string) string {
		base := headingAnchor(heading)
		anchor := base
		for used[anchor] {
			suffixes[base]++
			anchor = base + "-" + strconv.Itoa(suffixes[base])
		}
		used[anchor] = true
		return anchor
	}
	next("Command Catalog")
	next("Contents")
	next("Pipe operators")
	for _, verb := range verbs {
		anchors[verb] = next(verb)
		group := groups[verb]
		for index := range group {
			next(group[index].Path)
		}
	}
	return anchors
}

func headingAnchor(value string) string {
	var anchor textbuf.Buffer
	for _, character := range strings.ToLower(value) {
		switch {
		case character == ' ' || character == '\t':
			anchor.Byte('-')
		case character <= unicode.MaxASCII:
			if character >= 'a' && character <= 'z' ||
				character >= '0' && character <= '9' ||
				character == '-' || character == '_' {
				anchor.WriteRune(character)
			}
		case !unicode.IsPunct(character) && !unicode.IsSpace(character):
			anchor.WriteRune(character)
		}
	}
	if anchor.Len() == 0 {
		return "u--" + hex.EncodeToString([]byte(value))
	}
	return anchor.String()
}

// markdownLiteralProse escapes Markdown syntax triggers while leaving ordinary
// prose punctuation (`.`, `,`, `:`, `;`, `(`, `)`, `/`, `-`, `'`, `"`, `!`,
// `?`) unescaped. Inline syntax characters (`\`, "`", `*`, `_`, `[`, `]`, `<`,
// `>`, `~`, `|`) are always escaped, and CommonMark leading block markers
// (`#`, `- `, `+ `, `---`, `===`, `1. `, `1) `) are escaped at line start.
func markdownLiteralProse(value string) string {
	blockEscapeAt := leadingBlockMarkerIndex(value)
	var escaped textbuf.Buffer
	escaped.Grow(len(value))
	for index := range len(value) {
		character := value[index]
		if character == '\\' {
			escaped.Str(`\\`)
			continue
		}
		if index == blockEscapeAt {
			escaped.Byte('\\')
		} else if isMarkdownSyntaxByte(character) {
			escaped.Byte('\\')
		}
		escaped.Byte(character)
	}
	return escaped.String()
}

// isMarkdownSyntaxByte reports whether character triggers inline Markdown or
// table-cell syntax and must be backslash-escaped in literal prose.
func isMarkdownSyntaxByte(character byte) bool {
	switch character {
	case '`', '*', '_', '[', ']', '<', '>', '~', '|':
		return true
	default:
		return false
	}
}

// leadingBlockMarkerIndex returns the byte index to backslash-escape when a
// line opens with a CommonMark block marker (`#`, `- `, `+ `, thematic break,
// setext underline, or ordered list `1. ` / `1) `), or -1 when none applies.
func leadingBlockMarkerIndex(value string) int {
	pos := 0
	for pos < len(value) && pos < 3 && value[pos] == ' ' {
		pos++
	}
	if pos >= len(value) {
		return -1
	}
	switch value[pos] {
	case '#':
		return pos
	case '-':
		if isListDashOrRule(value[pos:]) {
			return pos
		}
	case '+':
		if pos+1 == len(value) {
			return pos
		}
		if value[pos+1] == ' ' {
			return pos
		}
		if value[pos+1] == '\t' {
			return pos
		}
	case '=':
		if isOnlyByteAndSpaces(value[pos:], '=') {
			return pos
		}
	}
	return orderedListDelimiterIndex(value, pos)
}

func isListDashOrRule(rest string) bool {
	if len(rest) == 1 {
		return true
	}
	if rest[1] == ' ' {
		return true
	}
	if rest[1] == '\t' {
		return true
	}
	return isOnlyByteAndSpaces(rest, '-')
}

func isOnlyByteAndSpaces(rest string, marker byte) bool {
	count := 0
	for index := range len(rest) {
		switch rest[index] {
		case marker:
			count++
		case ' ', '\t':
		default:
			return false
		}
	}
	return count > 0
}

func orderedListDelimiterIndex(value string, start int) int {
	digits := 0
	index := start
	for index < len(value) && value[index] >= '0' && value[index] <= '9' {
		digits++
		if digits > 9 {
			return -1
		}
		index++
	}
	if digits == 0 {
		return -1
	}
	if index >= len(value) {
		return -1
	}
	switch value[index] {
	case '.', ')':
	default:
		return -1
	}
	if index+1 == len(value) {
		return index
	}
	switch value[index+1] {
	case ' ', '\t':
		return index
	default:
		return -1
	}
}

func line(out *bytes.Buffer, value string) {
	out.WriteString(value)
	out.WriteByte('\n')
}

func writeInt(out *bytes.Buffer, value int) {
	var digits [20]byte
	out.Write(strconv.AppendInt(digits[:0], int64(value), 10))
}

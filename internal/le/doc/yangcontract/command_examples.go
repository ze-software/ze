// Design: docs/architecture/api/commands.md -- upgraded wiki catalog and command examples validation
// Overview: command_surfaces.go -- primary, equivalent, wiki, and llms contract validators
// Related: command_failures.go -- sibling declared-failure contract validators
// Related: command_render.go -- contract fixture rendering for declared examples
//
// command_examples.go holds the wiki upgraded-format helpers (targeted prose
// escaping, top-level Pipe operators table validation, compact pipe summary
// parsing, Column orders formatting) and the rendering and structural
// validation helpers for declared canonical command examples across the wiki
// catalog, website HTML and Markdown mirrors, and llms.txt.
package docyangcontract

import (
	"html"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Structural markers for upgraded wiki catalog sections and declared examples
// across command documentation surfaces.
const (
	wikiPipeOperatorsHeading   = "## Pipe operators"
	wikiPipeOperatorsTableHead = "| Operator | Class | Surface | Argument | Repeated | Description |"
	wikiPipeReferenceSuffix    = " ([Pipe operators](#pipe-operators))"
	wikiExamplesHeading        = "**Examples:**"
	exampleTableHeader         = "| Command | Summary |"
	htmlClassExamples          = "cli-examples"
	htmlClassEquivalentExample = "cmd-examples"
	htmlTagDiv                 = "div"
	htmlTagTbody               = "tbody"
	commandExamplesDimension   = "command examples"
)

type renderedCommandExampleDetail struct {
	command string
	summary string
}

// wikiLiteralProse mirrors clicatalog.markdownLiteralProse so wiki validation
// verifies targeted prose escaping independently of website mirror escaping.
func wikiLiteralProse(value string) string {
	blockEscapeAt := wikiLeadingBlockMarkerIndex(value)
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
		} else if isWikiMarkdownSyntaxByte(character) {
			escaped.Byte('\\')
		}
		escaped.Byte(character)
	}
	return escaped.String()
}

func isWikiMarkdownSyntaxByte(character byte) bool {
	switch character {
	case '`', '*', '_', '[', ']', '<', '>', '~', '|':
		return true
	default:
		return false
	}
}

func wikiLeadingBlockMarkerIndex(value string) int {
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
		if isWikiListDashOrRule(value[pos:]) {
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
		if isWikiOnlyByteAndSpaces(value[pos:], '=') {
			return pos
		}
	}
	return wikiOrderedListDelimiterIndex(value, pos)
}

func isWikiListDashOrRule(rest string) bool {
	if len(rest) == 1 {
		return true
	}
	if rest[1] == ' ' {
		return true
	}
	if rest[1] == '\t' {
		return true
	}
	return isWikiOnlyByteAndSpaces(rest, '-')
}

func isWikiOnlyByteAndSpaces(rest string, marker byte) bool {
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

func wikiOrderedListDelimiterIndex(value string, start int) int {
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

// wikiColumnOrders formats declared column orders as clicatalog.Render writes
// them: comma-separated code spans per record shape, separated by "; ".
func wikiColumnOrders(orders [][]string) string {
	shapes := make([]string, 0, len(orders))
	for _, order := range orders {
		shapes = append(shapes, wikiCodeList(order))
	}
	return strings.Join(shapes, "; ")
}

// validateWikiPipeOperatorTable verifies that the wiki catalog carries one
// top-level "## Pipe operators" Reference table whose rows match
// command.PipeOperatorCatalog() exactly.
func validateWikiPipeOperatorTable(surface, content string) []Issue {
	block, count := markdownHeadingContent(content, wikiPipeOperatorsHeading)
	if count != 1 {
		return []Issue{generatedCommandSurfaceValueIssue(
			surface, "<wiki catalog>", "wiki pipe operators section",
			"1 section", sectionsCountText(count),
		)}
	}
	actualRows := wikiTableRowsAfterHeader(block, wikiPipeOperatorsTableHead)
	catalog := command.PipeOperatorCatalog()
	expectedRows := make([]string, 0, len(catalog))
	var rendered textbuf.Buffer
	for _, op := range catalog {
		surfaceLabel := "all"
		if op.LocalOnly {
			surfaceLabel = availabilityLocalOnly
		}
		argCell := absentValueNone
		if hint := op.ArgHint(); hint != "" {
			argCell = markdownCodeLiteral(commandMarkdownTableValue(hint))
		}
		rendered.Reset().Str("| ").
			Str(markdownCodeLiteral(commandMarkdownTableValue(op.Name))).Str(markdownCellSep).
			Str(op.Class.String()).Str(markdownCellSep).
			Str(surfaceLabel).Str(markdownCellSep).
			Str(argCell).Str(markdownCellSep).
			Str(op.Repeat.String()).Str(markdownCellSep).
			Str(wikiLiteralProse(wikiTableProse(op.Description))).Str(" |")
		expectedRows = append(expectedRows, rendered.String())
	}
	return compareCommandNamedGroup(
		surface, "<wiki catalog>", "wiki pipe operator row",
		expectedRows, actualRows,
	)
}

func wikiTableRowsAfterHeader(content, header string) []string {
	lines := activeMarkdownLines(content)
	for index, line := range lines {
		if line != header {
			continue
		}
		if index+1 >= len(lines) {
			return nil
		}
		var rows []string
		for _, row := range lines[index+2:] {
			if !strings.HasPrefix(row, "| ") {
				break
			}
			rows = append(rows, row)
		}
		return rows
	}
	return nil
}

// parseWikiCompactPipes parses the compact per-command "**Pipes:** ..." line
// written by clicatalog.Render. It returns true when line starts with
// "**Pipes:** " (and is not "**Pipes:** not available"), recording parsed
// availability groups or malformed labels on scan.
func parseWikiCompactPipes(line string, scan *wikiPipeGroupScan) bool {
	rest, isCompact := strings.CutPrefix(line, "**Pipes:** ")
	if !isCompact {
		return false
	}
	summary, hasRef := strings.CutSuffix(rest, wikiPipeReferenceSuffix)
	if !hasRef {
		scan.unknownLabels = append(scan.unknownLabels, rest)
		return true
	}
	scan.headers++
	segments, valid := splitMarkdownOutsideCode(summary, "; ")
	if !valid {
		scan.unknownLabels = append(scan.unknownLabels, summary)
		return true
	}
	if len(segments) == 0 {
		scan.unknownLabels = append(scan.unknownLabels, summary)
		return true
	}
	for _, segment := range segments {
		separator, segValid := markdownInlineDelimiter(segment, ": ")
		if !segValid {
			scan.unknownLabels = append(scan.unknownLabels, segment)
			continue
		}
		if separator < 0 {
			scan.unknownLabels = append(scan.unknownLabels, segment)
			continue
		}
		qualifier := strings.TrimSpace(segment[:separator])
		values := strings.TrimSpace(segment[separator+2:])
		if !isWikiCompactAvailability(qualifier) {
			scan.unknownLabels = append(scan.unknownLabels, qualifier)
			continue
		}
		scan.groups[qualifier] = append(scan.groups[qualifier], wikiCompactOperatorNames(values))
	}
	return true
}

func isWikiCompactAvailability(qualifier string) bool {
	switch qualifier {
	case availabilityAlways, availabilityWithRows, availabilityWhenStreaming, availabilityLocalOnly:
		return true
	default:
		return false
	}
}

func wikiCompactOperatorNames(values string) []string {
	if values == "" {
		return []string{values}
	}
	tokens, valid := splitMarkdownOutsideCode(values, ", ")
	if !valid {
		return []string{values}
	}
	names := make([]string, 0, len(tokens))
	for _, token := range tokens {
		name, suffix, _, closed := markdownCodeSpanPrefix(token)
		if !closed {
			return []string{values}
		}
		if suffix != "" {
			return []string{values}
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return []string{values}
	}
	return names
}

func validateWikiCommandExamples(
	surface, commandPath, detail string,
	examples []command.CommandExample,
) []Issue {
	var issues []Issue
	headingCount := 0
	for _, line := range activeMarkdownLines(detail) {
		if line == wikiExamplesHeading {
			headingCount++
		}
	}
	expectedHeadings := 0
	if len(examples) != 0 {
		expectedHeadings = 1
	}
	if headingCount != expectedHeadings {
		issues = append(issues, generatedCommandSurfaceValueIssue(
			surface, commandPath, "wiki examples heading cardinality",
			decimalCountText(expectedHeadings), decimalCountText(headingCount),
		))
	}
	expectedRows := make([]string, 0, len(examples))
	var rendered textbuf.Buffer
	for _, example := range examples {
		rendered.Reset().Str("- ").
			Str(markdownCodeLiteral(wikiTableProse(normalizeWikiDescription(example.Command)))).
			Str(" -- ").
			Str(wikiLiteralProse(wikiTableProse(normalizeWikiDescription(example.Summary))))
		expectedRows = append(expectedRows, rendered.String())
	}
	issues = append(issues, compareCommandNamedGroups(
		surface, commandPath, "wiki example", expectedRows,
		wikiBulletGroups(detail, wikiExamplesHeading),
	)...)
	return issues
}

func expectedHTMLExampleDetails(examples []command.CommandExample) []renderedCommandExampleDetail {
	details := make([]renderedCommandExampleDetail, 0, len(examples))
	for _, example := range examples {
		details = append(details, renderedCommandExampleDetail{
			command: normalizeRenderedHTMLText(example.Command),
			summary: normalizeRenderedHTMLText(example.Summary),
		})
	}
	return details
}

func expectedMarkdownExampleDetails(examples []command.CommandExample) []renderedCommandExampleDetail {
	details := make([]renderedCommandExampleDetail, 0, len(examples))
	for _, example := range examples {
		details = append(details, renderedCommandExampleDetail{
			command: strings.Join(strings.Fields(normalizeMarkdownCodeSpan(example.Command)), " "),
			summary: strings.Join(strings.Fields(markdownInlineVisibleText(markdownLiteralProse(example.Summary))), " "),
		})
	}
	return details
}

func renderedExampleDetailValues(details []renderedCommandExampleDetail) []string {
	values := make([]string, 0, len(details))
	for _, detail := range details {
		var formatted textbuf.Buffer
		formatted.Str(detail.command).Str(": ").Str(detail.summary)
		values = append(values, formatted.String())
	}
	return values
}

func writeHTMLExampleDefinitionList(out *textbuf.Buffer, examples []command.CommandExample) {
	out.Str("<dl>")
	for _, example := range examples {
		out.Str("<dt><code>").Str(html.EscapeString(example.Command)).Str("</code></dt><dd>").
			Str(html.EscapeString(example.Summary)).Str("</dd>")
	}
	out.Str("</dl>")
}

func markdownExampleDetailList(examples []command.CommandExample, renderCode func(string) string) string {
	values := make([]string, 0, len(examples))
	for _, example := range examples {
		var item textbuf.Buffer
		item.Str(renderCode(example.Command)).Str(": ").Str(markdownLiteralProse(example.Summary))
		values = append(values, item.String())
	}
	return strings.Join(values, "; ")
}

func llmsExampleDetailList(examples []command.CommandExample) string {
	values := make([]string, 0, len(examples))
	for _, example := range examples {
		var item textbuf.Buffer
		item.Str(markdownCodeLiteral(example.Command)).Str(" (").
			Str(markdownCodeLiteral(example.Summary)).Byte(')')
		values = append(values, item.String())
	}
	return strings.Join(values, ", ")
}

func htmlExampleDefinitionList(
	document renderedHTMLDocument,
	dl *xhtml.Node,
) ([]renderedCommandExampleDetail, bool) {
	if !htmlVisibleSubtreeClosed(document, dl) {
		return nil, false
	}
	var children []*xhtml.Node
	for child := dl.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode {
			children = append(children, child)
		}
	}
	if len(children) == 0 {
		return nil, false
	}
	if len(children)%2 != 0 {
		return nil, false
	}
	details := make([]renderedCommandExampleDetail, 0, len(children)/2)
	for index := 0; index < len(children); index += 2 {
		term := children[index]
		definition := children[index+1]
		if term.Data != "dt" {
			return nil, false
		}
		if definition.Data != "dd" {
			return nil, false
		}
		if !htmlVisibleSubtreeClosed(document, term) {
			return nil, false
		}
		if !htmlVisibleSubtreeClosed(document, definition) {
			return nil, false
		}
		var codes []*xhtml.Node
		htmlWalk(term, func(node *xhtml.Node) {
			if node.Data == codeElement {
				codes = append(codes, node)
			}
		})
		if len(codes) != 1 {
			return nil, false
		}
		details = append(details, renderedCommandExampleDetail{
			command: normalizeRenderedHTMLText(htmlText(codes[0])),
			summary: normalizeRenderedHTMLText(htmlText(definition)),
		})
	}
	return details, true
}

func htmlPrimaryExampleDetails(
	document renderedHTMLDocument,
	row *xhtml.Node,
) ([]renderedCommandExampleDetail, int, bool) {
	var cells []*xhtml.Node
	for child := row.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != xhtml.ElementNode {
			continue
		}
		if child.Data != "td" {
			continue
		}
		cells = append(cells, child)
	}
	if len(cells) != 4 {
		return nil, 0, false
	}
	var details []renderedCommandExampleDetail
	groups := 0
	valid := true
	htmlWalk(cells[2], func(node *xhtml.Node) {
		if node.Data != htmlTagDiv {
			return
		}
		if !htmlHasClass(node, htmlClassExamples) {
			return
		}
		groups++
		var lists []*xhtml.Node
		htmlWalk(node, func(child *xhtml.Node) {
			if child.Data == "dl" {
				lists = append(lists, child)
			}
		})
		if len(lists) != 1 {
			valid = false
			return
		}
		parsed, ok := htmlExampleDefinitionList(document, lists[0])
		if !ok {
			valid = false
			return
		}
		details = append(details, parsed...)
	})
	return details, groups, valid
}

func primaryMarkdownDetails[T any](
	row, prefix string,
	parse func(string) (T, bool),
) ([]T, int, bool) {
	cells, valid := markdownTableCells(row)
	if !valid {
		return nil, 0, false
	}
	if len(cells) != 4 {
		return nil, 0, false
	}
	segments, valid := splitMarkdownOutsideCode(cells[2], "<br>")
	if !valid {
		return nil, 0, false
	}
	var details []T
	groups := 0
	for _, segment := range segments {
		value, found := strings.CutPrefix(strings.TrimSpace(segment), prefix)
		if !found {
			continue
		}
		groups++
		items, itemsValid := splitMarkdownOutsideCode(value, "; ")
		if !itemsValid {
			return nil, groups, false
		}
		if len(items) == 0 {
			return nil, groups, false
		}
		for _, item := range items {
			parsed, ok := parse(strings.TrimSpace(item))
			if !ok {
				return nil, groups, false
			}
			details = append(details, parsed)
		}
	}
	return details, groups, true
}

func primaryMarkdownExampleDetails(row string) ([]renderedCommandExampleDetail, int, bool) {
	return primaryMarkdownDetails(row, "Examples: ", parseMarkdownExampleItem)
}

func parseMarkdownExampleItem(item string) (renderedCommandExampleDetail, bool) {
	var detail renderedCommandExampleDetail
	parts, valid := splitMarkdownOutsideCode(item, ": ")
	if !valid {
		return detail, false
	}
	if len(parts) != 2 {
		return detail, false
	}
	cmdRaw, cmdOK := markdownCodeSpan(strings.TrimSpace(parts[0]))
	if !cmdOK {
		return detail, false
	}
	detail.command = strings.Join(strings.Fields(decodeCommandMarkdownTableValue(cmdRaw)), " ")
	detail.summary = strings.Join(strings.Fields(markdownInlineVisibleText(parts[1])), " ")
	if detail.command == "" {
		return detail, false
	}
	if detail.summary == "" {
		return detail, false
	}
	return detail, true
}

func htmlEquivalentExampleDetails(
	document renderedHTMLDocument,
	article *xhtml.Node,
) ([]renderedCommandExampleDetail, int, bool) {
	var details []renderedCommandExampleDetail
	groups := 0
	valid := true
	htmlWalk(article, func(node *xhtml.Node) {
		if node.Data != "table" {
			return
		}
		if !htmlHasClass(node, htmlClassEquivalentExample) {
			return
		}
		groups++
		if !htmlVisibleSubtreeClosed(document, node) {
			valid = false
			return
		}
		parsed, ok := htmlExampleTableRows(document, node)
		if !ok {
			valid = false
			return
		}
		details = append(details, parsed...)
	})
	return details, groups, valid
}

func htmlExampleTableRows(
	document renderedHTMLDocument,
	table *xhtml.Node,
) ([]renderedCommandExampleDetail, bool) {
	var body *xhtml.Node
	htmlWalk(table, func(node *xhtml.Node) {
		if body != nil {
			return
		}
		if node.Data == htmlTagTbody {
			body = node
		}
	})
	if body == nil {
		return nil, false
	}
	var details []renderedCommandExampleDetail
	for row := body.FirstChild; row != nil; row = row.NextSibling {
		if row.Type != xhtml.ElementNode {
			continue
		}
		if row.Data != "tr" {
			continue
		}
		if !htmlVisibleSubtreeClosed(document, row) {
			return nil, false
		}
		var cells []*xhtml.Node
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type != xhtml.ElementNode {
				continue
			}
			if cell.Data != "td" {
				continue
			}
			cells = append(cells, cell)
		}
		if len(cells) != 2 {
			return nil, false
		}
		var codes []*xhtml.Node
		htmlWalk(cells[0], func(node *xhtml.Node) {
			if node.Data == codeElement {
				codes = append(codes, node)
			}
		})
		if len(codes) != 1 {
			return nil, false
		}
		details = append(details, renderedCommandExampleDetail{
			command: normalizeRenderedHTMLText(htmlText(codes[0])),
			summary: normalizeRenderedHTMLText(htmlText(cells[1])),
		})
	}
	return details, len(details) > 0
}

func markdownExampleTableDetails(block string) ([]renderedCommandExampleDetail, bool) {
	lines := activeMarkdownLines(block)
	for index, line := range lines {
		if line != exampleTableHeader {
			continue
		}
		if index+1 >= len(lines) {
			return nil, false
		}
		if !strings.HasPrefix(lines[index+1], "|") {
			return nil, false
		}
		var details []renderedCommandExampleDetail
		for _, row := range lines[index+2:] {
			if !strings.HasPrefix(row, "| ") {
				break
			}
			cells, valid := markdownTableCells(row)
			if !valid {
				return nil, false
			}
			if len(cells) != 2 {
				return nil, false
			}
			cmdRaw, cmdOK := markdownCodeSpan(strings.TrimSpace(cells[0]))
			if !cmdOK {
				return nil, false
			}
			details = append(details, renderedCommandExampleDetail{
				command: strings.Join(strings.Fields(decodeCommandMarkdownTableValue(cmdRaw)), " "),
				summary: strings.Join(strings.Fields(markdownInlineVisibleText(strings.TrimSpace(cells[1]))), " "),
			})
		}
		return details, len(details) > 0
	}
	return nil, false
}

func validateEquivalentMarkdownExamples(
	path, rawContent string,
	cmd *publishedCommand,
) []Issue {
	expected := expectedMarkdownExampleDetails(cmd.Examples)
	expectedGroups := 0
	if len(expected) != 0 {
		expectedGroups = 1
	}
	block, groups := markdownHeadingContent(rawContent, "## Examples")
	if groups == 0 {
		if expectedGroups == 0 {
			return nil
		}
	}
	var actual []renderedCommandExampleDetail
	valid := true
	if groups == 1 {
		actual, valid = markdownExampleTableDetails(block)
	}
	return compareEquivalentDetailValues(
		path, cmd.Path, commandExamplesDimension,
		renderedExampleDetailValues(expected),
		renderedExampleDetailValues(actual),
		expectedGroups, groups, valid,
	)
}

func parseLLMSExamples(value string) []string {
	entries, valid := splitMarkdownOutsideCode(value, ", ")
	if !valid {
		return []string{""}
	}
	parsed := make([]string, 0, len(entries))
	for _, entry := range entries {
		detail, ok := parseLLMSExampleEntry(strings.TrimSpace(entry))
		if !ok {
			parsed = append(parsed, "")
			continue
		}
		parsed = append(parsed, renderedExampleDetailValues([]renderedCommandExampleDetail{detail})[0])
	}
	return parsed
}

func parseLLMSExampleEntry(entry string) (renderedCommandExampleDetail, bool) {
	var detail renderedCommandExampleDetail
	cmdText, rest, _, closed := markdownCodeSpanPrefix(entry)
	if !closed {
		return detail, false
	}
	detail.command = strings.Join(strings.Fields(cmdText), " ")
	afterParen, ok := strings.CutPrefix(rest, " (")
	if !ok {
		return detail, false
	}
	summaryText, afterSummary, _, summaryClosed := markdownCodeSpanPrefix(afterParen)
	if !summaryClosed {
		return detail, false
	}
	if afterSummary != ")" {
		return detail, false
	}
	detail.summary = strings.Join(strings.Fields(summaryText), " ")
	if detail.command == "" {
		return detail, false
	}
	if detail.summary == "" {
		return detail, false
	}
	return detail, true
}

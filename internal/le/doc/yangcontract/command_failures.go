// Design: docs/architecture/api/commands.md -- declared failure contract validation
// Overview: command_surfaces.go -- primary, equivalent, wiki, and llms contract validators
// Related: command_render.go -- contract fixture rendering for declared failures
//
// command_failures.go holds the rendering and structural-validation helpers for
// declared command failures (both visible commands and the dedicated hidden
// commands section under Choice C-1(a)) across the wiki catalog, website HTML
// and Markdown mirrors, and llms.txt.
package docyangcontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
)

// Structural markers for declared-failure sections on the wiki and website
// command surfaces.
const (
	wikiHiddenCommandsHeading  = "## Hidden commands"
	siteHiddenCommandsHeading  = "## Hidden commands with declared failures"
	wikiFailuresHeading        = "**Failures:**"
	failureTableHeader         = "| Error | Why | Fix |"
	hiddenFailuresDataRelPath  = "data/hidden-command-failures.json"
	htmlClassFailures          = "cli-failures"
	htmlClassFailureWhy        = "cli-failure-why"
	htmlClassHiddenFailures    = "cli-hidden-failures"
	htmlClassEquivalentFailure = "cmd-failures"
	wikiHiddenCommandsLabel    = "<wiki hidden commands>"
	hiddenCommandsLabel        = "<hidden commands>"
	commandFailuresDimension   = "command failures"
	absentSectionExpected      = "absent"
	ownerLinePrefix            = "Owner: "
	markdownCellSep            = " | "
	hiddenShortHelpLabel       = "hidden command short help"
	wikiHiddenShortHelpLabel   = "wiki hidden command short help"
)

func decimalCountText(count int) string {
	var tb textbuf.Buffer
	return tb.Int(int64(count)).String()
}

func sectionsCountText(count int) string {
	var tb textbuf.Buffer
	return tb.Int(int64(count)).Str(" sections").String()
}

type renderedCommandFailureDetail struct {
	message string
	why     string
	fix     string
}

type renderedHiddenCommandDetail struct {
	path      string
	owner     string
	shortHelp string
	failures  []renderedCommandFailureDetail
}

func expectedHTMLFailureDetails(failures []command.CommandFailure) []renderedCommandFailureDetail {
	details := make([]renderedCommandFailureDetail, 0, len(failures))
	for _, failure := range failures {
		details = append(details, renderedCommandFailureDetail{
			message: normalizeRenderedHTMLText(failure.Message),
			why:     normalizeRenderedHTMLText(failure.Why),
			fix:     normalizeRenderedHTMLText(failure.Fix),
		})
	}
	return details
}

func expectedMarkdownFailureDetails(failures []command.CommandFailure) []renderedCommandFailureDetail {
	details := make([]renderedCommandFailureDetail, 0, len(failures))
	for _, failure := range failures {
		details = append(details, renderedCommandFailureDetail{
			message: strings.Join(strings.Fields(markdownInlineVisibleText(markdownLiteralProse(failure.Message))), " "),
			why:     strings.Join(strings.Fields(markdownInlineVisibleText(markdownLiteralProse(failure.Why))), " "),
			fix:     strings.Join(strings.Fields(normalizeMarkdownCodeSpan(failure.Fix)), " "),
		})
	}
	return details
}

func renderedFailureDetailValues(details []renderedCommandFailureDetail) []string {
	values := make([]string, 0, len(details))
	for _, detail := range details {
		var formatted textbuf.Buffer
		formatted.Str(detail.message)
		if detail.why != "" {
			formatted.Str(" [why: ").Str(detail.why).Byte(']')
		}
		formatted.Str(" (fix: ").Str(detail.fix).Byte(')')
		values = append(values, formatted.String())
	}
	return values
}

func expectedWikiFailureRows(failures []command.CommandFailure) []string {
	rows := make([]string, 0, len(failures))
	var rendered textbuf.Buffer
	for _, failure := range failures {
		rendered.Reset().Str("| ").
			Str(markdownLiteralProse(wikiTableProse(normalizeWikiDescription(failure.Message)))).Str(markdownCellSep).
			Str(markdownLiteralProse(wikiTableProse(normalizeWikiDescription(failure.Why)))).Str(markdownCellSep).
			Str(markdownCodeLiteral(commandMarkdownTableValue(wikiTableProse(normalizeWikiDescription(failure.Fix))))).
			Str(" |")
		rows = append(rows, rendered.String())
	}
	return rows
}

func wikiFailureRows(content string) []string {
	lines := activeMarkdownLines(content)
	for index, line := range lines {
		if line != failureTableHeader {
			continue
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

func validateWikiCommandFailures(
	surface, commandPath, detail string,
	failures []command.CommandFailure,
) []Issue {
	var issues []Issue
	headingCount := 0
	for _, line := range activeMarkdownLines(detail) {
		if line == wikiFailuresHeading {
			headingCount++
		}
	}
	expectedHeadings := 0
	if len(failures) != 0 {
		expectedHeadings = 1
	}
	if headingCount != expectedHeadings {
		issues = append(issues, generatedCommandSurfaceValueIssue(
			surface, commandPath, "wiki failures heading cardinality",
			decimalCountText(expectedHeadings), decimalCountText(headingCount),
		))
	}
	issues = append(issues, compareCommandNamedGroup(
		surface, commandPath, "wiki failure",
		expectedWikiFailureRows(failures),
		wikiFailureRows(detail),
	)...)
	return issues
}

func splitWikiHiddenSection(content string) (mainContent, hiddenSection string, headingCount int) {
	lines := scanMarkdownLines(content)
	headingAt := -1
	for index, line := range lines {
		if !line.active {
			continue
		}
		if line.headingLevel != 2 {
			continue
		}
		if line.text != wikiHiddenCommandsHeading {
			continue
		}
		headingAt = index
		headingCount++
	}
	if headingCount != 1 {
		return content, "", headingCount
	}
	mainEnd := headingAt
	if mainEnd > 0 && lines[mainEnd-1].active && strings.TrimSpace(lines[mainEnd-1].text) == "" {
		mainEnd--
	}
	return markdownLineRange(lines, 0, mainEnd) + "\n",
		markdownLineRange(lines, headingAt+1, len(lines)),
		headingCount
}

func normalizeHiddenFailures(hidden []clicatalog.HiddenFailureEntry) []clicatalog.HiddenFailureEntry {
	if len(hidden) == 0 {
		return nil
	}
	nonEmpty := make([]clicatalog.HiddenFailureEntry, 0, len(hidden))
	for index := range hidden {
		if len(hidden[index].Failures) == 0 {
			continue
		}
		nonEmpty = append(nonEmpty, hidden[index])
	}
	slices.SortFunc(nonEmpty, func(left, right clicatalog.HiddenFailureEntry) int {
		return strings.Compare(left.Path, right.Path)
	})
	return nonEmpty
}

func validateWikiHiddenCommandsSection(
	surface, hiddenSection string,
	headingCount int,
	hidden []clicatalog.HiddenFailureEntry,
) []Issue {
	expected := normalizeHiddenFailures(hidden)
	if len(expected) == 0 {
		if headingCount == 0 {
			return nil
		}
		return []Issue{generatedCommandSurfaceValueIssue(
			surface, wikiHiddenCommandsLabel, "wiki hidden commands section",
			absentSectionExpected, sectionsCountText(headingCount),
		)}
	}
	if headingCount != 1 {
		return []Issue{generatedCommandSurfaceValueIssue(
			surface, wikiHiddenCommandsLabel, "wiki hidden commands section",
			"1 section", sectionsCountText(headingCount),
		)}
	}

	var issues []Issue
	for _, line := range scanMarkdownLines(hiddenSection) {
		if line.active && line.headingLevel == 2 {
			issues = append(issues, generatedCommandExtraIssue(
				surface, wikiHiddenCommandsLabel, namedCommandDimension("trailing section", line.text),
			))
		}
	}

	expectedPaths := make([]string, 0, len(expected))
	for index := range expected {
		expectedPaths = append(expectedPaths, expected[index].Path)
	}
	issues = append(issues, compareCommandNamedGroup(
		surface, wikiHiddenCommandsLabel, "hidden command detail",
		expectedPaths, wikiCommandDetailPaths(hiddenSection),
	)...)

	for index := range expected {
		entry := &expected[index]
		detail, detailCount := wikiCommandDetail(hiddenSection, entry.Path)
		if detailCount != 1 {
			issues = append(issues, commandContainerCountIssue(
				surface, entry.Path, "wiki hidden command detail section", detailCount,
			))
			continue
		}
		wantOwner := ownerLinePrefix + markdownCodeLiteral(entry.Owner)
		if !wikiLineEquals(detail, wantOwner) {
			issues = append(issues, generatedCommandContractIssue(
				surface, entry.Path, "wiki hidden command owner",
			))
		}
		if entry.ShortHelp != "" {
			wantSummary := markdownLiteralProse(wikiTableProse(normalizeWikiDescription(entry.ShortHelp)))
			if !wikiLineEquals(detail, wantSummary) {
				issues = append(issues, generatedCommandContractIssue(
					surface, entry.Path, wikiHiddenShortHelpLabel,
				))
			}
		} else if extra := hiddenDetailExtraneousLeadLines(detail); len(extra) != 0 {
			issues = append(issues, generatedCommandSurfaceValueIssue(
				surface, entry.Path, wikiHiddenShortHelpLabel,
				"", strings.Join(extra, " "),
			))
		}
		issues = append(issues, validateWikiCommandFailures(
			surface, entry.Path, detail, entry.Failures,
		)...)
	}
	return issues
}

func writeHTMLFailureDefinitionList(out *textbuf.Buffer, failures []command.CommandFailure) {
	out.Str("<dl>")
	for _, failure := range failures {
		out.Str("<dt>").Str(html.EscapeString(failure.Message)).Str("</dt><dd>")
		if failure.Why != "" {
			out.Str(`<span class="`).Str(htmlClassFailureWhy).Str(`">`).
				Str(html.EscapeString(failure.Why)).Str("</span> ")
		}
		out.Str("fix: <code>").Str(html.EscapeString(failure.Fix)).Str("</code></dd>")
	}
	out.Str("</dl>")
}

func markdownFailureDetailList(failures []command.CommandFailure, renderCode func(string) string) string {
	values := make([]string, 0, len(failures))
	for _, failure := range failures {
		var item textbuf.Buffer
		item.Str(markdownLiteralProse(failure.Message))
		if failure.Why != "" {
			item.Str(": ").Str(markdownLiteralProse(failure.Why))
		}
		item.Str(" (fix: ").Str(renderCode(failure.Fix)).Byte(')')
		values = append(values, item.String())
	}
	return strings.Join(values, "; ")
}

func llmsFailureDetailList(failures []command.CommandFailure) string {
	values := make([]string, 0, len(failures))
	for _, failure := range failures {
		var item textbuf.Buffer
		item.Str(markdownCodeLiteral(failure.Message))
		if failure.Why != "" {
			item.Str(" (").Str(markdownCodeLiteral(failure.Why)).Byte(')')
		}
		item.Str(" -> fix ").Str(markdownCodeLiteral(failure.Fix))
		values = append(values, item.String())
	}
	return strings.Join(values, ", ")
}

func htmlFailureDefinitionList(
	document renderedHTMLDocument,
	dl *xhtml.Node,
) ([]renderedCommandFailureDetail, bool) {
	if !htmlVisibleSubtreeClosed(document, dl) {
		return nil, false
	}
	var details []renderedCommandFailureDetail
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
		var whyNodes []*xhtml.Node
		var codeNodes []*xhtml.Node
		htmlWalk(definition, func(node *xhtml.Node) {
			if node.Data == spanElement && htmlHasClass(node, htmlClassFailureWhy) {
				whyNodes = append(whyNodes, node)
			}
			if node.Data == codeElement {
				codeNodes = append(codeNodes, node)
			}
		})
		if len(whyNodes) > 1 {
			return nil, false
		}
		if len(codeNodes) != 1 {
			return nil, false
		}
		why := ""
		if len(whyNodes) == 1 {
			why = normalizeRenderedHTMLText(htmlText(whyNodes[0]))
		}
		details = append(details, renderedCommandFailureDetail{
			message: normalizeRenderedHTMLText(htmlText(term)),
			why:     why,
			fix:     normalizeRenderedHTMLText(htmlText(codeNodes[0])),
		})
	}
	return details, true
}

func htmlPrimaryFailureDetails(
	document renderedHTMLDocument,
	row *xhtml.Node,
) ([]renderedCommandFailureDetail, int, bool) {
	var cells []*xhtml.Node
	for child := row.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode && child.Data == "td" {
			cells = append(cells, child)
		}
	}
	if len(cells) != 4 {
		return nil, 0, false
	}
	var details []renderedCommandFailureDetail
	groups := 0
	valid := true
	htmlWalk(cells[2], func(node *xhtml.Node) {
		if node.Data != "div" {
			return
		}
		if !htmlHasClass(node, htmlClassFailures) {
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
		parsed, ok := htmlFailureDefinitionList(document, lists[0])
		if !ok {
			valid = false
			return
		}
		details = append(details, parsed...)
	})
	return details, groups, valid
}

func primaryMarkdownFailureDetails(row string) ([]renderedCommandFailureDetail, int, bool) {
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
	var details []renderedCommandFailureDetail
	groups := 0
	for _, segment := range segments {
		value, found := strings.CutPrefix(strings.TrimSpace(segment), "Failures: ")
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
			parsed, ok := parseMarkdownFailureItem(strings.TrimSpace(item))
			if !ok {
				return nil, groups, false
			}
			details = append(details, parsed)
		}
	}
	return details, groups, true
}

func parseMarkdownFailureItem(item string) (renderedCommandFailureDetail, bool) {
	var detail renderedCommandFailureDetail
	parts, valid := splitMarkdownOutsideCode(item, " (fix: ")
	if !valid {
		return detail, false
	}
	if len(parts) != 2 {
		return detail, false
	}
	if !strings.HasSuffix(parts[1], ")") {
		return detail, false
	}
	fixPart := strings.TrimSpace(strings.TrimSuffix(parts[1], ")"))
	fixRaw, fixOK := markdownCodeSpan(fixPart)
	if !fixOK {
		return detail, false
	}
	detail.fix = strings.Join(strings.Fields(decodeCommandMarkdownTableValue(fixRaw)), " ")

	headParts, headValid := splitMarkdownOutsideCode(parts[0], ": ")
	if !headValid {
		return detail, false
	}
	if len(headParts) == 0 {
		return detail, false
	}
	if len(headParts) > 2 {
		return detail, false
	}
	detail.message = strings.Join(strings.Fields(markdownInlineVisibleText(headParts[0])), " ")
	if len(headParts) == 2 {
		detail.why = strings.Join(strings.Fields(markdownInlineVisibleText(headParts[1])), " ")
	}
	if detail.message == "" {
		return detail, false
	}
	if detail.fix == "" {
		return detail, false
	}
	return detail, true
}

func htmlEquivalentFailureDetails(
	document renderedHTMLDocument,
	article *xhtml.Node,
) ([]renderedCommandFailureDetail, int, bool) {
	var details []renderedCommandFailureDetail
	groups := 0
	valid := true
	htmlWalk(article, func(node *xhtml.Node) {
		if node.Data != "table" {
			return
		}
		if !htmlHasClass(node, htmlClassEquivalentFailure) {
			return
		}
		groups++
		if !htmlVisibleSubtreeClosed(document, node) {
			valid = false
			return
		}
		parsed, ok := htmlFailureTableRows(document, node)
		if !ok {
			valid = false
			return
		}
		details = append(details, parsed...)
	})
	return details, groups, valid
}

func htmlFailureTableRows(
	document renderedHTMLDocument,
	table *xhtml.Node,
) ([]renderedCommandFailureDetail, bool) {
	var body *xhtml.Node
	htmlWalk(table, func(node *xhtml.Node) {
		if node.Data == "tbody" && body == nil {
			body = node
		}
	})
	if body == nil {
		return nil, false
	}
	var details []renderedCommandFailureDetail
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
			if cell.Type == xhtml.ElementNode && cell.Data == "td" {
				cells = append(cells, cell)
			}
		}
		if len(cells) != 3 {
			return nil, false
		}
		var codes []*xhtml.Node
		htmlWalk(cells[2], func(node *xhtml.Node) {
			if node.Data == codeElement {
				codes = append(codes, node)
			}
		})
		if len(codes) != 1 {
			return nil, false
		}
		details = append(details, renderedCommandFailureDetail{
			message: normalizeRenderedHTMLText(htmlText(cells[0])),
			why:     normalizeRenderedHTMLText(htmlText(cells[1])),
			fix:     normalizeRenderedHTMLText(htmlText(codes[0])),
		})
	}
	return details, len(details) > 0
}

func markdownFailureTableDetails(block string) ([]renderedCommandFailureDetail, bool) {
	lines := activeMarkdownLines(block)
	for index, line := range lines {
		if line != failureTableHeader {
			continue
		}
		if index+1 >= len(lines) {
			return nil, false
		}
		if !strings.HasPrefix(lines[index+1], "|") {
			return nil, false
		}
		var details []renderedCommandFailureDetail
		for _, row := range lines[index+2:] {
			if !strings.HasPrefix(row, "| ") {
				break
			}
			cells, valid := markdownTableCells(row)
			if !valid {
				return nil, false
			}
			if len(cells) != 3 {
				return nil, false
			}
			fixRaw, fixOK := markdownCodeSpan(strings.TrimSpace(cells[2]))
			if !fixOK {
				return nil, false
			}
			details = append(details, renderedCommandFailureDetail{
				message: strings.Join(strings.Fields(markdownInlineVisibleText(strings.TrimSpace(cells[0]))), " "),
				why:     strings.Join(strings.Fields(markdownInlineVisibleText(strings.TrimSpace(cells[1]))), " "),
				fix:     strings.Join(strings.Fields(decodeCommandMarkdownTableValue(fixRaw)), " "),
			})
		}
		return details, len(details) > 0
	}
	return nil, false
}

func validateEquivalentMarkdownFailures(
	path, rawContent string,
	cmd *publishedCommand,
) []Issue {
	expected := expectedMarkdownFailureDetails(cmd.Failures)
	expectedGroups := 0
	if len(expected) != 0 {
		expectedGroups = 1
	}
	block, groups := markdownHeadingContent(rawContent, "## Failures")
	if groups == 0 && expectedGroups == 0 {
		return nil
	}
	var actual []renderedCommandFailureDetail
	valid := true
	if groups == 1 {
		actual, valid = markdownFailureTableDetails(block)
	}
	return compareEquivalentDetailValues(
		path, cmd.Path, commandFailuresDimension,
		renderedFailureDetailValues(expected),
		renderedFailureDetailValues(actual),
		expectedGroups, groups, valid,
	)
}

func parseLLMSFailures(value string) []string {
	entries, valid := splitMarkdownOutsideCode(value, ", ")
	if !valid {
		return []string{""}
	}
	parsed := make([]string, 0, len(entries))
	for _, entry := range entries {
		detail, ok := parseLLMSFailureEntry(strings.TrimSpace(entry))
		if !ok {
			parsed = append(parsed, "")
			continue
		}
		parsed = append(parsed, renderedFailureDetailValues([]renderedCommandFailureDetail{detail})[0])
	}
	return parsed
}

func parseLLMSFailureEntry(entry string) (renderedCommandFailureDetail, bool) {
	var detail renderedCommandFailureDetail
	message, rest, _, closed := markdownCodeSpanPrefix(entry)
	if !closed {
		return detail, false
	}
	detail.message = strings.Join(strings.Fields(message), " ")
	if afterParen, ok := strings.CutPrefix(rest, " ("); ok {
		whyText, afterWhy, _, whyClosed := markdownCodeSpanPrefix(afterParen)
		if !whyClosed {
			return detail, false
		}
		var afterClose string
		afterClose, ok = strings.CutPrefix(afterWhy, ")")
		if !ok {
			return detail, false
		}
		detail.why = strings.Join(strings.Fields(whyText), " ")
		rest = afterClose
	}
	fixPart, hasArrow := strings.CutPrefix(rest, " -> fix ")
	if !hasArrow {
		return detail, false
	}
	fix, fixOK := markdownCodeSpan(fixPart)
	if !fixOK {
		return detail, false
	}
	detail.fix = strings.Join(strings.Fields(fix), " ")
	if detail.message == "" {
		return detail, false
	}
	if detail.fix == "" {
		return detail, false
	}
	return detail, true
}

func renderPrimaryHiddenFailuresHTML(hidden []clicatalog.HiddenFailureEntry) string {
	nonEmpty := normalizeHiddenFailures(hidden)
	if len(nonEmpty) == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Str(`<section class="`).Str(htmlClassHiddenFailures).Str(`" aria-labelledby="cli-hidden-failures-title">`).Byte('\n')
	out.Str("<details>\n")
	out.Str(`<summary id="cli-hidden-failures-title">Hidden commands with declared failures <span>`).
		Int(int64(len(nonEmpty))).Str("</span></summary>\n")
	out.Str("<p>Hidden commands are omitted from operator command listings and tab completion. ").
		Str("Those that declare operational failure modes are documented here.</p>\n")
	out.Str("<table><thead><tr><th>Command</th><th>Owner</th><th>Description</th>").
		Str("<th>Failures</th></tr></thead><tbody>\n")
	for index := range nonEmpty {
		entry := &nonEmpty[index]
		out.Str("<tr><td><code>").Str(html.EscapeString(entry.Path)).Str("</code></td><td><code>").
			Str(html.EscapeString(entry.Owner)).Str("</code></td><td>").
			Str(strings.ReplaceAll(html.EscapeString(entry.ShortHelp), "\n", "<br>")).Str("</td><td>")
		writeHTMLFailureDefinitionList(&out, entry.Failures)
		out.Str("</td></tr>\n")
	}
	out.Str("</tbody></table>\n</details>\n</section>\n")
	return out.String()
}

func renderPrimaryHiddenFailuresMarkdown(hidden []clicatalog.HiddenFailureEntry) string {
	nonEmpty := normalizeHiddenFailures(hidden)
	if len(nonEmpty) == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Byte('\n').Str(siteHiddenCommandsHeading).Str("\n\n")
	out.Str("Hidden commands are omitted from operator command listings and tab completion. ").
		Str("Those that declare operational failure modes are documented here.\n")
	for index := range nonEmpty {
		entry := &nonEmpty[index]
		out.Str("\n### ").Str(markdownCodeLiteral(entry.Path)).Str("\n\n")
		if entry.ShortHelp != "" {
			out.Str(markdownLiteralProse(entry.ShortHelp)).Str("\n\n")
		}
		out.Str(ownerLinePrefix).Str(markdownCodeLiteral(entry.Owner)).Str("\n\n")
		out.Str(failureTableHeader).Str("\n| --- | --- | --- |\n")
		for _, failure := range entry.Failures {
			out.Str("| ").Str(markdownLiteralProse(failure.Message)).Str(markdownCellSep).
				Str(markdownLiteralProse(failure.Why)).Str(markdownCellSep).
				Str(markdownTableCodeLiteral(failure.Fix)).Str(" |\n")
		}
	}
	return out.String()
}

func appendPrimaryHiddenFailuresToRenderedSurfaces(
	root string,
	hidden []clicatalog.HiddenFailureEntry,
) error {
	nonEmpty := normalizeHiddenFailures(hidden)
	if len(nonEmpty) == 0 {
		return nil
	}
	htmlPath := filepath.Join(root, "reference", "cli", "index.html")
	htmlRaw, err := os.ReadFile(htmlPath) //nolint:gosec // temporary fixture generated in this call
	if err != nil {
		return fmt.Errorf("read rendered primary HTML for hidden failures: %w", err)
	}
	htmlContent := string(htmlRaw)
	hiddenHTML := renderPrimaryHiddenFailuresHTML(nonEmpty)
	if strings.Contains(htmlContent, "</body>") {
		htmlContent = strings.Replace(htmlContent, "</body>", hiddenHTML+"</body>", 1)
	} else {
		htmlContent += hiddenHTML
	}
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0o600); err != nil {
		return fmt.Errorf("write rendered primary HTML hidden failures: %w", err)
	}

	mdPath := filepath.Join(root, "reference", "cli", "index.md")
	mdRaw, err := os.ReadFile(mdPath) //nolint:gosec // temporary fixture generated in this call
	if err != nil {
		return fmt.Errorf("read rendered primary Markdown for hidden failures: %w", err)
	}
	mdContent := string(mdRaw) + renderPrimaryHiddenFailuresMarkdown(nonEmpty)
	if err := os.WriteFile(mdPath, []byte(mdContent), 0o600); err != nil {
		return fmt.Errorf("write rendered primary Markdown hidden failures: %w", err)
	}
	return nil
}

func validatePrimaryHTMLHiddenFailures(
	path string,
	document renderedHTMLDocument,
	hidden []clicatalog.HiddenFailureEntry,
) []Issue {
	expected := normalizeHiddenFailures(hidden)
	var sections []*xhtml.Node
	htmlWalk(document.root, func(node *xhtml.Node) {
		if node.Data == "section" && htmlHasClass(node, htmlClassHiddenFailures) {
			sections = append(sections, node)
		}
	})
	if len(expected) == 0 {
		if len(sections) == 0 {
			return nil
		}
		return []Issue{generatedCommandSurfaceValueIssue(
			path, hiddenCommandsLabel, "primary CLI HTML hidden commands section",
			absentSectionExpected, sectionsCountText(len(sections)),
		)}
	}
	if len(sections) != 1 {
		return []Issue{generatedCommandSurfaceValueIssue(
			path, hiddenCommandsLabel, "primary CLI HTML hidden commands section",
			"1 section", sectionsCountText(len(sections)),
		)}
	}
	actual, ok := parsePrimaryHTMLHiddenSection(document, sections[0])
	if !ok {
		return []Issue{malformedCommandContainerIssue(
			path, hiddenCommandsLabel, "primary CLI HTML hidden commands section",
		)}
	}
	return compareRenderedHiddenCommandDetails(path, expected, actual, true)
}

func parsePrimaryHTMLHiddenSection(
	document renderedHTMLDocument,
	section *xhtml.Node,
) ([]renderedHiddenCommandDetail, bool) {
	if !htmlVisibleSubtreeClosed(document, section) {
		return nil, false
	}
	var detailsNode, tbody *xhtml.Node
	htmlWalk(section, func(node *xhtml.Node) {
		if node.Data == "details" && detailsNode == nil {
			detailsNode = node
		}
		if node.Data == "tbody" && tbody == nil {
			tbody = node
		}
	})
	if detailsNode == nil {
		return nil, false
	}
	if tbody == nil {
		return nil, false
	}
	var rows []renderedHiddenCommandDetail
	for row := tbody.FirstChild; row != nil; row = row.NextSibling {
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
			if cell.Type == xhtml.ElementNode && cell.Data == "td" {
				cells = append(cells, cell)
			}
		}
		if len(cells) != 4 {
			return nil, false
		}
		pathVal, pathOK := singleCodeText(cells[0])
		if !pathOK {
			return nil, false
		}
		ownerVal, ownerOK := singleCodeText(cells[1])
		if !ownerOK {
			return nil, false
		}
		var dl *xhtml.Node
		htmlWalk(cells[3], func(node *xhtml.Node) {
			if node.Data == "dl" && dl == nil {
				dl = node
			}
		})
		if dl == nil {
			return nil, false
		}
		failures, failuresOK := htmlFailureDefinitionList(document, dl)
		if !failuresOK {
			return nil, false
		}
		rows = append(rows, renderedHiddenCommandDetail{
			path:      pathVal,
			owner:     ownerVal,
			shortHelp: normalizeRenderedHTMLText(htmlText(cells[2])),
			failures:  failures,
		})
	}
	return rows, true
}

func singleCodeText(cell *xhtml.Node) (string, bool) {
	var codes []*xhtml.Node
	htmlWalk(cell, func(node *xhtml.Node) {
		if node.Data == codeElement {
			codes = append(codes, node)
		}
	})
	if len(codes) != 1 {
		return "", false
	}
	return normalizeRenderedHTMLText(htmlText(codes[0])), true
}

func validatePrimaryMarkdownHiddenFailures(
	path, content string,
	hidden []clicatalog.HiddenFailureEntry,
) []Issue {
	expected := normalizeHiddenFailures(hidden)
	block, count := markdownHeadingContent(content, siteHiddenCommandsHeading)
	if len(expected) == 0 {
		if count == 0 {
			return nil
		}
		return []Issue{generatedCommandSurfaceValueIssue(
			path, hiddenCommandsLabel, "primary CLI Markdown hidden commands section",
			absentSectionExpected, sectionsCountText(count),
		)}
	}
	if count != 1 {
		return []Issue{generatedCommandSurfaceValueIssue(
			path, hiddenCommandsLabel, "primary CLI Markdown hidden commands section",
			"1 section", sectionsCountText(count),
		)}
	}
	var issues []Issue
	expectedPaths := make([]string, 0, len(expected))
	for index := range expected {
		expectedPaths = append(expectedPaths, expected[index].Path)
	}
	issues = append(issues, compareCommandNamedGroup(
		path, hiddenCommandsLabel, "hidden command detail",
		expectedPaths, wikiCommandDetailPaths(block),
	)...)
	for index := range expected {
		entry := &expected[index]
		detail, detailCount := wikiCommandDetail(block, entry.Path)
		if detailCount != 1 {
			issues = append(issues, commandContainerCountIssue(
				path, entry.Path, "primary CLI Markdown hidden command detail", detailCount,
			))
			continue
		}
		wantOwner := ownerLinePrefix + markdownCodeLiteral(entry.Owner)
		if !wikiLineEquals(detail, wantOwner) {
			issues = append(issues, generatedCommandContractIssue(
				path, entry.Path, "hidden command owner",
			))
		}
		if entry.ShortHelp != "" {
			wantSummary := strings.Join(strings.Fields(markdownInlineVisibleText(markdownLiteralProse(entry.ShortHelp))), " ")
			if !wikiDetailHasVisibleLine(detail, wantSummary) {
				issues = append(issues, generatedCommandContractIssue(
					path, entry.Path, hiddenShortHelpLabel,
				))
			}
		} else if extra := hiddenDetailExtraneousLeadLines(detail); len(extra) != 0 {
			issues = append(issues, generatedCommandSurfaceValueIssue(
				path, entry.Path, hiddenShortHelpLabel,
				"", strings.Join(extra, " "),
			))
		}
		actualFailures, ok := markdownFailureTableDetails(detail)
		expectedFailures := expectedMarkdownFailureDetails(entry.Failures)
		issues = append(issues, compareEquivalentDetailValues(
			path, entry.Path, "hidden command failures",
			renderedFailureDetailValues(expectedFailures),
			renderedFailureDetailValues(actualFailures),
			1, 1, ok,
		)...)
	}
	return issues
}

func wikiDetailHasVisibleLine(detail, want string) bool {
	for _, line := range activeMarkdownLines(detail) {
		if strings.Join(strings.Fields(markdownInlineVisibleText(line)), " ") == want {
			return true
		}
	}
	return false
}

// hiddenDetailExtraneousLeadLines returns non-blank lines in a hidden command
// detail block appearing before the failures heading or table that are not the
// Owner line. When expected ShortHelp is empty, any such line is extraneous
// summary prose.
func hiddenDetailExtraneousLeadLines(detail string) []string {
	var extra []string
	for _, line := range scanMarkdownLines(detail) {
		trimmed := strings.TrimSpace(line.text)
		if trimmed == "" {
			continue
		}
		if line.active {
			if line.text == wikiFailuresHeading {
				break
			}
			if line.text == failureTableHeader {
				break
			}
			if strings.HasPrefix(line.text, ownerLinePrefix) {
				continue
			}
		}
		extra = append(extra, trimmed)
	}
	return extra
}

func compareRenderedHiddenCommandDetails(
	path string,
	expected []clicatalog.HiddenFailureEntry,
	actual []renderedHiddenCommandDetail,
	isHTML bool,
) []Issue {
	expectedPaths := make([]string, 0, len(expected))
	for index := range expected {
		expectedPaths = append(expectedPaths, expected[index].Path)
	}
	actualPaths := make([]string, 0, len(actual))
	byPath := make(map[string]renderedHiddenCommandDetail, len(actual))
	for index := range actual {
		actualPaths = append(actualPaths, actual[index].path)
		byPath[actual[index].path] = actual[index]
	}
	issues := compareCommandNamedGroup(
		path, hiddenCommandsLabel, "hidden command row", expectedPaths, actualPaths,
	)
	for index := range expected {
		entry := &expected[index]
		got, found := byPath[entry.Path]
		if !found {
			continue
		}
		wantOwner := normalizeRenderedHTMLText(entry.Owner)
		if got.owner != wantOwner {
			issues = append(issues, generatedCommandSurfaceValueIssue(
				path, entry.Path, "hidden command owner", wantOwner, got.owner,
			))
		}
		wantHelp := normalizeRenderedHTMLText(entry.ShortHelp)
		if got.shortHelp != wantHelp {
			issues = append(issues, generatedCommandSurfaceValueIssue(
				path, entry.Path, hiddenShortHelpLabel, wantHelp, got.shortHelp,
			))
		}
		var expectedFailures []renderedCommandFailureDetail
		if isHTML {
			expectedFailures = expectedHTMLFailureDetails(entry.Failures)
		} else {
			expectedFailures = expectedMarkdownFailureDetails(entry.Failures)
		}
		issues = append(issues, compareEquivalentDetailValues(
			path, entry.Path, "hidden command failures",
			renderedFailureDetailValues(expectedFailures),
			renderedFailureDetailValues(got.failures),
			1, 1, true,
		)...)
	}
	return issues
}

func compareWebsiteHiddenCommandFailures(
	root, path string,
	hidden []clicatalog.HiddenFailureEntry,
) []Issue {
	expected := normalizeHiddenFailures(hidden)
	raw, err := os.ReadFile(path) //nolint:gosec // generated sibling checkout artifact
	if errors.Is(err, os.ErrNotExist) {
		if len(expected) == 0 {
			return nil
		}
		return []Issue{{
			File:    commandSurfacePath(root, path),
			Message: "the published website hidden-command failures catalog is missing",
			Detail:  "run `./le site build` to publish data/hidden-command-failures.json",
		}}
	}
	if err != nil {
		return []Issue{commandSurfaceReadIssue(commandSurfacePath(root, path), err)}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var published []clicatalog.HiddenFailureEntry
	if err := decoder.Decode(&published); err != nil {
		return []Issue{{
			File:    commandSurfacePath(root, path),
			Message: "could not parse the published website hidden-command failures catalog",
			Detail:  err.Error(),
		}}
	}
	if expected == nil {
		expected = []clicatalog.HiddenFailureEntry{}
	}
	publishedNormalized := normalizeHiddenFailures(published)
	if publishedNormalized == nil {
		publishedNormalized = []clicatalog.HiddenFailureEntry{}
	}
	wantJSON, err := json.Marshal(expected)
	if err != nil {
		return []Issue{{
			File:    commandSurfacePath(root, path),
			Message: "could not encode the live hidden-command failures catalog",
			Detail:  err.Error(),
		}}
	}
	gotJSON, err := json.Marshal(publishedNormalized)
	if err != nil {
		return []Issue{{
			File:    commandSurfacePath(root, path),
			Message: "could not encode the published website hidden-command failures catalog",
			Detail:  err.Error(),
		}}
	}
	if bytes.Equal(wantJSON, gotJSON) {
		return nil
	}
	return []Issue{{
		File:    commandSurfacePath(root, path),
		Message: "the published website hidden-command failures catalog and the live registries disagree",
		Detail:  "run `./le site build`; hidden commands with declared failures must match data/hidden-command-failures.json",
	}}
}

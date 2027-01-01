// Design: docs/architecture/core-design.md -- published command surfaces come from the live catalog
//
// command_render.go renders the command-contract fragments docvalid validates.
// It deliberately lives beside the validators so generation and validation
// share the same typed catalog in-process.
package docyangcontract

import (
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// renderCommandSurfaces writes the contract FIXTURE the drift check compares a
// published page against. It is unexported, and stays that way.
//
// What it emits is a bare doctype and one command card, not a publishable
// page: internal/le/site publishes the real pages from its own producers, and
// this package renders the fixture into a temporary tree to compare them
// against. It was reachable from outside as RenderCommandSurfaces until
// 2026-08-29, and commit 9f45348a7 used that route to publish the fixture over
// 396 pages of about 10KB each.
var renderCommandSurfaces = renderNativeCommandSurfaces

// CommandCatalog answers `ze help command '|' json` from the daemon binary named,
// run in dir, and refuses an answer that does not parse as the catalog.
// The caller's context owns the command and its process group until it is joined.
//
// It is exported for the site build, which publishes the catalog and every page
// derived from it. The site compiles the daemon once, from the checkout with
// every feature tag feature-gates.txt names, and reads both the catalog and the
// configuration tree from that one binary. This checker runs the same command
// built from the same tags, so a page can only disagree with the registries
// between one build and the next.
func CommandCatalog(ctx context.Context, dir, binary string) ([]byte, error) {
	raw, _, err := runCommandCatalog(ctx, dir, binary)
	return raw, err
}

func renderNativeCommandSurfaces(root string, commands []publishedCommand) error {
	slugs := make(map[string]string, len(commands))
	for index := range commands {
		command := &commands[index]
		slug := commandSurfaceSlug(command.Path)
		if slug == "" {
			return fmt.Errorf("command surface slug is empty for %q", command.Path)
		}
		if previous, exists := slugs[slug]; exists {
			return fmt.Errorf(
				"command surface slug %q collides for %q and %q",
				slug, previous, command.Path,
			)
		}
		slugs[slug] = command.Path
	}

	files := map[string][]byte{
		"reference/cli/index.html":                 renderPrimaryCommandHTML(commands),
		"reference/cli/index.md":                   renderPrimaryCommandMarkdown(commands),
		"reference/command-equivalents/index.html": renderEquivalentIndexHTML(commands),
		"reference/command-equivalents/index.md":   renderEquivalentIndexMarkdown(commands),
		llmsSurfaceName:                            renderCommandLLMS(commands),
	}
	for index := range commands {
		command := &commands[index]
		slug := commandSurfaceSlug(command.Path)
		files[filepath.Join("reference", "command-equivalents", slug, "index.html")] = renderEquivalentHTML(command)
		files[filepath.Join("reference", "command-equivalents", slug, "index.md")] = renderEquivalentMarkdown(command)
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return fmt.Errorf("create command surface directory %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return fmt.Errorf("write command surface %s: %w", path, err)
		}
	}
	return nil
}

func renderPrimaryCommandHTML(commands []publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("<!doctype html><html><body>\n<section class=\"cli-pipe-guide\"><table><tbody>\n")
	rows := primaryOperatorMetadata(commands)
	names := make([]string, 0, len(rows))
	for name := range rows {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		row := rows[name]
		out.Str("<tr><td><code>").Str(html.EscapeString(name)).
			Str("</code></td><td>").Str(html.EscapeString(row.class)).
			Str("</td><td>").Str(html.EscapeString(strings.Join(row.available, ", "))).
			Str("</td><td>").Str(html.EscapeString(row.description)).
			Str("</td></tr>\n")
	}
	out.Str("</tbody></table></section>\n<table><tbody>\n")
	for index := range commands {
		command := &commands[index]
		fmt.Fprintf(
			&out,
			"<tr id=\"cmd-%s\"><td><code>%s</code></td><td>%s</td><td>%s",
			commandSurfaceSlug(command.Path),
			html.EscapeString(command.typed()),
			html.EscapeString(command.Mode),
			html.EscapeString(command.ShortHelp),
		)
		if usage := command.additionalUsage(); usage != "" {
			out.Str("<br><code>").Str(html.EscapeString(usage)).Str("</code>")
		}
		if len(command.Failures) != 0 {
			out.Str(`<div class="`).Str(htmlClassFailures).Str(`"><strong>Failures</strong>`)
			writeHTMLFailureDefinitionList(&out, command.Failures)
			out.Str("</div>")
		}
		if len(command.Examples) != 0 {
			out.Str(`<div class="`).Str(htmlClassExamples).Str(`"><strong>Examples</strong>`)
			writeHTMLExampleDefinitionList(&out, command.Examples)
			out.Str("</div>")
		}
		out.Str("</td><td>")
		if command.AnswerShape != "" {
			fmt.Fprintf(&out, "<span>Answer shape</span><code>%s</code>", html.EscapeString(command.AnswerShape))
		}
		if len(command.AddressFields) != 0 {
			fmt.Fprintf(&out, "<span>Address fields</span><code>%s</code>", html.EscapeString(strings.Join(command.AddressFields, " · ")))
		}
		writePrimaryOperatorGroups(&out, command)
		if len(command.Pipes()) != 0 {
			out.Str("<strong>Command pipes</strong><div class=\"cli-pipe-chips\">")
			for _, pipe := range command.Pipes() {
				fmt.Fprintf(&out, "<code>%s</code>", html.EscapeString(commandPipeDisplayName(pipe)))
			}
			out.Str("</div><dl>")
			for _, pipe := range command.Pipes() {
				fmt.Fprintf(&out, "<dt><code>%s</code></dt><dd>%s</dd>", html.EscapeString(commandPipeDisplayName(pipe)), html.EscapeString(pipe.Description))
			}
			out.Str("</dl>")
		}
		if len(command.Aliases()) != 0 {
			out.Str("<strong>Aliases</strong><dl>")
			for _, alias := range command.Aliases() {
				fmt.Fprintf(&out, "<dt><code>%s</code></dt><dd>%s <code>%s</code></dd>", html.EscapeString(alias.Name), html.EscapeString(alias.Description), html.EscapeString(alias.Expansion))
			}
			out.Str("</dl>")
		}
		out.Str("</td></tr>\n")
	}
	out.Str("</tbody></table>\n</body></html>\n")
	return []byte(out.String())
}

func writePrimaryOperatorGroups(out *textbuf.Buffer, command *publishedCommand) {
	for _, group := range []struct{ availability, label string }{
		{availabilityAlways, alwaysLabel}, {availabilityWithRows, withRowsLabel}, {availabilityWhenStreaming, whileStreamingLabel}, {availabilityLocalOnly, localOnlyLabel},
	} {
		names := commandOperatorNames(command, group.availability)
		if len(names) != 0 {
			fmt.Fprintf(out, "<span>%s</span><code>%s</code>", group.label, html.EscapeString(strings.Join(names, " · ")))
		}
	}
}

func renderPrimaryCommandMarkdown(commands []publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("# CLI command catalog\n\n| Command | Mode | Description | Contract |\n|---|---|---|---|\n")
	for index := range commands {
		command := &commands[index]
		metadata := make([]string, 0, 8)
		if command.AnswerShape != "" {
			metadata = append(metadata,
				"Answer shape: "+markdownTableCodeLiteral(command.AnswerShape))
		}
		if len(command.AddressFields) != 0 {
			metadata = append(metadata,
				"Address fields: "+markdownTableCodeList(command.AddressFields))
		}
		for _, group := range []struct{ availability, label string }{{availabilityAlways, alwaysLabel}, {availabilityWithRows, withRowsLabel}, {availabilityWhenStreaming, whileStreamingLabel}, {availabilityLocalOnly, localOnlyLabel}} {
			if names := commandOperatorNames(command, group.availability); len(names) != 0 {
				metadata = append(metadata,
					group.label+": "+markdownTableCodeList(names))
			}
		}
		if len(command.Pipes()) != 0 {
			metadata = append(metadata, "Command: "+commandMarkdownTableValue(markdownFilterDetailList(command)))
		}
		if len(command.Aliases()) != 0 {
			metadata = append(metadata, "Aliases: "+commandMarkdownTableValue(markdownAliasDetailList(command)))
		}
		out.Str("| ")
		out.Str(markdownTableCodeLiteral(command.typed()))
		out.Str(" | ")
		out.Str(commandMarkdownValue(command.Mode))
		out.Str(" | ")
		out.Str(markdownLiteralProse(command.ShortHelp))
		if usage := command.additionalUsage(); usage != "" {
			out.Str("<br>").Str(markdownTableCodeLiteral(usage))
		}
		if len(command.Failures) != 0 {
			out.Str("<br>Failures: ").Str(markdownFailureDetailList(command.Failures, markdownTableCodeLiteral))
		}
		if len(command.Examples) != 0 {
			out.Str("<br>Examples: ").Str(markdownExampleDetailList(command.Examples, markdownTableCodeLiteral))
		}
		out.Str(" | ")
		out.Str(strings.Join(metadata, "<br>"))
		out.Str(" |\n")
	}
	return []byte(out.String())
}

func renderEquivalentIndexHTML(commands []publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("<!doctype html><html><body><table><tbody>\n")
	for index := range commands {
		command := &commands[index]
		slug := commandSurfaceSlug(command.Path)
		out.Str(`<tr id="cmd-eq-`).Str(slug).Str(`"><td><a href="`).Str(slug).Str(`/"><code>`)
		out.Str(html.EscapeString(command.typed())).Str("</code></a></td></tr>\n")
	}
	out.Str("</tbody></table></body></html>\n")
	return []byte(out.String())
}

func renderEquivalentIndexMarkdown(commands []publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("# Command Equivalents\n\n").Str(fullCatalogHeading).Str("\n\n")
	for index := range commands {
		command := &commands[index]
		out.Str("- [").Str(markdownCodeLiteral(command.typed())).Str("](").Str(commandSurfaceSlug(command.Path)).Str("/)\n")
	}
	return []byte(out.String())
}

// renderEquivalentHTML writes the Ze card of one detail page as the site's
// equivalentZeCard writes it (internal/le/site/equivalentdetail.go): the same
// element, classes, summary, row order and sections. This package holds no
// vendor map, so the card is open, as the site opens it for a command no vendor
// command is mapped to. The mode and the task support level are the
// catalog's bare words and not the site's labels for them.
func renderEquivalentHTML(command *publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("<!doctype html><html><body>\n").
		Str(`<details class="cmd-detail-card cmd-detail-ze" open>`).
		Str("<summary>Ze command usage, arguments and output</summary>\n").
		Str(`<dl class="cmd-meta">`).Byte('\n')
	if command.Usage != "" {
		writeEquivalentRow(&out, "Usage", "<code>"+html.EscapeString(command.Usage)+"</code>")
	}
	writeEquivalentRow(&out, "Registry path", "<code>"+html.EscapeString(command.Path)+"</code>")
	writeEquivalentRow(&out, "Mode", html.EscapeString(valueOr(command.Mode, "not listed")))
	writeEquivalentRow(&out, "Wire method",
		"<code>"+html.EscapeString(valueOr(command.WireMethod, "not listed"))+"</code>")
	writeEquivalentRow(&out, "Backends", codeListOr(command.Backend, "any backend"))
	writeEquivalentRow(&out, "Task support", html.EscapeString(valueOr(command.TaskSupport,
		"optional: the MCP call is synchronous, which is the default")))
	writeEquivalentRow(&out, "Subcommands",
		codeListOr(command.Subcommands, "none: this command takes no subcommand"))
	writeEquivalentPipeRows(&out, command)
	if command.AnswerShape != "" {
		writeEquivalentRow(&out, "Answer shape", html.EscapeString(command.AnswerShape))
	}
	if len(command.AddressFields) != 0 {
		writeEquivalentRow(&out, "Address fields",
			html.EscapeString(strings.Join(command.AddressFields, ", ")))
	}
	if len(command.ColumnOrders) != 0 {
		shapes := make([]string, 0, len(command.ColumnOrders))
		for _, order := range command.ColumnOrders {
			shapes = append(shapes, strings.Join(order, ", "))
		}
		writeEquivalentRow(&out, "Column order", html.EscapeString(strings.Join(shapes, "; ")))
	}
	out.Str("</dl>\n")
	if command.Description != "" {
		out.Str("<h3>Description</h3><p>").
			Str(strings.ReplaceAll(html.EscapeString(command.Description), "\n", "<br>")).
			Str("</p>\n")
	}
	out.Str("<h3>Arguments</h3>\n")
	writeEquivalentArguments(&out, command.Args)
	if len(command.Failures) != 0 {
		out.Str("\n<h3>Failures</h3>\n<table class=\"").Str(htmlClassEquivalentFailure).
			Str("\"><thead><tr><th>Error</th><th>Why</th><th>Fix</th></tr></thead><tbody>\n")
		for _, failure := range command.Failures {
			out.Str("<tr><td>").Str(html.EscapeString(failure.Message)).Str("</td><td>").
				Str(html.EscapeString(failure.Why)).Str("</td><td><code>").
				Str(html.EscapeString(failure.Fix)).Str("</code></td></tr>\n")
		}
		out.Str("</tbody></table>")
	}
	if len(command.Examples) != 0 {
		out.Str("\n<h3>Examples</h3>\n<table class=\"").Str(htmlClassEquivalentExample).
			Str("\"><thead><tr><th>Command</th><th>Summary</th></tr></thead><tbody>\n")
		for _, example := range command.Examples {
			out.Str("<tr><td><code>").Str(html.EscapeString(example.Command)).Str("</code></td><td>").
				Str(html.EscapeString(example.Summary)).Str("</td></tr>\n")
		}
		out.Str("</tbody></table>")
	}
	out.Str("\n</details>\n</body></html>\n")
	return []byte(out.String())
}

// writeEquivalentPipeRows writes the pipe rows of one Ze card: the operators by
// availability, or the bare term when the command reaches no pipe layer, then
// the command's own pipes, its aliases and its protocol pipes.
func writeEquivalentPipeRows(out *textbuf.Buffer, command *publishedCommand) {
	for _, group := range []struct{ availability, label string }{
		{availabilityAlways, pipesAlwaysLabel},
		{availabilityWithRows, equivalentAvailabilityLabel(availabilityWithRows, command.AnswerShape != "")},
		{availabilityWhenStreaming, pipesWhileStreamingLabel},
		{availabilityLocalOnly, pipesLocalOnlyLabel},
	} {
		if names := commandOperatorNames(command, group.availability); len(names) != 0 {
			writeEquivalentRow(out, group.label, html.EscapeString(strings.Join(names, ", ")))
		}
	}
	if commandReachesNoPipeLayer(command) && len(command.ProviderPipes()) == 0 {
		writeEquivalentRow(out, pipesNoneLabel, "none: this command reaches no pipe layer")
	}
	if len(command.Pipes()) != 0 {
		values := make([]string, 0, len(command.Pipes()))
		for _, pipe := range command.Pipes() {
			values = append(values, "<code>"+html.EscapeString(commandPipeDisplayName(pipe))+"</code>: "+html.EscapeString(pipe.Description))
		}
		writeEquivalentRow(out, "Command pipes", strings.Join(values, "<br>"))
	}
	if len(command.Aliases()) != 0 {
		values := make([]string, 0, len(command.Aliases()))
		for _, alias := range command.Aliases() {
			values = append(values, "<code>"+html.EscapeString(alias.Name)+"</code>: "+html.EscapeString(alias.Description)+" (<code>"+html.EscapeString(alias.Expansion)+"</code>)")
		}
		writeEquivalentRow(out, "Pipe aliases", strings.Join(values, "<br>"))
	}
	if len(command.ProviderPipes()) != 0 {
		values := make([]string, 0, len(command.ProviderPipes()))
		for _, pipe := range command.ProviderPipes() {
			values = append(values, "<code>"+html.EscapeString(commandPipeDisplayName(pipe.publishedCommandPipe))+"</code> (protocol <code>"+html.EscapeString(pipe.Protocol)+"</code>): "+html.EscapeString(pipe.Description))
		}
		writeEquivalentRow(out, "Protocol pipes", strings.Join(values, "<br>"))
	}
}

// writeEquivalentArguments writes the argument table of one Ze card.
func writeEquivalentArguments(out *textbuf.Buffer, arguments []publishedCommandArg) {
	if len(arguments) == 0 {
		out.Str("<p>No command-specific arguments listed.</p>")
		return
	}
	out.Str(`<table class="cmd-args"><thead><tr><th>Name</th><th>Type</th>`).
		Str("<th>Required</th><th>Values</th><th>Summary</th><th>Description</th></tr></thead><tbody>\n")
	for index := range arguments {
		argument := &arguments[index]
		required := "no"
		if argument.Mandatory {
			required = affirmativeCell
		}
		out.Str("<tr><td><code>").Str(html.EscapeString(argument.Name)).Str("</code></td><td>").
			Str(html.EscapeString(argument.Type)).Str("</td><td>").Str(required).
			Str("</td><td>").Str(codeListOr(argument.Values, "any value of this type")).
			Str("</td><td>").Str(html.EscapeString(argument.ShortHelp)).
			Str("</td><td>").Str(html.EscapeString(argument.Description)).Str("</td></tr>\n")
	}
	out.Str("</tbody></table>")
}

// writeEquivalentRow writes one term and its HTML value into the definition
// list of a Ze card.
func writeEquivalentRow(out *textbuf.Buffer, term, value string) {
	out.Str("<div><dt>").Str(term).Str("</dt><dd>").Str(value).Str("</dd></div>\n")
}

// valueOr answers value, or the words that state its absence.
func valueOr(value, absent string) string {
	if value == "" {
		return absent
	}
	return value
}

// codeListOr answers values as HTML code spans, or the words that state their
// absence.
func codeListOr(values []string, absent string) string {
	if len(values) == 0 {
		return absent
	}
	spans := make([]string, 0, len(values))
	for _, value := range values {
		spans = append(spans, "<code>"+html.EscapeString(value)+"</code>")
	}
	return strings.Join(spans, " ")
}

func isCommonMarkASCIIPunctuation(value byte) bool {
	return value >= '!' && value <= '/' ||
		value >= ':' && value <= '@' ||
		value >= '[' && value <= '`' ||
		value >= '{' && value <= '~'
}

func markdownCodeLiteral(value string) string {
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
	return delimiter + padding + value + padding + delimiter
}

func markdownTableCodeLiteral(value string) string {
	return markdownCodeLiteral(commandMarkdownTableValue(value))
}

func markdownTableCodeList(values []string) string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = markdownTableCodeLiteral(value)
	}
	return strings.Join(quoted, ", ")
}

func markdownLiteralProse(value string) string {
	value = strings.NewReplacer(
		"\r\n", " ",
		"\r", " ",
		"\n", " ",
	).Replace(value)
	var escaped textbuf.Buffer
	escaped.Grow(len(value))
	for index := range len(value) {
		character := value[index]
		if character == '\\' {
			escaped.Str(`\\`)
			continue
		}
		if isCommonMarkASCIIPunctuation(character) {
			escaped.Byte('\\')
		}
		escaped.Byte(character)
	}
	return escaped.String()
}

func renderEquivalentMarkdown(command *publishedCommand) []byte {
	var out textbuf.Buffer
	fmt.Fprintf(&out, "# %s\n\n## Ze command\n\n- Registry path: %s\n",
		markdownCodeLiteral(command.typed()), markdownCodeLiteral(command.Path))
	if command.AnswerShape != "" {
		fmt.Fprintf(&out, "- Answer shape: %s\n", commandMarkdownValue(command.AnswerShape))
	}
	if len(command.AddressFields) != 0 {
		fmt.Fprintf(&out, "- Address fields: %s\n", strings.Join(command.AddressFields, ", "))
	}
	for _, group := range []struct{ availability, label string }{
		{availabilityAlways, pipesAlwaysLabel},
		{availabilityWithRows, equivalentAvailabilityLabel(availabilityWithRows, command.AnswerShape != "")},
		{availabilityWhenStreaming, pipesWhileStreamingLabel},
		{availabilityLocalOnly, pipesLocalOnlyLabel},
	} {
		if names := commandOperatorNames(command, group.availability); len(names) != 0 {
			fmt.Fprintf(&out, "- %s: %s\n", group.label, strings.Join(names, ", "))
		}
	}
	if len(command.Pipes()) == 0 {
		out.Str("- Command pipes: none\n")
	} else {
		fmt.Fprintf(&out, "- Command pipes: %s\n", markdownFilterDetailList(command))
	}
	if len(command.Aliases()) == 0 {
		out.Str("- Pipe aliases: none\n")
	} else {
		fmt.Fprintf(&out, "- Pipe aliases: %s\n", markdownAliasDetailList(command))
	}
	if len(command.Failures) != 0 {
		out.Str("\n## Failures\n\n").Str(failureTableHeader).Str("\n| --- | --- | --- |\n")
		for _, failure := range command.Failures {
			out.Str("| ").Str(markdownLiteralProse(failure.Message)).Str(" | ").
				Str(markdownLiteralProse(failure.Why)).Str(" | ").
				Str(markdownTableCodeLiteral(failure.Fix)).Str(" |\n")
		}
	}
	if len(command.Examples) != 0 {
		out.Str("\n## Examples\n\n").Str(exampleTableHeader).Str("\n| --- | --- |\n")
		for _, example := range command.Examples {
			out.Str("| ").Str(markdownTableCodeLiteral(example.Command)).Str(" | ").
				Str(markdownLiteralProse(example.Summary)).Str(" |\n")
		}
	}
	out.Str("\n## Mapping intents\n")
	return []byte(out.String())
}

// markdownFilterDetailList writes a command's own pipes as the detail mirror
// and the primary mirror both list them: the name as a code span, its
// description after a colon, one semicolon between entries.
func markdownFilterDetailList(command *publishedCommand) string {
	values := make([]string, 0, len(command.Pipes()))
	for _, pipe := range command.Pipes() {
		value := markdownCodeLiteral(commandPipeDisplayName(pipe))
		if pipe.Description != "" {
			value += ": " + markdownLiteralProse(pipe.Description)
		}
		values = append(values, value)
	}
	return strings.Join(values, "; ")
}

// markdownAliasDetailList writes a command's pipe aliases the way both
// mirrors list them: the name, its description, and the expansion in
// parentheses, one semicolon between entries.
func markdownAliasDetailList(command *publishedCommand) string {
	values := make([]string, 0, len(command.Aliases()))
	for _, alias := range command.Aliases() {
		value := markdownCodeLiteral(alias.Name)
		if alias.Description != "" {
			value += ": " + markdownLiteralProse(alias.Description)
		}
		if alias.Expansion != "" {
			value += " (" + markdownCodeLiteral(alias.Expansion) + ")"
		}
		values = append(values, value)
	}
	return strings.Join(values, "; ")
}

// A protocol can add a pipe with the same name as another protocol's pipe.
func llmsProviderPipes(command *publishedCommand) []string {
	pipes := command.ProviderPipes()
	values := make([]string, 0, len(pipes))
	for _, pipe := range pipes {
		values = append(values, pipe.Protocol+":"+markdownCodeLiteral(pipe.Name))
	}
	return values
}

func renderCommandLLMS(commands []publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("# Ze\n\n## CLI command surface\n\n")
	for index := range commands {
		command := &commands[index]
		meta := []string{command.Mode}
		if command.WireMethod != "" {
			meta = append(meta, "wire "+command.WireMethod)
		}
		pipeGroups := make([]string, 0, 4)
		for _, availability := range []string{availabilityAlways, availabilityWithRows, availabilityWhenStreaming, availabilityLocalOnly} {
			if names := commandOperatorNames(command, availability); len(names) != 0 {
				pipeGroups = append(pipeGroups, availability+": "+strings.Join(names, " "))
			}
		}
		if len(pipeGroups) != 0 {
			meta = append(meta, "pipes "+strings.Join(pipeGroups, ", "))
		}
		if command.AnswerShape != "" {
			meta = append(meta, "shape "+command.AnswerShape)
		}
		if len(command.AddressFields) != 0 {
			meta = append(meta, "address-fields "+strings.Join(command.AddressFields, " "))
		}
		if len(command.Pipes()) != 0 {
			names := make([]string, 0, len(command.Pipes()))
			for _, pipe := range command.Pipes() {
				names = append(names, markdownCodeLiteral(pipe.Name))
			}
			meta = append(meta, "filters "+strings.Join(names, " "))
		}
		if len(command.Aliases()) != 0 {
			values := make([]string, 0, len(command.Aliases()))
			for _, alias := range command.Aliases() {
				values = append(values,
					markdownCodeLiteral(alias.Name)+"="+markdownCodeLiteral(alias.Expansion))
			}
			meta = append(meta, "aliases "+strings.Join(values, ", "))
		}
		if providers := llmsProviderPipes(command); len(providers) != 0 {
			meta = append(meta, "protocol-pipes "+strings.Join(providers, " "))
		}
		if len(command.Args) != 0 {
			values := make([]string, 0, len(command.Args))
			for _, arg := range command.Args {
				values = append(values, arg.Name+":"+arg.Type)
			}
			meta = append(meta, "args "+strings.Join(values, ", "))
		}
		if command.Usage != "" {
			meta = append(meta, "usage "+markdownCodeLiteral(command.Usage))
		}
		if len(command.Failures) != 0 {
			meta = append(meta, "failures "+llmsFailureDetailList(command.Failures))
		}
		if len(command.Examples) != 0 {
			meta = append(meta, "examples "+llmsExampleDetailList(command.Examples))
		}
		fmt.Fprintf(&out, "- %s (%s): %s\n", markdownCodeLiteral(command.Path), strings.Join(meta, "; "), markdownLiteralProse(command.ShortHelp))
	}
	return []byte(out.String())
}

func commandPipeDisplayName(pipe publishedCommandPipe) string {
	switch len(pipe.Keys) {
	case 0:
		if pipe.TakesArg {
			return pipe.Name + " <value>"
		}
		return pipe.Name
	case 1:
		return pipe.Name + " " + pipe.Keys[0] + " <value>"
	default:
		return pipe.Name + " <" + strings.Join(pipe.Keys, "|") + "> <value>"
	}
}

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
// What it emits is a bare doctype and one definition list, not a publishable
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

func renderEquivalentHTML(command *publishedCommand) []byte {
	var out textbuf.Buffer
	out.Str("<!doctype html><html><body>\n<article class=\"cmd-detail-card cmd-detail-ze\">\n<dl>")
	fmt.Fprintf(&out, "<div><dt>Registry path</dt><dd><code>%s</code></dd></div>", html.EscapeString(command.Path))
	if command.AnswerShape != "" {
		fmt.Fprintf(&out, "<div><dt>Answer shape</dt><dd>%s</dd></div>", html.EscapeString(command.AnswerShape))
	}
	if len(command.AddressFields) != 0 {
		fmt.Fprintf(&out, "<div><dt>Address fields</dt><dd>%s</dd></div>", html.EscapeString(strings.Join(command.AddressFields, ", ")))
	}
	for _, group := range []struct{ availability, label string }{
		{availabilityAlways, pipesAlwaysLabel},
		{availabilityWithRows, equivalentAvailabilityLabel(availabilityWithRows, command.AnswerShape != "")},
		{availabilityWhenStreaming, pipesWhileStreamingLabel},
		{availabilityLocalOnly, pipesLocalOnlyLabel},
	} {
		if names := commandOperatorNames(command, group.availability); len(names) != 0 {
			fmt.Fprintf(&out, "<div><dt>%s</dt><dd>%s</dd></div>", group.label, html.EscapeString(strings.Join(names, ", ")))
		}
	}
	if len(command.Pipes()) != 0 {
		values := make([]string, 0, len(command.Pipes()))
		for _, pipe := range command.Pipes() {
			values = append(values, "<code>"+html.EscapeString(commandPipeDisplayName(pipe))+"</code>: "+html.EscapeString(pipe.Description))
		}
		fmt.Fprintf(&out, "<div><dt>Command pipes</dt><dd>%s</dd></div>", strings.Join(values, "<br>"))
	}
	if len(command.Aliases()) != 0 {
		values := make([]string, 0, len(command.Aliases()))
		for _, alias := range command.Aliases() {
			values = append(values, "<code>"+html.EscapeString(alias.Name)+"</code>: "+html.EscapeString(alias.Description)+" (<code>"+html.EscapeString(alias.Expansion)+"</code>)")
		}
		fmt.Fprintf(&out, "<div><dt>Pipe aliases</dt><dd>%s</dd></div>", strings.Join(values, "<br>"))
	}
	out.Str("\n</dl>")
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
	out.Str("\n</article>\n</body></html>\n")
	return []byte(out.String())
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

// Design: website/AI.md -- the CLI reference is one published page of the live catalog
// Detail: catalog.go reads and groups the catalog; shell.go wraps this body.
// Related: equivalents.go publishes the same commands as a vendor map.
package site

import (
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docyangcontract "github.com/ze-software/ze/internal/le/doc/yangcontract"
)

// The CLI reference is registered from here, so a build discovers it through
// the registry rather than through a call the build states by name.
func init() {
	registerProducer(Producer{Name: "cli-reference", Render: renderCLIReference})
}

// The published route of the CLI reference, and the relative path back to the
// site root from it.
const (
	cliReferenceDest = "reference/cli/" + pageIndexFile
	cliReferenceRoot = "../../"
)

// renderCLIReference publishes reference/cli/index.html and its mirror.
func renderCLIReference(paths Paths) ([]string, error) {
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		return nil, err
	}
	hiddenFailures, err := loadHiddenCommandFailures(paths.Output)
	if err != nil {
		return nil, err
	}
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	snapshot, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	groups := groupCommands(commands)

	shell := pageShell{
		Title:       "CLI Reference - Ze",
		Description: cliReferenceDescription,
		Root:        cliReferenceRoot,
		Path:        cliReferenceDest,
		Sidebar:     pageSidebar(cliReferenceRoot, cliReferenceDest, links),
	}
	lookup := &factLookup{snapshot: snapshot}
	page := shell.render(cliReferenceBody(commands, groups, lookup, hiddenFailures...))
	mirror := cliReferenceMirror(commands, groups, lookup, hiddenFailures...)
	if err := lookup.failure(); err != nil {
		return nil, err
	}
	if err := writePublishedPage(paths.Output, cliReferenceDest, page, mirror); err != nil {
		return nil, err
	}
	return []string{"/" + strings.TrimSuffix(cliReferenceDest, pageIndexFile)}, nil
}

// cliReferenceDescription is the meta description and the social description.
//
// It states no count. A link preview is read without the page's script, so a
// number here would be the one copy of it that site.js can never refresh, and
// the counts are in the page itself, marked, where it can.
const cliReferenceDescription = "Every ze command, generated live from the binary's own " +
	"command registry, grouped by verb, with the pipe operators each one accepts."

// cliReferenceBody renders the page between <main> and </main>.
func cliReferenceBody(
	commands []catalogCommand,
	groups []commandGroup,
	lookup *factLookup,
	hidden ...hiddenCommandFailure,
) string {
	var body textbuf.Buffer
	body.Reset().Str("\n            <section aria-labelledby=\"cli-title\" class=\"md-content reveal cat-operate\">\n")
	body.Str(pageHero("CLI Reference", cliReferenceLead(lookup), "Reference", ` id="cli-title"`, heroClasses))
	body.Byte('\n')
	body.Str(`<div class="cli-reference-layout">`).Byte('\n')
	writeCommandNavigation(&body, groups, lookup)
	body.Str(`<div class="cli-reference-content">`).Byte('\n')
	writeCommandControls(&body, groups)
	body.Str(renderOperatorGuide(commands))
	for index := range groups {
		writeCommandGroup(&body, &groups[index], lookup)
	}
	body.Str(`<div id="cli-empty" class="catalog-empty" hidden><h2>No matching commands</h2>`).
		Str(`<p>Try another term or command group.</p><button type="button" data-reset-cli>Reset filters</button></div>`).Byte('\n')
	writeHiddenCommandFailuresHTML(&body, hidden)
	body.Str("</div></div>\n")
	body.Str("            </section>\n")
	return body.String()
}

// writeCommandNavigation keeps every group reachable independently of search
// and JavaScript, using the same stable ids as the command disclosures. Each
// group's count is the facts snapshot's, inside its marker.
func writeCommandNavigation(out *textbuf.Buffer, groups []commandGroup, lookup *factLookup) {
	out.Str(`<aside class="cli-group-nav"><details open><summary>Command groups</summary>`).
		Str(`<nav aria-label="Command groups">`).Byte('\n')
	for index := range groups {
		group := &groups[index]
		out.Str(`<a href="#cli-group-`).Str(commandSlug(group.Label)).Str(`">`).
			Str(html.EscapeString(group.Label)).Str(` <span>`).
			Str(lookup.marked(cliGroupKey(group.Label))).Str("</span></a>\n")
	}
	out.Str("</nav></details></aside>\n")
}

// cliGroupKey answers the snapshot key of one command group's count, keyed by
// the slug its disclosure id carries.
func cliGroupKey(label string) string {
	return "cli_group_commands." + commandSlug(label)
}

// writeCommandControls declares the existing search and progressive catalog
// controls together. The script reveals them only once they are wired.
func writeCommandControls(out *textbuf.Buffer, groups []commandGroup) {
	out.Str(`<div class="cli-toolbar" hidden><div class="cli-search-wrap">`).Byte('\n')
	out.Str(`<label for="cli-search">Find a command</label>`).
		Str(`<input id="cli-search" type="search" autocomplete="off" `).
		Str(`placeholder="Search commands, arguments or pipe operators…" aria-label="Filter commands" />`).Byte('\n')
	out.Str(`<div id="cli-suggestions" class="cli-suggestions" hidden></div></div>`).Byte('\n')
	out.Str(`<div class="cli-group-filter"><label for="cli-group-filter">Command group</label>`).
		Str(`<select id="cli-group-filter"><option value="all">All groups</option>`).Byte('\n')
	for index := range groups {
		group := &groups[index]
		out.Str(`<option value="cli-group-`).Str(commandSlug(group.Label)).Str(`">`).
			Str(html.EscapeString(group.Label)).Str("</option>\n")
	}
	out.Str(`</select></div><div class="cli-directory-actions">`).
		Str(`<button type="button" data-reset-cli>Reset filters</button>`).
		Str(`<button type="button" data-cli-expand="all">Expand groups</button>`).
		Str(`<button type="button" data-cli-expand="none">Collapse groups</button></div>`).Byte('\n')
	out.Str(`<p id="cli-filter-status" class="search-status" aria-live="polite"></p>`).Byte('\n')
	out.Str(`<div data-column-selector data-column-selector-target=".cli-group table" `).
		Str(`data-column-selector-columns="Command,Mode,Description,Pipes" `).
		Str(`data-column-selector-actions="true" data-column-selector-label="Show command columns"></div>`).Byte('\n')
	out.Str("</div>\n")
}

// cliReferenceLead is the hero paragraph. It is markup rather than plain text,
// because it names the catalog file as a link and the command a reader can run.
//
// The two counts are the facts snapshot's, marked, rather than a count of the
// catalog in hand: the snapshot counts the same catalog once, and every other
// page that names the command count shows that value.
func cliReferenceLead(lookup *factLookup) string {
	return lookup.marked("cli_commands") + " commands across " + lookup.marked("cli_groups") +
		" groups, generated straight from <code>ze help command '|' json</code> -- the same live " +
		"command registry the binary itself uses, including the pipe operators available to each " +
		`command. Full machine-readable list: <a href="` + cliReferenceRoot + catalogFile + `">` +
		catalogFile + "</a>."
}

// guideOperator is one row of the shared operator table: the facts that belong
// to the operator rather than to a command that accepts it.
type guideOperator struct {
	name, class, description string
	availability             []string
	// overridable marks an operator a command may run under its own name.
	overridable bool
	// fromGeneric is set once a generic entry stated the row's class and
	// description. Until then they are an override's, which describe one
	// command's operation rather than the operator.
	fromGeneric bool
}

// guideDescription answers the operator's description as the table states it.
//
// The sentence that says a command may replace the operator is declared once,
// beside the documentation drift check that reads this table
// (docyangcontract.OperatorGuideDescription), so the two cannot disagree.
func (row *guideOperator) guideDescription() string {
	return docyangcontract.OperatorGuideDescription(row.description, row.overridable)
}

// collectGuideOperators gathers each operator once, with the union of the
// availabilities the commands state for it.
//
// The catalog arrives sorted by command path, so the first command that names
// an operator decides its position, and the order is the same on every build.
// The class, the description and whether a command may replace it come from a
// generic entry: an override's description is its command's, the RIB's
// `count` counting routes.
func collectGuideOperators(commands []catalogCommand) []*guideOperator {
	rows := make(map[string]*guideOperator, 24)
	var order []*guideOperator
	for index := range commands {
		for _, operator := range commands[index].Operators() {
			row := rows[operator.Name]
			if row == nil {
				row = &guideOperator{name: operator.Name}
				rows[operator.Name] = row
				order = append(order, row)
			}
			if !row.fromGeneric {
				row.class, row.description = operator.Class, operator.Description
				row.overridable = operator.Overridable
				row.fromGeneric = operator.Source == pipeSourceGeneric
			}
			row.availability = appendOnce(row.availability, operator.Available)
			if operator.LocalOnly {
				row.availability = appendOnce(row.availability, availabilityLocalOnly)
			}
		}
	}
	return order
}

// renderOperatorGuide renders the shared table of pipe operators.
//
// The operators are collected across every command, because an operator's class
// and description are properties of the operator rather than of the command that
// accepts it. The availability column is the union, so `save` reads "Always,
// Local process only" once instead of contradicting itself between rows.
func renderOperatorGuide(commands []catalogCommand) string {
	order := collectGuideOperators(commands)
	if len(order) == 0 {
		return ""
	}
	var guide textbuf.Buffer
	guide.Reset().Str(`<section class="cli-pipe-guide" aria-labelledby="cli-pipe-guide-title">`).Byte('\n')
	guide.Str(`<div class="cli-pipe-guide-head">`).Byte('\n')
	guide.Str(`<span class="tag">Pipes</span>`).Byte('\n')
	guide.Str(`<div><h2 id="cli-pipe-guide-title">Pipe operators</h2>`).Byte('\n')
	guide.Str("<p>Each command row names the operators it accepts after <code>|</code>. ").
		Str("Availability comes from the live command registry: operators may require row data, ").
		Str("a streaming answer, or expansion by the operator's local process.</p></div>\n")
	guide.Str("</div>\n<details>\n")
	guide.Str("<summary>Operator reference <span>").Int(int64(len(order))).Str("</span></summary>\n")
	guide.Str("<table><thead><tr><th>Operator</th><th>Class</th><th>Available</th>").
		Str("<th>Description</th></tr></thead><tbody>\n")
	for _, row := range order {
		guide.Str("<tr><td><code>").Str(html.EscapeString(row.name)).Str("</code></td><td>").
			Str(html.EscapeString(operatorClassLabel(row.class))).Str("</td><td>").
			Str(html.EscapeString(availabilityList(row.availability))).Str("</td><td>").
			Str(html.EscapeString(row.guideDescription())).Str("</td></tr>\n")
	}
	guide.Str("</tbody></table>\n</details>\n</section>\n")
	return guide.String()
}

// operatorClassLabel answers the reader's word for one operator class, or the
// raw value when the catalog states a class this site has no word for.
func operatorClassLabel(class string) string {
	if label, known := operatorClassLabels[class]; known {
		return label
	}
	return class
}

// availabilityList answers one operator's availabilities as a reader's phrase,
// in availabilityOrder rather than in the order the commands happened to state.
func availabilityList(values []string) string {
	labels := make([]string, 0, len(values))
	for _, availability := range availabilityOrder {
		if slices.Contains(values, availability) {
			labels = append(labels, availabilityLabels[availability])
		}
	}
	return strings.Join(labels, ", ")
}

// appendOnce adds a value to a set held as a slice, which keeps the insertion
// order a map would lose. The sets here hold at most four values.
func appendOnce(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

// writeCommandGroup writes one open <details> holding one table of commands. Its
// count is the facts snapshot's, inside its marker.
func writeCommandGroup(out *textbuf.Buffer, group *commandGroup, lookup *factLookup) {
	out.Str(`<details class="cli-group" id="cli-group-`).Str(commandSlug(group.Label)).Str(`" open>`).Byte('\n')
	out.Str("<summary>").Str(html.EscapeString(group.Label)).
		Str(` <span class="cli-group-count">`).Str(lookup.marked(cliGroupKey(group.Label))).Str("</span></summary>\n")
	out.Str("<table><thead><tr><th>Command</th><th>Mode</th><th>Description</th>").
		Str("<th>Pipes</th></tr></thead><tbody>\n")
	for _, command := range group.Commands {
		writeCommandRow(out, command)
	}
	out.Str("</tbody></table></details>\n")
}

// writeCommandRow writes one command as one table row.
//
// The first cell carries the command as an operator types it (Typed) and nothing
// else. The row's id is derived from the registry path. The description cell adds
// the whole usage line when it states more than the first cell does.
func writeCommandRow(out *textbuf.Buffer, command *catalogCommand) {
	out.Str(`<tr id="cmd-`).Str(commandSlug(command.Path)).Str(`"><td><code>`).
		Str(html.EscapeString(command.Typed())).Str("</code></td>")
	out.Str(`<td><span class="cli-mode cli-mode-`).Str(html.EscapeString(command.Mode)).Str(`">`).
		Str(html.EscapeString(commandModeLabel(command.Mode))).Str("</span></td><td>")
	out.Str(strings.ReplaceAll(html.EscapeString(command.ShortHelp), "\n", "<br>"))
	if command.Usage != "" && command.Usage != command.Typed() {
		out.Str("<br><code>").Str(html.EscapeString(command.Usage)).Str("</code>")
	}
	writeCommandFacts(out, command)
	out.Str("</td><td>")
	writeCommandPipeCell(out, command)
	out.Str("</td></tr>\n")
}

// writeCommandFacts writes what the command model states beside the invocation
// form: the arguments an operator supplies, the backends that implement the
// command, its MCP task level, and the subcommands it leads to.
//
// A fact the catalog does not state is left out rather than written as absent.
// This cell is repeated for each of the catalog's commands, and "not declared"
// four times over says nothing a reader scanning the table needs; the detail
// page states the absences, one command at a time.
func hasCommandFacts(command *catalogCommand) bool {
	if len(command.Args) != 0 {
		return true
	}
	if len(command.Backend) != 0 {
		return true
	}
	if command.TaskSupport != "" {
		return true
	}
	if len(command.Subcommands) != 0 {
		return true
	}
	if len(command.Failures) != 0 {
		return true
	}
	return len(command.Examples) != 0
}

func writeCommandFacts(out *textbuf.Buffer, command *catalogCommand) {
	if !hasCommandFacts(command) {
		return
	}
	out.Str(`<details class="cli-command-facts"><summary>Arguments and execution</summary><div>`)
	if len(command.Args) != 0 {
		out.Str("<p><span>Arguments</span>").
			Str(strings.Join(argumentLines(command), "<br>")).Str("</p>")
	}
	if len(command.Backend) != 0 {
		out.Str("<p><span>Backends</span>").Str(codeSpanList(command.Backend)).Str("</p>")
	}
	if command.TaskSupport != "" {
		out.Str("<p><span>Task support</span>").
			Str(html.EscapeString(commandTaskSupportLabel(command.TaskSupport))).Str("</p>")
	}
	if len(command.Subcommands) != 0 {
		out.Str("<p><span>Subcommands</span>").Str(codeSpanList(command.Subcommands)).Str("</p>")
	}
	if len(command.Failures) != 0 {
		out.Str(`<div class="cli-failures"><strong>Failures</strong>`)
		writeFailureDefinitionListHTML(out, command.Failures)
		out.Str("</div>")
	}
	if len(command.Examples) != 0 {
		out.Str(`<div class="cli-examples"><strong>Examples</strong>`)
		writeExampleDefinitionListHTML(out, command.Examples)
		out.Str("</div>")
	}
	out.Str("</div></details>")
}

// writeExampleDefinitionListHTML writes each declared example as a
// definition-list pair carrying the invocation in a code span and its summary.
func writeExampleDefinitionListHTML(out *textbuf.Buffer, examples []catalogExample) {
	out.Str("<dl>")
	for _, example := range examples {
		out.Str("<dt><code>").Str(html.EscapeString(example.Command)).Str("</code></dt><dd>").
			Str(html.EscapeString(example.Summary)).Str("</dd>")
	}
	out.Str("</dl>")
}

// writeFailureDefinitionListHTML writes each declared failure mode as a
// definition-list pair carrying the operator-visible message, optional why
// explanation, and fix command in a code span.
func writeFailureDefinitionListHTML(out *textbuf.Buffer, failures []commandFailure) {
	out.Str("<dl>")
	for _, failure := range failures {
		out.Str("<dt>").Str(html.EscapeString(failure.Message)).Str("</dt><dd>")
		if failure.Why != "" {
			out.Str(`<span class="cli-failure-why">`).Str(html.EscapeString(failure.Why)).Str("</span> ")
		}
		out.Str("fix: <code>").Str(html.EscapeString(failure.Fix)).Str("</code></dd>")
	}
	out.Str("</dl>")
}

// writeHiddenCommandFailuresHTML appends the collapsible section documenting
// hidden commands that declare failures. Nothing is written when no hidden
// command declares failures.
func writeHiddenCommandFailuresHTML(out *textbuf.Buffer, hidden []hiddenCommandFailure) {
	nonEmpty := nonEmptyHiddenFailures(hidden)
	if len(nonEmpty) == 0 {
		return
	}
	out.Str(`<section class="cli-hidden-failures" aria-labelledby="cli-hidden-failures-title">`).Byte('\n')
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
		writeFailureDefinitionListHTML(out, entry.Failures)
		out.Str("</td></tr>\n")
	}
	out.Str("</tbody></table>\n</details>\n</section>\n")
}

// nonEmptyHiddenFailures returns the hidden entries that carry at least one
// declared failure, sorted by command path without mutating the caller's slice.
func nonEmptyHiddenFailures(hidden []hiddenCommandFailure) []hiddenCommandFailure {
	if len(hidden) == 0 {
		return nil
	}
	nonEmpty := make([]hiddenCommandFailure, 0, len(hidden))
	for index := range hidden {
		if len(hidden[index].Failures) == 0 {
			continue
		}
		nonEmpty = append(nonEmpty, hidden[index])
	}
	slices.SortFunc(nonEmpty, func(left, right hiddenCommandFailure) int {
		return strings.Compare(left.Path, right.Path)
	})
	return nonEmpty
}

// argumentLines writes one line for each argument: its name, its type, whether
// the command needs it, the closed set its type states, and the two texts the
// leaf declares, the summary first and the explanation after it.
func argumentLines(command *catalogCommand) []string {
	lines := make([]string, 0, len(command.Args))
	for _, argument := range command.Args {
		values := argumentValuesAny
		if len(argument.Values) != 0 {
			values = "one of " + codeSpanList(argument.Values)
		}
		lines = append(lines, "<code>"+html.EscapeString(argument.Name)+"</code> "+
			html.EscapeString(argument.Type)+", required: "+argumentRequiredLabel(argument)+
			", "+values+argumentTextsHTML(argument))
	}
	return lines
}

// argumentTextsHTML writes the texts an argument declares after its facts:
// the summary as a sentence and the explanation after it. An undeclared text
// writes nothing, and neither is derived from the other.
func argumentTextsHTML(argument catalogArg) string {
	var out textbuf.Buffer
	if argument.ShortHelp != "" {
		out.Str(": ").Str(html.EscapeString(argument.ShortHelp))
	}
	if argument.Description != "" {
		out.Str(" <span class=\"cmd-arg-help\">").Str(html.EscapeString(argument.Description)).Str("</span>")
	}
	return out.String()
}

// codeSpanList writes several values as the code spans a reader scans.
func codeSpanList(values []string) string {
	spans := make([]string, 0, len(values))
	for _, value := range values {
		spans = append(spans, "<code>"+html.EscapeString(value)+"</code>")
	}
	return strings.Join(spans, " ")
}

// writeCommandPipeCell writes the Pipes cell: a summary a reader can scan
// closed, and the detail behind it.
func writeCommandPipeCell(out *textbuf.Buffer, command *catalogCommand) {
	grouped := operatorsByAvailability(command)
	if len(grouped) == 0 && len(command.Pipes()) == 0 && len(command.Aliases()) == 0 &&
		len(command.ProviderPipes()) == 0 && command.AnswerShape == "" && len(command.AddressFields) == 0 &&
		len(command.ColumnOrders) == 0 {
		out.Str(`<span class="cli-pipe-none">None</span>`)
		return
	}
	out.Str(`<details class="cli-pipes"><summary>`).
		Str(html.EscapeString(commandPipeSummary(command))).Str(`</summary><div class="cli-pipe-detail">`)
	if command.AnswerShape != "" {
		out.Str("<p><span>Answer shape</span><code>").
			Str(html.EscapeString(command.AnswerShape)).Str("</code></p>")
	}
	if len(command.AddressFields) != 0 {
		out.Str("<p><span>Address fields</span><code>").
			Str(html.EscapeString(strings.Join(command.AddressFields, " · "))).Str("</code></p>")
	}
	if len(command.ColumnOrders) != 0 {
		out.Str("<p><span>Column order</span><code>").
			Str(html.EscapeString(columnOrdersLine(command))).Str("</code></p>")
	}
	if len(command.Pipes()) != 0 {
		out.Str(`<strong>Command pipes</strong><div class="cli-pipe-chips">`)
		for _, pipe := range command.Pipes() {
			out.Str(`<code title="`).Str(html.EscapeString(pipe.Description)).Str(`">`).
				Str(html.EscapeString(pipeDisplayName(pipe))).Str("</code>")
		}
		out.Str("</div>")
		out.Str(`<details class="cli-pipe-descriptions"><summary>Command pipe descriptions</summary><dl>`)
		for _, pipe := range command.Pipes() {
			out.Str("<dt><code>").Str(html.EscapeString(pipeDisplayName(pipe))).Str("</code></dt><dd>").
				Str(html.EscapeString(pipe.Description)).Str("</dd>")
		}
		out.Str("</dl></details>")
	}
	if len(command.Aliases()) != 0 {
		out.Str("<strong>Aliases</strong><dl>")
		for _, alias := range command.Aliases() {
			out.Str("<dt><code>").Str(html.EscapeString(alias.Name)).Str("</code></dt><dd>").
				Str(html.EscapeString(alias.Description)).Str(" <code>").
				Str(html.EscapeString(alias.Expansion)).Str("</code></dd>")
		}
		out.Str("</dl>")
	}
	if len(command.ProviderPipes()) != 0 {
		out.Str("<strong>Protocol pipes</strong><dl>")
		for _, pipe := range command.ProviderPipes() {
			out.Str("<dt><code>").Str(html.EscapeString(pipeDisplayName(pipe.catalogPipe))).
				Str("</code> (protocol <code>").Str(html.EscapeString(pipe.Protocol)).Str("</code>)</dt><dd>").
				Str(html.EscapeString(pipe.Description)).Str("</dd>")
		}
		out.Str("</dl>")
	}
	for _, availability := range availabilityOrder {
		names := grouped[availability]
		if len(names) == 0 {
			continue
		}
		out.Str("<p><span>").Str(html.EscapeString(availabilityLabels[availability])).Str("</span><code>").
			Str(html.EscapeString(strings.Join(names, " · "))).Str("</code></p>")
	}
	out.Str("</div></details>")
}

// commandPipeSummary is the one line a reader sees with the pipe detail closed.
func commandPipeSummary(command *catalogCommand) string {
	var parts []string
	if count := len(command.Pipes()); count != 0 {
		parts = append(parts, plural(count, "command pipe"))
	}
	if count := len(command.Aliases()); count != 0 {
		// "alias" is the one irregular plural on this page, so it is spelled
		// out rather than made to fit the regular rule plural states.
		word := " aliases"
		if count == 1 {
			word = " alias"
		}
		parts = append(parts, strconv.Itoa(count)+word)
	}
	if count := len(command.ProviderPipes()); count != 0 {
		parts = append(parts, plural(count, "protocol pipe"))
	}
	if count := len(command.Operators()); count != 0 {
		parts = append(parts, plural(count, "operator"))
	}
	if command.AnswerShape != "" {
		parts = append(parts, "answer: "+command.AnswerShape)
	}
	if count := len(command.AddressFields); count != 0 {
		parts = append(parts, plural(count, "address field"))
	}
	if count := len(command.ColumnOrders); count != 0 {
		parts = append(parts, plural(count, "column order"))
	}
	if len(parts) == 0 {
		return nothingDeclared
	}
	return strings.Join(parts, " · ")
}

// cliReferenceMirror renders the page's index.md sibling.
//
// It is written from the same groups the HTML uses, so the two cannot disagree
// about how the commands are organized.
func cliReferenceMirror(
	commands []catalogCommand,
	groups []commandGroup,
	lookup *factLookup,
	hidden ...hiddenCommandFailure,
) string {
	var out textbuf.Buffer
	out.Reset().Str("# CLI Reference\n\n")
	out.Str(lookup.plain("cli_commands")).Str(" commands across ").Str(lookup.plain("cli_groups")).
		Str(" groups, generated straight from `ze help command '|' json` -- the same live command registry ").
		Str("the binary itself uses, so this list cannot drift from what the binary actually supports. ").
		Str("Full machine-readable list (path, mode, description, pipe operators, command pipes, and ").
		Str("aliases for every command): [").Str(catalogFile).Str("](").Str(siteBase).Str(catalogFile).Str(").\n\n")
	out.Str(operatorGuideMirror(commands))
	for index := range groups {
		group := &groups[index]
		out.Str("## ").Str(group.Label).Str(" (").Str(lookup.plain(cliGroupKey(group.Label))).Str(")\n\n")
		out.Str("| Command | Mode | Description | Pipes |\n| --- | --- | --- | --- |\n")
		for _, command := range group.Commands {
			out.Str("| ").Str(markdownCellCode(command.Typed())).Str(" | ").
				Str(markdownCell(commandModeLabel(command.Mode))).Str(" | ").
				Str(commandMirrorDescription(command)).Str(" | ").
				Str(commandMirrorPipes(command)).Str(" |\n")
		}
		out.Byte('\n')
	}
	writeHiddenCommandFailuresMirror(&out, hidden)
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// writeHiddenCommandFailuresMirror appends the Markdown mirror's hidden
// commands section when at least one hidden command declares failures.
func writeHiddenCommandFailuresMirror(out *textbuf.Buffer, hidden []hiddenCommandFailure) {
	nonEmpty := nonEmptyHiddenFailures(hidden)
	if len(nonEmpty) == 0 {
		return
	}
	out.Str("## Hidden commands with declared failures\n\n")
	out.Str("Hidden commands are omitted from operator command listings and tab completion. ").
		Str("Those that declare operational failure modes are documented here.\n\n")
	for index := range nonEmpty {
		entry := &nonEmpty[index]
		out.Str("### ").Str(markdownCode(entry.Path)).Str("\n\n")
		if entry.ShortHelp != "" {
			out.Str(markdownProse(entry.ShortHelp)).Str("\n\n")
		}
		out.Str("Owner: ").Str(markdownCode(entry.Owner)).Str("\n\n")
		writeFailureMarkdownTableRows(out, entry.Failures)
		out.Byte('\n')
	}
}

// writeFailureMarkdownTableRows writes a three-column Markdown table of
// declared failure modes using Markdown prose escaping for Error and Why and
// table-safe code spans for Fix.
func writeFailureMarkdownTableRows(out *textbuf.Buffer, failures []commandFailure) {
	out.Str("| Error | Why | Fix |\n| --- | --- | --- |\n")
	for _, failure := range failures {
		out.Str("| ").Str(markdownProse(failure.Message)).Str(" | ").
			Str(markdownProse(failure.Why)).Str(" | ").
			Str(markdownCellCode(failure.Fix)).Str(" |\n")
	}
}

// writeExampleMarkdownTableRows writes a two-column Markdown table of declared
// canonical examples using table-safe code spans for Command and Markdown prose
// escaping for Summary.
func writeExampleMarkdownTableRows(out *textbuf.Buffer, examples []catalogExample) {
	out.Str("| Command | Summary |\n| --- | --- |\n")
	for _, example := range examples {
		out.Str("| ").Str(markdownCellCode(example.Command)).Str(" | ").
			Str(markdownProse(example.Summary)).Str(" |\n")
	}
}

// operatorGuideMirror writes the operator table as the mirror's own section.
//
// The mirror carries it because the page does: an operator's class and its
// description are stated once, for the whole catalog, and a mirror that dropped
// them would leave a reader of the Markdown with operator names and no way to
// learn what any of them does.
func operatorGuideMirror(commands []catalogCommand) string {
	order := collectGuideOperators(commands)
	if len(order) == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Reset().Str("## Pipe operators (").Int(int64(len(order))).Str(")\n\n")
	out.Str("Each command row names the operators it accepts after `|`.\n\n")
	out.Str("| Operator | Class | Available | Description |\n| --- | --- | --- | --- |\n")
	for _, row := range order {
		out.Str("| `").Str(markdownCell(row.name)).Str("` | ").
			Str(markdownCell(operatorClassLabel(row.class))).Str(" | ").
			Str(markdownCell(availabilityList(row.availability))).Str(" | ").
			Str(markdownProse(row.guideDescription())).Str(" |\n")
	}
	out.Byte('\n')
	return out.String()
}

// commandMirrorDescription writes one command's description, its usage line and
// what the command model states beside it, as one table cell.
func commandMirrorDescription(command *catalogCommand) string {
	parts := make([]string, 0, 6)
	if description := markdownProse(command.ShortHelp); description != "" {
		parts = append(parts, description)
	}
	if command.Usage != "" && command.Usage != command.Typed() {
		parts = append(parts, markdownCellCode(command.Usage))
	}
	if len(command.Args) != 0 {
		parts = append(parts, "Arguments: "+strings.Join(argumentMirrorLines(command), "<br>"))
	}
	if len(command.Backend) != 0 {
		parts = append(parts, "Backends: "+markdownCodeList(command.Backend, markdownCellCode))
	}
	if command.TaskSupport != "" {
		parts = append(parts, "Task support: "+markdownCell(commandTaskSupportLabel(command.TaskSupport)))
	}
	if len(command.Subcommands) != 0 {
		parts = append(parts, "Subcommands: "+markdownCodeList(command.Subcommands, markdownCellCode))
	}
	if len(command.Failures) != 0 {
		parts = append(parts, "Failures: "+failureMirrorList(command.Failures, markdownCellCode))
	}
	if len(command.Examples) != 0 {
		parts = append(parts, "Examples: "+exampleMirrorList(command.Examples, markdownCellCode))
	}
	return strings.Join(parts, "<br>")
}

// exampleMirrorList writes a command's declared examples as one mirror line:
// each example's command inside a code span followed by its escaped summary,
// separated by semicolons.
func exampleMirrorList(examples []catalogExample, renderCode func(string) string) string {
	values := make([]string, 0, len(examples))
	for _, example := range examples {
		var item textbuf.Buffer
		item.Str(renderCode(example.Command)).Str(": ").Str(markdownProse(example.Summary))
		values = append(values, item.String())
	}
	return strings.Join(values, "; ")
}

// failureMirrorList writes a command's declared failure modes as one mirror
// line: each failure's escaped message, optional escaped why after a colon, and
// its fix command inside a code span, separated by semicolons.
func failureMirrorList(failures []commandFailure, renderCode func(string) string) string {
	values := make([]string, 0, len(failures))
	for _, failure := range failures {
		var item textbuf.Buffer
		item.Str(markdownProse(failure.Message))
		if failure.Why != "" {
			item.Str(": ").Str(markdownProse(failure.Why))
		}
		item.Str(" (fix: ").Str(renderCode(failure.Fix)).Byte(')')
		values = append(values, item.String())
	}
	return strings.Join(values, "; ")
}

// argumentMirrorLines writes each argument as the line the mirrors carry, which
// states the same four facts as the page: name, type, whether the command needs
// the argument, and the closed set its type states.
func argumentMirrorLines(command *catalogCommand) []string {
	lines := make([]string, 0, len(command.Args))
	for _, argument := range command.Args {
		values := argumentValuesAny
		if len(argument.Values) != 0 {
			values = "one of " + markdownCodeList(argument.Values, markdownCellCode)
		}
		lines = append(lines, markdownCellCode(argument.Name)+" "+markdownCell(argument.Type)+
			", required: "+argumentRequiredLabel(argument)+", "+values+argumentTextsMarkdown(argument))
	}
	return lines
}

// argumentTextsMarkdown is argumentTextsHTML for the mirrors: the summary as
// a sentence, then the explanation, each only when declared.
func argumentTextsMarkdown(argument catalogArg) string {
	var out textbuf.Buffer
	if argument.ShortHelp != "" {
		out.Str(": ").Str(markdownProse(argument.ShortHelp))
	}
	if argument.Description != "" {
		out.Byte(' ').Str(markdownProse(argument.Description))
	}
	return out.String()
}

// commandMirrorPipes writes one command's pipe contract as one table cell.
func commandMirrorPipes(command *catalogCommand) string {
	var parts []string
	if command.AnswerShape != "" {
		parts = append(parts, "Answer shape: "+markdownCellCode(command.AnswerShape))
	}
	if len(command.AddressFields) != 0 {
		parts = append(parts, "Address fields: "+markdownCodeList(command.AddressFields, markdownCellCode))
	}
	if len(command.ColumnOrders) != 0 {
		parts = append(parts, "Column order: "+markdownCellCode(columnOrdersLine(command)))
	}
	// The two lists are the detail page's mirror renderers, so a command pipe
	// and an alias read the same on either surface, description included.
	if len(command.Pipes()) != 0 {
		parts = append(parts, "Command: "+commandPipeMirrorList(command, markdownCellCode))
	}
	if len(command.Aliases()) != 0 {
		parts = append(parts, "Aliases: "+aliasMirrorList(command, markdownCellCode))
	}
	if len(command.ProviderPipes()) != 0 {
		parts = append(parts, "Protocol pipes: "+providerPipeMirrorList(command, markdownCellCode))
	}
	grouped := operatorsByAvailability(command)
	for _, availability := range availabilityOrder {
		if names := grouped[availability]; len(names) != 0 {
			parts = append(parts, availabilityLabels[availability]+": "+markdownCodeList(names, markdownCellCode))
		}
	}
	if len(parts) == 0 {
		return nothingDeclared
	}
	return strings.Join(parts, "<br>")
}

// markdownProse preserves registry text as literal prose, including placeholders
// and punctuation that could start Markdown blocks. Code spans use markdownCode
// instead: backslash escapes are not active inside code.
func markdownProse(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
	first := strings.IndexAny(value, punctuation)
	if first == -1 {
		return value
	}
	var escaped textbuf.Buffer
	escaped.Grow(len(value))
	for first != -1 {
		escaped.Str(value[:first]).Byte('\\').Byte(value[first])
		value = value[first+1:]
		first = strings.IndexAny(value, punctuation)
	}
	escaped.Str(value)
	return escaped.String()
}

// markdownCell folds one value onto a single line and escapes the pipe that
// would otherwise split the table cell it sits in.
func markdownCell(value string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(value), " "), "|", `\|`)
}

// markdownCode keeps literal command text inside a code span. Its delimiter
// exceeds every backtick run in the value, so command text cannot close it.
func markdownCode(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	longest, run := 0, 0
	for _, character := range value {
		if character == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	delimiter := strings.Repeat("`", longest+1)
	if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
		value = " " + value + " "
	}
	return delimiter + value + delimiter
}

// markdownCellCode adds the GFM table escape before writing a code span.
func markdownCellCode(value string) string {
	return markdownCode(markdownCell(value))
}

// markdownCodeList writes a comma-separated list using its caller's rendering
// context: a detail paragraph or a GFM table cell.
func markdownCodeList(values []string, renderCode func(string) string) string {
	spans := make([]string, 0, len(values))
	for _, value := range values {
		spans = append(spans, renderCode(value))
	}
	return strings.Join(spans, ", ")
}

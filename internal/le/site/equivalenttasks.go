// Design: website/AI.md -- vendor comparisons by task in HTML and Markdown.
// Related: equivalents.go joins tasks to the live command catalog.
package site

import (
	"errors"
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// A configuration task has no live command page. Operational tasks get their
// spelling and link from the catalog, with just the filters for this task.
type equivalentTask struct {
	Task               string                         `json:"task"`
	Ze                 string                         `json:"ze"`
	Vendors            map[string][]equivalentCommand `json:"vendors"`
	slug, mode, search string
}

// A producer review stages the edited map over the last full build. Reuse its
// catalog and update the command figures without refreshing unrelated data.
func refreshEquivalentFacts(output string) error {
	var facts siteFacts
	if err := readArtifactJSON(output, factsFile, &facts); err != nil {
		return err
	}
	if err := factsFromCommandSurfaces(output, &facts); err != nil {
		return err
	}
	content, err := renderSiteFacts(&facts)
	if err != nil {
		return err
	}
	return writeNamedArtifact(output, factsFile, content)
}

func (row *equivalentRow) typedTask(entry *equivalentEntry) string {
	typed := row.Command.Typed()
	if entry.Option != "" {
		typed += " " + entry.Option
	}
	_, stages := equivalentCommandPath(entry.Ze[0])
	if len(stages) == 0 {
		return typed
	}
	return typed + " | " + strings.Join(stages, " | ")
}

func (row equivalentRow) directMatches() equivalentRow {
	var direct []*equivalentEntry
	for _, entry := range row.Entries {
		if entry.Ze[0] == row.Command.Path && entry.Option == "" {
			direct = append(direct, entry)
		}
	}
	row.Entries = direct
	return row
}

func catalogTasks(rows []*equivalentRow, vendors []string) []equivalentTask {
	tasks := make([]equivalentTask, 0, len(rows))
	for _, row := range rows {
		direct := row.directMatches()
		task := equivalentTask{Ze: row.Command.Typed(), slug: row.Slug, mode: commandModeLabel(row.Command.Mode), Vendors: make(map[string][]equivalentCommand)}
		for _, entry := range direct.Entries {
			for vendor, lines := range entry.Vendors {
				task.Vendors[vendor] = append(task.Vendors[vendor], lines...)
			}
		}
		task.search = row.searchText(vendors)
		tasks = append(tasks, task)
	}
	return tasks
}

func equivalentTasks(rows []equivalentRow, vendors []string) []equivalentTask {
	var tasks []equivalentTask
	for _, row := range rows {
		for _, entry := range row.Entries {
			view := row
			view.Entries = []*equivalentEntry{entry}
			if !view.hasVendorCommands(vendors) {
				continue
			}
			tasks = append(tasks, equivalentTask{Task: entry.Intent, Ze: row.typedTask(entry), Vendors: entry.Vendors, slug: row.Slug, mode: commandModeLabel(row.Command.Mode), search: view.searchText(vendors)})
		}
	}
	return tasks
}

func equivalentSpotlight(mapping *equivalentMapping, rows []equivalentRow, vendors []string) string {
	tasks := equivalentTasks(rows, vendors)
	if len(tasks) == 0 {
		return ""
	}
	return `<details class="cmd-eq-panel cmd-eq-mapped-first" open><summary>Commands with vendor CLI</summary>
<p class="cmd-eq-panel-note">Each row covers one task. Open details for differences and sources.` + mapping.questionMarkNote() + `</p>
` + equivalentTable(mapping, tasks, vendors, false) + "</details>\n"
}

// The second table's one heading, and the two anchors that reach it. The former
// anchor predates the editor commands in the heading, and links to it still work.
const (
	configurationHeading      = "Configuration statements and editor commands"
	configurationAnchor       = "configuration-statements-and-editor-commands"
	configurationAnchorFormer = "configuration-statements"
)

const configurationNote = "In the Ze editor, use set to edit the candidate configuration, show | compare to review it and commit now to apply it. Outside the editor, create interface and set sysctl act immediately. Use request commit start <name> to queue BGP updates and request commit end <name> to send them."

func equivalentConfiguration(mapping *equivalentMapping, vendors []string) string {
	if len(mapping.Configuration) == 0 {
		return ""
	}
	return `<span id="` + configurationAnchorFormer + `"></span><details class="cmd-eq-group" id="` + configurationAnchor +
		`" open><summary>` + configurationHeading + `</summary>
<p class="cmd-eq-panel-note">` + html.EscapeString(configurationNote) + "</p>\n" + equivalentTable(mapping, mapping.Configuration, vendors, false) + "</details>\n"
}

func equivalentTable(mapping *equivalentMapping, tasks []equivalentTask, vendors []string, catalog bool) string {
	var out textbuf.Buffer
	out.Str(`<div class="cmd-eq-table-wrap"><table class="cmd-eq-table cmd-eq-compact"><thead><tr>`)
	if !catalog {
		out.Str("<th>Task</th>")
	}
	out.Str("<th>Ze</th>")
	for _, vendor := range vendors {
		out.Str(`<th><span class="concept-software">`).Str(html.EscapeString(mapping.vendorLabel(vendor))).Str("</span></th>")
	}
	linked := catalog || len(tasks) > 0 && tasks[0].slug != ""
	if linked {
		out.Str("<th>Details</th>")
	}
	out.Str("</tr></thead><tbody>\n")
	var sources map[string]equivalentSourceDoc
	if !linked {
		sources = mapping.sources()
	}
	for _, task := range tasks {
		out.Str("<tr")
		if catalog {
			out.Str(` id="cmd-eq-`).Str(task.slug).Byte('"')
		}
		if task.search != "" {
			out.Str(` data-search="`).Str(html.EscapeString(task.search)).Byte('"')
		}
		out.Str(">")
		if !catalog {
			out.Str("<td>").Str(html.EscapeString(task.Task)).Str("</td>")
		}
		out.Str(`<td class="cmd-eq-ze">`)
		if linked {
			out.Str(`<a href="`).Str(task.slug).Str(`/">`)
		}
		out.Str("<code>").Str(html.EscapeString(task.Ze)).Str("</code>")
		if linked {
			out.Str(`</a><span class="cmd-mode">`).Str(html.EscapeString(task.mode)).Str("</span>")
		}
		out.Str("</td>")
		for _, vendor := range vendors {
			out.Str("<td>")
			lines := task.Vendors[vendor]
			if len(lines) == 0 {
				out.Str(`<span class="cmd-no-equivalent">-</span>`)
			}
			for _, line := range lines {
				out.Str(`<div class="cmd-compact-command"><code>`).Str(html.EscapeString(line.Command)).Str("</code>")
				if !linked {
					out.Str(sourceLinks(line.SourceRefs, sources))
				}
				out.Str(vendorLineMarks(line)).Str("</div>")
			}
			out.Str("</td>")
		}
		if linked {
			out.Str(`<td class="cmd-eq-detail-link"><a href="`).Str(task.slug).Str(`/">details</a></td>`)
		}
		out.Str("</tr>\n")
	}
	out.Str("</tbody></table></div>\n")
	return out.String()
}

// What the pages say about a vendor command whose behavior nobody confirmed.
// The tables mark it with a question mark and carry the legend. A detail page
// has room for the sentence itself.
const (
	unconfirmedLegend = "A question mark means the vendor lists the command but we could not confirm its behavior."
	unconfirmedDetail = "The vendor lists this command, but we could not confirm its behavior."
)

// questionMarkNote answers the legend as the sentence that closes a paragraph,
// and nothing when no command of the map is unconfirmed: a page with no question
// mark has none to explain.
func (mapping *equivalentMapping) questionMarkNote() string {
	for index := range mapping.Entries {
		for _, lines := range mapping.Entries[index].Vendors {
			for _, line := range lines {
				if line.Confidence == confidenceUnknown {
					return " " + unconfirmedLegend
				}
			}
		}
	}
	return ""
}

// configurationModeNote answers what every page writes after a vendor command
// typed in the vendor's configuration mode, and nothing for any other command.
func configurationModeNote(line equivalentCommand) string {
	if line.Mode == vendorModeConfiguration {
		return " (configuration mode)"
	}
	return ""
}

// vendorLineMarks answers what a table cell writes after a vendor command: the
// mode it is typed in, whether its behavior is unconfirmed, and its note.
func vendorLineMarks(line equivalentCommand) string {
	marks := configurationModeNote(line)
	if line.Confidence == confidenceUnknown {
		marks += ` <span title="Behavior not confirmed">?</span>`
	}
	if line.Notes != "" {
		marks += ` <span class="cmd-note">` + html.EscapeString(line.Notes) + "</span>"
	}
	return marks
}

// equivalentNames holds every name the map has used so far, each with the entry
// that used it first, so a second use can name both.
type equivalentNames struct {
	ids, intents, spellings map[string]string
	tasks                   map[string]bool
}

func newEquivalentNames() equivalentNames {
	return equivalentNames{
		ids: map[string]string{}, intents: map[string]string{}, spellings: map[string]string{},
		tasks: map[string]bool{},
	}
}

// comparableName folds case and spacing, so two names a reader cannot tell
// apart count as one.
func comparableName(name string) string {
	return strings.ToLower(collapseWhitespace(name))
}

// checkEntry refuses an entry that says nothing, and one that repeats another.
func (names equivalentNames) checkEntry(entry *equivalentEntry) error {
	if names.ids[entry.ID] != "" {
		return fmt.Errorf("two vendor map entries have the id %q, so a refusal could not say which one it means. "+
			"Give each entry its own id in %s", entry.ID, equivalentsFile)
	}
	names.ids[entry.ID] = entry.ID

	intent := comparableName(entry.Intent)
	if intent == "" {
		return fmt.Errorf("vendor map entry %s has no intent, so its row would not say which task it covers. "+
			"Describe the task under intent in %s", entry.ID, equivalentsFile)
	}
	if first := names.intents[intent]; first != "" {
		return fmt.Errorf("vendor map entries %s and %s both have the intent %q, so a reader would see one task twice. "+
			"Merge them, or word each intent for what sets it apart", first, entry.ID, entry.Intent)
	}
	names.intents[intent] = entry.ID

	if len(entry.Ze) == 0 {
		if entry.Option != "" {
			return fmt.Errorf("vendor map entry %s has the option %q but no Ze command to add it to. "+
				"Add the Ze command under ze, or remove option", entry.ID, entry.Option)
		}
		for _, lines := range entry.Vendors {
			if len(lines) != 0 {
				return nil
			}
		}
		return fmt.Errorf("vendor map entry %s has neither a Ze command nor a vendor command, so its row would be empty. "+
			"Add a command, or remove the entry from %s", entry.ID, equivalentsFile)
	}

	path, stages := equivalentCommandPath(entry.Ze[0])
	spelling := collapseWhitespace(strings.Join(append([]string{path + " " + entry.Option}, stages...), " | "))
	if first := names.spellings[spelling]; first != "" {
		return fmt.Errorf("vendor map entries %s and %s both name the Ze command %q, so one command would have two rows. "+
			"Merge them, or add the option or filter that sets one apart", first, entry.ID, spelling)
	}
	names.spellings[spelling] = entry.ID
	return nil
}

// checkTask refuses a configuration task another row already covers.
func (names equivalentNames) checkTask(task string) error {
	name := comparableName(task)
	if names.tasks[name] {
		return fmt.Errorf("two configuration rows have the task %q, so a reader would see one task twice. "+
			"Merge them, or word each task for what sets it apart", task)
	}
	names.tasks[name] = true
	return nil
}

// checkUnusedSources refuses a document no command cites. The index lists every
// document of the map as a source of its data, which would be untrue of this one.
func (mapping *equivalentMapping) checkUnusedSources() error {
	cited := make(map[string]bool)
	cite := func(vendors map[string][]equivalentCommand) {
		for vendor, lines := range vendors {
			for _, line := range lines {
				for _, ref := range line.SourceRefs {
					cited[vendor+" "+ref] = true
				}
			}
		}
	}
	for index := range mapping.Entries {
		cite(mapping.Entries[index].Vendors)
	}
	for index := range mapping.Configuration {
		cite(mapping.Configuration[index].Vendors)
	}
	for _, vendor := range slices.Sorted(maps.Keys(mapping.Vendors)) {
		for _, document := range mapping.Vendors[vendor].Documentation {
			if !cited[vendor+" "+document.ID] {
				return fmt.Errorf("the vendor command map defines the %s source %q, which no command cites, "+
					"yet the page would list it as a source. Cite it from the command it supports, "+
					"or remove it from vendors.%s.documentation in %s", vendor, document.ID, vendor, equivalentsFile)
			}
		}
	}
	return nil
}

// limitProtocolStage opens the pipe stage that selects a protocol. The catalog
// names that protocol beside each operation only the selection reaches
// (catalogPipeOperation.Protocol).
const limitProtocolStage = "limit protocol "

// selectedProtocols answers the protocols a line selects. The place of the
// selection among the stages does not matter to Ze, so it does not matter here.
func selectedProtocols(stages []string) []string {
	var protocols []string
	for _, stage := range stages {
		if protocol, selects := strings.CutPrefix(stage, limitProtocolStage); selects {
			protocols = append(protocols, strings.TrimSpace(protocol))
		}
	}
	return protocols
}

// pipeArgumentOptional is the argument kind of an operation that may be typed
// with or without a value.
const pipeArgumentOptional = "optional"

// acceptsArgument reports whether the operation runs with this value after it,
// or with none when value is empty.
func (operation *catalogPipeOperation) acceptsArgument(value string) bool {
	switch operation.Argument {
	case pipeArgumentOptional:
		return true
	case pipeArgumentNone:
		return value == ""
	default:
		// Every other kind names the sort of value the operation needs.
		return value != ""
	}
}

// checkPipeStage refuses a pipe stage Ze would refuse: a key the command does
// not take, an operation only an unselected protocol provides, a missing value
// or one the operation does not take. The caller has checked that the command
// answers the operation at all.
func (command *catalogCommand) checkPipeStage(stage string, protocols []string) error {
	name, value, _ := strings.Cut(stage, " ")
	value = strings.TrimSpace(value)
	var operations []*catalogPipeOperation
	keyed := false
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		if operation.Name == name {
			operations = append(operations, operation)
			keyed = keyed || len(operation.Keys) != 0
		}
	}
	if keyed {
		key, keyValue, _ := strings.Cut(value, " ")
		if strings.TrimSpace(keyValue) == "" {
			return fmt.Errorf("%q has no value, so it selects nothing. Supply a value for the %s key", stage, name)
		}
		operations = slices.DeleteFunc(operations, func(operation *catalogPipeOperation) bool {
			return !slices.Contains(operation.Keys, key)
		})
		if len(operations) == 0 {
			return fmt.Errorf("%q uses a key that %s does not take. "+
				"Choose a %s key from the %s catalog entry and supply its value", stage, command.Path, name, command.Path)
		}
	}
	unselected := ""
	reachable := false
	for _, operation := range operations {
		if operation.Source == pipeSourceProvider && !slices.Contains(protocols, operation.Protocol) {
			unselected = operation.Protocol
			continue
		}
		reachable = true
		if operation.acceptsArgument(value) {
			return nil
		}
	}
	if !reachable {
		return fmt.Errorf("%q works on %s only when the command selects the protocol %s, which this one does not, "+
			"so Ze would refuse it. Add | %s%s", stage, command.Path, unselected, limitProtocolStage, unselected)
	}
	if value == "" {
		return fmt.Errorf("| %s of %s needs a value and has none, so Ze would refuse it. Add the value after %s",
			name, command.Path, name)
	}
	return fmt.Errorf("| %s of %s takes no value but has %q, so Ze would refuse it. Remove the value",
		name, command.Path, value)
}

// validateConfiguration refuses a configuration row whose Ze line the editor
// would not take: a set line whose path the published schema lacks, and any
// other line the editor's own command table does not list. It must run after
// validate, which refuses a row with no Ze line.
func (mapping *equivalentMapping) validateConfiguration(tree map[string]configNode) error {
	forms := make(map[string]bool)
	for _, form := range cli.EditorHelpEntries() {
		forms[form.Name] = true
	}
	for index := range mapping.Configuration {
		task := &mapping.Configuration[index]
		line := collapseWhitespace(task.Ze)
		if path, isSet := strings.CutPrefix(line+" ", "set "); isSet {
			if err := checkConfigurationPath(tree, strings.Fields(path)); err != nil {
				return fmt.Errorf("configuration task %q: %q %w. Correct the path from %s",
					task.Task, line, err, configTreeFile)
			}
			continue
		}
		if !forms[line] {
			return fmt.Errorf("configuration task %q: %q is neither a set line nor a command of the Ze editor, "+
				"so a reader could not type it. Write it as ze config edit --help lists it", task.Task, line)
		}
	}
	return nil
}

// checkConfigurationPath walks the words after set through the schema. A list
// takes one word for each of its keys, and a leaf takes one value.
func checkConfigurationPath(tree map[string]configNode, words []string) error {
	if len(words) == 0 {
		return errors.New("names no configuration path")
	}
	root, known := tree[words[0]]
	if !known {
		return fmt.Errorf("starts with %q, which is not a configuration section", words[0])
	}
	node := &root
	name, rest := words[0], words[1:]
	for {
		keys := configListKeys(node)
		if len(rest) < len(keys) {
			return fmt.Errorf("gives no %s for %s", keys[len(rest)], name)
		}
		rest = rest[len(keys):]
		if len(rest) == 0 {
			return checkConfigurationEnd(node, name)
		}
		switch node.Kind {
		case configLeafList:
			return nil
		case configLeaf:
			if node.Type == "empty" {
				return fmt.Errorf("gives the value %q to %s, which takes none", rest[0], name)
			}
			if len(rest) > 1 {
				return fmt.Errorf("has %q after the value of %s", rest[1], name)
			}
			return nil
		}
		child := findConfigChild(node, rest[0])
		if child == nil {
			return fmt.Errorf("names %q, which %s does not hold", rest[0], name)
		}
		node, name, rest = child, rest[0], rest[1:]
	}
}

// checkConfigurationEnd judges a line that stops at node. The editor sets a
// container or an empty leaf by its name alone, and any other leaf by a value.
func checkConfigurationEnd(node *configNode, name string) error {
	switch node.Kind {
	case configLeafList:
		return fmt.Errorf("gives no value for %s", name)
	case configLeaf:
		if node.Type != "empty" {
			return fmt.Errorf("gives no value for %s", name)
		}
	}
	return nil
}

// configListKeys answers the names of the keys that select an entry of a list,
// and none for any other node.
func configListKeys(node *configNode) []string {
	keys, keyed := strings.CutPrefix(node.Kind, "list[")
	// refuse-by-default: guards checkConfigurationPath -- a node that is no keyed list is typed with no key.
	if !keyed {
		return nil
	}
	return strings.Fields(strings.TrimSuffix(keys, "]"))
}

// findConfigChild answers the child an operator types by this name, or nil when
// there is none. A choice and its cases group settings in the schema and are
// never typed, so the search looks through them. The schema bounds the depth.
func findConfigChild(node *configNode, name string) *configNode {
	for index := range node.Children {
		child := &node.Children[index]
		switch child.Kind {
		case "choice", "case":
			if found := findConfigChild(child, name); found != nil {
				return found
			}
		default:
			if child.Name == name {
				return child
			}
		}
	}
	return nil
}

func writeTaskMirror(out *textbuf.Buffer, mapping *equivalentMapping, tasks []equivalentTask, vendors []string, catalog bool) {
	linked := catalog || len(tasks) > 0 && tasks[0].slug != ""
	headers := []string{"Ze"}
	if !catalog {
		headers = []string{"Task", "Ze"}
	}
	if linked {
		headers = append(headers, "Mode")
	}
	headers = append(headers, mapping.vendorLabels(vendors)...)
	if linked {
		headers = append(headers, "Details")
	}
	out.Str("| ").Str(strings.Join(headers, " | ")).Str(" |\n| ").Str(strings.Repeat("--- | ", len(headers)-1)).Str("--- |\n")
	for _, task := range tasks {
		out.Str("| ")
		if !catalog {
			out.Str(markdownCell(task.Task)).Str(" | ")
		}
		out.Str(markdownCellCode(task.Ze))
		if linked {
			out.Str(" | ").Str(markdownCell(task.mode))
		}
		for _, vendor := range vendors {
			out.Str(" | ").Str(vendorOnlyMirrorCell(task.Vendors[vendor]))
		}
		if linked {
			out.Str(" | [details](").Str(task.slug).Str("/)")
		}
		out.Str(" |\n")
	}
}

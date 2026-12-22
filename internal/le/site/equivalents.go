// Design: website/AI.md -- one page per live command, mapping it onto the vendor CLIs
// Detail: catalog.go reads the live commands; website/data/command-equivalents.json the curation.
// Related: commands.go publishes the same commands as one reference table.
package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The command-equivalent pages are registered from here, so a build discovers
// them through the registry rather than through a call the build states by name.
func init() {
	registerProducer(Producer{Name: "command-equivalents", Render: renderCommandEquivalents})
}

// The published index of the vendor map, the directory its detail pages sit in,
// and the relative path back to the site root from each of the two depths.
const (
	equivalentsDirectory  = "reference/command-equivalents"
	equivalentsIndexDest  = equivalentsDirectory + "/" + pageIndexFile
	equivalentsIndexRoot  = "../../"
	equivalentsDetailRoot = "../../../"
	equivalentsFile       = "data/command-equivalents.json"
)

// equivalentMapping is the curated vendor map, as website/data holds it.
type equivalentMapping struct {
	SchemaVersion int                         `json:"schema-version"`
	Updated       string                      `json:"updated"`
	Title         string                      `json:"title"`
	Summary       string                      `json:"summary"`
	Vendors       map[string]equivalentVendor `json:"vendors"`
	Configuration []equivalentTask            `json:"configuration"`
	Entries       []equivalentEntry           `json:"entries"`
	// order holds the vendor ids as the curation WROTE them, which decides the
	// column order of every table and the card order of every detail page. A Go
	// map states no order, so it is read back from the raw document rather than
	// recovered by sorting: the authored order groups the vendors an operator
	// is most likely migrating from first, and sorting would lose that.
	order []string
}

// equivalentVendor is one vendor column: how it is named, and what it roots its
// configuration on, which is the fact that decides how a migration reads.
type equivalentVendor struct {
	Label         string                `json:"label"`
	ShortLabel    string                `json:"short-label"`
	RootingModel  string                `json:"rooting-model"`
	Documentation []equivalentSourceDoc `json:"documentation"`
}

// equivalentSourceDoc is one vendor document a curated command cites.
type equivalentSourceDoc struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	URL   string `json:"url"`
}

// equivalentEntry is one curated migration intent: what an operator wants to
// do, the Ze command that does it, and each vendor's spelling of the same thing.
type equivalentEntry struct {
	ID       string                         `json:"id"`
	Category string                         `json:"category"`
	Intent   string                         `json:"intent"`
	Notes    string                         `json:"notes"`
	Option   string                         `json:"option,omitempty"`
	Ze       []string                       `json:"ze"`
	Vendors  map[string][]equivalentCommand `json:"vendors"`
}

// equivalentCommand is one vendor command line, with the evidence behind it.
type equivalentCommand struct {
	Command    string   `json:"command"`
	Mode       string   `json:"mode"`
	Confidence string   `json:"confidence"`
	Notes      string   `json:"notes"`
	SourceRefs []string `json:"source-refs"`
}

// The confidence levels a curated vendor command can state, best evidence
// first. A level nothing names is refused rather than published with a blank
// badge, because the badge IS the evidence a reader judges the line by.
const (
	confidenceVerified = "verified"
	confidenceSeed     = "local-seed"
	confidenceLegacy   = "legacy"
	confidenceUnknown  = "unknown"
)

// The modes a curated vendor command can be typed in. The pages name the second
// beside the command, because a vendor refuses such a line at its operational
// prompt.
const (
	vendorModeOperational   = "operational"
	vendorModeConfiguration = "configuration-mode"
)

// confidenceOrder ranks the levels. A vendor cell lists them in this order, so
// a reader who takes the first line takes the best-evidenced one.
var confidenceOrder = map[string]int{
	confidenceVerified: 0, confidenceSeed: 1, confidenceLegacy: 2, confidenceUnknown: 3,
}

// confidenceLabel answers the badge word one level carries. Every level is
// published under its own name; local-seed is the one whose published word
// differs, because "seed" is what the badge has room for.
func confidenceLabel(confidence string) string {
	if confidence == confidenceSeed {
		return "seed"
	}
	return confidence
}

// equivalentRow joins one live command with every curated intent that names it.
type equivalentRow struct {
	Command *catalogCommand
	Slug    string
	Group   string
	Entries []*equivalentEntry
}

// renderCommandEquivalents publishes the vendor map: one index, one detail page
// for each live command, and a Markdown mirror beside each of them.
func renderCommandEquivalents(paths Paths) ([]string, error) {
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		return nil, err
	}
	if paths.producerReview {
		if err := stageSources(paths.Source, paths.Output, []string{equivalentsFile}); err != nil {
			return nil, err
		}
	}
	mapping, err := loadEquivalentMapping(paths.Output)
	if err != nil {
		return nil, err
	}
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	if err := mapping.validate(commands); err != nil {
		return nil, err
	}
	// A map with no configuration row states nothing the schema can judge.
	if len(mapping.Configuration) != 0 {
		_, tree, err := readConfigTree(paths.Output)
		if err != nil {
			return nil, err
		}
		if err := mapping.validateConfiguration(tree); err != nil {
			return nil, err
		}
	}
	if paths.producerReview {
		if err := refreshEquivalentFacts(paths.Output); err != nil {
			return nil, err
		}
	}
	snapshot, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	vendors := mapping.vendorIDs()
	rows, vendorOnly := mapping.rows(commands)

	routes := make([]string, len(rows)+1)
	routes[0], err = renderEquivalentIndex(paths, mapping, links, rows, vendorOnly, vendors, snapshot)
	if err != nil {
		return nil, err
	}
	// Each command writes its own directory and only reads the map.
	if err := inParallel(len(rows), func(index int) error {
		route, err := renderEquivalentDetail(paths, mapping, links, &rows[index], vendors)
		routes[index+1] = route
		return err
	}); err != nil {
		return nil, err
	}
	if err := removeRetiredDetailPages(paths.Output, rows); err != nil {
		return nil, err
	}
	return routes, nil
}

// loadEquivalentMapping reads the curated vendor map this build published. A key
// the site does not read is refused, because a misspelled one would otherwise
// drop what it holds from every page in silence.
func loadEquivalentMapping(output string) (*equivalentMapping, error) {
	path := filepath.Join(output, filepath.FromSlash(equivalentsFile))
	content, err := os.ReadFile(path) //nolint:gosec // a site build reads the artifact it was pointed at
	if err != nil {
		return nil, fmt.Errorf("read the vendor command map %s: %w", path, err)
	}
	mapping := &equivalentMapping{}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(mapping); err != nil {
		return nil, fmt.Errorf("read the vendor command map %s: %w. The site reads only the keys it knows, "+
			"so correct the spelling of an unknown key or remove it from %s", path, err, equivalentsFile)
	}
	if len(bytes.TrimSpace(content[decoder.InputOffset():])) != 0 {
		return nil, fmt.Errorf("the vendor command map %s holds data after its JSON object, which no page would show. "+
			"Remove it from %s", path, equivalentsFile)
	}
	mapping.order, err = jsonFieldKeys(content, "vendors")
	if err != nil {
		return nil, fmt.Errorf("read the vendor command map %s: %w", path, err)
	}
	return mapping, nil
}

// jsonFieldKeys answers the keys of one top-level object field, in the order the
// document writes them.
func jsonFieldKeys(document []byte, field string) ([]string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(document, &fields); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(fields[field]))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var keys []string
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, isName := key.(string)
		if !isName {
			return nil, fmt.Errorf("%s holds a key that is not a name", field)
		}
		keys = append(keys, name)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// equivalentCommandPath answers the live command a Ze spelling of the vendor
// map runs, the words before its first pipe, and the pipe stages typed after
// it. A spelling may select a view of a command (`show bmp | sessions`), and
// the page that carries it is that command's, because one page is published
// per live command.
func equivalentCommandPath(spelling string) (string, []string) {
	path, chain, piped := strings.Cut(spelling, " | ")
	if !piped {
		return path, nil
	}
	return path, strings.Split(chain, " | ")
}

// answersPipe reports whether the command answers the operation typed after a
// pipe, from the one list of everything it answers there (PipeOperations).
func (command *catalogCommand) answersPipe(operation string) bool {
	for index := range command.PipeOperations {
		if command.PipeOperations[index].Name == operation {
			return true
		}
	}
	return false
}

// validate refuses a mapping the pages cannot render honestly.
//
// The checks that matter are the ones a reader cannot make: a Ze path the
// binary no longer has, which would publish a migration hint for a command
// nobody can run; a confidence level nothing names, which would publish an
// unlabelled badge where the evidence belongs; and a source id the vendor's
// documentation list does not define, which the detail page would drop in
// silence and so publish a confidence badge with none of its evidence.
//
// validateConfiguration judges the configuration rows further, because that
// needs the published schema.
func (mapping *equivalentMapping) validate(commands []catalogCommand) error {
	if mapping.SchemaVersion != 1 {
		return fmt.Errorf("the vendor command map states schema-version %d, want 1", mapping.SchemaVersion)
	}
	if mapping.Updated != "" {
		if _, err := displayDate(mapping.Updated); err != nil {
			return fmt.Errorf("vendor map review date: %w", err)
		}
	}
	if len(mapping.Vendors) == 0 {
		return fmt.Errorf("the vendor command map names no vendor")
	}
	live := make(map[string]*catalogCommand, len(commands))
	for index := range commands {
		live[commands[index].Path] = &commands[index]
	}
	names := newEquivalentNames()
	for index := range mapping.Entries {
		entry := &mapping.Entries[index]
		if entry.ID == "" {
			return fmt.Errorf("the vendor command map holds an entry with no id")
		}
		if len(entry.Ze) > 1 {
			return fmt.Errorf("vendor map entry %s names %d Ze commands (%s). Give each command its own entry with the vendor commands for that task", entry.ID, len(entry.Ze), strings.Join(entry.Ze, ", "))
		}
		if err := names.checkEntry(entry); err != nil {
			return err
		}
		for _, spelling := range entry.Ze {
			path, stages := equivalentCommandPath(spelling)
			command := live[path]
			if command == nil {
				return fmt.Errorf("vendor map entry %s names %q, which the live command catalog does not have",
					entry.ID, spelling)
			}
			if entry.Option != "" && !strings.Contains(command.Usage, "["+entry.Option+"]") {
				return fmt.Errorf("vendor map entry %s adds an unknown option %q. Use an option from %q", entry.ID, entry.Option, command.Usage)
			}
			protocols := selectedProtocols(stages)
			for _, stage := range stages {
				operation, _, _ := strings.Cut(stage, " ")
				if !command.answersPipe(operation) {
					return fmt.Errorf("vendor map entry %s names %q, but the live command %s answers no | %s",
						entry.ID, spelling, path, operation)
				}
				if err := command.checkPipeStage(stage, protocols); err != nil {
					return fmt.Errorf("vendor map entry %s: %w", entry.ID, err)
				}
			}
		}
		for _, vendor := range slices.Sorted(maps.Keys(entry.Vendors)) {
			rows := entry.Vendors[vendor]
			if _, known := mapping.Vendors[vendor]; !known {
				return fmt.Errorf("vendor map entry %s names the unknown vendor %s", entry.ID, vendor)
			}
			for _, row := range rows {
				switch row.Mode {
				case vendorModeOperational, vendorModeConfiguration:
				default:
					return fmt.Errorf("vendor map entry %s lists %s command %q in mode %q. Use operational or configuration-mode for commands that act immediately. Move configuration statements to the configuration table", entry.ID, vendor, row.Command, row.Mode)
				}
				if _, known := confidenceOrder[row.Confidence]; !known {
					return fmt.Errorf("vendor map entry %s: %s command %q states the unknown confidence %q",
						entry.ID, vendor, row.Command, row.Confidence)
				}
				if err := mapping.checkSourceRefs(entry.ID, vendor, &row); err != nil {
					return err
				}
			}
		}
	}
	for _, task := range mapping.Configuration {
		if strings.TrimSpace(task.Task) == "" {
			return fmt.Errorf("configuration row %q needs a task description", task.Ze)
		}
		if strings.TrimSpace(task.Ze) == "" {
			return fmt.Errorf("incomplete configuration row %q. Supply a task and its Ze configuration line", task.Task)
		}
		if err := names.checkTask(task.Task); err != nil {
			return err
		}
		for _, vendor := range slices.Sorted(maps.Keys(task.Vendors)) {
			lines := task.Vendors[vendor]
			if _, known := mapping.Vendors[vendor]; !known {
				return fmt.Errorf("configuration task %q names unknown vendor %q. Use a vendor from %s", task.Task, vendor, equivalentsFile)
			}
			for _, line := range lines {
				if err := mapping.checkSourceRefs(task.Task, vendor, &line); err != nil {
					return err
				}
			}
		}
	}
	return mapping.checkUnusedSources()
}

// checkSourceRefs refuses a vendor command that is empty, that cites no
// document, or that cites one its vendor's documentation list does not define.
// sourceLinks renders only the documents it finds, so an undefined id would
// otherwise leave the command's confidence badge standing with no source behind
// it.
func (mapping *equivalentMapping) checkSourceRefs(entryID, vendor string, row *equivalentCommand) error {
	if strings.TrimSpace(row.Command) == "" {
		return fmt.Errorf("vendor map entry %s lists an empty %s command, which the page would show as a blank line. "+
			"Write the command, or remove it from the list in %s", entryID, vendor, equivalentsFile)
	}
	if len(row.SourceRefs) == 0 {
		return fmt.Errorf("vendor map entry %s: %s command %q cites no source, so a reader cannot check it. "+
			"Add source-refs with the id of a document listed under vendors.%s.documentation in %s",
			entryID, vendor, row.Command, vendor, equivalentsFile)
	}
	documents := mapping.Vendors[vendor].Documentation
	for _, ref := range row.SourceRefs {
		defined := slices.ContainsFunc(documents, func(document equivalentSourceDoc) bool {
			return document.ID == ref
		})
		if !defined {
			return fmt.Errorf("vendor map entry %s: %s command %q cites the source %q, which the %s "+
				"documentation list in %s does not define, so its detail page would show the confidence "+
				"badge without the evidence; add a document with that id under vendors.%s.documentation, "+
				"or cite a defined document that covers the command and set the confidence to what it supports",
				entryID, vendor, row.Command, ref, vendor, equivalentsFile, vendor)
		}
	}
	return nil
}

// reviewDate uses the date of the mapping review, independent of the site
// build and the live command catalog. Older maps carry no review date.
func (mapping *equivalentMapping) reviewDate() string {
	date, err := displayDate(mapping.Updated)
	if err != nil {
		return "Vendor map review date unavailable."
	}
	return "Vendor map last reviewed " + date + "."
}

// vendorIDs answers the vendor columns in the order the curation wrote them.
func (mapping *equivalentMapping) vendorIDs() []string {
	return mapping.order
}

// vendorLabel answers the short name a column header carries.
func (mapping *equivalentMapping) vendorLabel(id string) string {
	vendor := mapping.Vendors[id]
	if vendor.ShortLabel != "" {
		return vendor.ShortLabel
	}
	return vendor.Label
}

// sources answers every document a curated command can cite, keyed by its id.
func (mapping *equivalentMapping) sources() map[string]equivalentSourceDoc {
	sources := make(map[string]equivalentSourceDoc)
	for _, vendor := range mapping.Vendors {
		for _, document := range vendor.Documentation {
			sources[document.ID] = document
		}
	}
	return sources
}

// rows joins the live catalog with the curation: one row for each live command,
// and the entries that name no Ze command answered separately as vendor-only
// gaps, because those are the migrations Ze has no answer for yet.
func (mapping *equivalentMapping) rows(commands []catalogCommand) ([]equivalentRow, []*equivalentEntry) {
	byPath := make(map[string][]*equivalentEntry, len(commands))
	var vendorOnly []*equivalentEntry
	for index := range mapping.Entries {
		entry := &mapping.Entries[index]
		if len(entry.Ze) == 0 {
			vendorOnly = append(vendorOnly, entry)
			continue
		}
		path, _ := equivalentCommandPath(entry.Ze[0])
		byPath[path] = append(byPath[path], entry)
	}
	rows := make([]equivalentRow, 0, len(commands))
	for index := range commands {
		command := &commands[index]
		verb, _, _ := strings.Cut(command.Path, " ")
		rows = append(rows, equivalentRow{
			Command: command,
			Slug:    commandSlug(command.Path),
			Group:   verb,
			Entries: byPath[command.Path],
		})
	}
	return rows, vendorOnly
}

// vendorEquivalent is one vendor command and the migration intent it answers.
// The two travel together because a mirror states both, and a command with no
// intent beside it says nothing about WHY it is the equivalent.
type vendorEquivalent struct {
	Intent  string
	Command equivalentCommand
}

// vendorCommands answers one row's commands for one vendor, best evidence
// first, with a command two intents both name listed once.
func (row *equivalentRow) vendorCommands(vendor string) []vendorEquivalent {
	var commands []vendorEquivalent
	seen := make(map[string]bool)
	for _, entry := range row.Entries {
		for _, item := range entry.Vendors[vendor] {
			key := item.Command + "\x00" + item.Confidence
			if seen[key] {
				continue
			}
			seen[key] = true
			commands = append(commands, vendorEquivalent{Intent: entry.Intent, Command: item})
		}
	}
	sortEquivalentsByConfidence(commands)
	return commands
}

// sortEquivalentsByConfidence orders vendor commands best evidence first, then
// by the command itself, so a reader who takes the first line takes the safest.
func sortEquivalentsByConfidence(commands []vendorEquivalent) {
	sort.SliceStable(commands, func(left, right int) bool {
		leftRank := confidenceOrder[commands[left].Command.Confidence]
		rightRank := confidenceOrder[commands[right].Command.Confidence]
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		return commands[left].Command.Command < commands[right].Command.Command
	})
}

// hasVendorCommands reports whether any vendor column of this row is filled.
func (row *equivalentRow) hasVendorCommands(vendors []string) bool {
	for _, vendor := range vendors {
		if len(row.vendorCommands(vendor)) != 0 {
			return true
		}
	}
	return false
}

// removeRetiredDetailPages deletes the directory of a command the binary no
// longer has.
//
// Without this a renamed command leaves its old page published forever: the
// producer stops writing it, nothing else claims it, and the seed carries it
// into every later build. That is the failure this whole spec exists to remove,
// so a producer removes what it stops owning.
func removeRetiredDetailPages(output string, rows []equivalentRow) error {
	live := make(map[string]bool, len(rows))
	for index := range rows {
		live[rows[index].Slug] = true
	}
	root := filepath.Join(output, filepath.FromSlash(versionPath(equivalentsDirectory)))
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || live[entry.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// countEquivalentRows counts the rows a reviewer has mapped to an intent, and
// the rows that carry at least one vendor command. It is the one counter of the
// two populations: the facts snapshot publishes them, and the page shows the
// published values.
func countEquivalentRows(rows []equivalentRow, vendors []string) (reviewed, vendorCLI int) {
	for index := range rows {
		if len(rows[index].Entries) != 0 {
			reviewed++
		}
		if rows[index].hasVendorCommands(vendors) {
			vendorCLI++
		}
	}
	return reviewed, vendorCLI
}

// countVendorCoverage counts, for one vendor, the rows that list at least one of
// its commands and the command lines those rows list. It is the one counter of
// a coverage card: the facts snapshot publishes both, and the card shows the
// published values.
func countVendorCoverage(rows []equivalentRow, vendor string) (commands, lines int) {
	for index := range rows {
		count := len(rows[index].vendorCommands(vendor))
		lines += count
		if count != 0 {
			commands++
		}
	}
	return commands, lines
}

// countEquivalentGroup counts the rows of one verb's table that carry a vendor
// command, and the rows a reviewer has mapped. It is the one counter of a
// group's summary: the facts snapshot publishes both, and the summary shows the
// published values.
func countEquivalentGroup(group equivalentGroup, vendors []string) (equivalent, reviewed int) {
	for _, row := range group.Rows {
		direct := row.directMatches()
		if direct.hasVendorCommands(vendors) {
			equivalent++
		}
		if len(row.Entries) != 0 {
			reviewed++
		}
	}
	return equivalent, reviewed
}

// vendorCoverageKey answers the snapshot key of one figure of a vendor's
// coverage card: field is "commands" or "lines" (factsVendorCoverage).
func vendorCoverageKey(vendor, field string) string {
	return "equivalents.vendors." + vendor + "." + field
}

// equivalentGroupKey answers the snapshot key of one figure of a verb's table:
// field is "equivalent", "reviewed" or "total" (factsEquivalentGroup).
func equivalentGroupKey(label, field string) string {
	return "equivalents.groups." + commandSlug(label) + "." + field
}

// pluralFact answers one marked snapshot value followed by its unit, singular
// when the value is 1, the way plural spells a count.
func pluralFact(lookup *factLookup, key, unit string) string {
	value := lookup.plain(key)
	if value == "1" {
		return lookup.marked(key) + " " + unit
	}
	return lookup.marked(key) + " " + unit + "s"
}

// renderEquivalentIndex publishes the searchable map of every live command.
func renderEquivalentIndex(
	paths Paths, mapping *equivalentMapping, links pageLinks,
	rows []equivalentRow, vendorOnly []*equivalentEntry, vendors []string, snapshot siteFactSnapshot,
) (string, error) {
	shell := pageShell{
		Title: "Command Equivalents - Ze",
		Description: "Ze commands by task with side-by-side " +
			strings.Join(mapping.vendorLabels(vendors), ", ") + " equivalents.",
		Root:    equivalentsIndexRoot,
		Path:    equivalentsIndexDest,
		Sidebar: pageSidebar(equivalentsIndexRoot, equivalentsIndexDest, links),
	}
	lookup := &factLookup{snapshot: snapshot}
	page := shell.render(equivalentIndexBody(mapping, rows, vendorOnly, vendors, lookup))
	mirror := equivalentIndexMirror(mapping, rows, vendorOnly, vendors, lookup)
	if err := lookup.failure(); err != nil {
		return "", err
	}
	if err := writePublishedPage(paths.Output, equivalentsIndexDest, page, mirror); err != nil {
		return "", err
	}
	return "/" + strings.TrimSuffix(equivalentsIndexDest, pageIndexFile), nil
}

// vendorLabels answers the short names of several vendors, in the given order.
func (mapping *equivalentMapping) vendorLabels(vendors []string) []string {
	labels := make([]string, 0, len(vendors))
	for _, vendor := range vendors {
		labels = append(labels, mapping.vendorLabel(vendor))
	}
	return labels
}

// equivalentIndexBody renders the index between <main> and </main>.
//
// The headline counts are the facts snapshot's, each inside its marker: the
// snapshot counts them once (factsFromCommandSurfaces), so this page and every
// other page that names one show the same published value.
func equivalentIndexBody(
	mapping *equivalentMapping, rows []equivalentRow,
	vendorOnly []*equivalentEntry, vendors []string, lookup *factLookup,
) string {
	var body textbuf.Buffer
	body.Byte('\n').Str(`<section aria-labelledby="command-equivalents-title" `).
		Str(`class="md-content command-equivalents reveal cat-operate">`).Byte('\n')
	body.Str(pageHero("Command Equivalents",
		"Find the task you want to perform. Each row shows the Ze command with its required values and filters. A dash means we have no documented match for that vendor.",
		"Reference", ` id="command-equivalents-title"`, heroClasses))
	body.Str("<p>").Str(html.EscapeString(mapping.reviewDate())).Str(" Check the family and session scope before a reset.</p>")
	body.Byte('\n').Str(`<div class="cmd-eq-stats">`).Byte('\n')
	writeStat(&body, lookup.marked("cli_commands"), "live Ze commands")
	writeStat(&body, lookup.marked("equivalents.vendor_cli"), "commands with vendor CLI")
	writeStat(&body, lookup.marked("equivalents.reviewed"), "reviewed command rows")
	writeStat(&body, lookup.marked("equivalents.mapping_entries"), "reviewed tasks")
	writeStat(&body, lookup.marked("equivalents.vendor_only"), "vendor-only tasks")
	body.Str("</div>\n")
	body.Str(equivalentCoverage(mapping, vendors, lookup))
	body.Str(equivalentVendorSelector(mapping, vendors))
	body.Str(equivalentSearchShelf(mapping, vendors))
	body.Str(equivalentSpotlight(mapping, rows, vendors))
	body.Str(equivalentConfiguration(mapping, vendors))
	body.Str(`<section class="cmd-eq-full-catalog" aria-labelledby="cmd-eq-full-catalog-title">`).Byte('\n')
	body.Str(`<h2 id="cmd-eq-full-catalog-title">Full live command catalog</h2>`).Byte('\n')
	body.Str("<p>Only direct matches appear here. For filtered views, see the tasks above.").
		Str(mapping.questionMarkNote()).Str("</p>")
	body.Str("<noscript><p>JavaScript is disabled. Browser find works across the ").
		Str("side-by-side command table.</p></noscript>\n")
	for _, group := range groupEquivalentRows(rows) {
		body.Str(equivalentIndexGroup(mapping, group, vendors, lookup))
	}
	body.Str(equivalentVendorOnly(mapping, vendorOnly, vendors))
	body.Str("</section>\n")
	body.Str(equivalentSources(mapping))
	body.Str("</section>\n")
	return body.String()
}

// writeStat writes one headline number of the index, given as its marked
// element.
func writeStat(out *textbuf.Buffer, marked, label string) {
	out.Str("<div><strong>").Str(marked).Str("</strong><span>").Str(html.EscapeString(label)).
		Str("</span></div>\n")
}

// equivalentGroup is one verb's worth of rows in the full catalog.
type equivalentGroup struct {
	Label string
	Rows  []*equivalentRow
}

// groupEquivalentRows splits the rows by their command's verb, in verb order.
func groupEquivalentRows(rows []equivalentRow) []equivalentGroup {
	byVerb := make(map[string][]*equivalentRow, len(rows))
	var verbs []string
	for index := range rows {
		row := &rows[index]
		if _, seen := byVerb[row.Group]; !seen {
			verbs = append(verbs, row.Group)
		}
		byVerb[row.Group] = append(byVerb[row.Group], row)
	}
	slices.Sort(verbs)
	groups := make([]equivalentGroup, 0, len(verbs))
	for _, verb := range verbs {
		groups = append(groups, equivalentGroup{Label: verb, Rows: byVerb[verb]})
	}
	return groups
}

// equivalentCoverage renders the per-vendor coverage panel. Every figure is the
// facts snapshot's, inside its marker (countVendorCoverage counts them).
func equivalentCoverage(mapping *equivalentMapping, vendors []string, lookup *factLookup) string {
	var panel textbuf.Buffer
	panel.Str(`<section class="cmd-eq-overview" aria-labelledby="cmd-eq-overview-title">`).Byte('\n')
	panel.Str(`<div class="cmd-eq-overview-copy">`).Byte('\n')
	panel.Str(`<h2 id="cmd-eq-overview-title">Where equivalents exist</h2>`).Byte('\n')
	panel.Str("<p>").Str(lookup.marked("equivalents.vendor_cli")).Str(" Ze commands have at least one vendor CLI ").
		Str("equivalent today. ").Str(lookup.marked("equivalents.reviewed")).Str(" commands have been reviewed for migration ").
		Str("intent, including gaps where a direct vendor command is not listed.</p>\n")
	if len(mapping.Configuration) > 0 {
		panel.Str(`<p>Jump to <a href="#`).Str(configurationAnchor).
			Str(`">configuration statements and editor commands</a> or the <a href="#cmd-eq-full-catalog-title">full command catalog</a>.</p>`)
	}
	panel.Str("</div>\n")
	panel.Str(`<div class="cmd-eq-coverage-grid" aria-label="Vendor equivalent coverage">`).Byte('\n')
	for _, vendor := range vendors {
		panel.Str("<article><span>").Str(html.EscapeString(mapping.vendorLabel(vendor))).Str("</span><strong>").
			Str(lookup.marked(vendorCoverageKey(vendor, "commands"))).Str("</strong><small>Ze ").
			Str(pluralFact(lookup, vendorCoverageKey(vendor, "commands"), "command")).Str(", ").
			Str(pluralFact(lookup, vendorCoverageKey(vendor, "lines"), "command line")).Str("</small></article>\n")
	}
	panel.Str(`<article class="cmd-eq-coverage-total"><span>Total</span><strong>`).
		Str(lookup.marked("equivalents.vendor_lines")).
		Str("</strong><small>vendor command lines</small></article>\n")
	panel.Str("</div>\n</section>\n")
	return panel.String()
}

// equivalentVendorSelector renders the control that hides and shows columns.
func equivalentVendorSelector(mapping *equivalentMapping, vendors []string) string {
	labels := mapping.vendorLabels(vendors)
	preferred := labels[0]
	for _, vendor := range vendors {
		if vendor == "vyos" {
			preferred = mapping.vendorLabel(vendor)
		}
	}
	return `<div class="column-selector cmd-eq-column-selector" data-column-selector ` +
		`data-column-selector-target=".command-equivalents .cmd-eq-table" ` +
		`data-column-selector-columns="` + html.EscapeString(strings.Join(labels, ",")) + `" ` +
		`data-column-selector-default="` + html.EscapeString(preferred) + `" ` +
		`data-column-selector-mode="buttons" data-column-selector-actions="true" ` +
		`data-column-selector-label="Compare vendors" data-column-selector-kind="vendors">` +
		`<p class="column-selector-status" data-column-selector-status aria-live="polite"></p>` +
		"</div>\n"
}

// equivalentSearchShelf renders the search box above the tables.
func equivalentSearchShelf(mapping *equivalentMapping, vendors []string) string {
	var shelf textbuf.Buffer
	shelf.Str(`<section class="cmd-eq-search-shelf" aria-labelledby="cmd-eq-search-title">`).Byte('\n')
	shelf.Str(`<h2 id="cmd-eq-search-title">Search the command map</h2>`).Byte('\n')
	shelf.Str(`<p class="cmd-eq-panel-note">Search every generated Ze command, reviewed `).
		Str(`mapping note, and listed vendor command. Rows without vendor CLI remain visible in the `).
		Str("full catalog so missing coverage is explicit.</p>\n")
	shelf.Str(`<div class="cmd-eq-search-wrap">`).Byte('\n')
	shelf.Str(`<input id="cmd-eq-search" type="search" autocomplete="off" placeholder="Search Ze, `).
		Str(html.EscapeString(strings.Join(mapping.vendorLabels(vendors), ", "))).
		Str(` commands..." aria-label="Search command equivalents" />`).Byte('\n')
	shelf.Str(`<div id="cmd-eq-search-count" class="cmd-eq-search-count" aria-live="polite"></div>`).Byte('\n')
	shelf.Str("</div>\n</section>\n")
	return shelf.String()
}

// equivalentIndexGroup renders one verb's table inside the full catalog. Its
// summary counts are the facts snapshot's, inside their markers
// (countEquivalentGroup counts them); which of them the summary names follows
// the published values.
func equivalentIndexGroup(
	mapping *equivalentMapping, group equivalentGroup, vendors []string, lookup *factLookup,
) string {
	equivalent := lookup.plain(equivalentGroupKey(group.Label, "equivalent"))
	reviewed := lookup.plain(equivalentGroupKey(group.Label, "reviewed"))
	var counts []string
	if equivalent != "0" {
		counts = append(counts, lookup.marked(equivalentGroupKey(group.Label, "equivalent"))+" equivalent")
	}
	if reviewed != "0" && reviewed != equivalent {
		counts = append(counts, lookup.marked(equivalentGroupKey(group.Label, "reviewed"))+" reviewed")
	}
	counts = append(counts, lookup.marked(equivalentGroupKey(group.Label, "total"))+" total")

	var out textbuf.Buffer
	out.Str(`<details class="cmd-eq-group" id="cmd-eq-group-`).Str(commandSlug(group.Label)).Str(`" open>`).Byte('\n')
	out.Str("<summary>").Str(html.EscapeString(group.Label)).Str(` <span class="cmd-eq-count">`).
		Str(strings.Join(counts, ", ")).Str("</span></summary>\n")
	out.Str(equivalentTable(mapping, catalogTasks(group.Rows, vendors), vendors, true))
	out.Str("</details>\n")
	return out.String()
}

// searchText answers the lowercase haystack the page's own filter searches.
func (row *equivalentRow) searchText(vendors []string) string {
	// Both halves of the command's help are indexed. A reader searching this
	// page wants the most text, and the long form is where a command names the
	// thing an operator remembers it by.
	terms := []string{
		row.Command.Path, row.Command.Usage, row.Command.ShortHelp,
		row.Command.Description, row.Command.Mode, row.Command.WireMethod, row.Group,
	}
	for _, entry := range row.Entries {
		terms = append(terms, entry.Intent, entry.Category, entry.Notes, row.typedTask(entry))
	}
	for _, vendor := range vendors {
		for _, item := range row.vendorCommands(vendor) {
			terms = append(terms, vendor, item.Command.Command, item.Command.Confidence)
		}
	}
	return strings.ToLower(strings.Join(strings.Fields(strings.Join(terms, " ")), " "))
}

// equivalentVendorOnly renders the intents no Ze command answers yet.
func equivalentVendorOnly(mapping *equivalentMapping, entries []*equivalentEntry, vendors []string) string {
	if len(entries) == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Str(`<details class="cmd-eq-group cmd-eq-vendor-only" id="cmd-eq-vendor-only" open>`).Byte('\n')
	out.Str("<summary>Vendor-only gaps</summary>\n")
	out.Str(`<div class="cmd-eq-table-wrap">`).Byte('\n')
	out.Str(`<table class="cmd-eq-table cmd-eq-compact"><thead><tr><th>Intent</th>`)
	for _, vendor := range vendors {
		out.Str(`<th><span class="concept-software">`).Str(html.EscapeString(mapping.vendorLabel(vendor))).Str("</span></th>")
	}
	out.Str("<th>Notes</th></tr></thead><tbody>\n")
	for _, entry := range entries {
		out.Str("<tr><td><strong>").Str(html.EscapeString(entry.Intent)).Str(`</strong><span class="cmd-mode">`).
			Str(html.EscapeString(entry.Category)).Str("</span></td>")
		for _, vendor := range vendors {
			out.Str("<td>")
			rows := entry.Vendors[vendor]
			if len(rows) == 0 {
				out.Str(`<span class="cmd-no-equivalent">-</span>`)
			}
			for _, item := range rows {
				out.Str(`<div class="cmd-compact-command"><code>`).Str(html.EscapeString(item.Command)).
					Str("</code>").Str(vendorLineMarks(item)).Str("</div>")
			}
			out.Str("</td>")
		}
		out.Str("<td>").Str(html.EscapeString(entry.Notes)).Str("</td></tr>\n")
	}
	out.Str("</tbody></table></div></details>\n")
	return out.String()
}

// equivalentSources renders the vendor documents the curation cites.
func equivalentSources(mapping *equivalentMapping) string {
	var out textbuf.Buffer
	out.Str(`<details class="cmd-eq-sources"><summary>Data sources and confidence</summary>`).Byte('\n')
	out.Str("<p>Source links and confidence labels are shown on each command detail page. ").
		Str("Configuration statements and editor commands link directly to the vendor documentation.</p>\n")
	out.Str("<h2>Vendor documents</h2>\n")
	for _, id := range mapping.vendorIDs() {
		vendor := mapping.Vendors[id]
		out.Str("<h3>").Str(html.EscapeString(vendor.Label)).Str("</h3><ul>\n")
		for _, document := range vendor.Documentation {
			out.Str(`<li><a href="`).Str(html.EscapeString(document.URL)).Str(`" target="_blank" rel="noopener">`).
				Str(html.EscapeString(document.Label)).Str("</a> <code>").Str(html.EscapeString(document.ID)).
				Str("</code></li>\n")
		}
		out.Str("</ul>\n")
	}
	out.Str("</details>\n")
	return out.String()
}

// equivalentIndexMirror renders the index page's index.md sibling, with the
// snapshot's plain values where the page shows its marked ones.
func equivalentIndexMirror(
	mapping *equivalentMapping, rows []equivalentRow,
	vendorOnly []*equivalentEntry, vendors []string, lookup *factLookup,
) string {
	var out textbuf.Buffer
	out.Str("# Command Equivalents\n\n").Str(mapping.reviewDate()).Str(" Check the family and session scope before a reset.\n\n")
	out.Str(lookup.plain("cli_commands")).Str(" live Ze commands. ").Str(lookup.plain("equivalents.vendor_cli")).
		Str(" have vendor CLI today. ").Str(lookup.plain("equivalents.reviewed")).Str(" have been reviewed for migration ").
		Str("intent. Vendor commands are curated migration hints, not exhaustive vendor CLI catalogs.\n\n")
	out.Str("## Commands with vendor CLI\n\nEach row covers one task.").Str(mapping.questionMarkNote()).Str("\n\n")
	writeTaskMirror(&out, mapping, equivalentTasks(rows, vendors), vendors, false)
	if len(mapping.Configuration) > 0 {
		out.Str("\n## ").Str(configurationHeading).Str("\n\n").Str(configurationNote).Str("\n\n")
		writeTaskMirror(&out, mapping, mapping.Configuration, vendors, false)
	}
	out.Str("\n## Full live command catalog\n\n")
	out.Str("Only direct matches appear here. For filtered views, see the tasks above.").
		Str(mapping.questionMarkNote()).Str("\n\n")
	for _, group := range groupEquivalentRows(rows) {
		out.Str("\n### ").Str(group.Label).Str("\n\n")
		writeTaskMirror(&out, mapping, catalogTasks(group.Rows, vendors), vendors, true)
	}
	if len(vendorOnly) != 0 {
		out.Str("\n## Vendor-only gaps\n\n")
		out.Str("| Intent | ").Str(strings.Join(mapping.vendorLabels(vendors), " | ")).Str(" | Notes |\n")
		out.Str("| --- | ").Str(strings.Repeat("--- | ", len(vendors))).Str("--- |\n")
		for _, entry := range vendorOnly {
			out.Str("| ").Str(markdownCell(entry.Intent))
			for _, vendor := range vendors {
				out.Str(" | ").Str(vendorOnlyMirrorCell(entry.Vendors[vendor]))
			}
			out.Str(" | ").Str(markdownCell(entry.Notes)).Str(" |\n")
		}
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// vendorOnlyMirrorCell keeps multi-line instructions in the order they are typed.
func vendorOnlyMirrorCell(commands []equivalentCommand) string {
	if len(commands) == 0 {
		return "-"
	}
	spans := make([]string, 0, len(commands))
	for _, item := range commands {
		span := markdownCellCode(item.Command) + configurationModeNote(item)
		if item.Confidence == confidenceUnknown {
			span += " ?"
		}
		if item.Notes != "" {
			span += " " + markdownCell(item.Notes)
		}
		spans = append(spans, span)
	}
	return strings.Join(spans, "<br>")
}

// Design: website/AI.md -- vendor comparisons by task in HTML and Markdown.
// Related: equivalents.go joins tasks to the live command catalog.
package site

import (
	"html"
	"strings"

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
<p class="cmd-eq-panel-note">Each row covers one task. Open details for differences and sources. A question mark means the vendor lists the command but we could not confirm its behavior.</p>
` + equivalentTable(mapping, tasks, vendors, false) + "</details>\n"
}

const configurationNote = "In the Ze editor, use set to edit the candidate configuration, show | compare to review it and commit now to apply it. Outside the editor, create interface and set sysctl act immediately. Use request commit start <name> to queue BGP updates and request commit end <name> to send them."

func equivalentConfiguration(mapping *equivalentMapping, vendors []string) string {
	if len(mapping.Configuration) == 0 {
		return ""
	}
	return `<details class="cmd-eq-group" id="configuration-statements" open><summary>Configuration statements</summary>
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
				if line.Confidence == confidenceUnknown {
					out.Str(` <span title="Behavior undocumented">?</span>`)
				}
				if line.Notes != "" {
					out.Str(` <span class="cmd-note">`).Str(html.EscapeString(line.Notes)).Str("</span>")
				}
				out.Str("</div>")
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

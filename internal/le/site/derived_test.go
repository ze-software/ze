// Design: website/AI.md -- llms.txt is the one denormalized answer for a machine reader
package site

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// llmsPaths lays out one artifact carrying every data file llms.txt reads.
//
// The five files a page family owns are this checkout's own committed sources,
// so the sections derived from them are the ones the site really publishes. The
// three a later phase produces are small fixtures, because no producer writes
// them yet: phase 7 writes the plugin registry, phase 9 the facts snapshot, and
// the configuration reference the YANG tree.
func llmsPaths(t *testing.T) Paths {
	t.Helper()
	paths := commandSurfacePaths(t)
	root := repositoryRoot(t)
	shareCheckoutDerivations(t)
	for _, name := range []string{featuresFile, dependencyFile, navFile} {
		copyFixture(t, filepath.Join(root, "website", filepath.FromSlash(name)),
			filepath.Join(paths.Output, filepath.FromSlash(name)))
	}
	writeArtifactFile(t, paths.Output, factsFile, `{"cli_commands":402,"cli_groups":45,"config_sections":36,
		"dependencies":42,"changes":37,"features":{"core_experimental":52},
		"equivalents":{"mapping_entries":3,"reviewed":2,"vendor_cli":2,"vendor_only":1},
		"tests":{"unit_display":"23,700+","fuzz_display":"78","e2e_display":"1,700+"},
		"interop":{"scenarios":130,"scenarios_display":"130","suite_count":8,"target_display":"9"},
		"plugin_registrations":1,"generated_at":"2026-08-27"}`)
	addPageLocalCounts(t, paths.Output)
	writeArtifactFile(t, paths.Output, pluginFile, `[{"name":"bfd",
		"description":"Bidirectional Forwarding Detection (RFC 5880, 5881, 5883)",
		"config_roots":["bfd"],"dependencies":[],"optional_dependencies":[],
		"source_dir":"internal/component/bfd","yang_files":["a.yang","b.yang"]}]`)
	writeArtifactFile(t, paths.Output, configTreeFile, `{"bgp":{"kind":"container",
		"description":"BGP speaker configuration.","children":[{"name":"group"},{"name":"neighbor"}]}}`)
	return paths
}

// addPageLocalCounts adds to the snapshot in output the per-group and
// per-vendor counts the build derives from the fixture catalog and vendor map
// (factsFromCommandSurfaces), so the command pages find a value for every group
// and vendor they show, while the headline values the fixture states stay its
// own.
func addPageLocalCounts(t *testing.T, output string) {
	t.Helper()
	derived := siteFacts{Sources: map[string]string{}}
	if err := factsFromCommandSurfaces(output, &derived); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(output, filepath.FromSlash(factsFile))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(content, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["cli_group_commands"] = derived.CLIGroupCommands
	equivalents, isObject := snapshot["equivalents"].(map[string]any)
	if !isObject {
		t.Fatalf("the fixture snapshot holds no equivalents section: %s", content)
	}
	equivalents["groups"] = derived.Equivalents.Groups
	equivalents["vendors"] = derived.Equivalents.Vendors
	equivalents["vendor_lines"] = derived.Equivalents.VendorLines
	merged, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	writeArtifactFile(t, output, factsFile, string(merged))
}

// writeArtifactFile puts one data file into an artifact.
func writeArtifactFile(t *testing.T, output, name, content string) {
	t.Helper()
	path := filepath.Join(output, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// llmsSection matches a top-level heading of llms.txt.
var llmsSection = regexp.MustCompile(`(?m)^(#|##) .+$`)

// VALIDATES: llms.txt carries every section the retired renderer emitted, not
// the command section alone.
//
// This is the second live regression phase 4 closes. Since the interpreter
// cutover, internal/le/doc/yangcontract wrote the whole file from the command catalog:
// the published file is 1035 lines and the one a Go build produced was 399,
// carrying one of its eighteen sections. Nothing noticed, because no check
// answers for a published file that is not a route.
func TestLLMSCarriesEverySectionThePublishedFileHas(t *testing.T) {
	paths := llmsPaths(t)

	routes, err := renderLLMS(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 0 {
		t.Errorf("the llms producer claimed %v; llms.txt is a published file, not a route", routes)
	}
	content := readArtifact(t, paths.Output, llmsFile)
	got := llmsSection.FindAllString(content, -1)
	want := strings.Split(strings.TrimSpace(readFixture(t, "published-llms-sections.txt")), "\n")
	if len(got) != len(want) {
		t.Fatalf("llms.txt carries %d sections and the published file carries %d:\ngot  %v\nwant %v",
			len(got), len(want), got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("section %d is %q, the published file has %q", index+1, got[index], want[index])
		}
	}
}

// VALIDATES: each restored section states the facts it exists to carry.
//
// A section heading with nothing under it would satisfy the test above, so each
// section is checked for one fact only its own input can produce.
func TestEachLLMSSectionCarriesItsOwnInput(t *testing.T) {
	paths := llmsPaths(t)
	if _, err := renderLLMS(paths); err != nil {
		t.Fatal(err)
	}
	content := readArtifact(t, paths.Output, llmsFile)

	for _, fact := range []struct{ section, evidence string }{
		{"Product snapshot", "52 shipped or experimental feature cards, 402 CLI commands"},
		{"Quality and verification model", "`./le verify worktree` runs the whole native verification"},
		{"Comparison positioning", "Ze is compared with VyOS, freeRtr, osvbng and Teraplane"},
		{"Feature inventory", "- MCP Integration [automate, partial]: Connect an AI client to Ze to inspect routes and run commands.; Evidence https://ze-software.net/release/master/reference/feature-status/#feature-mcp-integration; chips: Streamable HTTP, OAuth 2.1"},
		{"Configuration model roots", "- `bgp`: BGP speaker configuration. Children: group, neighbor."},
		{"Plugin registry", "- `bfd`: Bidirectional Forwarding Detection"},
		{"CLI command surface", "- `show bgp` (read-only; wire ze-bgp:overview"},
		{"Vendor command equivalents", "Ze: `show bgp`. Junos MX: `show bgp summary` (operational, verified)"},
		{"Dependency rationale", "- `charm.land/bubbletea/v2`: The Elm-style TUI framework"},
		{"Complete documentation index", "(web: https://ze-software.net/release/master/use-cases/route-server/)"},
		{"Page map", "(web: https://ze-software.net/release/master/guides/quickstart/)"},
	} {
		if !strings.Contains(content, fact.evidence) {
			t.Errorf("the %s section does not carry %q", fact.section, fact.evidence)
		}
	}
}

// VALIDATES: the page map states this build's own numbers, not the menu's prose.
//
// Five navigation descriptions name a count. website/data/nav.json names each
// one as a {{ze:<dotted.key>}} token, so no number is authored once and read
// for a year: the page map states the value this build published, plain.
func TestThePageMapTakesItsCountsFromTheFactsSnapshot(t *testing.T) {
	paths := llmsPaths(t)
	writeArtifactFile(t, paths.Output, factsFile, `{"cli_commands":7,"config_sections":36,
		"dependencies":3,"changes":9,"features":{"core_experimental":5},
		"tests":{"unit_display":"1","fuzz_display":"2","e2e_display":"3"},
		"interop":{"scenarios":4,"scenarios_display":"4","suite_count":2,"target_display":"5"},
		"plugin_registrations":1,"generated_at":"2026-08-27"}`)

	if _, err := renderLLMS(paths); err != nil {
		t.Fatal(err)
	}
	content := readArtifact(t, paths.Output, llmsFile)
	for _, fresh := range []string{
		"Explore 5 features by category and maturity",
		"7 commands, generated from Ze's live binary",
		"3 direct packages, generated from go.mod",
		"36 sections, generated from Ze's YANG schemas",
		"9 update reports, what shipped",
	} {
		if !strings.Contains(content, fresh) {
			t.Errorf("the page map does not carry %q", fresh)
		}
	}
}

// VALIDATES: an input llms.txt states a fact from stops the build when it is
// absent, rather than leaving the section out.
//
// A file that reads complete and states less than it claims is the exact defect
// this phase closes, so a missing input is a refusal and not a shorter file.
func TestAMissingLLMSInputStopsTheBuild(t *testing.T) {
	paths := llmsPaths(t)
	absent := filepath.Join(paths.Output, filepath.FromSlash(pluginFile))
	if err := os.Remove(absent); err != nil {
		t.Fatal(err)
	}

	_, err := renderLLMS(paths)
	if err == nil {
		t.Fatal("llms.txt was published without its plugin registry rather than refused")
	}
	if !strings.Contains(err.Error(), pluginFile) {
		t.Errorf("the refusal does not name the missing input: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, llmsFile)); !os.IsNotExist(err) {
		t.Errorf("a partial llms.txt was written before the refusal: %v", err)
	}
}

// VALIDATES: the llms.txt command line carries the whole declared summary, with
// no character budget and no ellipsis (AC-9).
//
// The line used to hold 170 characters of one authored string, cut at a word
// boundary and closed with "...". A machine reader met a sentence that stopped
// mid-clause. The summary is declared as one line now, so the whole of it is
// what the line carries.
func TestLLMSCommandLineCarriesWholeSummary(t *testing.T) {
	paths := llmsPaths(t)
	summary := "Show every row of the test table, with the address family it belongs to, " +
		"the number of answers it has produced since the last clear, and the peer that " +
		"originated it, in the order the table holds them."
	writeCatalog(t, paths.Output, `[{"path":"show test","mode":"read-only",
		"wire-method":"ze-test:rows","short-help":"`+summary+`",
		"description":"The count column never restarts on its own."}]`)

	if _, err := renderLLMS(paths); err != nil {
		t.Fatal(err)
	}
	content := readArtifact(t, paths.Output, llmsFile)

	if len(summary) <= 170 {
		t.Fatalf("the fixture summary is %d characters, which the retired cut would not have trimmed",
			len(summary))
	}
	line := markdownVisibleText(t, commandLineOf(t, content, "show test"))
	if !strings.Contains(line, summary) {
		t.Errorf("llms.txt does not carry the whole summary:\n%s", commandLineOf(t, content, "show test"))
	}
	if strings.Contains(line, "...") {
		t.Errorf("the command line was cut and closed with an ellipsis:\n%s", line)
	}
	if strings.Contains(line, "never restarts on its own") {
		t.Errorf("the command line carries the long form, which the detail page renders:\n%s", line)
	}
}

// commandLineOf answers the llms.txt line naming one command.
func commandLineOf(t *testing.T, content, path string) string {
	t.Helper()
	for line := range strings.SplitSeq(content, "\n") {
		if strings.HasPrefix(line, "- `"+path+"` (") {
			return line
		}
	}
	t.Fatalf("llms.txt carries no line for %q", path)
	return ""
}

// VALIDATES: AC-17. llms.txt states the snapshot's plain values, the display
// form included where the pages show one.
//
// The method states a snapshot whose display forms differ from the raw counts
// beside them (120+ scenarios over 130 directories, 11 plugin registrations
// over a one-entry registry), and asks the file for the snapshot's plain
// figures, for neither recount, and for no marked span.
func TestLLMSAndMirrorsCarryPlainSnapshotValues(t *testing.T) {
	paths := llmsPaths(t)
	writeArtifactFile(t, paths.Output, factsFile, `{"cli_commands":402,"config_sections":36,
		"dependencies":42,"changes":37,"features":{"core_experimental":52},
		"tests":{"unit_display":"23,700+","fuzz_display":"78","e2e_display":"1,700+"},
		"interop":{"scenarios":130,"scenarios_display":"120+","suite_count":8,"target_display":"9"},
		"plugin_registrations":11,"generated_at":"2026-08-27"}`)

	if _, err := renderLLMS(paths); err != nil {
		t.Fatal(err)
	}
	content := readArtifact(t, paths.Output, llmsFile)
	for _, want := range []string{"120+ interop scenarios across 8 lab suites", "main recorded set has 9 test images", "11 plugin registrations",
		"23,700+ unit tests", "402 CLI commands"} {
		if !strings.Contains(content, want) {
			t.Errorf("llms.txt does not state %q", want)
		}
	}
	for _, recount := range []string{"130 interop scenarios", " 1 plugin registrations", "data-ze-stat"} {
		if strings.Contains(content, recount) {
			t.Errorf("llms.txt states %q rather than the snapshot's plain value", recount)
		}
	}
}

// VALIDATES: AC-19. Each module line of "Dependency rationale" states the
// module's licence identifier after its why sentence, so the line still opens
// with the module and its why, and neither a linked module nor a work that is
// not a module appears there.
//
// The method publishes the credited declaration of the dependency page's
// tests in place of the checkout's, renders llms.txt, and reads the section
// alone, from its heading to the next one.
func TestLLMSDependenciesStateEachLicence(t *testing.T) {
	paths := llmsPaths(t)
	writeArtifactFile(t, paths.Output, dependencyFile, creditedDeclaration)

	if _, err := renderLLMS(paths); err != nil {
		t.Fatal(err)
	}
	content := readArtifact(t, paths.Output, llmsFile)
	start := strings.Index(content, "## Dependency rationale\n")
	if start < 0 {
		t.Fatal("llms.txt carries no Dependency rationale section")
	}
	section := content[start:]
	if end := strings.Index(section[len("## "):], "\n## "); end >= 0 {
		section = section[:len("## ")+end]
	}
	for _, line := range []string{
		"- `example.com/alpha`: Alpha. Licence: `MIT`.\n",
		"- `example.com/gpl`: Lints. Licence: `GPL-3.0`.\n",
	} {
		if !strings.Contains(section, line) {
			t.Errorf("the section does not carry the line\n  %s\nit reads\n%s", line, section)
		}
	}
	for _, absent := range []string{"example.com/indirect", "Go standard library and runtime", "Copied writer"} {
		if strings.Contains(section, absent) {
			t.Errorf("the section lists %q, which is not a direct module", absent)
		}
	}
}

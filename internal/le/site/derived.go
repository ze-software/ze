// Design: website/AI.md -- llms.txt is the one denormalized answer for a machine reader
// Detail: llmsdata.go loads the inputs; catalog.go the live commands; docsmanifest.go the page list.
// Related: commands.go and equivalents.go publish the same commands as pages.
package site

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// llms.txt is registered from here, so a build discovers it through the
// registry rather than through a call the build states by name.
//
// It answers NO route: it is a published file, not a page, so the coverage
// arithmetic must not count it. AC-16 gives the named non-route artifacts their
// own check in phase 10.
func init() {
	registerProducer(Producer{Name: "llms", OnVersionChange: true, Render: renderLLMS})
}

// llmsFile is the published path of the denormalized machine-reader answer.
const llmsFile = "llms.txt"

// renderLLMS publishes llms.txt.
//
// The file is ONE producer's output. Before this, internal/le/doc/yangcontract wrote it
// from the command catalog alone, which cut it from 1035 lines to 399 and lost
// seventeen of its eighteen sections. A second writer for one path means the
// last writer wins and nothing says which one ran.
func renderLLMS(paths Paths) ([]string, error) {
	inputs, err := loadLLMSInputs(paths)
	if err != nil {
		return nil, err
	}
	snapshot, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	lookup := &factLookup{snapshot: snapshot}
	var out textbuf.Buffer
	writeLLMSIntro(&out)
	writeLLMSProductSnapshot(&out, lookup)
	writeLLMSQualityModel(&out, inputs)
	writeLLMSComparison(&out)
	writeLLMSFeatures(&out, inputs)
	writeLLMSConfigRoots(&out, inputs)
	writeLLMSPlugins(&out, inputs)
	writeLLMSCommands(&out, inputs)
	writeLLMSEquivalents(&out, inputs)
	writeLLMSDependencies(&out, inputs)
	if err := writeLLMSDocumentation(&out, paths); err != nil {
		return nil, err
	}
	if err := writeLLMSPageMap(&out, inputs, snapshot); err != nil {
		return nil, err
	}
	if err := lookup.failure(); err != nil {
		return nil, err
	}

	content := strings.TrimRight(out.String(), "\n") + "\n"
	path := filepath.Join(paths.Output, llmsFile)
	if err := writeAtomicFile(path, []byte(content), 0o644); err != nil {
		return nil, err
	}
	return nil, nil
}

// writeLLMSIntro states what this file is and how to read it.
func writeLLMSIntro(out *textbuf.Buffer) {
	out.Str("# Ze\n\n")
	out.Str("> Ze is an open-source configuration and protocol engine. The network operating ").
		Str("system built on it speaks BGP, manages Linux interfaces, programs the FIB, and serves the ").
		Str("same YANG-modeled configuration through CLI, SSH, web, API, and MCP. Its core holds the ").
		Str("supervisor, message bus, config provider, and plugin manager; protocols and services arrive ").
		Str("as subsystems or plugins.\n\n")
	out.Str("Pre-release: no tagged versions yet, built continuously from the main branch. ").
		Str("AGPLv3 open source. See the ExaBGP [migration path](").
		Str(mirrorURL("use-cases/exabgp-migration/")).Str(").\n\n")
	out.Str("This file collects information for AI tools in one place. It describes the product ").
		Str("and lists the website pages, so common questions should not require ").
		Str("fetching many separate pages. Page links still point at Markdown `index.md` files first, ").
		Str("with rendered web URLs beside them for humans. Full combined Markdown archive: [llms-full.txt](").
		Str(siteBase).Str("llms-full.txt); XML sitemap: [sitemap.xml](").Str(siteBase).Str("sitemap.xml).\n\n")
}

// writeLLMSProductSnapshot states what Ze is, in numbers this build derived.
//
// Every number is the facts snapshot's plain value, and where the pages show a
// display form (a floor with a plus) this file states that same form, so a
// reader comparing the two meets one figure.
func writeLLMSProductSnapshot(out *textbuf.Buffer, lookup *factLookup) {
	out.Str("## Product snapshot\n\n")
	out.Str("- Purpose: configuration and protocol engine for Linux routing, plus a network ").
		Str("operating system built on that core.\n")
	out.Str("- Protocols and subsystems in the shipped daemon: BGP, IS-IS, OSPF, BFD, static ").
		Str("routes, policy routing, FIB programming, interfaces, firewall, traffic control, DNS, DHCP, ").
		Str("NTP, IPsec, L2TP, PPPoE, telemetry, web UI, SSH CLI, MCP, and plugins.\n")
	out.Str("- Management interfaces: SSH CLI with commit and rollback, generated command ").
		Str("reference, server-rendered web workbench, looking glass, telemetry, gNMI, gRPC, MCP, ").
		Str("JSON/YAML/NDJSON/table output, and shell-like output pipes derived from the schema where ").
		Str("possible.\n")
	out.Str("- Dataplane: Linux netlink sockets, nftables, eBPF, AF_PACKET, psample, optional VPP ").
		Str("integrations, and namespace-aware testing.\n")
	out.Str("- Release state: pre-release, main-branch builds, no tagged stable release yet.\n")
	out.Str("- License and repos: AGPLv3. Canonical repository: ").Str(repositoryURL).Str(". Discord: ").
		Str(discordInvite).Str(".\n")
	out.Str("- Current generated counts: ").Str(lookup.plain("features.core_experimental")).
		Str(" shipped or experimental feature cards, ").
		Str(lookup.plain("cli_commands")).Str(" CLI commands, ").Str(lookup.plain("config_sections")).
		Str(" config sections, ").Str(lookup.plain("plugin_registrations")).Str(" plugin registrations, ").
		Str(lookup.plain("dependencies")).Str(" direct Go dependencies, ").Str(lookup.plain("changes")).
		Str(" update reports.\n")
	out.Str("- Test evidence counts: ").Str(lookup.plain("tests.unit_display")).Str(" unit tests, ").
		Str(lookup.plain("tests.fuzz_display")).Str(" fuzz targets, ").Str(lookup.plain("tests.e2e_display")).
		Str(" end-to-end transcript steps, ").Str(lookup.plain("interop.scenarios_display")).
		Str(" interop scenarios across ").Str(lookup.plain("interop.suite_count")).
		Str(" lab suites; the main recorded set has ").Str(lookup.plain("interop.target_display")).
		Str(" test images, and other suites use additional images.\n")
	out.Str("- Plans for the release and later improvements (a plan does not mean a feature is ready): [roadmap](").
		Str(siteBase).Str("project/roadmap/index.md), [snapshot JSON](").
		Str(siteBase).Str(roadmapDataFile).Str(").\n")
	out.Str("- Generated date: ").Str(lookup.plain("generated_at")).Str(".\n\n")
}

// writeLLMSQualityModel states how Ze proves what it claims, and with which
// commands a reader can re-run each layer.
//
// Every command here is an action this repository registers today. The retired
// renderer named eight `make` targets, and `make` went with the interpreter
// cutover, so a reader who copied that paragraph got "no rule to make target".
func writeLLMSQualityModel(out *textbuf.Buffer, inputs *llmsInputs) {
	tests := inputs.Facts.Tests
	out.Str("## Quality and verification model\n\n")
	out.Str("Ze tests behavior at several levels because bugs appear at different boundaries.\n\n")
	out.Str("- Local Go tests: package behavior, parser rules, encoders, state transitions, ").
		Str("validation paths, and error shapes. Current scale: ").Str(tests.UnitDisplay).Str(" unit tests.\n")
	out.Str("- Race, coverage, and fuzz: fuzz targets are normal Go tests with generated ").
		Str("input. Current scale: ").Str(tests.FuzzDisplay).Str(" fuzz targets.\n")
	out.Str("- gomu mutation checks: mutate production Go code and rerun tests to find weak ").
		Str("assertions. gomu is advisory, not the default CI gate.\n")
	out.Str("- Functional `.ci` transcripts: drive processes, CLI commands, files, HTTP, ").
		Str("syslog, peers, daemons, exits, and BGP wire expectations. BGP failures are decoded ").
		Str("structurally, not shown as raw hex only.\n")
	out.Str("- Browser `.wb` transcripts: drive the rendered web UI through real browser flows.\n")
	out.Str("- Editor `.et` transcripts: drive the headless interactive editor.\n")
	out.Str("- QEMU: runs Linux-only behavior from macOS or CI where netlink sockets, nftables, eBPF, ").
		Str("PPP, network namespaces, and kernel modules exist.\n")
	out.Str("- Interop: ").Int(int64(inputs.Facts.Interop.Scenarios)).Str(" scenarios across ").
		Int(int64(inputs.Facts.Interop.SuiteCount)).Str(" lab suites. The main recorded set has ").
		Str(inputs.Facts.Interop.TargetDisplay).Str(" test images; other suites use additional images. ").
		Str("Scenarios exchange messages with FRR, BIRD, GoBGP, Teraplane and other real daemons where applicable.\n")
	out.Str("- Verify workflow: `./le verify worktree` runs the whole native verification ").
		Str("population against a fixed commit in a detached worktree, writes stage logs under `tmp/`, ").
		Str("groups related failures, and prints narrow rerun commands. `./le repo` is the ").
		Str("narrower handoff gate.\n")
	out.Str("- Rule for regressions: do not hide a failure with a skip or loose assertion. ").
		Str("Test at the layer that can observe the behavior, add the narrow test, rerun it, ").
		Str("then rerun the gate that should have caught it.\n\n")
	out.Str("Useful commands: `go test -race -run TestName ./internal/...`, `./le test fuzz run`, ").
		Str("`gomu run`, `./le test bgp plugin 42 -v`, `./le test qemu netns`, ").
		Str("`./le test integration interop`, `./le verify evidence release-candidate`.\n\n")
}

// writeLLMSComparison states which daemons Ze is compared with, and on what
// evidence a comparison claim rests.
func writeLLMSComparison(out *textbuf.Buffer) {
	out.Str("## Comparison positioning\n\n")
	out.Str("- BGP comparison lens: Ze is compared with BIRD, FRR, OpenBGPD, GoBGP, bio-rd, ").
		Str("ExaBGP, RustyBGP, rustbgpd, and freeRtr across AFI/SAFI, core protocol, policy, security, ").
		Str("observability, APIs, operations, and best-path behavior.\n")
	out.Str("- Network OS lens: Ze is compared with VyOS, freeRtr, osvbng and Teraplane across routing, ").
		Str("interfaces, firewall, NAT, VPN, AAA, services, management APIs, automation, packaging, ").
		Str("observability, tests, and implementation model.\n")
	out.Str("- Evidence policy: capability claims should cite upstream code, official feature ").
		Str("documentation, or the integration layer that owns the behavior. `Unclear`, `Partial`, and ").
		Str("`Not found` are valid outcomes when evidence does not support a stronger claim.\n")
	out.Str("- Comparison pages are advice for product decisions, not marketing copy.\n\n")
}

// writeLLMSFeatures lists every feature card in the order website/data states.
func writeLLMSFeatures(out *textbuf.Buffer, inputs *llmsInputs) {
	out.Str("## Feature inventory\n\n")
	for index := range inputs.Features.Sections {
		section := &inputs.Features.Sections[index]
		if len(section.Cards) == 0 {
			continue // the page publishes no section its cards' state left empty
		}
		counts := make(map[string]int, 4)
		for cardIndex := range section.Cards {
			counts[cardStatus(section.Cards[cardIndex].state.String())]++
		}
		summary := make([]string, 0, len(counts))
		for _, status := range sortedStatuses(counts) {
			summary = append(summary, strconv.Itoa(counts[status])+" "+status)
		}
		out.Str("### ").Str(cleanInline(section.Heading)).Str(" (").Int(int64(len(section.Cards))).Str(" cards: ").
			Str(strings.Join(summary, ", ")).Str(")\n")
		if lead := cleanInline(section.Lead); lead != "" {
			out.Str(lead).Byte('\n')
		}
		for cardIndex := range section.Cards {
			out.Str(featureCardLine(&section.Cards[cardIndex])).Byte('\n')
		}
		out.Byte('\n')
	}
}

// cardStatus answers a card's status, defaulting to the one a card with none
// carries: a card that ships is the ordinary case and states nothing.
func cardStatus(status string) string {
	if status == "" {
		return "current"
	}
	return status
}

// sortedStatuses answers the statuses of one section in ascending order, so the
// count line is the same on every build.
func sortedStatuses(counts map[string]int) []string {
	statuses := make([]string, 0, len(counts))
	for status := range counts {
		statuses = append(statuses, status)
	}
	slices.Sort(statuses)
	return statuses
}

// featureCardLine writes one feature card as one line.
func featureCardLine(card *featureCard) string {
	line := "- " + cleanInline(card.Title) + " [" + cleanInline(orUncategorized(card.Category)) +
		", " + cardStatus(card.state.String()) + "]"
	parts := []string{cleanInline(card.Summary)}
	for index, id := range card.Features {
		parts = append(parts, cleanInline(card.evidenceLabel(index))+" "+siteBase+versionPath(featureEvidenceHref(id)))
	}
	if chips := cardChipNames(card); len(chips) != 0 {
		parts = append(parts, "chips: "+strings.Join(chips, ", "))
	}
	bullets := make([]string, 0, len(card.Bullets))
	for _, bullet := range card.Bullets {
		if cleaned := cleanInline(bullet); cleaned != "" {
			bullets = append(bullets, cleaned)
		}
	}
	if len(bullets) != 0 {
		parts = append(parts, strings.Join(bullets, "; "))
	}
	link := mirrorURL(card.Href)
	if strings.Contains(card.Href, "#") {
		// Heading IDs are generated by the HTML renderer.
		link = siteBase + versionPath(card.Href)
	}
	parts = append(parts, "link: "+link)
	return line + ": " + strings.Join(parts, "; ")
}

// cardChipNames answers the chip labels of one card, dropping the empty ones.
func cardChipNames(card *featureCard) []string {
	names := make([]string, 0, len(card.Chips))
	for _, chip := range card.Chips {
		if cleaned := cleanInline(chip.Text); cleaned != "" {
			names = append(names, cleaned)
		}
	}
	return names
}

// orUncategorized answers a category, or says the card declared none.
func orUncategorized(value string) string {
	if value == "" {
		return "uncategorized"
	}
	return value
}

// writeLLMSConfigRoots lists the top-level YANG config roots and their direct
// children, which is enough to orient without fetching the full reference.
func writeLLMSConfigRoots(out *textbuf.Buffer, inputs *llmsInputs) {
	out.Str("## Configuration model roots\n\n")
	out.Str("Top-level YANG-derived config roots. Child names are direct children only, ").
		Str("enough to orient without fetching the full reference.\n\n")
	names := make([]string, 0, len(inputs.ConfigTree))
	for name := range inputs.ConfigTree {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		node := inputs.ConfigTree[name]
		// The summary, then the explanation, each only where the root
		// declares it; a root declaring neither states its kind.
		description := trimInline(node.ShortHelp, 180)
		if explanation := trimInline(node.Description, 180); explanation != "" {
			if description != "" {
				description += " "
			}
			description += explanation
		}
		if description == "" {
			description = cleanInline(orConfigRoot(node.Kind))
		}
		children := make([]string, 0, len(node.Children))
		for _, child := range node.Children {
			children = append(children, cleanInline(child.Name))
		}
		listed := ""
		if len(children) != 0 {
			listed = strings.Join(children[:minimum(len(children), configChildrenListed)], ", ")
			if len(children) > configChildrenListed {
				listed += ", ..."
			}
		}
		listed = orNone(listed)
		out.Str("- `").Str(name).Str("`: ").Str(description).Str(" Children: ").Str(listed).Str(".\n")
	}
	out.Byte('\n')
}

// configChildrenListed bounds the children one root names, so a root with sixty
// leaves does not push the rest of the file out of a reader's window.
const configChildrenListed = 14

// minimum answers the smaller of two counts.
func minimum(left, right int) int {
	if left < right {
		return left
	}
	return right
}

// orConfigRoot answers a node's kind, or names it a config root.
func orConfigRoot(value string) string {
	if value == "" {
		return "config root"
	}
	return value
}

// writeLLMSPlugins lists every runtime plugin registration.
func writeLLMSPlugins(out *textbuf.Buffer, inputs *llmsInputs) {
	out.Str("## Plugin registry\n\n")
	out.Str("Each registration comes from the Go runtime registry. Config roots come from ").
		Str("plugin metadata and YANG files.\n\n")
	plugins := make([]registryPlugin, len(inputs.Plugins))
	copy(plugins, inputs.Plugins)
	sort.Slice(plugins, func(left, right int) bool { return plugins[left].Name < plugins[right].Name })
	for index := range plugins {
		plugin := &plugins[index]
		out.Str("- `").Str(cleanInline(plugin.Name)).Str("`: ").Str(trimInline(plugin.Description, 170)).
			Str(" Config roots: ").Str(joinOrNone(plugin.ConfigRoots)).Str(". Dependencies: ").
			Str(joinOrNone(plugin.Dependencies)).Str(". Optional: ").Str(joinOrNone(plugin.OptionalDependencies)).
			Str(". Start after (order only): ").Str(joinOrNone(plugin.StartAfter)).
			Str(". YANG files: ").Int(int64(len(plugin.YangFiles))).Str(". Source: `").
			Str(cleanInline(plugin.SourceDir)).Str("`.\n")
	}
	out.Byte('\n')
}

// joinOrNone writes a list for a reader, saying "none" rather than leaving the
// sentence to end on a colon.
func joinOrNone(values []string) string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := cleanInline(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return orNone(strings.Join(cleaned, ", "))
}

// writeLLMSCommands lists every live command, grouped by its verb.
//
// The section heading is `## CLI command surface` and each command is one `- `
// line opening with its path in a code span. Both are read back by the
// documentation drift check, which extracts this section by heading and each
// command's metadata from its line.
func writeLLMSCommands(out *textbuf.Buffer, inputs *llmsInputs) {
	commands := inputs.Commands
	modes := make(map[string]int, 4)
	byVerb := make(map[string][]*catalogCommand, 32)
	var verbs []string
	for index := range commands {
		command := &commands[index]
		modes[command.Mode]++
		verb, _, _ := strings.Cut(command.Path, " ")
		if _, seen := byVerb[verb]; !seen {
			verbs = append(verbs, verb)
		}
		byVerb[verb] = append(byVerb[verb], command)
	}
	slices.Sort(verbs)

	modeNames := make([]string, 0, len(modes))
	for mode := range modes {
		modeNames = append(modeNames, mode)
	}
	slices.Sort(modeNames)
	counted := make([]string, 0, len(modeNames))
	for _, mode := range modeNames {
		counted = append(counted, strconv.Itoa(modes[mode])+" "+mode)
	}

	out.Str("## CLI command surface\n\n")
	out.Str("The command catalog is generated from `ze help command '|' json`, not ").Str("hand-written. Modes: ").
		Str(strings.Join(counted, ", ")).Str(".\n")
	out.Str("`daemon` commands require a running Ze daemon. `read-only` commands query ").
		Str("state. `offline` commands can run without daemon state. `pipes` groups operators as ").
		Str("`always`, `with-rows`, `when-streaming`, or `local-only`; these qualifiers are part of ").
		Str("the contract. An operator absent from those groups is refused by name.\n\n")
	for _, verb := range verbs {
		group := byVerb[verb]
		out.Str("### `").Str(verb).Str("` commands (").Int(int64(len(group))).Str(")\n")
		for _, command := range group {
			// The whole summary, with no character budget: it is declared as
			// one line, so there is nothing left for a cut to do but stop a
			// sentence mid-clause.
			out.Str("- `").Str(command.Path).Str("` (").Str(commandMetadataLine(command)).Str("): ").
				Str(markdownProse(command.ShortHelp)).Byte('\n')
		}
		out.Byte('\n')
	}
}

// commandMetadataLine writes one command's whole contract as one clause.
func commandMetadataLine(command *catalogCommand) string {
	meta := []string{command.Mode}
	if command.WireMethod != "" {
		meta = append(meta, "wire "+command.WireMethod)
	}
	grouped := operatorsByAvailability(command)
	var pipeGroups []string
	for _, availability := range availabilityOrder {
		if names := grouped[availability]; len(names) != 0 {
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
			names = append(names, "`"+pipe.Name+"`")
		}
		meta = append(meta, "filters "+strings.Join(names, " "))
	}
	if len(command.Aliases()) != 0 {
		values := make([]string, 0, len(command.Aliases()))
		for _, alias := range command.Aliases() {
			values = append(values, "`"+alias.Name+"`=`"+alias.Expansion+"`")
		}
		meta = append(meta, "aliases "+strings.Join(values, ", "))
	}
	if len(command.ProviderPipes()) != 0 {
		values := make([]string, 0, len(command.ProviderPipes()))
		for _, pipe := range command.ProviderPipes() {
			values = append(values, pipe.Protocol+":`"+pipe.Name+"`")
		}
		meta = append(meta, "protocol-pipes "+strings.Join(values, " "))
	}
	if len(command.Args) != 0 {
		values := make([]string, 0, len(command.Args))
		for _, argument := range command.Args {
			values = append(values, argument.Name+":"+argument.Type)
		}
		meta = append(meta, "args "+strings.Join(values, ", "))
	}
	if command.Usage != "" {
		meta = append(meta, "usage `"+command.Usage+"`")
	}
	if len(command.Failures) != 0 {
		meta = append(meta, "failures "+llmsFailuresValue(command.Failures))
	}
	if len(command.Examples) != 0 {
		meta = append(meta, "examples "+llmsExamplesValue(command.Examples))
	}
	return strings.Join(meta, "; ")
}

// llmsExamplesValue encodes a command's declared canonical examples for one
// llms.txt metadata segment. Every field sits inside a code span so
// punctuation never splits the surrounding command line.
func llmsExamplesValue(examples []catalogExample) string {
	values := make([]string, 0, len(examples))
	for _, example := range examples {
		var item textbuf.Buffer
		item.Str(markdownCode(example.Command)).Str(" (").Str(markdownCode(example.Summary)).Byte(')')
		values = append(values, item.String())
	}
	return strings.Join(values, ", ")
}

// llmsFailuresValue encodes a command's declared failure modes for one llms.txt
// metadata segment. Every field sits inside a code span so punctuation inside
// messages, why prose, or fixes never splits the surrounding command line.
func llmsFailuresValue(failures []commandFailure) string {
	values := make([]string, 0, len(failures))
	for _, failure := range failures {
		var item textbuf.Buffer
		item.Str(markdownCode(failure.Message))
		if failure.Why != "" {
			item.Str(" (").Str(markdownCode(failure.Why)).Byte(')')
		}
		item.Str(" -> fix ").Str(markdownCode(failure.Fix))
		values = append(values, item.String())
	}
	return strings.Join(values, ", ")
}

// writeLLMSEquivalents lists the curated vendor command map.
func writeLLMSEquivalents(out *textbuf.Buffer, inputs *llmsInputs) {
	mapping := inputs.Equivalents
	vendors := mapping.vendorIDs()
	out.Str("## Vendor command equivalents\n\n")
	out.Str(cleanInline(mapping.Summary)).Byte('\n')
	out.Str("Updated: ").Str(cleanInline(mapping.Updated)).Str(".\n")
	rooted := make([]string, 0, len(vendors))
	for _, vendor := range vendors {
		rooted = append(rooted, mapping.vendorLabel(vendor)+" ("+mapping.Vendors[vendor].RootingModel+")")
	}
	out.Str("Vendors: ").Str(strings.Join(rooted, ", ")).Str(".\n\n")
	for index := range mapping.Entries {
		entry := &mapping.Entries[index]
		parts := []string{"- " + cleanInline(entry.Category) + ": " + cleanInline(entry.Intent)}
		ze := make([]string, 0, len(entry.Ze))
		for _, path := range entry.Ze {
			ze = append(ze, "`"+path+"`")
		}
		parts = append(parts, "Ze: "+strings.Join(ze, ", "))
		for _, vendor := range vendors {
			rows := entry.Vendors[vendor]
			if len(rows) == 0 {
				continue
			}
			lines := make([]string, 0, len(rows))
			for _, item := range rows {
				line := "`" + item.Command + "`"
				var meta []string
				if item.Mode != "" {
					meta = append(meta, item.Mode)
				}
				if item.Confidence != "" {
					meta = append(meta, item.Confidence)
				}
				if len(meta) != 0 {
					line += " (" + strings.Join(meta, ", ") + ")"
				}
				lines = append(lines, line)
			}
			parts = append(parts, mapping.vendorLabel(vendor)+": "+strings.Join(lines, "; "))
		}
		out.Str(strings.Join(parts, ". ")).Str(".\n")
	}
	out.Byte('\n')
}

// writeLLMSDependencies states why Ze takes each direct Go module, and under
// which licence. A line opens with the module and its why, so a reader that
// cuts it short still has the reason; the licence identifier follows, as the
// Dependencies page states it. The declaration's linked modules and its other
// works are not listed: this section answers why Ze takes each direct module.
func writeLLMSDependencies(out *textbuf.Buffer, inputs *llmsInputs) {
	out.Str("## Dependency rationale\n\n")
	out.Str("Direct Go modules are grouped by why Ze needs them. This is generated from ").
		Str("go.mod plus curated rationale, not copied from package names alone.\n\n")
	for index := range inputs.Dependencies.Categories {
		category := &inputs.Dependencies.Categories[index]
		out.Str("### ").Str(cleanInline(category.Name)).Str(" (").Int(int64(len(category.Modules))).Str(")\n")
		for moduleIndex := range category.Modules {
			module := &category.Modules[moduleIndex]
			out.Str("- `").Str(cleanInline(module.Module)).Str("`: ").Str(trimInline(module.Why, 240)).
				Str(" Licence: ").Str(llmsLicence(module.Licence)).Str(".\n")
		}
		out.Byte('\n')
	}
}

// llmsLicence answers the licence a "Dependency rationale" line states: the
// declared SPDX expression as code, or the page's own statement that the
// declaration records none, never an empty value that reads as no licence.
func llmsLicence(licence string) string {
	if licence == "" {
		return creditNotRecorded
	}
	return "`" + cleanInline(licence) + "`"
}

// writeLLMSPageMap lists the curated navigation, dropdown by dropdown.
func writeLLMSPageMap(out *textbuf.Buffer, inputs *llmsInputs, snapshot siteFactSnapshot) error {
	out.Str("## Page map\n\n")
	out.Str("Every link points to the page Markdown mirror first. The web URL is the ").
		Str("human-rendered version of the same page.\n\n")
	for index := range inputs.Nav.Dropdowns {
		dropdown := &inputs.Nav.Dropdowns[index]
		out.Str("## ").Str(dropdown.Label).Str("\n\n")
		for _, column := range dropdown.Columns {
			for _, entry := range column {
				if entry.LabelOnly != "" {
					out.Str("### ").Str(entry.LabelOnly).Byte('\n')
					continue
				}
				line, err := navEntryLine(entry, snapshot)
				if err != nil {
					return err
				}
				out.Str(line)
			}
		}
		out.Byte('\n')
	}
	out.Str("## More\n\n")
	for _, link := range inputs.Nav.TrailingLinks {
		out.Str("- [").Str(link.Label).Str("](").Str(mirrorURL(link.Href)).Str(") (web: ").Str(pageURL(link.Href)).
			Str(")\n")
	}
	out.Str("- [Discord](").Str(discordInvite).Str("): community and support\n")
	out.Str("- [GitHub](").Str(repositoryURL).Str("): canonical repository, issues, wiki\n")
	return nil
}

// navEntryLine writes one navigation entry, its description's tokens resolved
// to the facts snapshot's plain values.
//
// A menu description ages: "402 commands" is written once and read for a year,
// so nav.json names each number as a {{ze:<dotted.key>}} token, and the menu
// and this file state the value this build published.
func navEntryLine(entry navEntry, snapshot siteFactSnapshot) (string, error) {
	description, err := snapshot.substitute(entry.Desc, false)
	if err != nil {
		return "", fmt.Errorf("data/%s: the %q entry: %w", navDataFile, entry.Title, err)
	}
	return "- [" + entry.Title + "](" + mirrorURL(entry.Href) + "): " + cleanInline(description) +
		" (web: " + pageURL(entry.Href) + ")\n", nil
}

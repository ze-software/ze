// Design: website/AI.md -- approved hero ticks and capability-directory presentation
package site

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

// Sections share the gap outside their frames. The management walkthrough
// has its own frame and must not get a second inset or a divider.
func TestHomepageSectionSpacing(t *testing.T) {
	doc, err := xhtml.Parse(strings.NewReader(homeTemplate))
	if err != nil {
		t.Fatal(err)
	}
	home := metricNodeWithClass(doc, "site-home")
	if home == nil {
		t.Fatal("homepage container is missing")
	}
	for child := home.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode && child.Data == "hr" {
			t.Error("standalone horizontal rule between homepage sections")
		}
	}

	const sections = "#top .site-home > section"
	const panel = "#top .site-home > .home-section-panel"
	const framed = panel + ":not(.home-section-panel-management)"
	const management = "#top .site-home > :is(.home-section-panel-management, .usp-grid)"
	const gap = "var(--section-gap) auto 0"
	const inset = "var(--section-inset)"
	for _, want := range []struct{ selector, property, value string }{
		{".site-home", "--section-gap", "clamp(2.5rem, 6vw, 6rem)"},
		{".site-home", "--section-inset", "clamp(1rem, 3vw, 2.75rem)"},
		{sections, "margin", gap},
		{panel, "padding", inset},
		{framed, "border", "1px solid var(--surface-edge)"},
		{".site-home #proof.index4-evidence", "border", "1px solid var(--line)"},
	} {
		if got := styleDeclared(t, want.selector)[want.property]; got != want.value {
			t.Errorf("%s sets %s to %q, want %q", want.selector, want.property, got, want.value)
		}
	}

	panelSelector := regexp.MustCompile(`(\.home-section-panel(-[a-z-]+)?|#try|#why-ze|#features-summary)$`)
	var managementFlush bool
	for _, rule := range websiteStyleRules(t) {
		// The rule reader also splits the comma inside :is().
		if strings.Join(rule.selectors, ", ") == management {
			managementFlush = approvedStyleDeclaration(rule.body, "padding") == "0"
		}
		for _, selector := range rule.selectors {
			if selector != sections && selector != framed && (!strings.Contains(selector, ".site-home ") || !panelSelector.MatchString(selector)) {
				continue
			}
			for _, decl := range cssDeclarations(rule.body) {
				property, value := decl[0], decl[1]
				switch {
				case selector == sections && property == "margin" && value == gap,
					selector == panel && property == "padding" && value == inset,
					selector == framed && property == "border" && value == "1px solid var(--surface-edge)":
					continue
				case property == "margin", strings.HasPrefix(property, "margin-"),
					property == "padding", strings.HasPrefix(property, "padding-"),
					property == "border", property == "border-top", property == "border-bottom",
					property == "border-block", property == "border-block-start", property == "border-block-end":
					if value != "0" && value != "none" {
						t.Errorf("%s: %s sets %s to %q", rule.file, selector, property, value)
					}
				}
			}
		}
	}
	if !managementFlush {
		t.Error("management walkthrough must have no outer padding")
	}
}

// Every hero key point receives the approved tick without repeating the glyph
// in authored copy or splitting a tick from its label when the row wraps.
func TestHeroKeyPointsUseApprovedTicks(t *testing.T) {
	row := sliceBetween(t, homeTemplate, `<p class="hero-start-points"`, "</p>")
	points := regexp.MustCompile(`<span>([^<]*)</span>`).FindAllStringSubmatch(row, -1)
	want := []string{"Self-contained", "YANG-defined configuration", "Built-in SSH", "Extend with plugins", "Appliance option", "ExaBGP compatible", "AI-friendly"}
	if strings.Count(row, "<span>") != 8 || !strings.HasSuffix(strings.TrimSpace(row), `<span><a href="features/">And more <b aria-hidden="true">↗</b></a></span>`) {
		t.Error("the eighth point must link to the feature catalog")
	}
	var got []string
	for _, point := range points {
		got = append(got, point[1])
	}
	if !slices.Equal(got, want) {
		t.Fatalf("hero key points = %v, want %v", got, want)
	}
	var tick, nowrap bool
	for _, rule := range websiteStyleRules(t) {
		if slices.Contains(rule.selectors, ".site-home .hero-start-points span::before") &&
			strings.Contains(rule.body, `content: "✓"`) && strings.Contains(rule.body, "color: #87d5fa") {
			tick = true
		}
		// The ruled tick color holds in every theme: any rule that reaches the
		// tick and states a color of its own must state #87d5fa, so an override
		// for one theme, a breakpoint or a more specific selector goes red.
		for _, selector := range rule.selectors {
			if !heroTickSelector(selector) {
				continue
			}
			for _, declaration := range cssDeclarations(rule.body) {
				if !heroTickColorKept(declaration) {
					t.Errorf("%s: %q sets %s: %s, but the owner ruled the hero tick #87d5fa in every theme",
						rule.file, selector, declaration[0], declaration[1])
				}
			}
		}
		if slices.Contains(rule.selectors, ".site-home .hero-start-points span") &&
			strings.Contains(rule.body, "white-space: nowrap") {
			nowrap = true
		}
	}
	if !tick || !nowrap {
		t.Errorf("hero key points need a shared blue tick and an unbroken label: tick=%t nowrap=%t", tick, nowrap)
	}
}

// heroTickSelector reports whether a selector styles the hero key-point tick,
// whatever theme, state or extra qualifier it adds.
func heroTickSelector(selector string) bool {
	return strings.Contains(selector, "hero-start-points") && strings.Contains(selector, ":before")
}

// heroTickColorKept reports whether one declaration on a tick rule keeps the
// ruled color. The text fill may follow the color (currentColor) or name it;
// every other property is outside the ruling.
func heroTickColorKept(declaration [2]string) bool {
	value := strings.ToLower(declaration[1])
	switch declaration[0] {
	case "color":
		return value == "#87d5fa"
	case "-webkit-text-fill-color":
		return value == "currentcolor" || value == "#87d5fa"
	}
	return true
}

// cssDeclarations splits a rule body into property and value pairs, the
// property lower-cased, both trimmed.
func cssDeclarations(body string) [][2]string {
	var declarations [][2]string
	for declaration := range strings.SplitSeq(body, ";") {
		property, value, found := strings.Cut(declaration, ":")
		if !found {
			continue
		}
		declarations = append(declarations, [2]string{
			strings.ToLower(strings.TrimSpace(property)), strings.TrimSpace(value),
		})
	}
	return declarations
}

// The approved capability treatment keeps the generated inventory and useful
// reference destinations while making maturity and lookup paths explicit.
func TestHomepageCapabilitiesRetainGeneratedDestinations(t *testing.T) {
	paths := homeFixture(t)
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	section := sliceBetween(t, page, `<section id="features-summary"`, "</section>")
	for _, text := range []string{
		"Capabilities and current limitations.",
		`data-ze-stat="cli_commands">499</span> CLI commands`,
		`data-ze-stat="plugin_registrations">96</span> registered plugins`,
		"The YANG tree", "next website build updates the reference",
	} {
		if !strings.Contains(section, text) {
			t.Errorf("capability section omits %q", text)
		}
	}
	targets := linkTargets(section)
	for _, target := range []string{"reference/configuration/", "reference/cli/", "reference/plugins/", "reference/feature-status/", "docs/", "features/"} {
		if !slices.Contains(targets, "release/master/"+target) {
			t.Errorf("capability section omits destination %s", target)
		}
	}
	features, err := loadFeatureData(paths)
	if err != nil {
		t.Fatal(err)
	}
	directory := homeFeatureOverview(features)
	for _, family := range []string{"guides/", "features/"} {
		directory = strings.ReplaceAll(directory, `href="`+family, `href="release/master/`+family)
	}
	if !strings.Contains(section, directory) {
		t.Error("capability section does not preserve the complete generated feature directory")
	}
	var fourColumns bool
	for _, rule := range websiteStyleRules(t) {
		if slices.Contains(rule.selectors, ".site-home .home-section-panel-map .capability-grid") &&
			strings.Contains(rule.body, "repeat(4, minmax(0, 1fr))") {
			fourColumns = true
		}
	}
	if !fourColumns {
		t.Error("capability directory has no approved four-column desktop layout")
	}
}

// The four reasons to choose Ze appear once, directly between the hero and
// Getting started. Each card keeps its approved label, title, copy and link.
func TestWhyZeCardsCarryApprovedArguments(t *testing.T) {
	const opening = `<section id="reasons-to-choose-ze" class="cards usp-grid reveal" aria-label="Reasons to choose Ze">`
	row := sliceBetween(t, homeTemplate, opening, "</section>")
	if got := strings.Count(homeTemplate, "usp-grid"); got != 1 {
		t.Fatalf("homepage has %d reason card rows, want one", got)
	}
	var fourColumns bool
	for _, rule := range websiteStyleRules(t) {
		if slices.Contains(rule.selectors, ".site-home .usp-grid") &&
			approvedStyleDeclaration(rule.body, "grid-template-columns") == "repeat(4, minmax(0, 1fr))" {
			fourColumns = true
		}
	}
	if !fourColumns {
		t.Error("desktop reason cards need a four-column row")
	}
	doc, err := xhtml.Parse(strings.NewReader(homeTemplate))
	if err != nil {
		t.Fatal(err)
	}
	home := metricNodeWithClass(doc, "site-home")
	hero := metricNodeWithClass(doc, "hero")
	reasons := metricNodeWithClass(doc, "usp-grid")
	if home == nil || hero == nil || reasons == nil || hero.Parent != home || reasons.Parent != home {
		t.Fatal("hero and reason cards must be direct children of the homepage")
	}
	previous := reasons.PrevSibling
	for previous != nil && previous.Type == xhtml.TextNode && strings.TrimSpace(previous.Data) == "" {
		previous = previous.PrevSibling
	}
	if previous != hero {
		t.Error("reason cards must immediately follow the hero")
	}
	// Since the owner's redesign of 2026-12-19 the countdown sits directly
	// before recent updates (website/AI.md, Owner rulings, pinned by
	// TestHomepageCountdownPrecedesUpdates), so "Getting started with Ze."
	// follows the reason cards.
	started := metricNodeWithClass(doc, "home-section-panel-try")
	if started == nil || started.Parent != home {
		t.Fatal("Getting started must be a direct child of the homepage")
	}
	next := reasons.NextSibling
	for next != nil && next.Type == xhtml.TextNode && strings.TrimSpace(next.Data) == "" {
		next = next.NextSibling
	}
	if next != started {
		t.Error("Getting started must immediately follow the reason cards")
	}
	cards := regexp.MustCompile(`(?s)<span class="cat">([^<]*)</span>\s*<h3><a href="([^"]*)">([^<]*)</a></h3>`).FindAllStringSubmatch(row, -1)
	want := [][3]string{
		{"ExaBGP", "features/exabgp-compatibility/", "ExaBGP on steroids"},
		{"Peering", "guides/irr-filtering/", "Made for operators"},
		{"Deployment", "guides/ze-install/", "Run it the way you want"},
		{"AI", "guides/ai-agent/", "Made for AI assistants"},
	}
	var got [][3]string
	for _, card := range cards {
		got = append(got, [3]string{card[1], card[2], card[3]})
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Why Ze cards = %v, want %v", got, want)
	}
	words := strings.Join(strings.Fields(row), " ")
	for _, text := range []string{
		"Used as a controller, Ze behaves like ExaBGP",
		"Its native API offers much more",
		"finds the AS-SET in PeeringDB",
		"a Docker container, or a node in a containerlab topology",
		"describe the symptom",
	} {
		if !strings.Contains(words, text) {
			t.Errorf("Why Ze cards omit approved argument %q", text)
		}
	}
}

// TestHomepageProtocolCoverage keeps key capabilities in the carousel itself.
// A mention in the collapsed directory or elsewhere on the page cannot supply it.
func TestHomepageProtocolCoverage(t *testing.T) {
	page, _ := renderHomeFixture(t)
	tour := sliceBetween(t, page, `class="protocol-slides"`, `class="protocol-foot"`)
	cards := []struct {
		id    string
		terms []string
	}{
		{"routing", []string{"eBGP", "iBGP", "BMP", "OSPFv2", "OSPFv3", "IS-IS", "BMP collector", "peer events"}},
		{"policy", []string{"PeeringDB", "IRR", "firewall", "any language", "Accepted", "Rejected", "Dropped"}},
		{"interfaces", []string{"Linux", "VLAN", "forwarding table", "firewall"}},
		{"failover", []string{"BFD", "VRRP"}},
		{"transport", []string{"MPLS", "LDP", "RSVP-TE"}},
		{"vpn", []string{"WireGuard", "IPsec", "IKEv2"}},
		{"access", []string{"PPPoE", "L2TP", "RADIUS"}},
		{"services", []string{"DHCP", "DNS", "NTP"}},
	}
	if count := strings.Count(tour, `class="protocol-slide"`); count != len(cards) {
		t.Fatalf("feature carousel has %d cards, want %d", count, len(cards))
	}
	for _, card := range cards {
		block := sliceBetween(t, tour, `<article class="protocol-slide" id="protocol-`+card.id+`"`, "</article>")
		doc, err := xhtml.Parse(strings.NewReader(block))
		if err != nil {
			t.Fatal(err)
		}
		text := metricNodeText(doc)
		for _, term := range card.terms {
			if !strings.Contains(text, term) {
				t.Errorf("homepage %s card omits %q", card.id, term)
			}
		}
	}
}

// The routing map must explain the edge and the core without a session toggle.
// Check the visible SVG labels separately from the article and image description.
func TestHomepageRoutingMap(t *testing.T) {
	card := sliceBetween(t, homeTemplate, `id="protocol-routing"`, "</article>")
	diagram := sliceBetween(t, card, `class="protocol-art routing-map"`, "</svg>")
	for _, label := range []string{"eBGP", "iBGP", "OSPF or IS-IS", "BMP", "Collector"} {
		if !strings.Contains(diagram, ">"+label+"</text>") {
			t.Errorf("routing diagram lacks the visible label %q", label)
		}
	}
	if strings.Contains(card, "<input") || strings.Contains(card, "Session up") || strings.Contains(card, "Session down") {
		t.Error("the routing card still has a session control")
	}
}

// TestHomepageProtocolRow guards against responsive rules that split the
// eight controls across multiple rows.
func TestHomepageProtocolRow(t *testing.T) {
	var columns bool
	for _, rule := range websiteStyleRules(t) {
		if !slices.Contains(rule.selectors, ".protocol-picker:not([hidden])") &&
			!slices.Contains(rule.selectors, ".protocol-picker") {
			continue
		}
		for declaration := range strings.SplitSeq(rule.body, ";") {
			property, value, _ := strings.Cut(declaration, ":")
			if strings.TrimSpace(property) != "grid-template-columns" {
				continue
			}
			columns = true
			if strings.TrimSpace(value) != "repeat(8, auto)" {
				t.Errorf("protocol picker must keep all eight tabs on one row, got %q", declaration)
			}
		}
	}
	if !columns {
		t.Error("protocol picker has no eight-column layout")
	}
}

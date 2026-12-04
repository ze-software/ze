// Design: website/AI.md -- the homepage trial panel and management walkthrough.
package site

import (
	"slices"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

// VALIDATES: the trial panel introduces one topic per paragraph and finishes
// with the compile-time build choice. The demo link still leads to the
// separate management walkthrough.
func TestHomepageBuildSizePanelStaysWithTrialChoices(t *testing.T) {
	section := sliceBetween(t, homeTemplate, `<section class="home-section-panel home-section-panel-run`, "</section>")
	const opening = `<div class="build-size">`
	panel := sliceBetween(t, section, opening, `<div class="index4-choice-grid`)
	document, err := xhtml.Parse(strings.NewReader(panel))
	if err != nil {
		t.Fatal(err)
	}
	box := metricNodeWithClass(document, "build-size")
	if box == nil {
		t.Fatal("trial panel is missing")
	}
	var paragraphs []string
	for node := box.FirstChild; node != nil; node = node.NextSibling {
		if node.Type == xhtml.TextNode && strings.TrimSpace(node.Data) == "" {
			continue
		}
		if node.Type != xhtml.ElementNode || node.Data != "p" {
			t.Fatalf("trial panel contains %q outside its paragraphs", node.Data)
		}
		paragraphs = append(paragraphs, strings.TrimSpace(metricNodeText(node)))
	}
	topics := []string{"Ze runs BGP", "For network services,", "For route policy,", "Build Ze to fit your needs."}
	if len(paragraphs) != len(topics) {
		t.Fatalf("trial panel has %d paragraphs, want %d", len(paragraphs), len(topics))
	}
	for i, topic := range topics {
		if !strings.HasPrefix(paragraphs[i], topic) {
			t.Errorf("paragraph %d begins %q, want %q", i+1, paragraphs[i], topic)
		}
	}
	const build = `<strong id="build-size-title">Build Ze to fit your needs.</strong> Choose which optional subsystems to include at compile time, from a focused service to a full network OS. Subsystems you leave out are excluded from the binary.`
	if !strings.Contains(panel, "<p>"+build+"</p>") || strings.Contains(homeTemplate, "How Ze is different") {
		t.Error("trial panel must end with its build guidance and omit the retired heading")
	}
	management := sliceBetween(t, homeTemplate, `<section id="why-ze"`, "</section>")
	const introduction = "On Linux, routing, filtering and management usually come from separate tools. " +
		"Ze brings them together in one program with one configuration."
	const heading = `<h2 id="management-title">Manage Ze the way you manage a router.</h2>`
	if !strings.Contains(strings.Join(strings.Fields(management), " "), heading+" <p>"+introduction+"</p>") ||
		strings.Count(homeTemplate, introduction) != 1 {
		t.Error("the integration paragraph must appear once, directly under the management heading")
	}
	demo := sliceBetween(t, management, `<div class="why-demo">`, "</article>")
	walkthrough := sliceBetween(t, demo, `<figure class="screen product-screen" id="ssh-walkthrough" data-product-panel>`, "</figure>")
	if !strings.Contains(management, `<h2 id="management-title">Manage Ze the way you manage a router.</h2>`) ||
		!strings.Contains(walkthrough, "{management_demo}") || !strings.Contains(homeTemplate, `href="#why-ze">Watch the configuration demo</a>`) {
		t.Error("the configuration demo link must lead to the management heading and walkthrough player")
	}
	if got := strings.Count(homeTemplate, `class="build-size"`); got != 1 {
		t.Errorf("homepage has %d build-size panels, want one", got)
	}
	if got := strings.Count(homeTemplate, "Build Ze to fit your needs."); got != 1 {
		t.Errorf("homepage repeats the build-size heading %d times, want one", got)
	}
	introEnd := strings.Index(section, "</div>")
	panelStart := strings.Index(section, opening)
	if panelStart < introEnd {
		t.Error("build-size panel must follow the trial-choice introduction")
	}
	cardsStart := strings.Index(section, "{run_cards}")
	if cardsStart < 0 {
		t.Fatal("trial choices omit the generated deployment cards")
	}
	if cardsStart < panelStart {
		t.Error("build-size panel must precede the generated deployment cards")
	}
	for _, want := range []struct {
		selector string
		style    string
	}{
		{".site-home .build-size", "background: var(--panel)"},
		{".site-home .build-size", "border: 1px solid var(--line)"},
		{".site-home .build-size strong", "color: var(--blue)"},
		{".site-home .build-size p", "color: var(--muted)"},
		{".site-home .build-size p + p", "margin-top: 0.4em"},
	} {
		var found bool
		for _, rule := range websiteStyleRules(t) {
			if slices.Contains(rule.selectors, want.selector) {
				if strings.Contains(rule.body, want.style) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("build-size panel lacks approved style %s { %s }", want.selector, want.style)
		}
	}
}

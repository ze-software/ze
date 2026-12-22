// Design: website/AI.md -- approved deployment choices and homepage reading order.
package site

import (
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// The trial choices immediately follow Getting started. Method: inspect the
// rendered page between those sections and reject any intervening section.
func TestHomepageTrialChoicesFollowGettingStarted(t *testing.T) {
	page, _ := renderHomeFixture(t)
	between := sliceBetween(t, page, `<section id="try"`, `<section class="home-section-panel home-section-panel-run`)
	if strings.Count(between, "<section") != 1 {
		t.Fatal("another section separates Getting started from the trial choices")
	}
}

// The published choices use the approved deployment names and destinations.
// Method: render the real authored data instead of the historical fixture.
func TestHomepageDeploymentChoicesUseApprovedPaths(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	paths := homeFixture(t)
	copyFixture(t, filepath.Join(root, "website", "data", audienceDataFile),
		filepath.Join(paths.Source, "data", audienceDataFile))
	if _, err := renderHome(paths); err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, homeDest)
	mirror := readArtifact(t, paths.Output, "index.md")
	section := sliceBetween(t, page, `<section class="home-section-panel home-section-panel-run`, `</section>`)
	cards := strings.Split(section, `<article class="index4-choice`)[1:]
	want := []struct {
		label string
		href  string
		role  string
		title string
	}{
		{"Linux", "guides/ubuntu-build-install/", "use your host as a router", "Run Ze on your <span>Linux</span> host."},
		{"Docker", "guides/docker/", "routing daemon in a container", "Run Ze in <span>Docker</span>."},
		{"Appliance", "guides/appliance/", "dedicated router on hardware or a VM", "Make a <span>Linux A/B appliance</span>."},
		{"Containerlab", "guides/netlab/", "test network", "Test Ze in <span>Containerlab</span>."},
	}
	if len(cards) != len(want) {
		t.Fatalf("homepage has %d deployment choices, want %d", len(cards), len(want))
	}
	for index, choice := range want {
		card, _, _ := strings.Cut(cards[index], "</article>")
		for _, text := range []string{`class="index4-choice-badge">` + choice.label + `</span>`, `href="release/master/` + choice.href + `"`, choice.role} {
			if !strings.Contains(card, text) {
				t.Errorf("%s choice omits %q", choice.label, text)
			}
		}
		if !strings.Contains(card, "<h3>"+choice.title+"</h3>") {
			t.Errorf("%s heading should highlight its platform: %s", choice.label, choice.title)
		}
		plain := strings.NewReplacer("<span>", "", "</span>", "").Replace(choice.title)
		if !strings.Contains(mirror, "### "+plain+"\n") {
			t.Errorf("the homepage mirror lost the heading %q", plain)
		}
		if index < 2 && !strings.Contains(card, `href="release/master/use-cases/exabgp-migration/"`) {
			t.Errorf("%s choice omits the ExaBGP migration path", choice.label)
		}
	}
	if got := styleDeclared(t, ".index4-try .index4-choice h3 span")["color"]; got != "var(--blue)" {
		t.Errorf("deployment heading accent = %q, want the theme's blue", got)
	}
	if !strings.Contains(section, `href="release/master/guides/quickstart/"`) {
		t.Error("deployment section lost the two-peer quickstart")
	}
}

// VALIDATES: the platform and the surrounding heading text stay plain text
// even when an author includes markup-like characters in a title accent.
func TestHomepageDeploymentTitleEscapesItsAccent(t *testing.T) {
	card := audienceCard{
		Title: "A & <Linux> host > VM", TitleAccent: "<Linux>", Label: "Platform",
		Body: "Run Ze", SuccessLabel: "Check", Success: "Inspect routes",
		Link: &audienceLink{Href: "guides/", Label: "Guide"},
	}
	fragment, err := homeRunCards([]audienceCard{card})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fragment, "<h3>A &amp; <span>&lt;Linux&gt;</span> host &gt; VM</h3>") {
		t.Error("the deployment heading did not escape all three parts around the accent")
	}
	card.TitleAccent = "missing"
	if _, err := homeRunCards([]audienceCard{card}); err == nil {
		t.Error("a deployment card with an accent absent from its title rendered successfully")
	}
}

// Design: docs/contributing/gh-pages.md -- feature links and guide navigation.
package site

import (
	"path/filepath"
	"strings"
	"testing"
)

// PREVENTS: stale output or a literal example tag satisfying a link to a missing section.
func TestGuideTargetsUsePublishedHeadings(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	writeFixtureFile(t, filepath.Join(paths.Repository, "docs", "guide", "ipsec.md"), "# IPsec\n\n## First tunnel\n")
	writeFixtureFile(t, filepath.Join(paths.Repository, "docs", "guide", "quickstart.md"),
		"# Start\n\n<a name=\"setup\"></a>\n\n```html\n<a id=\"old\"></a>\n```\n")
	writeFixtureFile(t, filepath.Join(paths.Output, "guides", "quickstart", "index.html"), `<a id="old"></a>`)
	card := featureCard{ID: "vpn", Href: "guides/ipsec/#first-tunnel", Related: []pageLink{{Href: "guides/quickstart/#setup"}}}
	if err := validateGuideTargets(paths, []featureCard{card}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ target, why string }{
		{"guides/quickstart/#old", "missing heading or anchor"},
		{"guides/quickstart/#", "empty anchor"},
		{"guides/invented/", "unpublished page"},
	} {
		card.Related[0].Href = tc.target
		if err := validateGuideTargets(paths, []featureCard{card}); err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("related target %q, expected %q, got %v", tc.target, tc.why, err)
		}
	}
}

// PREVENTS: a second feature silently replacing the first feature's overview.
func TestGuideTargetsRequireDistinctPrimaryLinks(t *testing.T) {
	cards := []featureCard{{ID: "first", Href: "guides/ipsec/"}, {ID: "second", Href: "guides/ipsec/"}}
	if err := validateGuideTargets(Paths{}, cards); err == nil || !strings.Contains(err.Error(), "both use guides/ipsec/") {
		t.Fatalf("expected a duplicate primary link refusal, got %v", err)
	}
}

// VALIDATES: sidebar and mirror keep related tasks, the card and the declaration distinct.
func TestGuideRelatedLinks(t *testing.T) {
	const directory = "guides/ipsec/"
	const overview = "features/#feature-vpn"
	task := pageLink{Href: "guides/quickstart/#setup", Label: "Start", Desc: "Set up Ze."}
	data := featureData{
		Tasks: map[string]pageLink{"start": task},
		Cards: []featureCard{{
			ID: "vpn", Href: directory, TaskIDs: []string{"start"},
			Features: []string{"ike"}, declarationNames: []string{"IKE"},
		}},
	}
	if err := data.resolveTasks(); err != nil {
		t.Fatal(err)
	}
	guides := guideNavigation{index: map[string]pageLink{directory: {Href: overview, Label: "VPN"}}}
	links := pageLinks{
		External: map[string]pageLinkTarget{"spec": {URL: "https://example.org/spec", Label: "Spec"}},
		Pages: map[string]pageLinkSpec{directory: {Groups: []pageLinkGroup{{
			Title: "More", Links: []pageLink{task, {Href: directory}, {External: "spec"}},
		}}}},
	}
	spec := guides.guideSidebar(directory, []*featureCard{&data.Cards[0]}, links)
	mirror := versionMirrorLinks(guideMirrorLinks(spec), "/guides/ipsec/")
	for _, want := range []string{
		"[Start](" + siteBase + "release/master/guides/quickstart/#setup)",
		"[VPN](" + siteBase + "release/master/" + overview + ")",
		"[IKE](" + siteBase + "release/master/reference/feature-status/#feature-ike)",
		"[Spec](https://example.org/spec)",
	} {
		if strings.Count(mirror, want) != 1 {
			t.Errorf("expected one %q in %q", want, mirror)
		}
	}
	if strings.Contains(mirror, "/guides/ipsec/") {
		t.Errorf("link back to the current guide in %q", mirror)
	}
}

// VALIDATES: a guide that no card has as its main guide names every feature
// that lists it as a related task, while a main guide keeps its own sidebar.
// PREVENTS: a reader of the authorization guide having no way back to a feature.
func TestARelatedGuideLeadsBackToItsFeatures(t *testing.T) {
	profiles := pageLink{Href: "guides/authorization/#defining-profiles", Label: "Profiles", Desc: "Define a profile."}
	accounts := pageLink{Href: "guides/authorization/", Label: "Authorization", Desc: "Limit an account."}
	logs := pageLink{Href: "guides/logging/", Label: "Logs", Desc: "Read the log."}
	audit := pageLink{Href: "guides/audit/", Label: "Audit", Desc: "Read the records."}
	data := featureData{Cards: []featureCard{
		{ID: "audit", Title: "Audit", Summary: "Review changes.", Href: "guides/audit/", Related: []pageLink{profiles, accounts, logs}},
		{ID: "login", Title: "Login", Summary: "Control access.", Href: "guides/authentication/", Related: []pageLink{profiles, audit}},
		{ID: "evidence", Kind: featureKindEvidence, Title: "Evidence", Href: "features/interoperability-testing/"},
	}}
	guides := newGuideNavigation(&data, pageLinks{})

	mirror := guideMirrorLinks(guides.pages["guides/authorization/"])
	for _, want := range []string{
		"## Feature overviews", "## Main guides",
		"[Audit](" + siteBase + "features/#feature-audit)", "[Audit guide](" + siteBase + "guides/audit/)",
		"[Login](" + siteBase + "features/#feature-login)", "[Login guide](" + siteBase + "guides/authentication/)",
		"[All guides](" + siteBase + guideDirectory + ")",
	} {
		if strings.Count(mirror, want) != 1 {
			t.Errorf("expected one %q in %q", want, mirror)
		}
	}
	mirror = guideMirrorLinks(guides.pages["guides/logging/"])
	for _, want := range []string{"## Feature overview\n", "## Main guide\n", "Review changes."} {
		if !strings.Contains(mirror, want) {
			t.Errorf("a guide of one feature lacks %q in %q", want, mirror)
		}
	}
	mirror = guideMirrorLinks(guides.pages["guides/audit/"])
	if !strings.Contains(mirror, "## Related tasks") || strings.Contains(mirror, "feature-login") {
		t.Errorf("a main guide lost its own sidebar to a related feature: %q", mirror)
	}
}

// VALIDATES: a published guide needs a card or a stated reason, and the list of
// reasons holds no guide that is unknown, reached by a card or unexplained.
// PREVENTS: a new guide published with no feature leading to it, in silence.
func TestAGuideNoFeatureReachesIsRefused(t *testing.T) {
	pages := []sitePage{
		{Dest: "guides/index.html"}, {Dest: "features/bgp/index.html"}, {Dest: "guides/ipsec/index.html"},
		{Dest: "guides/logging/index.html"}, {Dest: "guides/chaos/index.html"},
	}
	cards := []featureCard{{ID: "vpn", Href: "guides/ipsec/#tunnel", Related: []pageLink{{Href: "guides/logging/"}}}}
	const chaos = "guides/chaos/"
	const reason = "Developer tooling."
	data := featureData{Cards: cards, UncatalogedGuides: map[string]string{chaos: reason}}
	if err := data.checkGuideCoverage(pages); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		omitted map[string]string
		want    string
	}{
		{"unreached", nil, `add "guides/chaos/" to a card`},
		{"no reason", map[string]string{chaos: " "}, `"guides/chaos/" needs an explanation`},
		{"unknown", map[string]string{chaos: reason, "guides/gone/": reason}, `unknown uncataloged guide "guides/gone/"`},
		{"overlap", map[string]string{chaos: reason, "guides/logging/": reason}, `"guides/logging/" appears both`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data.UncatalogedGuides = tc.omitted
			if err := data.checkGuideCoverage(pages); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want a refusal holding %q", err, tc.want)
			}
		})
	}
}

// VALIDATES: the committed catalog leads to every published guide or says why
// it does not, and a guide reached as a related task links back to its feature.
func TestThePublishedGuidesLeadBackToAFeature(t *testing.T) {
	root := repositoryRoot(t)
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: t.TempDir()}
	guides, err := loadGuideNavigation(paths, pageLinks{})
	if err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{"guides/authorization/", "guides/gnmi/", "guides/mcp/tasks/", "guides/graceful-restart/"} {
		if !strings.Contains(guideMirrorLinks(guides.pages[directory]), "]("+siteBase+"features/#feature-") {
			t.Errorf("%s has no link back to a feature", directory)
		}
	}
}

// PREVENTS: silently dropping an overview or attaching one to an unrelated link.
func TestGuideIndexMarkers(t *testing.T) {
	guides := guideNavigation{index: map[string]pageLink{
		"guides/ipsec/": {Label: "VPN", Desc: "Build a tunnel.", Href: "features/#feature-vpn"},
	}}
	const entry = "- [IPsec](ipsec/) <!-- feature-guide -->"
	got, err := guides.expandIndex([]byte(entry + " [Next](next/)\n"))
	if err != nil || string(got) != "- [IPsec](ipsec/) — Build a tunnel. [VPN overview](../features/#feature-vpn). [Next](next/)\n" {
		t.Fatalf("guide index = %q, error %v", got, err)
	}
	for _, body := range []string{"- [IPsec](ipsec/)", entry + "\n" + entry, "- [Next](next/) <!-- feature-guide -->"} {
		if _, err := guides.expandIndex([]byte(body)); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}

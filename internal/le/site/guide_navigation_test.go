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

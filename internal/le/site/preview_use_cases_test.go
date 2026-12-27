// VALIDATES: the use case page numbers its places once and links pages that exist.
// PREVENTS: a number on the map that leads to the wrong section, or a dead link.
package site

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	useCasesTestSpots = `<svg><a href="#edge" class="spot"><g><text>Ze</text><g class="badge"><text>1</text></g></g></a>` +
		`<a href="#vpn" class="spot"><g><text>Ze</text><g class="badge"><text>2</text></g></g></a></svg>`
	useCasesTestList     = `<ol><li><a href="#edge"><b>1</b>Edge</a></li><li><a href="#vpn"><b>2</b>VPN</a></li></ol>`
	useCasesTestSections = `<section id="edge"><b>1</b></section><section id="vpn"><b>2</b></section>`
)

// VALIDATES: each number on the map and in the list has its section.
// PREVENTS: a section that moves while the map keeps its old number.
func TestUseCaseNumbers(t *testing.T) {
	for name, test := range map[string]struct {
		markup string
		want   string
	}{
		"all agree":           {useCasesTestSpots + useCasesTestList + useCasesTestSections, ""},
		"no section":          {useCasesTestSpots, "no section"},
		"section without one": {`<section id="edge"></section>`, `"edge"`},
		"sections moved":      {`<section id="vpn"><b>2</b></section><section id="edge"><b>1</b></section>`, `"vpn"`},
		"map number wrong":    {strings.Replace(useCasesTestSpots, "<text>2<", "<text>3<", 1) + useCasesTestList + useCasesTestSections, "the map links number"},
		"list id wrong":       {useCasesTestSpots + strings.Replace(useCasesTestList, "#vpn", "#gone", 1) + useCasesTestSections, "#gone"},
		"map place missing":   {useCasesTestList + useCasesTestSections, "the map has no number 1"},
	} {
		parts, err := useCasesRead(test.markup)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkUseCasesError(t, name, parts.checkNumbers(), test.want)
	}
}

// VALIDATES: a link reaches a published page, and a configuration link reaches
// a page whose examples the site check gives to Ze.
// PREVENTS: a dead link, and a promise of a configuration nobody checked.
func TestUseCaseLinks(t *testing.T) {
	published := map[string]bool{"guides/vrrp/": true, "guides/cli/": true}
	examples := map[string]int{"guides/vrrp/index.html": 1}
	for name, test := range map[string]struct {
		markup string
		want   string
	}{
		"published":          {`<a class="more" href="{root}guides/vrrp/#timers">x</a><a href="{root}guides/cli/">x</a>`, ""},
		"no such page":       {`<a href="{root}guides/gone/">x</a>`, "guides/gone/"},
		"no checked example": {`<a class="more" href="{root}guides/cli/">x</a>`, "guides/cli/"},
	} {
		parts, err := useCasesRead(test.markup)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkUseCasesError(t, name, parts.checkLinks(published, examples), test.want)
	}
	_, err := useCasesRead(`<a href="http://localhost:8000/guides/vrrp/">x</a>`)
	checkUseCasesError(t, "link that leaves the site", err, "localhost")
}

func checkUseCasesError(t *testing.T, name string, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: answered %v, want an error with %q", name, err, want)
	}
}

// VALIDATES: the real page passes its checks and reaches every published use case.
// PREVENTS: a use case that today's overview links and this page loses.
func TestUseCasesPreviewRendersFromTheRealSources(t *testing.T) {
	repository := repositoryRoot(t)
	paths := Paths{Repository: repository, Source: filepath.Join(repository, "website"), Output: t.TempDir()}
	for index := range previewPages {
		page := &previewPages[index]
		if page.Name != "use-cases" {
			continue
		}
		content, err := page.render(paths)
		if err != nil {
			t.Fatal(err)
		}
		for _, example := range useCasePages {
			route := strings.TrimSuffix(example.Dest, pageIndexFile)
			if route != useCasesRoute && !strings.Contains(content, versionPath(route)+`"`) {
				t.Errorf("the page does not link %s", route)
			}
		}
		return
	}
	t.Fatal("previewPages has no use-cases page")
}

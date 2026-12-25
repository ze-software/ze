package docreach

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/feature"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

const (
	source      = "internal/component/thing/thing.go"
	guide       = "docs/guide/thing.md"
	guideOther  = "docs/guide/other.md"
	websitePage = "website/use-cases/thing/index.md"
)

// thing is a feature that holds source and declares guide.
func thing() feature.Declaration {
	return feature.Declaration{
		ID: "thing", Source: "features/thing.md",
		Components: []string{"internal/component/thing"}, Docs: []string{guide},
	}
}

// everyPage is a website that publishes every page.
func everyPage(string) bool { return true }

// noPage is a website that publishes none.
func noPage(string) bool { return false }

func derive(t *testing.T, input *Input) Answer {
	t.Helper()
	answer, err := Derive(input)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func paths(pages []Page) []string {
	names := make([]string, 0, len(pages))
	for _, page := range pages {
		names = append(names, page.Path)
	}
	return names
}

func pageNamed(t *testing.T, pages []Page, name string) Page {
	t.Helper()
	for _, page := range pages {
		if page.Path == name {
			return page
		}
	}
	t.Fatalf("%s is not among %v", name, paths(pages))
	return Page{}
}

func websiteLink(target string) []docindex.WebsitePage {
	return []docindex.WebsitePage{{Path: websitePage, Text: "# Thing\n\n<!-- source: " + target + " -->\n"}}
}

// VALIDATES: a Page row with a section is owed as the page that holds it.
// PREVENTS: a published page read as unpublished because of its #section.
func TestPageWithASectionIsJudgedAsItsPage(t *testing.T) {
	declaration := thing()
	declaration.Docs = nil
	declaration.Page = guide + "#limits"
	answer := derive(t, &Input{
		Changed: []string{source}, Declarations: []feature.Declaration{declaration},
		Published: func(page string) bool { return page == guide },
	})
	if got := paths(answer.Owed); !slices.Equal(got, []string{guide}) {
		t.Errorf("owed = %v, want %s", got, guide)
	}
}

// VALIDATES: a declared page the website does not publish is to read.
// PREVENTS: a closure asked about a page no visitor can open.
func TestUnpublishedPageIsToRead(t *testing.T) {
	answer := derive(t, &Input{
		Changed: []string{source}, Declarations: []feature.Declaration{thing()}, Published: noPage,
	})
	if len(answer.Owed) != 0 {
		t.Errorf("owed = %v, want none", paths(answer.Owed))
	}
	pageNamed(t, answer.ToRead, guide)
}

// VALIDATES: a website page that links a changed file is owed.
func TestWebsitePageLinkingAChangedFileIsOwed(t *testing.T) {
	answer := derive(t, &Input{Changed: []string{source}, Published: everyPage, Website: websiteLink(source)})
	if got := paths(answer.Owed); !slices.Equal(got, []string{websitePage}) {
		t.Errorf("owed = %v, want %s", got, websitePage)
	}
}

// VALIDATES: a link to a directory, with or without its slash, puts a page
// under ToRead for a file directly in it, and ties nothing below it.
// PREVENTS: a closure asked about every page that names a parent directory.
func TestDirectoryLinkIsToReadForItsOwnFilesOnly(t *testing.T) {
	for _, tc := range []struct {
		name, link string
		toRead     []string
	}{
		{"own-directory", "internal/component/thing", []string{websitePage}},
		{"trailing-slash", "internal/component/thing/", []string{websitePage}},
		{"parent-directory", "internal/component", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := derive(t, &Input{Changed: []string{source}, Published: everyPage, Website: websiteLink(tc.link)})
			if len(answer.Owed) != 0 {
				t.Errorf("owed = %v, want none", paths(answer.Owed))
			}
			if got := paths(answer.ToRead); !slices.Equal(got, tc.toRead) {
				t.Errorf("to read = %v, want %v", got, tc.toRead)
			}
		})
	}
}

// VALIDATES: a comparison page counts as changed when only its data changed.
// PREVENTS: a page whose tables moved read as one nobody updated.
func TestComparisonPageChangesWithItsData(t *testing.T) {
	const page, data = "website/compare/nos.md", "website/data/comparisons/nos.json"
	answer := derive(t, &Input{
		Changed: []string{source, data}, Published: everyPage,
		Website:   []docindex.WebsitePage{{Path: page, Text: "<!-- source: " + source + " -->\n"}},
		DataFiles: map[string]string{page: data},
	})
	if !pageNamed(t, answer.Owed, page).Changed {
		t.Errorf("%s reads as unchanged although %s changed", page, data)
	}
}

// VALIDATES: the pages that name a changed symbol come before the others,
// whatever their paths.
func TestPagesNamingAChangedSymbolComeFirst(t *testing.T) {
	answer := derive(t, &Input{
		Changed: []string{source}, Published: everyPage,
		Touched: map[string]Touched{source: {Names: map[string]bool{"Limit": true}}},
		Documents: map[string][]docindex.AnchorClaim{source: {
			{Doc: "docs/a.md", Symbols: []string{"Other"}},
			{Doc: "docs/z.md", Symbols: []string{"Limit", "Other"}},
		}},
	})
	if got, want := paths(answer.ToRead), []string{"docs/z.md", "docs/a.md"}; !slices.Equal(got, want) {
		t.Fatalf("to read = %v, want %v", got, want)
	}
	want := []Tie{{Kind: TieSymbol, Path: source, Symbols: []string{"Limit"}}}
	if got := answer.ToRead[0].Ties; !reflect.DeepEqual(got, want) {
		t.Errorf("ties = %+v, want %+v", got, want)
	}
}

// VALIDATES: a page tied by its feature and by two links to one file is in one
// group, with one tie for each.
// PREVENTS: one page listed as owed and as reading.
func TestPageIsInOneGroupWithAllItsTies(t *testing.T) {
	answer := derive(t, &Input{
		Changed: []string{source}, Published: everyPage, Declarations: []feature.Declaration{thing()},
		Documents: map[string][]docindex.AnchorClaim{source: {{Doc: guide}, {Doc: guide}}},
	})
	want := []Tie{{Kind: TieDocs, Feature: "thing"}, {Kind: TieFile, Path: source}}
	if got := pageNamed(t, answer.Owed, guide).Ties; !reflect.DeepEqual(got, want) {
		t.Errorf("ties = %+v, want %+v", got, want)
	}
	if slices.Contains(paths(answer.ToRead), guide) {
		t.Errorf("%s is under both groups", guide)
	}
}

// VALIDATES: a source link of a page for agents ties no public page.
func TestAgentPagesAreNotPublic(t *testing.T) {
	answer := derive(t, &Input{
		Changed: []string{source}, Published: everyPage,
		Documents: map[string][]docindex.AnchorClaim{source: {{Doc: "ai/doors/thing.md"}}},
	})
	if len(answer.ToRead) != 0 {
		t.Errorf("to read = %v, want none", paths(answer.ToRead))
	}
}

// VALIDATES: once a feature is named, its pages are owed and the pages of
// another feature that holds the change are reading. A named feature that
// holds none of the change is said to hold none.
func TestNamedFeatureDecidesWhichPagesAreOwed(t *testing.T) {
	other := feature.Declaration{
		ID: "other", Source: "features/other.md",
		Components: []string{"internal/component/other"}, Docs: []string{guideOther},
	}
	for _, tc := range []struct {
		named     string
		owed      string
		holdsNone bool
	}{
		{"thing", guide, false},
		{"other", guideOther, true},
	} {
		t.Run(tc.named, func(t *testing.T) {
			answer := derive(t, &Input{
				Changed: []string{source}, Published: everyPage, Named: tc.named,
				Declarations: []feature.Declaration{other, thing()},
			})
			if got := paths(answer.Owed); !slices.Equal(got, []string{tc.owed}) {
				t.Errorf("owed = %v, want %s", got, tc.owed)
			}
			if answer.NamedHoldsNone != tc.holdsNone {
				t.Errorf("NamedHoldsNone = %v, want %v", answer.NamedHoldsNone, tc.holdsNone)
			}
			if want := []Holder{{Feature: "thing", Files: 1}}; !slices.Equal(answer.Features, want) {
				t.Errorf("features = %v, want %v", answer.Features, want)
			}
		})
	}
}

// VALIDATES: a named feature no declaration gives is an error.
// PREVENTS: a misspelled feature read as one with no pages.
func TestUndeclaredNamedFeatureIsRefused(t *testing.T) {
	_, err := Derive(&Input{Changed: []string{source}, Published: everyPage, Named: "absent"})
	if err == nil {
		t.Fatal("accepted")
	}
	if !strings.Contains(err.Error(), "absent") {
		t.Errorf("the error does not name the feature: %v", err)
	}
}

// VALIDATES: a wiki page is listed with the edited pages it follows, whether
// or not the website publishes them, and is left out when it follows none.
func TestWikiPagesFollowTheEditedPages(t *testing.T) {
	answer := derive(t, &Input{
		Changed: []string{guide}, Published: noPage,
		Follows: []sitewiki.Follow{
			{Page: "thing.md", Follows: []string{guideOther, guide}},
			{Page: "other.md", Follows: []string{guideOther}},
		},
	})
	want := []WikiPage{{Path: "thing.md", Follows: []string{guide}}}
	if !reflect.DeepEqual(answer.Wiki, want) {
		t.Errorf("wiki = %v, want %v", answer.Wiki, want)
	}
}

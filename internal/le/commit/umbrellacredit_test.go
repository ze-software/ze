// VALIDATES: the closure of a numbered child spec takes a correction committed under its
// umbrella's stem as proof that a page was corrected, for a departure and for the child's
// news fragment; and a departure from the full text of a published standard asks for the
// correction in Ze's summary of it (spec-bgp-graceful-restart-rfc-defects, Thomas,
// 2026-12-31).
// PREVENTS: a corrected page refused because one commit names one spec; the work of an
// unrelated spec, or of a sibling, passing for that correction; and a closure that can
// only pass by editing a published RFC.
package commit

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

const (
	creditUmbrella = "departure"
	creditChild    = "departure-1-render"
	creditSibling  = "departure-2-sibling"
	creditSpec     = "plan/release/fixes/spec-" + creditChild + ".md"
	creditFragment = newsFragmentDirectory + creditChild + ".md"
	creditGuide    = "docs/guide/widget.md"
	creditFull     = "standards/rfc/full/rfc4271.txt"
	creditSummary  = "standards/rfc/short/rfc4271.md"

	creditDraft        = "standards/rfc/drafts/draft-ietf-idr-linklocal-capability.txt"
	creditDraftSummary = "standards/rfc/short/draft-ietf-idr-linklocal-capability.md"
)

// creditFixture lands an umbrella, its child that departs from page, a sibling and a spec
// of no set, then the child's reviewed work, which corrects nothing. A design judge has
// approved the departure.
func creditFixture(t *testing.T, page string) string {
	t.Helper()
	root := newCommitRepository(t)
	configureCommitAuthor(t, root)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "umbrella-credit-fixture")
	text := strings.ReplaceAll(departureSpecText, departurePage, page)
	commitFixture(t, root, "the set", map[string]string{
		"plan/release/fixes/spec-" + creditUmbrella + ".md": "# Spec: departure\n",
		"plan/release/fixes/spec-" + creditSibling + ".md":  "# Spec: sibling\n",
		"plan/release/fixes/spec-unrelated.md":              "# Spec: unrelated\n",
		creditSpec:                                          text,
		departurePage:                                       "# Widget\n",
		creditFull:                                          "RFC 4271\n",
		creditSummary:                                       "# RFC 4271\n",
		newsTopicsPath:                                      newsVocabulary,
		siteManifestFile:                                    siteManifestFixture("guide/widget.md"),
		creditGuide:                                         "# Guide\n",
	}, nil)
	commitFixture(t, root, "child work\n\n"+trailerSpecWork+creditChild,
		map[string]string{departureCode: "package internal\n\nconst Departure = 1\n"}, nil)
	recordFixtureReview(t, root, "spec", creditChild, "verdict", "clean", "rounds", "1", "file", departureCode)
	if err := designtest.SeedJudgment(root, creditSpec, text, "approve"); err != nil {
		t.Fatal(err)
	}
	return root
}

// closeCredit prepares the closure of the child.
func closeCredit(root, noNews string) error {
	_, err := Create(root, &Options{Subject: "close the child", Remove: []string{creditSpec}, NoNews: noNews})
	return err
}

// TestDepartureCorrectedUnderTheUmbrella commits the correction of a departure under one
// stem after another, and closes the child after each.
func TestDepartureCorrectedUnderTheUmbrella(t *testing.T) {
	const noNews = "fixture: no operator-visible change"
	for _, departed := range []struct{ name, page, corrected, refusal string }{
		{"design-page", departurePage, departurePage, "the change set does not correct it\n"},
		{"published-standard", creditFull, creditSummary, "the change set does not correct it in " + creditSummary + "\n"},
		{"internet-draft", creditDraft, creditDraftSummary, "the change set does not correct it in " + creditDraftSummary + "\n"},
	} {
		t.Run(departed.name, func(t *testing.T) {
			root := creditFixture(t, departed.page)
			for _, stem := range []string{"unrelated", creditSibling} {
				commitFixture(t, root, "a correction\n\n"+trailerSpecWork+stem,
					map[string]string{departed.corrected: "# Corrected by " + stem + "\n"}, nil)
				err := closeCredit(root, noNews)
				if err == nil {
					t.Fatalf("a page corrected only under %s closed the child", stem)
				}
				for _, want := range []string{
					"it departs from " + departed.page + ", and " + departed.refusal,
					"Spec-work: " + creditChild + ")", "Spec-work: " + creditUmbrella + ")",
				} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal does not say %q: %v", want, err)
					}
				}
			}
			commitFixture(t, root, "a correction\n\n"+trailerSpecWork+creditUmbrella,
				map[string]string{departed.corrected: "# Corrected by the umbrella\n"}, nil)
			if err := closeCredit(root, noNews); err != nil {
				t.Fatalf("a page corrected under the umbrella was refused: %v", err)
			}
		})
	}
}

// TestDepartureFromAStandardWithNoSummarySaysSo closes a spec that departs from a standard
// that Ze has not summarized.
func TestDepartureFromAStandardWithNoSummarySaysSo(t *testing.T) {
	root := creditFixture(t, "standards/rfc/full/rfc4291.txt")
	err := closeCredit(root, "fixture: no operator-visible change")
	if err == nil {
		t.Fatal("a departure that nobody corrected was closed")
	}
	if want := "Ze has no summary standards/rfc/short/rfc4291.md yet: write it with /ze-rfc"; !strings.Contains(err.Error(), want) {
		t.Fatalf("the refusal does not say %q: %v", want, err)
	}
}

// TestUnapprovedDepartureOfAChildStaysRefused proves that the umbrella's commits answer
// for the correction alone, never for the approval.
func TestUnapprovedDepartureOfAChildStaysRefused(t *testing.T) {
	root := creditFixture(t, departurePage)
	// Another design text: the judgment recorded above is not about it.
	commitFixture(t, root, "another design\n\n"+trailerSpecWork+creditUmbrella, map[string]string{
		creditSpec:    strings.ReplaceAll(departureSpecText, "renders its own text", "renders another text"),
		departurePage: "# Corrected\n",
	}, nil)
	err := closeCredit(root, "fixture: no operator-visible change")
	if err == nil {
		t.Fatal("a departure that no judge approved was closed on the umbrella's correction")
	}
	if want := "departs from " + departurePage + " without an approved design review"; !strings.Contains(err.Error(), want) {
		t.Fatalf("refused for another reason: %v\nwant %q", err, want)
	}
}

// TestChildFragmentWrittenUnderTheUmbrella closes the child with a fragment, and the guide
// it names, that a commit under another stem wrote.
func TestChildFragmentWrittenUnderTheUmbrella(t *testing.T) {
	fragment := newsFragmentText("spec: "+creditChild+"\ntopic: BGP\nfeature: none: fixture\n"+
		"pages: "+creditGuide+"\ncompare: none: fixture\n", newsValidSections())
	for _, one := range []struct{ name, fragmentStem, pageStem, want string }{
		{"umbrella", creditUmbrella, creditUmbrella, ""},
		{"fragment-of-another-spec", "unrelated", creditUmbrella, "a stale fragment"},
		{"page-of-another-spec", creditUmbrella, "unrelated", creditGuide + ", which no work of this spec changed"},
	} {
		t.Run(one.name, func(t *testing.T) {
			root := creditFixture(t, departurePage)
			commitFixture(t, root, "news\n\n"+trailerSpecWork+one.fragmentStem, map[string]string{creditFragment: fragment}, nil)
			commitFixture(t, root, "guide\n\n"+trailerSpecWork+one.pageStem,
				map[string]string{creditGuide: "# Guide\n\nThe widget renders.\n"}, nil)
			commitFixture(t, root, "correction\n\n"+trailerSpecWork+creditUmbrella,
				map[string]string{departurePage: "# Corrected\n"}, nil)
			err := closeCredit(root, "")
			if one.want == "" {
				if err != nil {
					t.Fatalf("news written under the umbrella was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("news of another spec closed the child")
			}
			if !strings.Contains(err.Error(), one.want) {
				t.Fatalf("refused for another reason: %v\nwant %q", err, one.want)
			}
		})
	}
}

// TestUmbrellaPagesOwedByTheChild files the child under a feature whose declaration lists
// two guides. The umbrella updated the one that the fragment names, and changed the source
// that a website page links to. The child answers for its feature's pages, and not for the
// page that only the umbrella's work reaches.
func TestUmbrellaPagesOwedByTheChild(t *testing.T) {
	const second = "docs/guide/second.md"
	fragment := func(checked string) string {
		return newsFragmentText("spec: "+creditChild+"\ntopic: BGP\nfeature: thing\n"+
			"pages: "+creditGuide+"\ncompare: none: fixture\n"+checked, newsValidSections())
	}
	root := creditFixture(t, departurePage)
	commitFixture(t, root, "the feature", map[string]string{
		thingFeature:     thingDeclaration("Docs", creditGuide+", "+second),
		thingSource:      thingBefore,
		thingLab:         "<h1>Thing lab</h1>\n" + thingLink,
		second:           "# Second\n",
		siteManifestFile: siteManifestFixture("guide/widget.md", "guide/second.md"),
	}, nil)
	commitFixture(t, root, "umbrella work\n\n"+trailerSpecWork+creditUmbrella, map[string]string{
		creditFragment: fragment(""),
		creditGuide:    "# Guide\n\nThe widget renders.\n",
		departurePage:  "# Corrected\n",
		thingSource:    thingBefore + "\n// Changed under the umbrella.\n",
	}, nil)

	err := closeCredit(root, "")
	if err == nil {
		t.Fatal("a page of the feature that nobody updated or read closed the child")
	}
	if want := "it leaves out 1 published page(s)"; !strings.Contains(err.Error(), want) {
		t.Fatalf("refused for another reason: %v\nwant %q", err, want)
	}
	if !strings.Contains(err.Error(), second) {
		t.Errorf("the refusal does not name %s: %v", second, err)
	}
	assertRefusalOmits(t, err, thingLab)
	const unnamed = "a commit under the umbrella updated it, so name it under pages or compare"
	assertRefusalOmits(t, err, unnamed)

	commitFixture(t, root, "umbrella work\n\n"+trailerSpecWork+creditUmbrella,
		map[string]string{second: "# Second\n\nThe widget renders.\n"}, nil)
	err = closeCredit(root, "")
	if err == nil {
		t.Fatal("a page updated under the umbrella closed the child with nobody naming it")
	}
	if !strings.Contains(err.Error(), unnamed) {
		t.Errorf("the refusal does not say %q: %v", unnamed, err)
	}

	commitFixture(t, root, "umbrella work\n\n"+trailerSpecWork+creditUmbrella,
		map[string]string{creditFragment: fragment("checked: " + second + "\n")}, nil)
	if err := closeCredit(root, ""); err != nil {
		t.Fatalf("a page updated under the umbrella and named was asked about again: %v", err)
	}
}

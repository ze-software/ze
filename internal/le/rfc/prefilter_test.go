// Design: docs/contributing/rfc-conformance-gates.md -- what a check skips changes no answer

package rfc

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// prefilterSamples are short texts at the edge of each pattern: a keyword at
// either end of a text, cut short, glued to a letter, in mixed case, and
// spelled with U+017F, which `(?i)` folds onto `s`.
var prefilterSamples = []string{
	"", " ", "\n", "must", "MUST", "Must Not", "mus", "xmust", "mustard", "mu\u017ft", "\u017fhall", "SHALL NOT",
	"shal", "required", "REQUIRE", "unrequired", "m\xffust", "A speaker MUST\nsend it.",
	"key words", "Key Words are to be INTERPRETED", "The \u212aey word\u017f ... RFC 2119", "key words (BCP 14)",
	"key words bcp\t14", "interpreted as described in RFC 2119", "interpreted as described in [BCP 14]",
	"interpreted", "RFC 2119", "key words and nothing else", "21 19",
	"[Page 3]", "[Page 12]  ", "[Page]", "[page 3]", "text [Page 3] text", "Bradner   [Page\t1]\r",
	"1.  Introduction", "A.  Appendix", "Appendix B.  Notes", "a.  lower", " 1.  indented", "9", "\u00c9tat",
	"one\n\ntwo", "\n\none\n \t\ntwo\n", "one\n\v\ntwo", "one\n\u00a0\ntwo", "one\r\n\r\ntwo", "\f\n\none",
	"# a", " \t# a\nb # c\n#", "#", "a\n\t#\xff\r\nb", "\n#\n", "a b\tc\u0085d\u00a0e\u2003f", "\xffa \xfe\ufffd b",
}

// prefilterTexts answers the samples, with the texts of this checkout that
// reach every shape the patterns read: RFCs from before and after the RFC 2119
// key words, one that cites BCP 14, a draft, a contract, a summary, a Go test
// file and the functional tests of the rfc actions.
func prefilterTexts(t *testing.T) []string {
	t.Helper()
	root := checkoutRoot(t)
	texts := slices.Clone(prefilterSamples)
	for _, rel := range []string{
		"standards/rfc/full/rfc791.txt", "standards/rfc/full/rfc905.txt", "standards/rfc/full/rfc1035.txt",
		"standards/rfc/full/rfc2181.txt", "standards/rfc/full/rfc7606.txt", "standards/rfc/full/rfc9234.txt",
		"standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt", "standards/rfc/full/sflow-v5.txt",
		"standards/rfc/short/rfc7606.md", "internal/le/rfc/tags_test.go",
	} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // a path under the checkout
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(raw))
	}
	functional, err := filepath.Glob(filepath.Join(root, "test", "ui", "le-rfc-*.ci"))
	if err != nil {
		t.Fatal(err)
	}
	if len(functional) == 0 {
		t.Fatal("no test/ui/le-rfc-*.ci file, so no functional test is compared")
	}
	for _, path := range functional {
		raw, readErr := os.ReadFile(path) //nolint:gosec // a path under the checkout
		if readErr != nil {
			t.Fatal(readErr)
		}
		texts = append(texts, string(raw))
	}
	return texts
}

// prefilterPieces answers every text whole, and each of its lines and
// sentences, the units the guarded patterns are handed.
func prefilterPieces(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, text := range prefilterTexts(t) {
		out = append(out, text)
		out = append(out, strings.Split(text, "\n")...)
		out = append(out, splitSentences(strings.Join(strings.Fields(text), " "))...)
	}
	return out
}

// TestAPrefilterRefusesNoTextItsPatternMatches holds each guard to its pattern
// over every sample, line and sentence: a guard that says no never hides a
// match, and the two that answer for the pattern answer what it does.
//
// VALIDATES: the guarded readers find the sites, the key-words paragraphs, the
// headings and the page footers the patterns alone found.
// PREVENTS: an obligation, or a section, that a check stops seeing because a
// guard skipped the text that states it.
func TestAPrefilterRefusesNoTextItsPatternMatches(t *testing.T) {
	matched := map[string]int{}
	for _, text := range prefilterPieces(t) {
		for name, pattern := range map[string]*regexp.Regexp{
			"keyword": siteKeywordRE, "prose": siteProseRE, "source": sourceKeywordRE,
		} {
			if !pattern.MatchString(text) {
				continue
			}
			matched[name]++
			if !mayHoldSite(text) {
				t.Errorf("mayHoldSite refuses %.80q, which the %s pattern matches", text, name)
			}
		}
		want := boilerplateRE.FindStringIndex(text)
		if want != nil {
			matched["boilerplate"]++
		}
		if got := boilerplateIn(text); !slices.Equal(got, want) {
			t.Errorf("boilerplateIn(%.80q) = %v, the pattern answers %v", text, got, want)
		}
		if sectionHeadingRE.MatchString(text) {
			matched["heading"]++
			if !mayBeHeading(text) {
				t.Errorf("mayBeHeading refuses %.80q, which the heading pattern matches", text)
			}
		}
		footer := pageFooterRE.MatchString(text)
		if footer {
			matched["footer"]++
		}
		if got := pageFooterIn(text); got != footer {
			t.Errorf("pageFooterIn(%.80q) = %v, the pattern answers %v", text, got, footer)
		}
	}
	for _, name := range []string{"keyword", "prose", "source", "boilerplate", "heading", "footer"} {
		if matched[name] == 0 {
			t.Errorf("no text matched the %s pattern, so its guard was held to nothing", name)
		}
	}
}

// TestParagraphsCutsWhereTheBlankLinePatternDid holds paragraphs to the split
// it replaced: `\n\s*\n`, whitespace collapsed, empty ones dropped.
//
// VALIDATES: every site id, which counts the sentences of a section in order.
// PREVENTS: two paragraphs fused, or one cut, at a line that only looks blank.
func TestParagraphsCutsWhereTheBlankLinePatternDid(t *testing.T) {
	blankLine := regexp.MustCompile(`\n\s*\n`)
	for _, text := range prefilterTexts(t) {
		var want []string
		for _, one := range blankLine.Split(text, -1) {
			if flat := strings.Join(strings.Fields(one), " "); flat != "" {
				want = append(want, flat)
			}
		}
		if got := paragraphs(text); !reflect.DeepEqual(got, want) {
			t.Errorf("paragraphs(%.60q) answers %d paragraph(s), the pattern %d: %.200q, want %.200q",
				text, len(got), len(want), got, want)
		}
	}
}

// TestBehaviorBytesReadersAnswerWhatTheyReplaced holds dropHashComments and
// dropSpace to the pattern and the strings.Map call they replaced.
//
// VALIDATES: every recorded unit and producer fingerprint, taken over the old
// answer, still compares equal to one taken now.
// PREVENTS: a byte kept or dropped that stales the records of a whole carrier.
func TestBehaviorBytesReadersAnswerWhatTheyReplaced(t *testing.T) {
	hashComment := regexp.MustCompile(`(?m)^[ \t]*#.*$`)
	for _, text := range prefilterTexts(t) {
		if got, want := dropHashComments(text), hashComment.ReplaceAllString(text, ""); got != want {
			t.Errorf("dropHashComments(%.60q) = %.60q, the pattern leaves %.60q", text, got, want)
		}
		want := strings.Map(func(char rune) rune {
			if unicode.IsSpace(char) {
				return -1
			}
			return char
		}, text)
		if got := dropSpace(text); got != want {
			t.Errorf("dropSpace(%.60q) = %.60q, strings.Map answers %.60q", text, got, want)
		}
	}
}

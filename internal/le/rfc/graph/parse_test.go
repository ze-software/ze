package graph

// VALIDATES: the reference and header parser over each corpus trap (AC-2).
// PREVENTS: a missed edge shrinking a profile closure.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDashSeparatedReferenceHeading checks the heading used by RFC 2845.
// Method: parse exact citations from a dash-separated section and reject
// prose, non-normative headings and table-of-contents entries beside it.
func TestDashSeparatedReferenceHeading(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
		refs bool
	}{
		{
			name: "RFC 2845 heading and next section boundary",
			text: "8 - References\n\n" +
				"   [RFC1034] Mockapetris, P., RFC 1034, November 1987.\n\n" +
				"9 - Authors' Addresses\n\n   RFC 9999\n",
			want: []string{"rfc1034"},
			refs: true,
		},
		{
			name: "indented heading remains accepted",
			text: "   8 - References\n\n   [RFC1034] RFC 1034.\n",
			want: []string{"rfc1034"},
			refs: true,
		},
		{
			name: "indented table of contents with dot leaders",
			text: "Table of Contents\n\n   8 - References ........ 20\n\n   RFC 9999\n",
		},
		{
			name: "column zero table of contents with page number",
			text: "Table of Contents\n\n8 - References 20\n\n   RFC 9999\n",
		},
		{
			name: "prose with heading prefix",
			text: "8 - References are listed elsewhere.\n\n   RFC 9999\n",
		},
		{
			name: "non-normative heading",
			text: "8 - Non-Normative References\n\n   RFC 9999\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.text)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !slices.Equal(got.Cites, tc.want) {
				t.Errorf("Cites = %v, want %v", got.Cites, tc.want)
			}
			if got.HasReferences != tc.refs {
				t.Errorf("HasReferences = %v, want %v", got.HasReferences, tc.refs)
			}
		})
	}
}

// TestNormativeReferenceParse holds the reference parser to every trap the
// corpus research found (AC-2): a table of contents that repeats the headings
// indented, `RFC` wrapped onto the next line, `RFC-NNNN`, a combined
// References section, page furniture inside the section, a draft version
// suffix, and the informative section that must not be read.
// Method: one fixture per trap, each asserting the exact citation list.
func TestNormativeReferenceParse(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
		refs bool
	}{
		{
			name: "toc duplicates are not headings, informative is not read",
			text: "Table of Contents\n\n   9.  Normative References ........ 20\n   10. Informative References ...... 21\n\n" +
				"1.  Introduction\n\n   See [RFC1997].\n\n" +
				"9.  Normative References\n\n   [RFC4271]  Rekhter, Y., RFC 4271.\n\n" +
				"10.  Informative References\n\n   [RFC1771]  old, RFC 1771.\n",
			want: []string{"rfc4271"},
			refs: true,
		},
		{
			name: "RFC wrapped to the next line and RFC-NNNN",
			text: "Normative References\n\n   [1] Postel, J., RFC\n       791, 1981.\n   [2] Mills, RFC-1305.\n\nAuthors' Addresses\n\n   RFC 9999\n",
			want: []string{"rfc791", "rfc1305"},
			refs: true,
		},
		{
			name: "combined References runs through its subsections",
			text: "1.  Intro\n\n9.  References\n\n   [1] RFC 2453\n\n9.1  Additional References\n\n   [2] RFC 1058\n\nAuthor's Address\n\n   RFC 7777\n",
			want: []string{"rfc2453", "rfc1058"},
			refs: true,
		},
		{
			name: "page furniture does not end the section",
			text: "Normative References\n\n   [RFC4271] RFC 4271.\n\nRekhter, et al.         Standards Track                    [Page 98]\n\f\n" +
				"RFC 4271                         BGP-4                      January 2006\n\n   [RFC4760] RFC 4760.\n\nInformative References\n",
			want: []string{"rfc4271", "rfc4760"},
			refs: true,
		},
		{
			name: "draft citation loses its version, a six-digit number is no RFC",
			text: "Normative References\n\n   draft-ietf-idr-bgp-multisession-07\n   RFC 123456\n   RFC 0\n",
			want: []string{"draft-ietf-idr-bgp-multisession"},
			refs: true,
		},
		{
			name: "non-normative references are not read",
			text: "Normative References\n\n   [RFC4271] RFC 4271.\n\nNon-Normative References\n\n   [RFC1771] RFC 1771.\n\n" +
				"Non Normative References\n\n   [RFC1997] RFC 1997.\n",
			want: []string{"rfc4271"},
			refs: true,
		},
		{
			name: "no references section at all",
			text: "1.  Intro\n\n   This text cites RFC 4271 in prose only.\n",
			want: nil,
			refs: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.text)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !slices.Equal(got.Cites, tc.want) {
				t.Errorf("Cites = %v, want %v", got.Cites, tc.want)
			}
			if got.HasReferences != tc.refs {
				t.Errorf("HasReferences = %v, want %v", got.HasReferences, tc.refs)
			}
		})
	}
	if _, err := Parse("  \n"); err == nil {
		t.Error("an empty text parsed; it must be refused")
	}
}

// TestHeaderLinksParse holds the header reader to the lineage forms the corpus
// uses (AC-2): the author column on the same line, a continuation line, `RFC`
// and `RFCs` prefixes, an IEN list that is not RFCs, an `(if approved)` note,
// and the prose sentence old RFCs carry instead of a header line.
// Method: one fixture per form, asserting both lists exactly.
func TestHeaderLinksParse(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		updates   []string
		obsoletes []string
	}{
		{
			name:      "author column and continuation line",
			text:      "Network Working Group                                         Y. Rekhter\nUpdates: 1997, 4271, 4360,                                    A. Author\n         4456, 6368                                           Org\nObsoletes: 1771                                            S. Hares, Ed.\n\n",
			updates:   []string{"rfc1997", "rfc4271", "rfc4360", "rfc4456", "rfc6368"},
			obsoletes: []string{"rfc1771"},
		},
		{
			name:      "RFC and RFCs prefixes, IENs dropped, note cut",
			text:      "Obsoletes: RFCs 760, 777, IENs 128, 129\nUpdates: 4271 (if approved)\n\n",
			updates:   []string{"rfc4271"},
			obsoletes: []string{"rfc760", "rfc777"},
		},
		{
			name:      "prose lineage with RFC wrapped and an anchor",
			text:      "Network Working Group\n\nAbstract\n\n   This memo obsoletes RFC\n   2463 [RFC-2463] and RFC 2464. This document updates RFC 2780.\n\n1.  Introduction\n\n   This document updates RFC 9999 in the body, which is not front matter.\n",
			updates:   []string{"rfc2780"},
			obsoletes: []string{"rfc2463", "rfc2464"},
		},
		{
			name: "no lineage",
			text: "Network Working Group\n\nAbstract\n\n   This document updates the definition of options.\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.text)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !slices.Equal(got.Updates, tc.updates) {
				t.Errorf("Updates = %v, want %v", got.Updates, tc.updates)
			}
			if !slices.Equal(got.Obsoletes, tc.obsoletes) {
				t.Errorf("Obsoletes = %v, want %v", got.Obsoletes, tc.obsoletes)
			}
		})
	}
}

// TestRFCNumberBounds holds the five-digit bound of the boundary table: 1 and
// 99999 are RFC numbers, 0 and a six-digit run are not.
func TestRFCNumberBounds(t *testing.T) {
	for digits, want := range map[string]bool{"1": true, "99999": true, "0": false, "100000": false} {
		if _, ok := rfcStem(digits); ok != want {
			t.Errorf("rfcStem(%q) = %v, want %v", digits, ok, want)
		}
	}
	if !strings.HasPrefix(DraftStem("draft-a-b-16"), "draft-a-b") || DraftStem("draft-a-b-16") != "draft-a-b" {
		t.Errorf("DraftStem kept the version: %q", DraftStem("draft-a-b-16"))
	}
}

// TestIsReferencesHeadingAnswersThePattern holds isReferencesHeading to
// combinedHeadingRE over the headings it was written for, near misses, and
// every line of four corpus texts, one of them indenting its heading.
//
// VALIDATES: the same references sections, so the same graph edges.
// PREVENTS: a heading the suffix test skips, which would drop every normative
// citation of that text.
func TestIsReferencesHeadingAnswersThePattern(t *testing.T) {
	lines := []string{"", "s", "References", "REFERENCES", "reference", "11. References", "Appendix A. References",
		"7 - Bibliography", "References and Bibliography", "bibliographies", "reference\u017f", "Reference\xff",
		"Normative References", "12.1.  references", "preferences", "Security"}
	for _, stem := range []string{"rfc791", "rfc905", "rfc2845", "rfc7606"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "standards", "rfc", "full", stem+".txt")) //nolint:gosec // a path under the checkout
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, strings.Split(string(raw), "\n")...)
	}
	matched := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		want := combinedHeadingRE.MatchString(trimmed)
		if want {
			matched++
		}
		if got := isReferencesHeading(trimmed); got != want {
			t.Errorf("isReferencesHeading(%q) = %v, the pattern answers %v", trimmed, got, want)
		}
	}
	if matched < 8 {
		t.Errorf("only %d line(s) matched the pattern, so the comparison proves little", matched)
	}
}

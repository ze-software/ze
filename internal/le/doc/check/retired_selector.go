// Design: docs/architecture/le/doc.md -- the retired selector value sweep
// Related: retired.go -- shared historical record matcher (retiredRecords) and owned-row skipper
// Related: repository.go -- the tracked-file walk shared by links and retired sweeps
//
// The sweep finds a retired data-plane selector value (netlink, nft, tc, now
// kernel) wherever a line uses it to name a data plane, in every file git tracks
// outside the declared file classes F-1 to F-4. The same words name Linux
// mechanisms too, so the word alone is no finding: its place on the line
// decides (namesDataPlane). No list of exceptions exists. A new shape that names
// a data plane belongs in namesDataPlane, with a fixture line. It exits 1 on any
// finding, 2 on an unreadable file, and runs as a stage of the full verify
// (internal/le/verify/engine/stages.go).

package doccheck

import (
	"bytes"
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The three retired data-plane selector values and their single successor,
// declared once, in the sweep (AC-20 of spec-dataplane-compatibility-guard).
const (
	selectorValNetlink         = "netlink"
	selectorValNFT             = "nft"
	selectorValTC              = "tc"
	retiredSelectorReplacement = "kernel"
)

var retiredSelectorValues = [...]string{
	selectorValNetlink,
	selectorValNFT,
	selectorValTC,
}

// retiredSelectorNotZePrefixes declares file class F-2: vendored code, copied
// references, the website's vendored xterm.js build, and patches to Linux or
// vendored modules whose words Ze does not write. A published standard kept under
// standards/<publisher>/full/ is F-2 too (retiredSelectorStandardsCopy).
var retiredSelectorNotZePrefixes = [...]string{
	"vendor/",
	"third_party/",
	"standards/reference/",
	"website/assets/vendor/xterm/",
	"deploy/kernel/runtime/patches/",
	"internal/le/vendorpatch/patches/",
	creditTextsPrefix,
}

// retiredSelectorStandardsCopy reports whether rel is a published standard
// kept verbatim under standards/<publisher>/full/, for any publisher (file
// class F-2): its words are the publisher's, never Ze's.
func retiredSelectorStandardsCopy(rel string) bool {
	rest, found := strings.CutPrefix(rel, "standards/")
	if !found {
		return false
	}
	_, rest, found = strings.Cut(rest, "/")
	if !found {
		return false
	}
	return strings.HasPrefix(rest, "full/")
}

// retiredSelectorSweepFiles and retiredSelectorSweepDir declare file class
// F-3: the sweep itself, its test, and its fixture tree.
var retiredSelectorSweepFiles = [...]string{
	"internal/le/doc/check/retired_selector.go",
	"internal/le/doc/check/retired_selector_test.go",
}

const retiredSelectorSweepDir = "internal/le/doc/check/testdata/retired_selector/"

// retiredSelectorProofFiles declares file class F-4: the AC-19 tests that write
// an old selector value on purpose to prove it is refused.
var retiredSelectorProofFiles = [...]string{
	"internal/component/config/dataplane_retired_values_test.go",
	"test/parse/dataplane-refuses-old-backend-names.ci",
	"test/plugin/dataplane-old-backend-names-refuse-start.ci",
}

// RetiredSelectorMatch is one tracked occurrence of a retired selector value.
type RetiredSelectorMatch struct {
	File        string `json:"file"`
	Line        int    `json:"line"`
	Old         string `json:"old"`
	Replacement string `json:"replacement"`
}

// retiredSelectorReport is the answer of `le doc check retired-selector-values`.
type retiredSelectorReport struct {
	Matches    []RetiredSelectorMatch `json:"matches"`
	Count      int                    `json:"count"`
	Unreadable []string               `json:"unreadable,omitempty"`
}

// Text renders every finding naming its file, line, old value and successor,
// any unreadable file, and the finding count.
func (r retiredSelectorReport) Text() string {
	var out textbuf.Buffer
	for _, match := range r.Matches {
		out.Str(match.File).Byte(':').Int(int64(match.Line)).
			Str(": retired selector value ").Str(match.Old).
			Str(" (use ").Str(match.Replacement).Str(")\n")
	}
	for _, rel := range r.Unreadable {
		out.Str("unreadable: ").Str(rel).Byte('\n')
	}
	out.Int(int64(r.Count)).Str(" tracked occurrence(s) name a retired selector value\n")
	return out.String()
}

// byteSpan is a half-open byte range [start, end) inside a file.
type byteSpan struct {
	start int
	end   int
}

// retiredSelectorFileExcluded returns the file-class exclusion predicate
// applying F-1 through F-4 in order.
func retiredSelectorFileExcluded(recordMatch func(string) bool) func(string) bool {
	return func(rel string) bool {
		// F-1: history records shared with retired.go.
		if recordMatch(rel) {
			return true
		}
		// F-2: not Ze's text.
		if retiredSelectorStandardsCopy(rel) {
			return true
		}
		for _, prefix := range &retiredSelectorNotZePrefixes {
			if strings.HasPrefix(rel, prefix) {
				return true
			}
		}
		// F-3: the sweep itself, its tests and its fixture tree.
		if slices.Contains(retiredSelectorSweepFiles[:], rel) {
			return true
		}
		if strings.HasPrefix(rel, retiredSelectorSweepDir) {
			return true
		}
		// F-4: the AC-19 refusal proof tests.
		return slices.Contains(retiredSelectorProofFiles[:], rel)
	}
}

// sweepRetiredSelectors walks every tracked file under root outside file
// classes F-1 to F-4 and returns every retired selector value that names a data
// plane.
func sweepRetiredSelectors(root string) (retiredSelectorReport, error) {
	recordMatch := newRetiredRecordMatcher()
	files, err := trackedFiles(root)
	if err != nil {
		return retiredSelectorReport{}, err
	}

	report := retiredSelectorReport{Matches: []RetiredSelectorMatch{}}
	unreadable, err := walkTracked(root, files, retiredSelectorFileExcluded(recordMatch), func(rel string, raw []byte) error {
		if slices.Contains(raw, 0) {
			return nil
		}
		scanRetiredSelectorFile(rel, raw, &report.Matches)
		return nil
	})
	if err != nil {
		return retiredSelectorReport{}, err
	}
	for _, file := range unreadable {
		var tb textbuf.Buffer
		report.Unreadable = append(report.Unreadable, tb.Str(file.rel).Str(": ").Err(file.err).String())
	}
	report.Count = len(report.Matches)
	return report, nil
}

// runRetiredSelectorCheck is `le doc check retired-selector-values` (AC-20).
func runRetiredSelectorCheck(root string) (any, int) {
	report, err := sweepRetiredSelectors(root)
	if err != nil {
		return errorReport{Error: err.Error()}, 2
	}
	if len(report.Unreadable) != 0 {
		return report, 2
	}
	if len(report.Matches) != 0 {
		return report, 1
	}
	return report, 0
}

// scanRetiredSelectorFile scans one tracked non-binary file and appends every
// retired selector value that names a data plane to matches.
func scanRetiredSelectorFile(rel string, raw []byte, matches *[]RetiredSelectorMatch) {
	isGo := strings.HasSuffix(rel, ".go")
	var textSpans []byteSpan
	if isGo {
		textSpans = goTextSpans(rel, raw)
	}
	spanCursor := 0
	ownsRows := retiredOwnsRows(rel)
	inOwnedRows := false

	text := string(raw)
	lineNo := 0
	for lineStart := 0; lineStart <= len(text); {
		end := strings.IndexByte(text[lineStart:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += lineStart
		}
		lineNo++
		line := text[lineStart:end]
		nextStart := end + 1

		if ownsRows {
			inOwnedRows = retiredOwnedRowsAfter(inOwnedRows, line)
			if inOwnedRows {
				lineStart = nextStart
				continue
			}
		}

		for pos := 0; pos < len(line); {
			if !isWordByte(line[pos]) {
				pos++
				continue
			}
			wordStart := pos
			for pos < len(line) && isWordByte(line[pos]) {
				pos++
			}
			old, matched := matchRetiredSelectorValue(line[wordStart:pos])
			if !matched {
				continue
			}
			// An identifier of Go code is never a selector value.
			if isGo {
				absStart := lineStart + wordStart
				absEnd := lineStart + pos
				if !offsetInTextSpans(textSpans, &spanCursor, absStart, absEnd) {
					continue
				}
			}
			if !namesDataPlane(line, wordStart, pos) {
				continue
			}
			*matches = append(*matches, RetiredSelectorMatch{
				File:        rel,
				Line:        lineNo,
				Old:         old,
				Replacement: retiredSelectorReplacement,
			})
		}
		lineStart = nextStart
	}
}

// A line names a data plane with a word when the text around the word has one of
// these shapes. Each reads lower-case text: a selectorAfter, selectorBackendCall or
// selectorBackendList shape the text before the word, a selectorBefore shape the
// text after it.
var (
	// backend nft, backend: "nft", backend != "nft", data plane (nft), backend is
	// nft, backend to nft.
	selectorAfterBackend = regexp.MustCompile("(?:^|[^a-z])(?:backends?|data[- ]?planes?)(?: is| to)?[ \t\"'`:=!({\\[]+$")
	// const defaultBackendName = "nft", kernelDataPlane := "netlink".
	selectorNamedValue = regexp.MustCompile("(?:backend|data_?plane)[a-z0-9_]*[ \t]*(?::=|=|:)[ \t]*[\"'`]$")
	// enum nft; and the selector nft.
	selectorAfterEnum = regexp.MustCompile("(?:^|[^a-z])(?:enum|selector)[ \t]+[\"'`]?$")
	// LoadBackend("nft") and Register("nft", newBackend).
	selectorBackendCall = regexp.MustCompile("(?:backend|register)\\([ \t]*[\"'`]$")
	// ze:backend "nft vpp", for each word of the list.
	selectorBackendList = regexp.MustCompile("ze:backend[ \t]+\"[^\"]*$")
	// default "tc", defaults to nft.
	selectorAfterDefault = regexp.MustCompile("(?:^|[^a-z])defaults?(?: to| is)?[ \t\"'`:=]+$")
	// vpp/nft, one plane of a choice.
	selectorAfterPlane = regexp.MustCompile("(?:^|[^a-z0-9_./-])[\"'`]?(?:vpp|kernel|netlink|nft|tc)[\"'`]?(?:/| / )[\"'`]?$")

	// nft backend, nft-backed, nft data plane, nft plane, nft-only.
	selectorBeforeBackend = regexp.MustCompile("^(?:[\"'`)]?[ \t-]+(?:backends?|backed|(?:data[- ]?)?planes?)|-only)(?:[^a-z]|$)")
	// nft or vpp, vpp or nft: a choice in words. "netlink and VPP monitors" is no
	// choice: it names two mechanisms.
	selectorBeforeOrPlane = regexp.MustCompile("^[\"'`]?[ \t]+or[ \t]+[\"'`]?vpp(?:[^a-z0-9_./-]|[.](?:[ \t]|$)|$)")
	selectorAfterOrPlane  = regexp.MustCompile("(?:^|[^a-z0-9_./-])vpp[\"'`]?[ \t]+or[ \t]+[\"'`]?$")
	// nft and vpp backends: two planes that one word names together.
	selectorBeforeAndPlane = regexp.MustCompile("^[\"'`]?[ \t]+and[ \t]+[\"'`]?(?:vpp|kernel)[\"'`]?[ \t]+(?:[a-z]+[ \t]+)?(?:backends?|data[- ]?planes?)(?:[^a-z]|$)")
	// nft (the default), nft by default, with nft only, back to `nft`: a value somebody sets.
	selectorBeforeDefault = regexp.MustCompile("^[\"'`]?[ \t]+(?:\\((?:the )?default\\)|by default(?:[^a-z]|$))")
	selectorBeforeOnly    = regexp.MustCompile("^[\"'`]?[ \t]+only[ \t]*(?:[^a-z \t]|$)")
	selectorAfterBackTo   = regexp.MustCompile("(?:^|[^a-z])back to [\"'`]?$")
	selectorEndOfValue    = regexp.MustCompile("^[\"'`]?(?:[^a-z0-9_./\"'`-]|[.](?:[ \t]|$)|$)")
	// nft interface backend: one or two words that describe the backend, none of
	// them in selectorJoiningWords.
	selectorBeforeDescribed = regexp.MustCompile("^[\"'`]?[ \t]+([a-z]+)[ \t]+(?:([a-z]+)[ \t]+)?(?:backends?|data[- ]?planes?)(?:[^a-z]|$)")
	// nft/vpp, one plane of a choice.
	selectorBeforePlane = regexp.MustCompile("^[\"'`]?(?:/| / )[\"'`]?(?:vpp|kernel|netlink|nft|tc)(?:[^a-z0-9_./-]|[.](?:[ \t]|$)|$)")
)

// selectorJoiningWords end the phrase that the old name belongs to: in "netlink
// in the backend" the name does not describe the backend.
var selectorJoiningWords = []string{
	"a", "an", "and", "as", "at", "by", "each", "every", "for", "from", "in", "into", "is", "its", "no", "of", "on",
	"or", "so", "that", "the", "this", "to", "when", "which", "with",
}

// describesBackend reports whether after opens with one or two words that
// describe a backend, so that the old name before them names it.
func describesBackend(after string) bool {
	words := selectorBeforeDescribed.FindStringSubmatch(after)
	if words == nil {
		return false
	}
	return !slices.Contains(selectorJoiningWords, words[1]) && !slices.Contains(selectorJoiningWords, words[2])
}

// namesDataPlane reports whether the word at line[start:end] stands where a
// data plane is named: as the value of a backend or of a default, as the name of
// a backend, or as one plane of a choice. Elsewhere the word is a Linux
// mechanism (a netlink socket, the nft program), a path or part of a longer
// name.
func namesDataPlane(line string, start, end int) bool {
	before, after := strings.ToLower(line[:start]), strings.ToLower(line[end:])
	for _, shape := range []*regexp.Regexp{
		selectorAfterBackend, selectorBackendCall, selectorBackendList, selectorAfterDefault, selectorAfterPlane,
		selectorAfterOrPlane, selectorNamedValue, selectorAfterEnum,
	} {
		if shape.MatchString(before) {
			return true
		}
	}
	// "back to netlink.LinkByIndex" calls a function.
	if selectorAfterBackTo.MatchString(before) && selectorEndOfValue.MatchString(after) {
		return true
	}
	// internal/plugins/firewall/nft and iface-netlink are names of their own.
	if strings.HasSuffix(before, "/") {
		return false
	}
	if strings.HasSuffix(before, "-") {
		return false
	}
	if strings.HasSuffix(before, ".") {
		return false
	}
	for _, shape := range []*regexp.Regexp{
		selectorBeforeBackend, selectorBeforePlane, selectorBeforeOrPlane, selectorBeforeAndPlane, selectorBeforeDefault, selectorBeforeOnly,
	} {
		if shape.MatchString(after) {
			return true
		}
	}
	return describesBackend(after)
}

// matchRetiredSelectorValue reports whether word folds to one of the declared
// retired selector values, returning its canonical lower-case spelling.
func matchRetiredSelectorValue(word string) (string, bool) {
	for _, value := range retiredSelectorValues {
		if len(word) == len(value) && strings.EqualFold(word, value) {
			return value, true
		}
	}
	return "", false
}

// goTextSpans returns sorted half-open byte ranges of every comment, string
// literal and rune literal in a Go file, as go/scanner tokenizes it.
func goTextSpans(rel string, raw []byte) []byteSpan {
	fset := token.NewFileSet()
	file := fset.AddFile(rel, fset.Base(), len(raw))
	var s scanner.Scanner
	s.Init(file, raw, nil, scanner.ScanComments)
	var spans []byteSpan
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		// Only comments, string literals and rune literals carry non-code text for O-1.
		//exhaustive:ignore
		switch tok {
		case token.COMMENT, token.STRING, token.CHAR:
			offset := file.Offset(pos)
			spans = append(spans, byteSpan{
				start: offset,
				end:   goTokenEnd(raw, offset, tok, lit),
			})
		}
	}
	return spans
}

// goTokenEnd computes the raw byte end offset of a comment, string, or rune
// token, avoiding CR-stripping drift on raw strings or comments.
func goTokenEnd(raw []byte, offset int, tok token.Token, lit string) int {
	// Only line comments, block comments and raw strings need raw-byte scanning.
	//exhaustive:ignore
	switch tok {
	case token.COMMENT:
		if offset+1 < len(raw) && raw[offset+1] == '/' {
			if nl := bytes.IndexByte(raw[offset:], '\n'); nl >= 0 {
				return offset + nl
			}
			return len(raw)
		}
		if offset+1 < len(raw) && raw[offset+1] == '*' {
			if closeIdx := bytes.Index(raw[offset+2:], []byte("*/")); closeIdx >= 0 {
				return offset + 2 + closeIdx + 2
			}
			return len(raw)
		}
	case token.STRING:
		if offset < len(raw) && raw[offset] == '`' {
			if closeIdx := bytes.IndexByte(raw[offset+1:], '`'); closeIdx >= 0 {
				return offset + 1 + closeIdx + 1
			}
			return len(raw)
		}
	}
	return min(offset+len(lit), len(raw))
}

// offsetInTextSpans reports whether [start, end) lies inside any sorted span,
// advancing cursor monotonically across the file.
func offsetInTextSpans(spans []byteSpan, cursor *int, start, end int) bool {
	for *cursor < len(spans) && spans[*cursor].end <= start {
		*cursor++
	}
	if *cursor >= len(spans) {
		return false
	}
	span := spans[*cursor]
	return span.start <= start && end <= span.end
}

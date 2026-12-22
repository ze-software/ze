// Design: docs/architecture/site-facts.md -- the plain-text guard over a built artifact
// Related: factmark.go -- markedFact, the one element a published value may stand in
// Related: actions.go -- runCheck reports what this file finds
// Related: rfccompliance.go -- rfcComplianceDirectory, the RFC section the ratchet may list

package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// plainFigure is one snapshot value a page shows outside its marker: the page,
// the figure as the reader sees it, and the snapshot key it matched.
type plainFigure struct {
	Page   string `json:"page"`
	Figure string `json:"figure"`
	Key    string `json:"key"`
}

// publishedFigure is one string the guard looks for in a page's text.
//
// A figure with no Unit is one of the snapshot's display strings, carrying a
// thousands separator or a "+", which reads as nothing but that figure wherever
// it stands. A figure with a Unit is a whole number of 100 or more, or a round
// display string (one significant digit, as "100+"), which is a published value
// only beside its unit word: smaller numbers, bare numbers and round figures
// are too common in prose (years, section numbers, "100+ days", counts of other
// things) to match without refusing pages that are right. A whole number needs
// its unit word as the very next word. A round display string is Nearby: any
// word sharing its unit's stem within unitWindowWords words of the same clause
// counts ("100+ Go fuzz targets", "200+ tests in the editor"), because its "+"
// already makes it rarer in prose than a bare number. A key whose last word
// holds no letter (an index) has no unit word, so neither its whole number nor
// its round display string is guarded here.
type publishedFigure struct {
	Key    string
	Text   string
	Unit   string
	Nearby bool
}

// unitWindowWords is how many words after a round display string the guard
// reads for its unit word. Four reaches "200+ tests in the editor", the
// farthest phrasing a copy of a current fact takes; "100+ days of fuzzing" is
// the price, refused as a fuzz count, and a page that means days writes the
// figure another way or marks the real one.
const unitWindowWords = 4

// unitStemMin is the shortest unit stem matched as a word prefix. A shorter
// unit ("ms") would prefix too many words, so it must stand whole.
const unitStemMin = 4

// rawFigureMin is the smallest whole number the guard matches beside its unit
// word. A value under it is matched only as a display string.
const rawFigureMin = 100

// displayFigurePattern matches a display string: a grouped number, a number
// with a "+", or both.
var displayFigurePattern = regexp.MustCompile(`^(?:\d{1,3}(?:,\d{3})+\+?|\d+\+)$`)

// publishedFigures answers every figure the snapshot publishes, sorted by key,
// so a value two keys share is reported under the first.
//
// The figures derive from the snapshot's own keys, so a value a later section
// adds is guarded with no edit here. A key's unit word is the last word of its
// own name, with the _display suffix dropped: cli_commands is "commands",
// tests.unit_display is "unit". A last word with no letter is an index, not a
// unit, and its key is skipped unless its value is a display string that is
// not round.
func publishedFigures(snapshot siteFactSnapshot) []publishedFigure {
	var figures []publishedFigure
	for _, key := range snapshot.keys() {
		if strings.HasPrefix(key, "_") {
			continue
		}
		value, _ := snapshot.value(key)
		if displayFigurePattern.MatchString(value) {
			if !roundDisplayFigure(value) {
				figures = append(figures, publishedFigure{Key: key, Text: value})
				continue
			}
			// A round display string ("100+", "2,000+") is "a hundred or
			// more" in any sentence: matched bare, tests.fuzz_display at
			// "100+" refused a talk's "100+ days". Near its unit word it is
			// still the published value, so it is matched there.
			unit := factUnit(key)
			if !strings.ContainsFunc(unit, unicode.IsLetter) {
				continue
			}
			figures = append(figures, publishedFigure{Key: key, Text: value, Unit: unit, Nearby: true})
			continue
		}
		number, err := strconv.Atoi(value)
		if err != nil {
			continue
		}
		if number < rawFigureMin {
			continue
		}
		unit := factUnit(key)
		// A key that ends in an index (health.<metric>.detail.15, the 15th
		// figure of a sentence) names no unit word, so no text can show it
		// beside one: matched against the index, the year of a date in that
		// sentence was refused beside every footer stamped at 15:xx. Those
		// figures are policed on their own page by
		// TestEveryHealthFigureIsAMarkedSnapshotValue.
		if !strings.ContainsFunc(unit, unicode.IsLetter) {
			continue
		}
		figures = append(figures, publishedFigure{Key: key, Text: value, Unit: unit})
		if grouped := groupThousands(number); grouped != value {
			figures = append(figures, publishedFigure{Key: key, Text: grouped, Unit: unit})
		}
	}
	return figures
}

// roundDisplayFigure answers whether a display string has one significant
// digit: every digit after the first is a zero ("100+", "2,000+").
func roundDisplayFigure(value string) bool {
	digits := strings.TrimSuffix(strings.ReplaceAll(value, ",", ""), "+")
	return strings.Trim(digits[1:], "0") == ""
}

// factUnit answers the unit word of one snapshot key.
func factUnit(key string) string {
	name := key[strings.LastIndex(key, ".")+1:]
	name = strings.TrimSuffix(name, "_display")
	return name[strings.LastIndex(name, "_")+1:]
}

// plainFigureRatchetFile is the committed list, relative to the website
// sources, of the RFC pages that may still show server-written figures. The
// RFC section's own spec (spec-rfc-figures-sectioned-presentation) empties it
// as each page moves to data-ze-rfc markers; the check only ever shrinks it.
const plainFigureRatchetFile = "data/plain-figure-ratchet.json"

// plainFigureCheck is what the guard answers for one artifact: the figures
// pages show outside a marker, and the ratchet entries owed removal because
// their page shows none.
type plainFigureCheck struct {
	Figures      []plainFigure
	StaleRatchet []string
}

// plainFigureRatchet is the committed ratchet file.
type plainFigureRatchet struct {
	Pages []plainFigureRatchetPage `json:"pages"`
}

// plainFigureRatchetPage is one listed page and why it still shows plain
// figures.
type plainFigureRatchetPage struct {
	Page   string `json:"page"`
	Reason string `json:"reason"`
}

// checkPlainFigures walks every HTML page of one artifact and answers each
// snapshot value it shows outside a marker, less the pages the ratchet lists,
// and each listed page that shows none.
//
// The snapshot is the artifact's own data/site-facts.json, which is the file a
// reader's browser fills the marked values from. An artifact without one is
// refused, because no value could be told from plain text. The ratchet is read
// from the website sources, never from the artifact, and never written.
func checkPlainFigures(source, output string) (plainFigureCheck, error) {
	ratcheted, err := loadPlainFigureRatchet(source)
	if err != nil {
		return plainFigureCheck{}, err
	}
	findings, err := plainFiguresOfArtifact(output)
	if err != nil {
		return plainFigureCheck{}, err
	}
	var check plainFigureCheck
	carried := map[string]bool{}
	for _, finding := range findings {
		if ratcheted[finding.Page] {
			carried[finding.Page] = true
			continue
		}
		check.Figures = append(check.Figures, finding)
	}
	for page := range ratcheted {
		if !carried[page] {
			check.StaleRatchet = append(check.StaleRatchet, page)
		}
	}
	slices.Sort(check.StaleRatchet)
	return check, nil
}

// loadPlainFigureRatchet reads the committed ratchet file and answers the set
// of pages it lists.
//
// A missing file, a field it does not hold, a page outside the RFC section, a
// path that is not clean, a page listed twice and a page with no reason are
// each refused by name: the list exists only for the RFC section's
// server-written figures, so an entry anywhere else would be an exemption.
func loadPlainFigureRatchet(source string) (map[string]bool, error) {
	path := filepath.Join(source, filepath.FromSlash(plainFigureRatchetFile))
	content, err := os.ReadFile(path) //nolint:gosec // the check reads the committed list of the checkout it serves
	if err != nil {
		return nil, fmt.Errorf("read the plain-figure ratchet %s: %w; the file is committed with the website sources, "+
			"so restore it from git: git show HEAD:website/%s", path, err, plainFigureRatchetFile)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var ratchet plainFigureRatchet
	if err := decoder.Decode(&ratchet); err != nil {
		return nil, fmt.Errorf("parse the plain-figure ratchet %s: %w; it holds only {\"pages\": [{\"page\", \"reason\"}]}", path, err)
	}
	if ratchet.Pages == nil {
		return nil, fmt.Errorf("the plain-figure ratchet %s states no \"pages\" list; an empty list is written []", path)
	}
	section := rfcComplianceDirectory + "/"
	listed := make(map[string]bool, len(ratchet.Pages))
	for _, entry := range ratchet.Pages {
		if !strings.HasPrefix(entry.Page, section) {
			return nil, fmt.Errorf("the plain-figure ratchet %s lists %q, which is outside the RFC section %s; "+
				"only an RFC page may be listed, so mark the page's figures with data-ze-stat and remove the entry",
				path, entry.Page, section)
		}
		if pathpkg.Clean(entry.Page) != entry.Page {
			return nil, fmt.Errorf("the plain-figure ratchet %s lists %q, which is not a clean artifact path; write it as %q",
				path, entry.Page, pathpkg.Clean(entry.Page))
		}
		page := versionPath(entry.Page)
		if listed[page] {
			return nil, fmt.Errorf("the plain-figure ratchet %s lists %q twice; remove the second entry", path, entry.Page)
		}
		if strings.TrimSpace(entry.Reason) == "" {
			return nil, fmt.Errorf("the plain-figure ratchet %s lists %q with no reason; state why its figures are still server-written",
				path, entry.Page)
		}
		listed[page] = true
	}
	return listed, nil
}

// plainFiguresOfArtifact walks every published HTML file of one artifact and
// answers each snapshot value it shows outside a marker.
//
// Release snapshots have their own facts. The current build also skips
// every path publicationIgnored names (the artifact's own ignore list, tmp/
// among it, and the git metadata), so a page kept under tmp/ for review is not
// judged as a published one. It does not skip unpublishedDirectories: assets/
// holds no route, yet assets/header.html is the shared header every page shows,
// and its navigation descriptions carry figures a reader sees.
func plainFiguresOfArtifact(output string) ([]plainFigure, error) {
	snapshot, err := loadSiteFactSnapshot(output)
	if err != nil {
		return nil, err
	}
	if snapshot.facts == nil {
		return nil, fmt.Errorf("%s is absent, so the site check cannot tell a published value from plain text; "+
			"build the artifact first: ./le site build output %s", snapshot.path, output)
	}
	figures := publishedFigures(snapshot)
	var findings []plainFigure
	err = filepath.WalkDir(output, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(output, path)
		if err != nil {
			return err
		}
		if publicationIgnored(filepath.ToSlash(relative)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if isReleaseDirectory(relative) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), htmlExtension) {
			return nil
		}
		if datedUpdateReport(filepath.ToSlash(relative)) {
			return nil
		}
		content, err := os.ReadFile(path) //nolint:gosec // the check reads the artifact it was pointed at
		if err != nil {
			return err
		}
		found, err := plainFigures(filepath.ToSlash(relative), string(content), figures)
		if err != nil {
			return err
		}
		findings = append(findings, found...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return findings, nil
}

// datedUpdateReport answers whether page is one dated update report,
// project/changes/<YYYY-MM-DD>/index.html. A report states the values of its
// own day and its post keeps them fixed (ze-stat-snapshot), so a figure on it
// is history: on the day it is published it equals the live value, and it is
// still never a copy that should follow it.
func datedUpdateReport(page string) bool {
	rest, ok := strings.CutPrefix(page, changesDirectory+"/")
	if !ok {
		return false
	}
	date, name, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	if name != pageIndexFile {
		return false
	}
	_, err := time.Parse(time.DateOnly, date)
	return err == nil
}

// plainFigures answers each figure one page shows outside a marker.
//
// It walks the parsed page, the head included, because a title or a link
// preview description is read without the script that fills a marker. Text
// inside an element carrying data-ze-stat (a value of data/site-facts.json) or
// data-ze-rfc (a value of data/rfc/<stem>.json) is marked. Text inside code,
// pre, script and style is not prose a reader takes as a figure, and a template
// is a history list's unfilled row. The text attributes a reader or a crawler
// reads (meta content, title, alt, aria-label) are judged with the text, except
// one the element marks as a history file's value (data-ze-history-<attribute>).
func plainFigures(page, content string, figures []publishedFigure) ([]plainFigure, error) {
	document, err := xhtml.Parse(strings.NewReader(content))
	if err != nil {
		return nil, err
	}
	var findings []plainFigure
	// The walk is iterative, so a deeply nested page costs memory, never stack.
	stack := []*xhtml.Node{document}
	for len(stack) != 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == xhtml.TextNode {
			findings = append(findings, figuresIn(page, node.Data, figures)...)
			continue
		}
		if node.Type == xhtml.ElementNode {
			if figureMarked(node) {
				continue
			}
			if slices.Contains([]string{htmlTagCode, "pre", htmlTagScript, htmlTagStyle, htmlTagTemplate}, node.Data) {
				continue
			}
			for _, attribute := range node.Attr {
				if !figureAttribute(node.Data, attribute.Key) {
					continue
				}
				if historyPlacedAttribute(node, attribute.Key) {
					continue
				}
				findings = append(findings, figuresIn(page, attribute.Val, figures)...)
			}
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
	}
	return findings, nil
}

// figureMarked answers whether an element carries one of the four markers:
// a site-facts value, an RFC figure, an RFC proof bar (rfc-figures.js fills
// its text from data/rfc/<stem>.json, as it fills data-ze-rfc) or a
// history figure: a size of the committed size history, or a value of the view
// of a history file the build derives (historyview.go).
func figureMarked(node *xhtml.Node) bool {
	for _, attribute := range node.Attr {
		if attribute.Key == "data-ze-stat" {
			return true
		}
		if attribute.Key == "data-ze-rfc" {
			return true
		}
		if attribute.Key == "data-ze-rfc-bar" {
			return true
		}
		if attribute.Key == "data-ze-history" {
			return true
		}
	}
	return false
}

// htmlTagTemplate is the unfilled row of a history list: its markers name no
// row, and the rows a reader sees follow it.
const htmlTagTemplate = "template"

// historyPlacedAttribute answers whether an element's attribute is a value of
// a history file: the element marks it data-ze-history-<attribute>, and the
// build and site.js write the file's value into it.
func historyPlacedAttribute(node *xhtml.Node, name string) bool {
	for _, attribute := range node.Attr {
		if attribute.Key == "data-ze-history-"+name {
			return true
		}
	}
	return false
}

// figureAttribute answers whether an attribute holds text a reader or a
// crawler reads as prose.
func figureAttribute(element, attribute string) bool {
	switch attribute {
	case "title", "alt", "aria-label":
		return true
	case "content":
		return element == "meta"
	}
	return false
}

// figuresIn answers each figure one run of text shows. A position two keys
// share is reported once, under the first key.
func figuresIn(page, text string, figures []publishedFigure) []plainFigure {
	var findings []plainFigure
	reported := map[int]bool{}
	for _, figure := range figures {
		for offset := 0; offset < len(text); {
			index := strings.Index(text[offset:], figure.Text)
			if index < 0 {
				break
			}
			start := offset + index
			end := start + len(figure.Text)
			offset = end
			if !figureStandsAlone(text, start, end) {
				continue
			}
			if !unitMatches(figure, text[end:]) {
				continue
			}
			if rfcDocumentNumber(text[:start], figure.Text) {
				continue
			}
			if reported[start] {
				continue
			}
			reported[start] = true
			findings = append(findings, plainFigure{Page: page, Figure: figure.Text, Key: figure.Key})
		}
	}
	return findings
}

// rfcDocumentNumber recognizes a bare document identifier in prose such as
// "RFC 7947 requirements and tests". Grouping separators and '+' belong to
// counts, so a figure written with either keeps its ordinary unit check.
func rfcDocumentNumber(before, figure string) bool {
	if strings.ContainsAny(figure, ",+") {
		return false
	}
	before = strings.TrimRightFunc(before, unicode.IsSpace)
	prefix := strings.TrimRightFunc(before, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	})
	label := before[len(prefix):]
	return strings.EqualFold(label, "RFC") || strings.EqualFold(label, "RFCs")
}

// figureStandsAlone answers whether text[start:end] is a whole number rather
// than a piece of a longer one.
func figureStandsAlone(text string, start, end int) bool {
	if start > 0 {
		previous := text[start-1]
		if isFigureDigit(previous) {
			return false
		}
		if previous == ',' {
			return false
		}
		if previous == '.' {
			return false
		}
	}
	if end >= len(text) {
		return true
	}
	if isFigureDigit(text[end]) {
		return false
	}
	if end+1 < len(text) && isFigureDigit(text[end+1]) {
		return text[end] != ',' && text[end] != '.'
	}
	return true
}

// isFigureDigit answers whether one byte is an ASCII digit.
func isFigureDigit(character byte) bool {
	return character >= '0' && character <= '9'
}

// unitMatches answers whether the text after a figure carries the unit word the
// figure needs: none for a display string, the very next word for a whole
// number, a word of the unit's stem nearby for a round display string.
func unitMatches(figure publishedFigure, rest string) bool {
	if figure.Unit == "" {
		// An attached unit makes a different quantity: "2,209ms" is not
		// a copy of a displayed count of "2,209" requirements.
		next, _ := utf8.DecodeRuneInString(rest)
		return !unicode.IsLetter(next)
	}
	if figure.Nearby {
		return unitNear(rest, figure.Unit)
	}
	return unitFollows(rest, figure.Unit)
}

// unitNear answers whether one of the first unitWindowWords words after a
// figure shares its unit's stem ("fuzz" for fuzzers and fuzzing, "package" for
// packages). The window ends at a clause mark, so "100+ days)" never reads the
// next sentence, and at the next figure, which owns the words after it: in
// "100+ scenarios and 100+ fuzz targets" the fuzz word is the second figure's.
func unitNear(rest, unit string) bool {
	if clause := strings.IndexAny(rest, ".,;:!?()[]"); clause >= 0 {
		rest = rest[:clause]
	}
	stem := strings.TrimSuffix(unit, "s")
	words := strings.FieldsFunc(rest, func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	})
	for position, word := range words {
		if position == unitWindowWords {
			return false
		}
		if isFigureDigit(word[0]) {
			return false
		}
		word = strings.ToLower(word)
		if unitStemOf(word, unit, stem) {
			return true
		}
	}
	return false
}

// unitStemOf answers whether one lowercase word is the unit word or shares its
// stem. A stem shorter than unitStemMin must stand whole, singular or plural.
func unitStemOf(word, unit, stem string) bool {
	if len(stem) < unitStemMin {
		return word == unit || word == unit+"s" || word+"s" == unit
	}
	return strings.HasPrefix(word, stem)
}

// unitFollows answers whether the next word after a number is its unit word,
// in the singular or the plural.
func unitFollows(rest, unit string) bool {
	trimmed := strings.TrimLeftFunc(rest, unicode.IsSpace)
	if len(trimmed) == len(rest) {
		return false
	}
	end := strings.IndexFunc(trimmed, func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	})
	if end < 0 {
		end = len(trimmed)
	}
	word := strings.ToLower(trimmed[:end])
	if word == "" {
		return false
	}
	return word == unit || word == unit+"s" || word+"s" == unit
}

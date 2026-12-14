// Design: docs/contributing/spec-workflow.md -- plain-text RFC and publisher standard sections
// Related: readrecord.go -- Section type, Markdown Sections, RecordRead, and SectionRead
package readrecord

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// wholeSectionHeading is the synthetic heading carried by WholeSection for
// unnumbered plain-text standards.
const wholeSectionHeading = "Whole"

// TextSections parses column-0 numbered RFC/draft section headings (numeric
// `1.`, `4.1.`, `4.1.2.`, `Appendix A.`, and bare dotted appendix forms such
// as `A.  Title` / `A.1 Title`, skipping indented lines, table-of-contents
// dot-leader lines, and RFC page headers/footers) into Section values carrying
// 1-based Start, End, Through, Heading, and Text. The loop is bounded by the
// line count.
func TextSections(text string) []Section {
	lines := pageLines(text)
	var headings []heading
	inPageHeader := false
	highestTop := 0
	for index, line := range lines {
		if strings.ContainsRune(line, '\f') {
			inPageHeader = true
			continue
		}
		if inPageHeader {
			if strings.TrimSpace(line) == "" {
				inPageHeader = false
			}
			continue
		}
		if isPageFooterLine(line) {
			continue
		}
		if isTOCLeaderLine(line) {
			continue
		}
		level, title, ok := textHeadingOf(line, &highestTop)
		if !ok {
			continue
		}
		headings = append(headings, heading{index: index, level: level, text: title})
	}
	return buildSections(lines, headings)
}

// FindTextSection answers the first plain-text section matching query by exact
// heading (whitespace-normalized), leading section number or appendix ID (such
// as "3", "4.1", "Section 4.1", "§3", "Appendix A", or "Appendix F.1"), or
// exact title text.
func FindTextSection(sections []Section, query string) (Section, bool) {
	norm := collapseSpaces(query)
	if norm == "" {
		return Section{}, false
	}
	normHeading := normalizeTextHeading(norm)
	for _, section := range sections {
		if section.Heading == norm {
			return section, true
		}
		if normalizeTextHeading(section.Heading) == normHeading {
			return section, true
		}
	}
	wantID := normalizeSectionIDQuery(norm)
	if wantID != "" {
		for _, section := range sections {
			secID, _, ok := splitTextHeading(section.Heading)
			if !ok {
				continue
			}
			if strings.EqualFold(secID, wantID) {
				return section, true
			}
			if bare, isAppendix := cutFoldPrefix(secID, "Appendix "); isAppendix {
				if strings.EqualFold(bare, wantID) {
					return section, true
				}
			}
		}
	}
	for _, section := range sections {
		_, secTitle, ok := splitTextHeading(section.Heading)
		if !ok {
			continue
		}
		if secTitle != "" && secTitle == norm {
			return section, true
		}
	}
	return Section{}, false
}

// LineRangeSection builds a Section covering the 1-based inclusive line range
// [start, through] of text. It returns false when start < 1, through < start,
// or through exceeds the number of lines in text.
func LineRangeSection(text string, start, through int) (Section, bool) {
	lines := pageLines(text)
	if start < 1 {
		return Section{}, false
	}
	if through < start {
		return Section{}, false
	}
	if through > len(lines) {
		return Section{}, false
	}
	var label textbuf.Buffer
	label.Str("lines ").Int(int64(start)).Byte('-').Int(int64(through))
	return Section{
		Heading: label.String(),
		Level:   1,
		Start:   start,
		End:     through,
		Through: through,
		Text:    textbuf.Join(lines[start-1:through], "\n"),
	}, true
}

// WholeSection builds a Section covering every line (1..totalLines) of text
// with Heading "Whole", for unnumbered publisher texts and whole-file reads.
func WholeSection(text string) Section {
	lines := pageLines(text)
	if len(lines) == 0 {
		return Section{Heading: wholeSectionHeading}
	}
	return Section{
		Heading: wholeSectionHeading,
		Level:   1,
		Start:   1,
		End:     len(lines),
		Through: len(lines),
		Text:    textbuf.Join(lines, "\n"),
	}
}

// textHeadingOf parses a column-0 RFC or Internet-Draft section heading and
// returns its hierarchy level (1 + dot count), normalized heading text, and
// true when matched.
func textHeadingOf(line string, highestTop *int) (level int, text string, ok bool) {
	if line == "" {
		return 0, "", false
	}
	if line[0] == ' ' {
		return 0, "", false
	}
	if line[0] == '\t' {
		return 0, "", false
	}
	if appendixLevel, matched := appendixHeadingLevel(line); matched {
		return appendixLevel, collapseSpaces(line), true
	}
	if numLevel, matched := numericHeadingLevel(line, highestTop); matched {
		return numLevel, collapseSpaces(line), true
	}
	if bareLevel, matched := bareAlphaHeadingLevel(line); matched {
		return bareLevel, collapseSpaces(line), true
	}
	return 0, "", false
}

func appendixHeadingLevel(line string) (int, bool) {
	rest, ok := cutFoldPrefix(line, "appendix")
	if !ok {
		return 0, false
	}
	if rest == "" {
		return 0, false
	}
	if !isHorizontalSpace(rest[0]) {
		return 0, false
	}
	pos := skipHorizontalSpace(rest, 0)
	if pos >= len(rest) {
		return 0, false
	}
	if !isASCIIUpper(rest[pos]) {
		return 0, false
	}
	pos++
	for pos < len(rest) && isASCIIDigit(rest[pos]) {
		pos++
	}
	pos, dots := skipDottedDigits(rest, pos)
	if pos == len(rest) {
		return 1 + dots, true
	}
	if rest[pos] == '.' || rest[pos] == ':' {
		pos++
		if pos == len(rest) {
			return 1 + dots, true
		}
	}
	if !isHorizontalSpace(rest[pos]) {
		return 0, false
	}
	return 1 + dots, true
}

func numericHeadingLevel(line string, highestTop *int) (int, bool) {
	if line[0] < '1' {
		return 0, false
	}
	if line[0] > '9' {
		return 0, false
	}
	pos := 0
	for pos < len(line) && isASCIIDigit(line[pos]) {
		pos++
	}
	topNum, err := strconv.Atoi(line[:pos])
	if err != nil {
		return 0, false
	}
	pos, dots := skipDottedDigits(line, pos)
	trailingDot := false
	if pos < len(line) && line[pos] == '.' {
		trailingDot = true
		pos++
	}
	if pos >= len(line) {
		return 0, false
	}
	if !isHorizontalSpace(line[pos]) {
		return 0, false
	}
	title := strings.TrimSpace(line[pos:])
	if title == "" {
		return 0, false
	}
	if dots == 0 && !trailingDot {
		if topNum != *highestTop+1 {
			return 0, false
		}
		if !isASCIILetter(title[0]) {
			return 0, false
		}
	}
	*highestTop = max(*highestTop, topNum)
	return 1 + dots, true
}

func bareAlphaHeadingLevel(line string) (int, bool) {
	if !isASCIIUpper(line[0]) {
		return 0, false
	}
	pos := 1
	for pos < len(line) && isASCIIDigit(line[pos]) {
		pos++
	}
	pos, dots := skipDottedDigits(line, pos)
	trailingDot := false
	if pos < len(line) && line[pos] == '.' {
		trailingDot = true
		pos++
	}
	if dots == 0 && !trailingDot {
		return 0, false
	}
	if pos >= len(line) {
		return 0, false
	}
	if !isHorizontalSpace(line[pos]) {
		return 0, false
	}
	spaceEnd := skipHorizontalSpace(line, pos)
	if spaceEnd >= len(line) {
		return 0, false
	}
	if dots == 0 && spaceEnd-pos < 2 && !isASCIIUpper(line[spaceEnd]) {
		return 0, false
	}
	return 1 + dots, true
}

// isPageFooterLine reports whether line ends with an RFC page footer `[Page N]`.
func isPageFooterLine(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	if !strings.HasSuffix(trimmed, "]") {
		return false
	}
	const marker = "[Page "
	open := strings.LastIndex(trimmed, marker)
	if open < 0 {
		return false
	}
	digits := trimmed[open+len(marker) : len(trimmed)-1]
	if digits == "" {
		return false
	}
	for index := range len(digits) {
		if !isASCIIDigit(digits[index]) {
			return false
		}
	}
	return true
}

// isTOCLeaderLine reports whether line ends with a table-of-contents dot
// leader (`...` or `. . .`) followed by a page number (arabic or roman).
func isTOCLeaderLine(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	if trimmed == "" {
		return false
	}
	end := len(trimmed)
	pageStart := end
	for pageStart > 0 && isASCIIAlphaNum(trimmed[pageStart-1]) {
		pageStart--
	}
	if pageStart == end {
		return false
	}
	pos := pageStart
	for pos > 0 && isHorizontalSpace(trimmed[pos-1]) {
		pos--
	}
	dots := 0
	for pos > 0 {
		if trimmed[pos-1] == '.' {
			dots++
			pos--
			continue
		}
		if trimmed[pos-1] == ' ' && pos >= 2 && trimmed[pos-2] == '.' {
			pos--
			continue
		}
		break
	}
	return dots >= 3
}

func collapseSpaces(text string) string {
	return textbuf.Join(strings.Fields(text), " ")
}

func normalizeTextHeading(heading string) string {
	id, title, ok := splitTextHeading(heading)
	if !ok {
		return strings.ToLower(heading)
	}
	var tb textbuf.Buffer
	tb.Str(strings.ToLower(id))
	if title != "" {
		tb.Byte(' ').Str(title)
	}
	return tb.String()
}

func normalizeSectionIDQuery(query string) string {
	cleaned := query
	if rest, ok := cutFoldPrefix(cleaned, "section "); ok {
		cleaned = strings.TrimSpace(rest)
	} else if rest, ok := strings.CutPrefix(cleaned, "§"); ok {
		cleaned = strings.TrimSpace(rest)
	}
	return strings.TrimRight(cleaned, ".:")
}

func splitTextHeading(heading string) (id, title string, ok bool) {
	if rest, isAppendix := cutFoldPrefix(heading, "appendix "); isAppendix {
		tok, after, _ := strings.Cut(strings.TrimSpace(rest), " ")
		cleanTok := strings.TrimRight(tok, ".:")
		if cleanTok == "" {
			return "", "", false
		}
		var tb textbuf.Buffer
		return tb.Str("Appendix ").Str(cleanTok).String(), strings.TrimSpace(after), true
	}
	tok, after, _ := strings.Cut(heading, " ")
	cleanTok := strings.TrimRight(tok, ".:")
	if cleanTok == "" {
		return "", "", false
	}
	return cleanTok, strings.TrimSpace(after), true
}

func cutFoldPrefix(text, prefix string) (string, bool) {
	if len(text) < len(prefix) {
		return "", false
	}
	if !strings.EqualFold(text[:len(prefix)], prefix) {
		return "", false
	}
	return text[len(prefix):], true
}

func skipHorizontalSpace(text string, start int) int {
	pos := start
	for pos < len(text) && isHorizontalSpace(text[pos]) {
		pos++
	}
	return pos
}

func skipDottedDigits(text string, pos int) (next, dots int) {
	for pos < len(text) && text[pos] == '.' {
		if pos+1 >= len(text) {
			break
		}
		if !isASCIIDigit(text[pos+1]) {
			break
		}
		dots++
		pos += 2
		for pos < len(text) && isASCIIDigit(text[pos]) {
			pos++
		}
	}
	return pos, dots
}

func isHorizontalSpace(ch byte) bool {
	if ch == ' ' {
		return true
	}
	return ch == '\t'
}

func isASCIIDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func isASCIIUpper(ch byte) bool {
	return ch >= 'A' && ch <= 'Z'
}

func isASCIILetter(ch byte) bool {
	if isASCIIUpper(ch) {
		return true
	}
	return ch >= 'a' && ch <= 'z'
}

func isASCIIAlphaNum(ch byte) bool {
	if isASCIILetter(ch) {
		return true
	}
	return isASCIIDigit(ch)
}

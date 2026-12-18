// Design: docs/contributing/rfc-conformance-gates.md -- one check reads the whole corpus, so what it skips decides its time
// Related: inventory.go -- the site, boilerplate and heading patterns these guard
// Related: tags.go -- the tag patterns, guarded by their own literal
//
// A pattern that opens on `\b`, on a line anchor or on a case-folded letter
// gives the regexp engine no literal to seek to, so it walks every byte of a
// text it does not match. Each function here answers false only for a text its
// pattern cannot match, so a caller that skips the pattern on false reads
// exactly what it read before.
package rfc

import "strings"

// longS is U+017F, the one letter outside ASCII that `(?i)` folds onto `s`.
const longS = "\u017f"

// containsFold answers whether text holds word in any case. word MUST be lower
// case ASCII letters, and MUST hold neither `k` nor `s` unless the caller also
// looks for the non-ASCII letters that fold onto them.
func containsFold(text, word string) bool {
	if containsFoldFrom(text, word, word[0]) {
		return true
	}
	return containsFoldFrom(text, word, word[0]-'a'+'A')
}

// containsFoldFrom answers containsFold for the spellings that open with
// first. The loop ends because every turn cuts at least one byte off text.
func containsFoldFrom(text, word string, first byte) bool {
	for {
		at := strings.IndexByte(text, first)
		if at < 0 {
			return false
		}
		if len(text)-at < len(word) {
			return false
		}
		if strings.EqualFold(text[at:at+len(word)], word) {
			return true
		}
		text = text[at+1:]
	}
}

// mayHoldSite answers whether siteKeywordRE, siteProseRE or sourceKeywordRE can
// match in text: each needs "must", "shall" or "required" in some case.
func mayHoldSite(text string) bool {
	for _, word := range [...]string{"must", "shall", "required"} {
		if containsFold(text, word) {
			return true
		}
	}
	return strings.Contains(text, longS)
}

// boilerplateIn answers the first match of boilerplateRE in text, nil when it
// has none. Both alternatives of the pattern end in "interpreted", in RFC 2119
// or in BCP 14, so a text that holds none of the three is not walked.
func boilerplateIn(text string) []int {
	if strings.Contains(text, "2119") {
		return boilerplateRE.FindStringIndex(text)
	}
	for _, word := range [...]string{"interpreted", "bcp"} {
		if containsFold(text, word) {
			return boilerplateRE.FindStringIndex(text)
		}
	}
	return nil
}

// mayBeHeading answers whether sectionHeadingRE can match line: each of its
// alternatives opens on a digit or an upper-case letter at column 0.
func mayBeHeading(line string) bool {
	if line == "" {
		return false
	}
	if '0' <= line[0] && line[0] <= '9' {
		return true
	}
	return 'A' <= line[0] && line[0] <= 'Z'
}

// pageFooterIn answers whether line carries the "[Page N]" footer pageFooterRE
// matches.
func pageFooterIn(line string) bool {
	if !strings.Contains(line, "[Page") {
		return false
	}
	return pageFooterRE.MatchString(line)
}

// paragraphs answers the runs of body between blank lines, each on one line
// with its whitespace collapsed, and no empty one. A line is blank when it
// holds only what `\s` matches.
func paragraphs(body string) []string {
	var out []string
	var words []string
	for line := range strings.SplitSeq(body, "\n") {
		if strings.Trim(line, "\t\f\r ") != "" {
			words = append(words, strings.Fields(line)...)
			continue
		}
		if len(words) > 0 {
			out = append(out, strings.Join(words, " "))
			words = words[:0]
		}
	}
	if len(words) > 0 {
		out = append(out, strings.Join(words, " "))
	}
	return out
}

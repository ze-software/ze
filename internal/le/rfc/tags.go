// Design: docs/architecture/core-design.md -- the authored half of the two-way link
// Overview: rfc.go -- the types, the paths and the closed sets every reader here shares
//
// tags.go finds `RFC requirement: <ID> <polarity>` in the three shapes a test
// can take. The link between an obligation and its proof is two-way and only
// ONE side is authored: the tag lives in the test, so it dies with the test. A
// hand-written back-link would outlive the test it names.
//
// Each reader refuses to report "no tags" for a file it could not read. That is
// the whole reason the Python reader is tokenized rather than regex-scanned: a
// scenario check is full of quoted protocol text, and a `#` inside a string is
// not a comment.
package rfc

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	goTagRE         = regexp.MustCompile(`^\s*//\s*RFC requirement:\s*(?P<rest>.*)$`)
	ciTagRE         = regexp.MustCompile(`^#\s*RFC requirement:\s*(?P<rest>.*)$`)
	terminatorRE    = regexp.MustCompile(`terminator=(?P<name>[A-Za-z0-9_]+)`)
	changedTagRE    = regexp.MustCompile(`RFC requirement:\s*[A-Za-z0-9][A-Za-z0-9.-]*-\d+`)
	goImportLineRE  = regexp.MustCompile(`^(?:import\s*\(|\)|import\s+)?(?:[A-Za-z_.][A-Za-z0-9_.]*\s+)?"[^"]+"$`)
	goImportDelimRE = regexp.MustCompile(`^(?:import\s*\(|\))$`)
)

// The two comment markers a tag can open a line with. A carrier's shape
// decides which, and the claim reader takes the same one its scanner took.
const (
	goComment   = "//"
	hashComment = "#"
)

// parseTagRest reads the words after the marker: the id, then the mandatory
// polarity or the gap marker, then the claim.
//
// Polarity is never inferred, because a negative-only test passes if the code
// rejects everything and a positive-only one passes if it accepts everything.
// Only the pair pins behavior to the requirement.
//
// The claim is the rest of the line, and it is what the tag ADVERTISES its unit
// demonstrates. Until 2026-08-31 nothing read it, which is how a tag could
// promise an assertion its body never makes. extendClaim below adds the lines
// it runs onto, and discriminate.go fingerprints the whole of it.
func parseTagRest(rest, where string) (Tag, error) {
	var tb textbuf.Buffer
	parts := strings.Fields(rest)
	if len(parts) == 0 {
		return Tag{}, parseErr(tb.Str(where).Str(": empty 'RFC requirement:' tag"))
	}
	rid := strings.TrimRight(parts[0], tagPunct)
	if len(parts) < 2 {
		return Tag{}, parseErr(tb.Str(where).Str(": tag for ").Str(rid).
			Str(" has no polarity. Polarity is mandatory and never inferred: ").
			Str("'RFC requirement: ").Str(rid).Str(" positive|negative -- note'"))
	}
	polarity := strings.TrimRight(strings.ToLower(parts[1]), tagPunct)
	// The gap marker is the annotation's own word, because the tag demonstrates
	// that annotation: the row stays `{gap}`, and the test asserts the correct
	// behavior Ze lacks. It takes the polarity's place since it proves neither
	// direction.
	if polarity == AnnotationGap {
		return Tag{RID: rid, Gap: true, Claim: strings.Join(parts[2:], " ")}, nil
	}
	if !polarities[polarity] {
		return Tag{}, parseErr(tb.Str(where).Str(": tag for ").Str(rid).
			Str(" has invalid polarity ").Str(pyRepr(parts[1])).Str("; expected one of ").
			Str(pyRepr(Polarities())).Str(", or '").Str(AnnotationGap).
			Str("' for a test that demonstrates a {gap} row"))
	}
	return Tag{RID: rid, Polarity: polarity, Claim: strings.Join(parts[2:], " ")}, nil
}

// extendClaim answers the whole prose one tag claims: head, the words after the
// polarity on the tag's own line, plus the comment lines the claim runs onto.
//
// The claim is a comment PARAGRAPH rather than a line. 2,701 of the 3,900 tags
// in this checkout carry a claim that continues under the tag's own line, so
// reading one line would leave two thirds of the corpus free to widen its
// sentence with no fingerprint moving -- which is the over-claim the
// discrimination record exists to refuse.
//
// The paragraph ends at the first line that is not a comment, at an empty
// comment line, which is Go's own paragraph break inside a doc comment, and at
// the next tag, which opens a claim of its own.
//
// Whitespace runs collapse to one space, so re-wrapping one sentence across the
// line boundary changes nothing and changing a word changes everything. A
// reflow is noise; a reworded claim is the thing under judgement.
func extendClaim(head string, lines []string, at int, marker string) string {
	words := strings.Fields(head)
	for index := at + 1; index < len(lines); index++ {
		body, commented := commentBody(lines[index], marker)
		if !commented || body == "" || strings.Contains(body, tagMarker) {
			break
		}
		words = append(words, strings.Fields(body)...)
	}
	return strings.Join(words, " ")
}

// commentBody answers the text of one comment line, and false for a line that
// is not a comment.
func commentBody(line, marker string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, marker) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(trimmed, marker)), true
}

// tagWhere renders the `<path>:<line>` a tag's message opens with.
func tagWhere(path string, line int) string {
	var tb textbuf.Buffer
	return tb.Str(path).Byte(':').Int(int64(line)).String()
}

// scanGoTags finds `// RFC requirement: <ID> <polarity>` anywhere in a Go test
// file, and `// RFC requirement: <ID> gap`, whose Demonstration it resolves
// from the function around it (gapDemonstration).
//
// Deliberately not limited to doc comments: one function can cover a dozen
// requirements across a hundred table cases, so tags must be placeable inline
// at the case. A function-level-only tag would stay green after the single
// enforcing case was deleted.
func scanGoTags(src, path string) ([]Tag, error) {
	lines := strings.Split(src, "\n")
	var out []Tag
	for i, line := range lines {
		// The pattern holds this literal, and most lines of a tagged file
		// hold no tag.
		if !strings.Contains(line, tagMarker) {
			continue
		}
		found := goTagRE.FindStringSubmatch(line)
		if found == nil {
			continue
		}
		tag, err := parseTagRest(found[1], tagWhere(path, i+1))
		if err != nil {
			return nil, err
		}
		tag.File, tag.Line = path, i+1
		tag.Claim = extendClaim(tag.Claim, lines, i, goComment)
		if tag.Gap {
			tag.Demonstration = gapDemonstration(path, src, tag.Line, tag.RID)
		}
		out = append(out, tag)
	}
	return out, nil
}

// scanCITags finds `# RFC requirement: <ID> <polarity>` in a .ci file.
//
// Two constraints come from the real parser: a comment is only a comment at
// line start after trimming, and content inside a `terminator=` block is RAW
// FILE CONTENT rather than .ci syntax. Scanning those blocks would invent
// phantom tags from an embedded shell script's own comments.
func scanCITags(src, path string) ([]Tag, error) {
	lines := strings.Split(src, "\n")
	var out []Tag
	terminator := ""
	for i, line := range lines {
		if terminator != "" {
			if strings.TrimSpace(line) == terminator {
				terminator = ""
			}
			continue
		}
		stripped := strings.TrimSpace(line)
		if found := ciTagRE.FindStringSubmatch(stripped); found != nil {
			tag, err := parseTagRest(found[1], tagWhere(path, i+1))
			if err != nil {
				return nil, err
			}
			tag.File, tag.Line = path, i+1
			tag.Claim = extendClaim(tag.Claim, lines, i, hashComment)
			out = append(out, tag)
			continue
		}
		if strings.HasPrefix(stripped, hashComment) {
			continue
		}
		if found := terminatorRE.FindStringSubmatch(stripped); found != nil {
			terminator = found[1]
		}
	}
	return out, nil
}

// scanLegacyPythonTags reads the deleted interop checker shape from the parent
// commit during this cutover. Current-tree carriers never select it.
func scanLegacyPythonTags(src, path string) ([]Tag, error) {
	lines := strings.Split(src, "\n")
	var out []Tag
	for index, line := range lines {
		stripped := strings.TrimSpace(line)
		found := ciTagRE.FindStringSubmatch(stripped)
		if found == nil || !strings.HasPrefix(stripped, hashComment) {
			continue
		}
		tag, err := parseTagRest(found[1], tagWhere(path, index+1))
		if err != nil {
			return nil, err
		}
		tag.File, tag.Line = path, index+1
		tag.Claim = extendClaim(tag.Claim, lines, index, hashComment)
		out = append(out, tag)
	}
	return out, nil
}

// ChangedTags answers the RFC tags whose test behavior changed between old
// and new.
//
// Removing a tag is itself a change even though tags are comments. Otherwise
// comment-only, whitespace-only, and Go import-only edits are ignored. The
// caller supplies one tagged unit (or the whole file for a file-scoped
// carrier), so changing an untagged sibling cannot claim an RFC approval.
func ChangedTags(path, oldText, newText string) []string {
	oldTags := changedTagNames(oldText)
	if len(oldTags) == 0 {
		return nil
	}
	newTags := changedTagNames(newText)
	var dropped []string
	for _, tag := range oldTags {
		if !containsSorted(newTags, tag) {
			dropped = append(dropped, tag)
		}
	}
	if len(dropped) > 0 {
		return dropped
	}
	if importOnlyGoEdit(path, oldText, newText) {
		return nil
	}
	if behaviorBytes(path, oldText) == behaviorBytes(path, newText) {
		return nil
	}
	return oldTags
}

func changedTagNames(text string) []string {
	found := changedTagRE.FindAllString(text, -1)
	if len(found) == 0 {
		return nil
	}
	slices.Sort(found)
	return compactStrings(found)
}

func containsSorted(values []string, value string) bool {
	index := sort.SearchStrings(values, value)
	return index < len(values) && values[index] == value
}

func compactStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}

func importOnlyGoEdit(path, oldText, newText string) bool {
	if !strings.HasSuffix(path, ".go") {
		return false
	}
	seen := false
	for _, side := range []string{oldText, newText} {
		for line := range strings.SplitSeq(dropGoLineComments(side), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			seen = true
			if !goImportLineRE.MatchString(line) && !goImportDelimRE.MatchString(line) {
				return false
			}
		}
	}
	return seen
}

// dropCarrierBlocks removes the body of every `tmpfs=` block, keeping the
// opening directive and the terminator line. A `stdin=` block is left whole:
// it is carrier input, and `stdin=peer:terminator=EOF_PEER` holds the
// `expect=bgp:...:hex=...` wire expectations themselves.
//
// scanCITags already refuses to read inside such a block, because the content
// is RAW FILE CONTENT rather than .ci syntax. behaviorBytes owes the same rule:
// a block holds a fixture the carrier writes to disk, not an assertion the
// carrier makes, so moving a fixture out of the file changes no tested
// behavior. Without this, replacing an embedded fixture with a compiled one
// read as a change to every RFC requirement the carrier tags, and 27 tests
// demanded owner approval for an edit that touched no assertion.
//
// What still counts as a change: a dropped tag, which ChangedTags answers
// before it reaches here, and any edit to the carrier's own directive lines,
// which are outside every block.
func dropCarrierBlocks(text string) string {
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	terminator := ""
	for _, line := range lines {
		if terminator != "" {
			if strings.TrimSpace(line) == terminator {
				terminator = ""
				kept = append(kept, line)
			}
			continue
		}
		kept = append(kept, line)
		stripped := strings.TrimSpace(line)
		if strings.HasPrefix(stripped, "#") {
			continue
		}
		if !strings.HasPrefix(stripped, "tmpfs=") {
			continue
		}
		if found := terminatorRE.FindStringSubmatch(stripped); found != nil {
			terminator = found[1]
		}
	}
	return strings.Join(kept, "\n")
}

// dropGoLineComments removes every `//` and the rest of its line, keeping the
// newline: what `(?m)//.*$` replaced with nothing. It is read by hand because
// that pattern runs over the whole text of every tagged unit on each check,
// and a plain search for the two slashes skips what the regexp engine walked.
func dropGoLineComments(text string) string {
	if !strings.Contains(text, "//") {
		return text
	}
	var kept strings.Builder
	kept.Grow(len(text))
	for {
		at := strings.Index(text, "//")
		if at < 0 {
			kept.WriteString(text)
			return kept.String()
		}
		kept.WriteString(text[:at])
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			return kept.String()
		}
		text = text[at+end:]
	}
}

func behaviorBytes(path, text string) string {
	if strings.HasSuffix(path, ciSuffix) || strings.HasSuffix(path, etSuffix) ||
		strings.HasSuffix(path, ".py") {
		text = dropCarrierBlocks(text)
		text = dropHashComments(text)
	} else {
		text = dropGoLineComments(text)
	}
	return dropSpace(text)
}

// dropHashComments empties every line that opens on `#` after blanks and tabs,
// keeping its newline: what `(?m)^[ \t]*#.*$` replaced with nothing.
func dropHashComments(text string) string {
	if !strings.Contains(text, hashComment) {
		return text
	}
	var kept strings.Builder
	kept.Grow(len(text))
	for line := range strings.SplitAfterSeq(text, "\n") {
		if !strings.HasPrefix(strings.TrimLeft(line, " \t"), hashComment) {
			kept.WriteString(line)
			continue
		}
		if strings.HasSuffix(line, "\n") {
			kept.WriteByte('\n')
		}
	}
	return kept.String()
}

// dropSpace removes every rune unicode.IsSpace accepts and writes U+FFFD for a
// byte that is not UTF-8, as strings.Map answers for the same text. A recorded
// fingerprint is taken over this answer. It is read by hand because it runs
// over every tagged unit a check fingerprints, and copying the bytes between
// two blanks at once spares a call for each rune.
func dropSpace(text string) string {
	var kept strings.Builder
	kept.Grow(len(text))
	start := 0
	for at := 0; at < len(text); {
		char, size := rune(text[at]), 1
		if char >= utf8.RuneSelf {
			char, size = utf8.DecodeRuneInString(text[at:])
		}
		if unicode.IsSpace(char) {
			kept.WriteString(text[start:at])
			start = at + size
		}
		if char == utf8.RuneError {
			// A valid U+FFFD is three bytes and is written back as it was.
			kept.WriteString(text[start:at])
			kept.WriteRune(utf8.RuneError)
			start = at + size
		}
		at += size
	}
	kept.WriteString(text[start:])
	return kept.String()
}

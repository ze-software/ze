// Design: docs/contributing/spec-workflow.md -- per-agent section and plain-text read records
//
// Package readrecord owns the per-agent records of what an agent has read of a
// markdown page: the whole-read marker the door gate keeps for a door, and the
// section read record, one append-only file per page and agent that holds the
// digest of every section a Read returned whole, and, for a Read of part of a
// page, the digest of each line it returned at its line number
// (spec-design-needs-owner-approval, "The records"
// and the Changed-Wire Census rows "Section read record").
//
// The writer is the Read hook (internal/le/hookruntime, hookSourceRead); the
// readers are the hook's owed-set computation and `le spec design judge`. The
// format, the key a checkout's copy carries (CheckoutLabel, CheckoutKey) and
// where a reader outside the hook looks (Stores) live here, outside
// hookruntime, so both sides read one declaration: the spec design package
// cannot import hookruntime, which imports it.
//
// A section is a heading and every line up to the next heading of its level
// or a higher one, its trailing blank lines trimmed. Its digest is the SHA-256
// of that text, so a row added to the section stales the record, and an edit
// elsewhere in the page leaves it current.
//
// A section larger than one Read can return (the Read tool refuses a result
// over its token cap) is read in parts. Each part leaves a span record: its
// first line number and the digest of every line it returned. SectionRead
// counts the section read when the span records, taken together, returned
// every line from its heading through Through, and each line of the section's
// text as it stands now, at the number it stands at now. A line changed after
// the reads, or a read of a version whose lines sat elsewhere, leaves that
// line owed.
package readrecord

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// Section is one heading's span of a markdown page.
type Section struct {
	// Heading is the heading's text, its #s and surrounding blanks removed.
	Heading string
	// Level is the number of #s, 1 to 6.
	Level int
	// Start and End are the 1-based lines of the heading and of the section's
	// last non-blank line, inclusive.
	Start int
	End   int
	// Through is the 1-based line a Read must reach for RecordRead to judge
	// the section whole: the heading that closes it, else the last line of
	// the text it was read from, so a Read that returns it shows where the
	// section ends.
	Through int
	// Text is the section's lines, Start to End, joined by "\n".
	Text string
	// closed reports whether a heading of its level or a higher one ended it,
	// rather than the end of the text it was read from.
	closed bool
}

// ReadLimit answers the Read limit that, from offset Start, records the
// section: the lines from its heading through Through.
func (s Section) ReadLimit() int { return s.Through - s.Start + 1 }

// ReadPart is one Read of a section read in parts: the 1-based line it starts
// at and the number of lines it returns.
type ReadPart struct {
	Offset int
	Limit  int
}

// Last answers the 1-based line the part ends on.
func (p ReadPart) Last() int { return p.Offset + p.Limit - 1 }

// partOctetsMax bounds the section text one advised Read returns. The Read
// tool refuses a result over 25,000 tokens: the Design decisions section of
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, 74,194 bytes, measured
// 29,391 tokens, about 2.5 bytes a token, so 30,000 bytes is about 12,000
// tokens, under half the cap, which leaves room for the line-number prefix the
// tool adds to each line.
const partOctetsMax = 30000

// partLinesMax bounds the lines one advised Read returns, so a section of many
// short lines, whose line-number prefixes cost tokens of their own, stays
// under the cap too.
const partLinesMax = 1000

// ReadParts answers the Reads that record the section, from its heading
// through Through: one Read of ReadLimit lines when the section's text fits
// one part, else consecutive parts of at most partOctetsMax bytes and
// partLinesMax lines each, which SectionRead combines. A line longer than
// partOctetsMax is a part of its own, so the loop always advances; it is
// bounded by the section's line count.
func (s Section) ReadParts() []ReadPart {
	var parts []ReadPart
	offset, octets := s.Start, 0
	for index, line := range strings.Split(s.Text, "\n") {
		number := s.Start + index
		size := len(line) + 1
		if number > offset {
			if partFull(octets+size, number-offset+1) {
				parts = append(parts, ReadPart{Offset: offset, Limit: number - offset})
				offset, octets = number, 0
			}
		}
		octets += size
	}
	return append(parts, ReadPart{Offset: offset, Limit: s.Through - offset + 1})
}

// partFull reports whether a part of octets bytes and lines lines is over the
// bounds of one advised Read.
func partFull(octets, lines int) bool {
	if octets > partOctetsMax {
		return true
	}
	return lines > partLinesMax
}

// ReadAdvice answers the Read tool calls that record the section, as a refusal
// prints them: one offset and limit, or each part of a section too large for
// one Read, with the reminder that the parts count together.
func (s Section) ReadAdvice() string {
	parts := s.ReadParts()
	var advice textbuf.Buffer
	if len(parts) == 1 {
		advice.Str("Read it with ")
	} else {
		advice.Str("Read it in ").Int(int64(len(parts))).Str(" parts, which count together: ")
	}
	for index, part := range parts {
		if index > 0 {
			advice.Str(", then ")
		}
		advice.Str("offset ").Int(int64(part.Offset)).Str(" and limit ").Int(int64(part.Limit))
	}
	return advice.String()
}

// Digest is the SHA-256 of the section's text, in hex.
func (s Section) Digest() string {
	sum := sha256.Sum256([]byte(s.Text))
	return hex.EncodeToString(sum[:])
}

// Sections answers every Markdown section of text, in page order. A heading
// inside a fenced code block is not a heading. The loop is bounded by the line
// count.
func Sections(text string) []Section {
	return sectionsOf(pageLines(text))
}

// Find answers the first section of sections whose heading is heading.
func Find(sections []Section, heading string) (Section, bool) {
	for _, section := range sections {
		if section.Heading == heading {
			return section, true
		}
	}
	return Section{}, false
}

// pageLines splits text into its lines, each with a trailing carriage return
// removed, and without the empty element a final newline leaves.
func pageLines(text string) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, "\r")
	}
	return lines
}

// heading is one heading line: its 0-based index, level and text.
type heading struct {
	index int
	level int
	text  string
}

// sectionsOf finds the headings of lines outside fences, then closes each at
// the next heading of its level or a higher one.
func sectionsOf(lines []string) []Section {
	var headings []heading
	inFence := false
	for index, line := range lines {
		if fenceLine(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		level, text, ok := headingOf(line)
		if !ok {
			continue
		}
		headings = append(headings, heading{index: index, level: level, text: text})
	}
	return buildSections(lines, headings)
}

// buildSections closes each heading at the next heading of its level or a
// higher one, trimming trailing blank lines from End while keeping Through at
// the closing heading (or the last line of lines).
func buildSections(lines []string, headings []heading) []Section {
	sections := make([]Section, 0, len(headings))
	for position, opened := range headings {
		last := len(lines) - 1
		through := len(lines)
		closed := false
		for _, next := range headings[position+1:] {
			if next.level <= opened.level {
				last = next.index - 1
				through = next.index + 1
				closed = true
				break
			}
		}
		for last > opened.index && strings.TrimSpace(lines[last]) == "" {
			last--
		}
		sections = append(sections, Section{
			Heading: opened.text, Level: opened.level,
			Start: opened.index + 1, End: last + 1, Through: through,
			Text:   textbuf.Join(lines[opened.index:last+1], "\n"),
			closed: closed,
		})
	}
	return sections
}

// fenceLine reports whether line opens or closes a fenced code block.
func fenceLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "```") {
		return true
	}
	return strings.HasPrefix(trimmed, "~~~")
}

// headingOf reads an ATX heading: one to six #s, a blank, then the text.
func headingOf(line string) (level int, text string, ok bool) {
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level == 0 {
		return 0, "", false
	}
	if level > 6 {
		return 0, "", false
	}
	if level == len(line) {
		return 0, "", false
	}
	if line[level] != ' ' {
		return 0, "", false
	}
	return level, strings.TrimSpace(line[level:]), true
}

// SessionDir is the directory every per-agent read record lives in: the
// session root's tmp/session, which the session reaper clears.
func SessionDir(sessionRoot string) string {
	return filepath.Join(sessionRoot, "tmp", "session")
}

// CheckoutLabel names dir, a checkout other than the session's root, both
// resolved: its path relative to that root when it lies inside it
// (`.claude/worktrees/<name>`), else its absolute path.
func CheckoutLabel(sessionRoot, dir string) string {
	relative, err := filepath.Rel(sessionRoot, dir)
	if err != nil {
		return filepath.ToSlash(dir)
	}
	if !filepath.IsLocal(relative) {
		return filepath.ToSlash(dir)
	}
	return filepath.ToSlash(relative)
}

// CheckoutKey is how a record's name carries relative, a checkout-relative
// path, for the checkout label names (CheckoutLabel): unchanged for the
// session's root (label ""), and under the SHA-256 of the label for another
// checkout, so a read of one checkout's copy is no record for another's, and a
// checkout's path of any depth keeps the name inside NAME_MAX (a name too long
// to create would refuse the edit forever).
func CheckoutKey(label, relative string) string {
	if label == "" {
		return relative
	}
	digest := sha256.Sum256([]byte(label))
	return hex.EncodeToString(digest[:]) + "/" + relative
}

// Store is one place a reader looks for an agent's read records of one
// checkout's pages: a session root's tmp/session, and the label that session
// root gives the checkout ("" when the checkout is that root).
type Store struct {
	// Dir is the session root's tmp/session (SessionDir).
	Dir   string
	label string
}

// Key answers the key relative, a path of the store's checkout, carries in
// the store's record names (CheckoutKey).
func (store Store) Key(relative string) string { return CheckoutKey(store.label, relative) }

// Stores answers every store that can hold an agent's read records of the
// checkout at root, as the Read hook writes them. The hook keeps every record
// in its session root's tmp/session, the harness's project directory, which a
// process started from a Bash call is not told. For a session started in the
// checkout that root is the checkout itself. For a worktree the harness opened
// under another checkout's .claude/worktrees (lepath.WorktreeMainCheckout), a
// session started in that holding checkout and working in the worktree keeps
// them in the holder's tmp/session, under the worktree's label. A record in
// either store names this checkout's copy and this agent alone, so a reader
// counts one found in either; a record of another checkout's copy carries
// another key and counts in neither.
func Stores(root string) []Store {
	// A root whose links cannot be resolved is judged as spelled, a guard:
	// the hook labels a checkout from its resolved directory, so a spelling
	// through a link can miss the holder's store, which leaves the rows owed
	// and refused with the Read that clears them, never counted unread as read.
	checkout := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		checkout = resolved
	}
	stores := make([]Store, 0, 2)
	stores = append(stores, Store{Dir: SessionDir(root)})
	holder := lepath.WorktreeMainCheckout(checkout)
	if holder == checkout {
		return stores
	}
	return append(stores, Store{Dir: SessionDir(holder), label: CheckoutLabel(holder, checkout)})
}

// markerName escapes a key into one file name component.
var markerName = strings.NewReplacer("%", "%25", "/", "%2F", "+", "%2B")

// WholeReadMarker names the file recording one agent's whole read of the
// document key names (its checkout-relative path, or the checkout-qualified
// key the door gate spells for another checkout's copy), for fingerprint
// (lepath.AgentFingerprint). The file's existence is the record.
func WholeReadMarker(sessionDir, key, fingerprint string) string {
	return filepath.Join(sessionDir, ".doc-read-"+markerName.Replace(key)+"-"+fingerprint)
}

// SectionMarker names the append-only file holding one agent's section reads
// of the page key names, for fingerprint. The key is hashed, so a checkout
// path of any depth keeps the name inside NAME_MAX.
func SectionMarker(sessionDir, key, fingerprint string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(sessionDir, ".section-read-"+hex.EncodeToString(sum[:])+"-"+fingerprint)
}

// WholeDigest answers the SHA-256 hex digest of text's normalized lines
// (pageLines joined by "\n"), so a whole-file read returned line by line
// compares identically with the file on disk regardless of CRLF or a trailing
// newline.
func WholeDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.Join(pageLines(text), "\n")))
	return hex.EncodeToString(sum[:])
}

// CompleteSections answers every section that content returned whole: closed
// by a following heading of its level or a higher one, or reaching the page's
// last line when reachesEnd is true.
func CompleteSections(content string, reachesEnd bool) []Section {
	return completeSections(pageLines(content), reachesEnd)
}

func completeSections(lines []string, reachesEnd bool) []Section {
	sections := sectionsOf(lines)
	complete := make([]Section, 0, len(sections))
	for _, section := range sections {
		if !section.closed && !reachesEnd {
			continue
		}
		complete = append(complete, section)
	}
	return complete
}

// spanPrefix opens a span record line. A section record line opens with a
// 64-digit hex digest, so the two never collide.
const spanPrefix = "lines\t"

// spanRecordLinesMax bounds the line digests one span record line carries, so
// a record line stays far inside bufio.Scanner's 64 KiB token limit (1,000
// digests of 17 bytes): a longer line would make SectionRead fail on the
// append-only record forever. A Read returning more lines writes several.
const spanRecordLinesMax = 1000

// lineDigest is the digest a span record keeps of one line: the first eight
// bytes of its SHA-256, in hex. The record guards against an agent editing
// from a stale or partial read, not against forgery, and 64 bits keep a
// 1,000-line span record line at 17 KB.
//
// A byte order mark that opens the line is left out. The Read tool drops the
// mark of a file that opens with one, as many RFC texts do, so without this line
// 1 of the file never has the digest of the line the Read returned.
func lineDigest(line string) string {
	sum := sha256.Sum256([]byte(strings.TrimPrefix(line, "\ufeff")))
	return hex.EncodeToString(sum[:8])
}

// RecordRead appends to marker one line for every section a Read returned
// whole, and, unless the Read returned the whole page, span records of the
// lines it returned. content is what the Read returned, from line start
// (1-based) of a page of total lines. A section is whole when the content
// holds its heading and the heading that ends it (Section.Through), or reaches
// the page's last line. A section cut by the Read's end records no section
// line; its lines are in the span record, so the Reads that return the rest of
// it complete the section (SectionRead).
//
// The Read tool counts the empty line after a page's final newline in total,
// while pageLines drops it, so a Read of the whole page ends one line short of
// total: the end is reached at start+len(lines) >= total, not only past it.
// That bound also admits a Read that stopped one line short of a page whose
// last line holds text, and that is safe: SectionRead compares the recorded
// digest with the section as it stands, and a Read cut short digests a
// different text for the last section, so it never counts as its read.
//
// The span lines are content split on "\n" with nothing dropped: the Read
// tool joins the lines it returns with "\n", so a range ending on a blank line
// ends in "\n", and pageLines would lose that line and leave a one-line gap
// between two adjacent parts. A Read of a whole Markdown page writes no span
// record, since every Markdown section of it is recorded whole; a Read of a
// whole plain-text file (no Markdown headings) writes span records so
// SectionRead verifies TextSections, LineRangeSection, and WholeSection reads
// with the same line-digest format.
func RecordRead(marker, content string, start, total int) error {
	lines := pageLines(content)
	reachesEnd := start+len(lines) >= total
	complete := completeSections(lines, reachesEnd)
	var record strings.Builder
	for _, section := range complete {
		record.WriteString(section.Digest())
		record.WriteByte('\t')
		record.WriteString(section.Heading)
		record.WriteByte('\n')
	}
	wholePage := start == 1 && reachesEnd
	if !wholePage {
		writeSpanRecords(&record, strings.Split(content, "\n"), start)
	}
	if wholePage && len(complete) == 0 && len(lines) > 0 {
		writeSpanRecords(&record, strings.Split(content, "\n"), start)
	}
	if record.Len() == 0 {
		return nil
	}
	return appendSectionRecord(marker, record.String())
}

// RecordTextRead appends digest-pinned line-span records for a plain-text
// standard read (starting at 1-based line start) to marker without parsing
// column-0 `#` lines as Markdown headings. Calling this instead of RecordRead
// for tracked standards/ full-text files ensures whole-file reads of texts
// containing `#` comments or upstream Markdown headings (such as RFC 8032 or
// openconfig-gnmi-authentication.txt) still record line spans for SectionRead.
func RecordTextRead(marker, content string, start int) error {
	if len(pageLines(content)) == 0 {
		return nil
	}
	var record strings.Builder
	writeSpanRecords(&record, strings.Split(content, "\n"), start)
	if record.Len() == 0 {
		return nil
	}
	return appendSectionRecord(marker, record.String())
}

func appendSectionRecord(marker, payload string) error {
	file, err := os.OpenFile(marker, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // a marker under the session's tmp/session, named by SectionMarker
	if err != nil {
		return fmt.Errorf("record the sections read: %w", err)
	}
	if _, err := file.WriteString(payload); err != nil {
		file.Close() //nolint:errcheck,gosec // the write error is the one reported
		return fmt.Errorf("record the sections read: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("record the sections read: %w", err)
	}
	return nil
}

// writeSpanRecords appends to record the span record lines of lines, the text
// a Read returned from line start: "lines", a tab, the 1-based number of the
// first line, a tab, and each line's digest, space-separated, at most
// spanRecordLinesMax a record line.
func writeSpanRecords(record *strings.Builder, lines []string, start int) {
	for first := 0; first < len(lines); first += spanRecordLinesMax {
		last := min(first+spanRecordLinesMax, len(lines))
		record.WriteString(spanPrefix)
		record.WriteString(strconv.Itoa(start + first))
		record.WriteByte('\t')
		for index, line := range lines[first:last] {
			if index > 0 {
				record.WriteByte(' ')
			}
			record.WriteString(lineDigest(strings.TrimRight(line, "\r")))
		}
		record.WriteByte('\n')
	}
}

// SectionRead reports whether marker records a read of section as it stands:
// a line carrying the section's current digest and heading, or span records
// that together returned every line from the section's heading through
// Through, each line of its text with the digest it has now at the number it
// has now (spanCoverage). A marker that does not exist records nothing, which
// answers false with no error; a marker that cannot be read is an error, never
// "not read".
func SectionRead(marker string, section Section) (bool, error) {
	file, err := os.Open(marker) //nolint:gosec // a marker under the session's tmp/session, named by SectionMarker
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the section record %s: %w", marker, err)
	}
	defer file.Close() //nolint:errcheck // read-only

	want := section.Digest() + "\t" + section.Heading
	spans := newSpanCoverage(section)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if line == want {
			return true, nil
		}
		if span, isSpan := strings.CutPrefix(line, spanPrefix); isSpan {
			spans.add(span)
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read the section record %s: %w", marker, err)
	}
	return spans.complete(), nil
}

// spanCoverage is the union of span records over one section: which of its
// lines, from Start through Through, some Read returned as they stand now.
// NOT safe for concurrent use.
type spanCoverage struct {
	section Section
	// digests holds lineDigest of each line of the section's text, Start to
	// End; the lines past End through Through are the blank lines that close
	// it and the heading that ends it, which the section's text does not hold,
	// so a span covers them by number alone.
	digests []string
	covered []bool
	owed    int
}

// newSpanCoverage answers the coverage of section with no line yet returned.
func newSpanCoverage(section Section) *spanCoverage {
	lines := strings.Split(section.Text, "\n")
	digests := make([]string, len(lines))
	for index, line := range lines {
		digests[index] = lineDigest(line)
	}
	owed := section.Through - section.Start + 1
	return &spanCoverage{section: section, digests: digests, covered: make([]bool, owed), owed: owed}
}

// add marks the lines span, a span record line without its prefix, returned
// as they stand now. A span line that does not parse marks nothing, a guard:
// only this package writes the record, and a line it cannot read is no
// evidence of a read, so the lines it might name stay owed and the next
// refusal names the Read that clears them.
func (c *spanCoverage) add(span string) {
	first, digests, found := strings.Cut(span, "\t")
	if !found {
		return
	}
	start, err := strconv.Atoi(first)
	if err != nil {
		return
	}
	for index, digest := range strings.Split(digests, " ") {
		c.mark(start+index, digest)
	}
}

// mark marks line number returned with digest, when it lies in the section
// and, inside the section's text, digest is that line's digest now.
func (c *spanCoverage) mark(number int, digest string) {
	if number < c.section.Start {
		return
	}
	if number > c.section.Through {
		return
	}
	position := number - c.section.Start
	if position < len(c.digests) {
		if digest != c.digests[position] {
			return
		}
	}
	if c.covered[position] {
		return
	}
	c.covered[position] = true
	c.owed--
}

// complete reports whether every line from Start through Through is marked.
func (c *spanCoverage) complete() bool { return c.owed == 0 }

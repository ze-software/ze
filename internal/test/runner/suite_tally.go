// Design: docs/architecture/testing/ci-format.md -- summary line reader moved beside Display.Summary
// Overview: display.go -- Display.Summary, the sole producer of the summary line
//
// SuiteTally reads how many tests a functional .ci suite executed, passed, or
// skipped out of a copy of its stdout stream. Moving this reader beside
// Display.Summary lets both internal/le/test/functional and internal/le/test/qemu
// share one line format and parser.

package runner

import (
	"slices"
	"strconv"
	"strings"
)

// TallyLineMax bounds the line being assembled. A .ci test can print a single
// line of any length, and the summary is under 100 columns, so a longer line
// is discarded rather than accumulated.
const TallyLineMax = 4096

// Tally verdict words matching Display.Summary output.
const (
	TallyPass = "pass"
	TallyFail = "fail"
)

// BoundedLines assembles the lines of a child's output, whatever pieces the
// pipe delivers them in, and holds at most tallyLineMax bytes of one. It is NOT
// safe for concurrent use.
type BoundedLines struct {
	line []byte
	over bool
}

// Feed hands read each line p completes, without its newline. A discarded line
// is handed over empty.
func (l *BoundedLines) Feed(p []byte, read func(line string)) {
	for _, b := range p {
		if b == '\n' {
			read(string(l.line))
			l.line = l.line[:0]
			l.over = false
			continue
		}
		if l.over {
			continue
		}
		if len(l.line) == TallyLineMax {
			l.over = true
			l.line = l.line[:0]
			continue
		}
		l.line = append(l.line, b)
	}
}

// BufferedLen returns how many bytes of an incomplete line are currently buffered.
func (l *BoundedLines) BufferedLen() int {
	return len(l.line)
}

// Flush hands any incomplete trailing line held in the buffer to read, so a
// stream ending without a trailing newline does not lose its final verdict line.
func (l *BoundedLines) Flush(read func(line string)) {
	if l.over {
		l.line = l.line[:0]
		l.over = false
		return
	}
	if len(l.line) == 0 {
		return
	}
	read(string(l.line))
	l.line = l.line[:0]
}

// SuiteTally counts the tests one functional suite executed, by reading the
// runner's summary line out of a copy of its stdout.
//
// It is an io.Writer so it can sit beside the terminal in a MultiWriter and
// never delay a byte a person is waiting for. It is NOT safe for concurrent use.
type SuiteTally struct {
	BoundedLines
	// Seen says a summary or examined-nothing line was read.
	Seen bool
	// ExaminedNothing says Display.ExaminedNothing or runner printed examined nothing.
	ExaminedNothing bool
	// Tests is how many tests the suite executed: passed plus failed plus timed out.
	Tests     int
	Passed    int
	Summaries int
	Verdict   string
	Skipped   bool
	// SkippedCount carries N when the summary includes `skip N` or `examined nothing: N selected, N skipped`.
	SkippedCount int
}

// Write assembles lines and reads the summary out of each completed one.
func (t *SuiteTally) Write(p []byte) (int, error) {
	t.Feed(p, t.read)
	return len(p), nil
}

// Close flushes any trailing incomplete line through read.
func (t *SuiteTally) Close() error {
	t.Flush(t.read)
	return nil
}

// read takes the count from one line when that line is Display.Summary or ExaminedNothing.
func (t *SuiteTally) read(line string) {
	clean := withoutANSI(line)
	if t.readExaminedNothing(clean) {
		return
	}
	fields := strings.Fields(clean)
	if len(fields) < 3 {
		return
	}
	if fields[0] != TallyPass && fields[0] != TallyFail {
		return
	}
	if !strings.HasSuffix(fields[2], "%") {
		return
	}
	passed, total, ok := strings.Cut(fields[1], "/")
	if !ok {
		return
	}
	executed, err := strconv.Atoi(total)
	if err != nil {
		return
	}
	t.Seen = true
	t.ExaminedNothing = false
	t.Tests = executed
	t.Summaries++
	t.Verdict = fields[0]
	t.Passed, err = strconv.Atoi(passed)
	if err != nil {
		t.Passed = -1
	}
	t.Skipped = slices.Contains(fields[3:], "skip")
	if t.Skipped {
		t.SkippedCount = skipCountAfterKeyword(fields[3:])
	} else {
		t.SkippedCount = 0
	}
}

func (t *SuiteTally) readExaminedNothing(clean string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(clean), "examined nothing:")
	if !ok {
		return false
	}
	t.Seen = true
	t.ExaminedNothing = true
	t.Tests = 0
	t.Passed = 0
	t.Summaries++
	t.Verdict = "examined nothing"
	t.Skipped = false
	t.SkippedCount = 0
	fields := strings.Fields(rest)
	for i := 0; i+1 < len(fields); i++ {
		if strings.TrimSuffix(fields[i+1], ",") == "skipped" {
			if n, err := strconv.Atoi(fields[i]); err == nil && n > 0 {
				t.Skipped = true
				t.SkippedCount = n
			}
			break
		}
	}
	return true
}

func skipCountAfterKeyword(fields []string) int {
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "skip" {
			if n, err := strconv.Atoi(fields[i+1]); err == nil {
				return n
			}
		}
	}
	return 0
}

// withoutANSI removes CSI color escapes the runner writes when attached to a TTY.
func withoutANSI(line string) string {
	if !strings.ContainsRune(line, 0x1b) {
		return line
	}
	var out strings.Builder
	out.Grow(len(line))
	for i := 0; i < len(line); i++ {
		if line[i] != 0x1b {
			out.WriteByte(line[i])
			continue
		}
		i++
		if i >= len(line) {
			continue
		}
		if line[i] != '[' {
			continue
		}
		for i++; i < len(line); i++ {
			if line[i] >= '@' && line[i] <= '~' {
				break
			}
		}
	}
	return out.String()
}

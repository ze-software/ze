// Design: docs/architecture/config/change-file-structural-ops.md -- what a resume says of the values it replaced
// Overview: editor_resume.go -- the resume, which writes the notice before it loses a value
// Related: editor_commit_force.go -- the notice log and its other kind of entry

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// resumeNoticeWord stands in a line of the notice log where a forced commit
// names the path. No path starts with `#`. The rest of the line is one quoted
// text for each setting that the resume replaced.
const resumeNoticeWord = "# resume"

// replaced answers the texts of an entry that a resume wrote. resumed is false
// for an entry of a forced commit.
func (line *discardNoticeLine) replaced() (texts []string, resumed bool) {
	if line.path != resumeNoticeWord {
		return nil, false
	}
	for quoted := range strings.SplitSeq(line.forcer, "\t") {
		if text, err := strconv.Unquote(quoted); err == nil {
			texts = append(texts, text)
		}
	}
	return texts, true
}

// resumeNoticeText is what the operator reads.
func resumeNoticeText(replaced []string) string {
	var notice textbuf.Buffer
	notice.Str("Two of your sessions had changed the same settings, and the change of the later session was kept:")
	for _, text := range replaced {
		notice.Byte('\n').Str(text)
	}
	return notice.String()
}

// SetReplacedReport sends what a resume replaced to report, and none of it to
// the notice log of the account. A command that changes an artifact as a whole
// says it in its own answer. The caller MUST set it before ResumeSession.
func (e *Editor) SetReplacedReport(report func(text string)) {
	e.replacedReport = report
}

// tellReplaced puts replaced, already masked, in the notice log of the account
// as one entry, less the texts that wait there from an attempt that failed. The
// resume MUST stop on an error: its next write loses the values.
func (e *Editor) tellReplaced(guard storage.WriteGuard, replaced []string) error {
	if len(replaced) == 0 {
		return nil
	}
	if e.replacedReport != nil {
		e.replacedReport(resumeNoticeText(replaced))
		return nil
	}
	path := DiscardNoticePath(e.originalPath, e.session.User)
	data, err := guard.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("resume: read %s: %w", path, err)
	}
	lines := parseDiscardNotice(data)
	waiting := map[string]bool{}
	for i := range lines {
		if lines[i].shown != 0 {
			continue
		}
		texts, _ := lines[i].replaced()
		for _, text := range texts {
			waiting[text] = true
		}
	}
	fresh := slices.DeleteFunc(slices.Clone(replaced), func(text string) bool { return waiting[text] })
	if len(fresh) == 0 {
		return nil
	}
	var entry textbuf.Buffer
	for i, text := range fresh {
		if i != 0 {
			entry.Byte('\t')
		}
		entry.Str(strconv.Quote(text))
	}
	lines = append(lines, discardNoticeLine{stamp: nextNoticeStamp(lines), path: resumeNoticeWord, forcer: entry.String()})
	if err := writeDiscardNotice(guard, path, lines); err != nil {
		return fmt.Errorf("resume: %w", err)
	}
	return nil
}

// StatusLine is a text of several lines on the one line of a status or banner.
func StatusLine(text string) string {
	return strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "; ")
}

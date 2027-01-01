// Design: docs/architecture/cli/error-surface.md -- checked operator-error wire text.
package opererr

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// FromRendered checks an operator error received as Error() text. Unlike New
// and Wrap, it accepts external input and returns an error for incomplete text.
// Valid text renders byte for byte as received, without adding another fix.
//
// The first line is Problem; the text up to the final "fix: " block is Why.
// Embedded line breaks and rendered causes stay in that text. The flat wire
// format cannot recover the producer's original part boundaries or Go cause
// identities: Unwrap answers nil. Use native errors directly within a process.
func FromRendered(text string) (*Error, error) {
	correction := strings.LastIndex(text, "\n"+fixLabel)
	if correction < 0 {
		return nil, errors.New("operator error text has no final fix block")
	}
	problem, why, separated := strings.Cut(text[:correction], "\n")
	if !separated {
		return nil, errors.New("operator error text has no separate explanation")
	}
	fix := text[correction+1+len(fixLabel):]
	if strings.TrimSpace(problem) == "" {
		return nil, errors.New("operator error text has no problem")
	}
	if strings.TrimSpace(why) == "" {
		return nil, errors.New("operator error text has no explanation")
	}
	if strings.TrimSpace(fix) == "" {
		return nil, errors.New("operator error text has no correction")
	}
	return &Error{problem: problem, why: why, fix: fix}, nil
}

// FromRenderedBlocks is FromRendered for a refusal of several indented blocks,
// each with its own fix, such as the refusal of a commit ("Value refusals" in
// docs/architecture/config/yang-config-design.md). Its last line MUST be the fix
// of the last block, whatever its indentation. That line becomes Fix without the
// indentation, and Error() answers text byte for byte, indentation included.
func FromRenderedBlocks(text string) (*Error, error) {
	start := strings.LastIndexByte(text, '\n') + 1
	last := strings.TrimLeft(text[start:], " \t")
	if !strings.HasPrefix(last, fixLabel) {
		return nil, errors.New("operator error text does not end with a fix")
	}
	refusal, err := FromRendered(text[:start] + last)
	if err != nil {
		return nil, err
	}
	refusal.fixIndent = text[start : len(text)-len(last)]
	return refusal, nil
}

// LastFix answers the fix on the last line of text, the Error() of any error. It
// answers false for a text that ends otherwise, because what follows a fix may be
// no part of the command.
func LastFix(text string) (string, bool) {
	last := text[strings.LastIndexByte(text, '\n')+1:]
	fix, labeled := strings.CutPrefix(last, fixLabel)
	return fix, labeled && fix != ""
}

// AboveFix is text, the Error() of any error, with note on a line of its own above
// the final fix, so the command to type stays the last thing the operator reads. A
// text with no fix takes note as its last line. The fixes note itself carries are
// left out when text has one: a refusal shows one fix.
func AboveFix(text, note string) string {
	correction := strings.LastIndex(text, "\n"+fixLabel)
	if correction < 0 {
		return text + "\n" + note
	}
	var out textbuf.Buffer
	out.Str(text[:correction])
	for line := range strings.SplitSeq(note, "\n") {
		if strings.HasPrefix(line, fixLabel) {
			continue
		}
		out.Byte('\n').Str(line)
	}
	return out.Str(text[correction:]).String()
}

// joined is a refusal with the errors of what was done after it.
type joined struct {
	refusal error
	later   []error
}

// Join answers refusal with later, the errors of what was done after it: an undo
// that failed, a cleanup that failed. It is errors.Join with one difference: the fix
// of refusal stays the last line (AboveFix). A nil error is left out. With no
// refusal it is errors.Join of later, and with no other error it is refusal itself.
func Join(refusal error, later ...error) error {
	if refusal == nil {
		return errors.Join(later...)
	}
	var kept []error
	for _, err := range later {
		if err != nil {
			kept = append(kept, err)
		}
	}
	if len(kept) == 0 {
		return refusal
	}
	return &joined{refusal: refusal, later: kept}
}

func (j *joined) Error() string {
	text := j.refusal.Error()
	for _, err := range j.later {
		text = AboveFix(text, err.Error())
	}
	return text
}

// Unwrap answers the refusal, then each error after it.
func (j *joined) Unwrap() []error { return append([]error{j.refusal}, j.later...) }

// WithoutFixes is text, the Error() of any error, without the fix line of each
// operator error in it, for a refusal that carries another fix. The problem and
// the why of every one of them stay, joined on one line. text can be nested,
// joined or cut short. Of a fix written on several lines only the first line goes.
func WithoutFixes(text string) string {
	var kept textbuf.Buffer
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, fixLabel) {
			continue
		}
		if line == "" {
			continue
		}
		if kept.Len() > 0 {
			kept.Str(": ")
		}
		kept.Str(line)
	}
	return kept.String()
}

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

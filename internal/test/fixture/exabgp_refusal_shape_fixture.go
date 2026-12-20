// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_refusal_shape.go -- the registration of this check
// Related: exabgp_document.go -- how a member of an answer is read

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	refusalShapeUsage = "usage: exabgp/refusal-shape json|text <file>"
	// refusalTextPrefix opens the reason as the API 4 form writes it.
	refusalTextPrefix = "error: "
)

// refusalShapeDriver implements `le test fixture exabgp/refusal-shape`. It reads
// the file once and checks how ze refused one command of an ExaBGP script.
func refusalShapeDriver(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(refusalShapeUsage)
	}
	lines, err := readExaBGPLines(args[1])
	if err != nil {
		return err
	}
	reason, err := refusalReason(args[0], lines)
	if err != nil {
		return fmt.Errorf("%s: %w; it holds %q", args[1], err, lines)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: ").Str(args[1]).Str(" is refused as ").Str(args[0]).Str(": ").Str(reason).Byte('\n').StdOut()
}

// refusalReason answers why ze refused, from the two lines of one answer: the
// reason in the form of the script's API version, then error. An empty reason is
// refused, because it tells the script nothing.
func refusalReason(shape string, lines []string) (string, error) {
	if len(lines) != 2 {
		return "", fmt.Errorf("%d lines, want a reason and then error", len(lines))
	}
	if lines[1] != statusError {
		return "", fmt.Errorf("the last line is %q, want error", lines[1])
	}
	var reason string
	switch shape {
	case renderJSON:
		document, err := decodeExaBGPLine(lines[0])
		if err != nil {
			return "", err
		}
		member, found := exabgpMember(document, statusError)
		if !found {
			return "", errors.New("the JSON reason has no error member")
		}
		text, isText := member.(string)
		if !isText {
			return "", errors.New("the error member is no text")
		}
		reason = text
	case renderText:
		text, found := strings.CutPrefix(lines[0], refusalTextPrefix)
		if !found {
			return "", fmt.Errorf("the reason does not start with %q", refusalTextPrefix)
		}
		reason = text
	default: // the word comes from the .ci
		return "", fmt.Errorf("unknown shape %q; %s", shape, refusalShapeUsage)
	}
	if strings.TrimSpace(reason) == "" {
		return "", errors.New("the reason is empty")
	}
	return reason, nil
}

// Design: docs/architecture/testing/ci-format.md -- web browser expectation checking
// Related: parser.go -- .wb file parsing
// Related: expect_attribute_test.go -- the attribute expectation's shape and reading

package webtesting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// expectDeadline bounds how long a POSITIVE expectation waits for the thing
	// it is looking for. Size it against the browser subprocess cost, not an
	// ideal page render. One snapshot or eval round trip can cost seconds, and a
	// 10-step test that runs in 3s alone can take 20-45s in the full gate. At 5s
	// this budget bought one or two samples and `commit-flow.wb` lost the race.
	// It stays inside the per-test timeout, so a missing element fails this step.
	expectDeadline = 15 * time.Second
	expectPoll     = 100 * time.Millisecond
)

// retryPositive re-evaluates check until it passes or the deadline expires, and
// returns the LAST failure so the error still carries a current snapshot.
//
// Positive expectations must poll because `action=wait` cannot prove the update
// they are waiting for has started. waitLoad's predicate (runner.go
// inflightIdleExpr) is `no in-flight request AND quiet for 120ms`, which is true
// both AFTER a request finishes and BEFORE one begins: a click that dispatches
// its htmx request asynchronously leaves a window in which the page is idle, the
// wait returns immediately, and a single-sample assertion reads the pre-request
// DOM. That is what failed `commit-flow.wb` line 15 and
// `scenario-interface-setup.wb` in the loaded suite while both passed alone.
//
// NEGATIVE expectations deliberately do NOT poll. "Not present" is satisfied by
// the first sample, so retrying could only ever convert a real failure into a
// pass by sampling earlier; the preceding wait is what makes the absence
// meaningful.
func (b *Browser) retryPositive(check func() error) error {
	return b.retryCommand(check)
}

// retryCommand re-runs anything that reports failure as an error until it
// succeeds or expectDeadline expires, returning the LAST error. retryPositive is
// its assertion use; Browser.Click and Browser.ClickID are its command use.
//
// A click needs it for the same reason a positive expectation does, and the
// suite proved it: `click #commit-review-btn: exit status 1` on commit-flow.wb
// line 17, one full-suite run in five, while line 15 had just found that same
// button's text. agent-browser reports a missing element as a non-zero exit, so
// clicking a control the previous step produced asynchronously is a race unless
// the click waits for it.
//
// Retrying a click cannot double-submit the failure mode this exists for: an
// element that is not there was not clicked. A command that acted and THEN
// reported an error would be re-run, which is the accepted residual.
//
// The deadline usually kills an attempt in progress, whose error says only
// that it was killed. The failure of the last attempt that ran to its end is
// reported before it, because that one names what the page lacked.
func (b *Browser) retryCommand(run func() error) error {
	restore := b.bounded(expectDeadline)
	defer restore()
	var completed error
	for {
		if err := context.Cause(b.ctx); err != nil {
			return errors.Join(completed, err)
		}
		err := run()
		if err == nil {
			return context.Cause(b.ctx)
		}
		if context.Cause(b.ctx) != nil {
			return errors.Join(completed, err, context.Cause(b.ctx))
		}
		completed = err
		if waitErr := waitContext(b.ctx, expectPoll); waitErr != nil {
			return errors.Join(err, waitErr)
		}
	}
}

// retryFetch re-runs a browser QUERY until it succeeds, and is not an assertion
// retry: it loops on the command erroring, never on what the command returned.
//
// `agent-browser html` can exit non-zero in a loaded suite. A negative
// expectation then fails on `html: exit status 1`, which says nothing about the
// page. Negatives cannot use retryPositive because that can hide a real failure.
// They can require a usable answer before they judge it.
func (b *Browser) retryFetch(fetch func() (string, error)) (string, error) {
	restore := b.bounded(expectDeadline)
	defer restore()
	for {
		if err := context.Cause(b.ctx); err != nil {
			return "", err
		}
		out, err := fetch()
		if err == nil {
			return out, context.Cause(b.ctx)
		}
		if waitErr := waitContext(b.ctx, expectPoll); waitErr != nil {
			return "", errors.Join(err, waitErr)
		}
	}
}

// checkExpectation validates a single expectation against the current browser state.
func checkExpectation(b *Browser, e *WBExpectation) error {
	switch e.Kind {
	case "element":
		return checkElement(b, e)
	case "breadcrumb":
		return checkBreadcrumb(b, e)
	case "html":
		return checkHTML(b, e)
	case "head":
		return checkHead(b, e)
	case "url":
		return checkURL(b, e)
	case "title":
		return checkTitle(b, e)
	case "attribute":
		return checkAttribute(b, e)
	}
	return fmt.Errorf("unknown expectation kind %q", e.Kind)
}

// errAttributeShape names the one form an attribute expectation takes.
var errAttributeShape = errors.New("attribute expectation needs selector=, name= and exactly one of value= or contains=, each nonempty")

// checkAttribute judges one attribute of the first element a CSS selector
// matches, the root element included. Every other expectation reads the body,
// the head, the address or the accessibility tree, and none of them can see
// an attribute a script sets on the root element: the theme a stored browser
// setting applies before the first paint, or the custom property a script
// writes into the root's style. `value` compares the whole attribute, and
// `contains` one substring of it.
//
// It is positive only, and polls: a script sets the attribute after the
// navigation lands. A key it does not know is refused before the browser is
// asked, because a misspelled key would otherwise judge nothing and pass.
func checkAttribute(b *Browser, e *WBExpectation) error {
	selector := e.Values["selector"]
	if selector == "" {
		return errAttributeShape
	}
	name := e.Values["name"]
	if name == "" {
		return errAttributeShape
	}
	// Three keys: the selector, the name and one condition. A fourth key, or
	// a third that is neither condition, is refused below.
	if len(e.Values) != 3 {
		return errAttributeShape
	}
	want, whole := e.Values["value"]
	if !whole {
		var partial bool
		want, partial = e.Values["contains"]
		if !partial {
			return errAttributeShape
		}
	}
	if want == "" {
		return errAttributeShape
	}

	return b.retryPositive(func() error {
		out, err := b.runAgentOutput("get", "attr", selector, name)
		if err != nil {
			return fmt.Errorf("attribute %s of %s: %w", name, selector, err)
		}
		current := strings.TrimSpace(out)
		if whole {
			if current != want {
				return fmt.Errorf("attribute %s of %s is %q, not %q", name, selector, current, want)
			}
			return nil
		}
		if !strings.Contains(current, want) {
			return fmt.Errorf("attribute %s of %s is %q, which does not contain %q", name, selector, current, want)
		}
		return nil
	})
}

func checkElement(b *Browser, e *WBExpectation) error {
	if len(e.Values) == 0 {
		return fmt.Errorf("element expectation requires id, not-id, text or not-text")
	}
	for key, value := range e.Values {
		switch key {
		case "id", "not-id", "text", "not-text":
			if value == "" {
				return fmt.Errorf("element expectation %s requires a nonempty value", key)
			}
		default:
			return fmt.Errorf("unsupported element expectation qualifier %q", key)
		}
	}
	snap, err := b.retryFetch(b.Snapshot)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}

	if id, ok := e.Values["id"]; ok {
		var tb textbuf.Buffer
		attrDouble := tb.Str("id=\"").Str(id).Byte('"').String()
		attrSingle := tb.Reset().Str("id='").Str(id).Byte('\'').String()
		if err := b.retryPositive(func() error {
			html, htmlErr := b.getHTML()
			if htmlErr != nil {
				return fmt.Errorf("html: %w", htmlErr)
			}
			if !strings.Contains(html, attrDouble) && !strings.Contains(html, attrSingle) {
				current, snapErr := b.Snapshot()
				if snapErr != nil {
					current = snap
				}
				return fmt.Errorf("expected element with id %q not found in DOM; snapshot:\n%s", id, current)
			}
			return nil
		}); err != nil {
			return err
		}
	}

	if id, ok := e.Values["not-id"]; ok {
		html, htmlErr := b.retryFetch(b.getHTML)
		if htmlErr != nil {
			return fmt.Errorf("html: %w", htmlErr)
		}
		if strings.Contains(html, "id=\""+id+"\"") || strings.Contains(html, "id='"+id+"'") {
			return fmt.Errorf("unexpected element with id %q found", id)
		}
	}

	if text, ok := e.Values["text"]; ok {
		want := strings.ToLower(text)
		if err := b.retryPositive(func() error {
			fullSnap, textErr := b.fullSnapshot()
			if textErr != nil {
				return fmt.Errorf("full snapshot: %w", textErr)
			}
			if !strings.Contains(strings.ToLower(fullSnap), want) {
				return fmt.Errorf("expected element with text %q not found in snapshot:\n%s", text, fullSnap)
			}
			return nil
		}); err != nil {
			return err
		}
	}

	if text, ok := e.Values["not-text"]; ok {
		fullSnap, textErr := b.retryFetch(b.fullSnapshot)
		if textErr != nil {
			return fmt.Errorf("full snapshot: %w", textErr)
		}
		if strings.Contains(strings.ToLower(fullSnap), strings.ToLower(text)) {
			return fmt.Errorf("unexpected element with text %q found in snapshot:\n%s", text, fullSnap)
		}
	}

	return nil
}

func checkHTML(b *Browser, e *WBExpectation) error {
	read := b.getHTML
	if id, scoped := e.Values["id"]; scoped {
		if id == "" {
			return errors.New("html expectation id requires a nonempty value")
		}
		read = func() (string, error) {
			return b.runAgentOutput("get", "html", "#"+id)
		}
	}
	html, err := b.retryFetch(read)
	if err != nil {
		return fmt.Errorf("html: %w", err)
	}
	if sub, ok := e.Values["contains"]; ok {
		if err := b.retryPositive(func() error {
			current, htmlErr := read()
			if htmlErr != nil {
				return fmt.Errorf("html: %w", htmlErr)
			}
			if !strings.Contains(current, sub) {
				return fmt.Errorf("HTML does not contain %q%s", sub, htmlEvidence(current))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if sub, ok := e.Values["not-contains"]; ok {
		if strings.Contains(html, sub) {
			return fmt.Errorf("HTML unexpectedly contains %q%s", sub, htmlEvidence(html))
		}
	}
	return nil
}

// htmlEvidenceLimit bounds the excerpt a failed HTML assertion carries. A
// workbench page is tens of kilobytes and a test report is read in a terminal,
// so the whole document helps nobody; this is enough to show the shell, the
// form and the first fields.
const htmlEvidenceLimit = 4000

// htmlEvidence renders what the page actually held, for a message that would
// otherwise state only what it did not hold.
//
// checkElement already prints its whole snapshot on failure and checkHTML
// printed nothing, so an `expect=html:contains=` red named the string it wanted
// and gave the reader no way to see what was there instead. That is a verdict
// with its cause withheld (plan/journal/failing-gate-prints-no-cause.md), and
// it cost a session the diagnosis of test/web/interface-mac-override.wb.
//
// The excerpt is TRUNCATED and says so, because a reader who takes a bounded
// excerpt for the whole document reads the absence of a string in it as the
// absence of that string on the page, which is the same wrong answer one layer
// along.
func htmlEvidence(html string) string {
	var tb textbuf.Buffer
	tb.Str("\nHTML was ").Int(int64(len(html))).Str(" bytes")
	if len(html) <= htmlEvidenceLimit {
		return tb.Str(":\n").Str(html).String()
	}
	// Both ends rather than the head alone. A workbench page opens with the
	// shell and the navigation, which is the same on every page and answers
	// nothing; the form and its fields are further down. Taking only the first
	// bytes showed a reader the chrome and hid the thing under test.
	half := htmlEvidenceLimit / 2
	return tb.Str(", first and last ").Int(int64(half)).
		Str(" shown and the MIDDLE TRUNCATED:\n").Str(html[:half]).
		Str("\n...[").Int(int64(len(html) - 2*half)).Str(" bytes omitted]...\n").
		Str(html[len(html)-half:]).String()
}

// checkHead validates one expectation against the page head, which is where a
// page states which assets it loads. checkHTML cannot answer for it: `get html
// <selector>` returns one element's inner HTML, and it reads the body.
//
// The head is written once per navigation and no swap rewrites it, so the
// positive form still polls: the wait is for the NAVIGATION to land, not for
// the head to change.
func checkHead(b *Browser, e *WBExpectation) error {
	head, err := b.retryFetch(b.getHeadHTML)
	if err != nil {
		return fmt.Errorf("head: %w", err)
	}

	if sub, ok := e.Values["contains"]; ok {
		if err := b.retryPositive(func() error {
			current, headErr := b.getHeadHTML()
			if headErr != nil {
				return fmt.Errorf("head: %w", headErr)
			}
			if !strings.Contains(current, sub) {
				return fmt.Errorf("the page head does not contain %q; it holds:\n%s", sub, current)
			}
			return nil
		}); err != nil {
			return err
		}
	}

	if sub, ok := e.Values["not-contains"]; ok {
		if strings.Contains(head, sub) {
			return fmt.Errorf("the page head unexpectedly contains %q; it holds:\n%s", sub, head)
		}
	}

	return nil
}

// breadcrumbSelector scopes a breadcrumb assertion to the breadcrumb.
const breadcrumbSelector = ".breadcrumb-list"

// checkBreadcrumb judges the breadcrumb, and reads only the breadcrumb.
//
// It used to substring-match the page-wide INTERACTIVE snapshot, which carries
// no static text at all. A breadcrumb's own segment is a span, so on a page one
// level deep the trail is invisible there and the assertion can only pass by
// matching something else. test/web/nav-direct-url.wb asserted the trail on
// /show/bgp/ and was answered by the word BGP inside a YANG description, which
// is what an editor was accidentally named before its label bound to it. The
// match is case-insensitive, so nothing marked that as a different kind of hit.
func checkBreadcrumb(b *Browser, e *WBExpectation) error {
	snap, err := b.scopedSnapshot(breadcrumbSelector)
	if err != nil {
		return fmt.Errorf("snapshot %s: %w", breadcrumbSelector, err)
	}

	snapLower := strings.ToLower(snap)

	if csv, ok := e.Values["contains"]; ok {
		for seg := range strings.SplitSeq(csv, ",") {
			seg = strings.TrimSpace(seg)
			if !strings.Contains(snapLower, strings.ToLower(seg)) {
				return fmt.Errorf("breadcrumb missing segment %q in snapshot:\n%s", seg, snap)
			}
		}
	}

	if csv, ok := e.Values["not-contains"]; ok {
		for seg := range strings.SplitSeq(csv, ",") {
			seg = strings.TrimSpace(seg)
			if strings.Contains(snapLower, "\""+strings.ToLower(seg)+"\"") ||
				strings.Contains(snapLower, " "+strings.ToLower(seg)+" ") {
				return fmt.Errorf("breadcrumb has unexpected segment %q", seg)
			}
		}
	}

	return nil
}

// checkURL judges the ADDRESS BAR. It read the accessibility snapshot until
// 2026-08-15, which never carries the address, so `expect=url:contains=` could
// only ever fail. No .wb used it, so nothing was red and nothing was proven:
// a history assertion needs the one page property that a swap does not change.
//
// The positive form polls, because a push lands with the swap it belongs to.
func checkURL(b *Browser, e *WBExpectation) error {
	if sub, ok := e.Values["contains"]; ok {
		if err := b.retryPositive(func() error {
			current, urlErr := b.getURL()
			if urlErr != nil {
				return fmt.Errorf("url: %w", urlErr)
			}
			if !strings.Contains(current, sub) {
				return fmt.Errorf("the address %q does not contain %q", current, sub)
			}

			return nil
		}); err != nil {
			return err
		}
	}

	if sub, ok := e.Values["not-contains"]; ok {
		current, urlErr := b.retryFetch(b.getURL)
		if urlErr != nil {
			return fmt.Errorf("url: %w", urlErr)
		}
		if strings.Contains(current, sub) {
			return fmt.Errorf("the address %q unexpectedly contains %q", current, sub)
		}
	}

	return nil
}

func checkTitle(b *Browser, e *WBExpectation) error {
	text, err := b.fullSnapshot()
	if err != nil {
		return fmt.Errorf("full snapshot: %w", err)
	}

	if sub, ok := e.Values["contains"]; ok {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(sub)) {
			return fmt.Errorf("page text does not contain %q", sub)
		}
	}

	return nil
}

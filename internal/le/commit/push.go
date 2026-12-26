// Design: docs/contributing/committing.md -- the push route over the derived push debt
// Related: owed.go -- the derivation every answer here reads
// Related: script.go -- the commit script whose marker and header the push-only script shares
package commit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/le/human"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	pushrecord "github.com/ze-software/ze/internal/le/push/record"
)

// pushTag is the tag a push-only script's name carries in place of a commit
// tag: the script prepares no commit, so no message file holds the tag.
const pushTag = "push"

// debtStatusCommand is the re-check the push-only script runs against P.
const debtStatusCommand = "./le commit " + keywordDebtStatus + " commit "

// pushPrepared is what `./le commit push` answers: the script it wrote and
// the commit the script pushes.
type pushPrepared struct {
	Script     string `json:"script"`
	Target     string `json:"target"`
	Remote     string `json:"remote"`
	Branch     string `json:"branch"`
	Applicable bool   `json:"applicable"`
	// Lint is the lint of the lines the published range adds. It refuses
	// nothing (pushLint).
	Lint LintState `json:"lint"`
	// PushCheck is what the last `./le push check` found about the commit this
	// push publishes, read from its record. It refuses nothing (pushCheckLine).
	PushCheck string `json:"push-check"`
}

// preparePush derives what a push owes and, when the derivation admits it,
// writes the push-only script. The code is 2 for an authorisation the line
// gave that is refused, 1 for a refusal the derivation or a pending commit
// script names, and 3 for a push it cannot prepare at all because the
// checkout, its upstream, a file or git could not be read.
func preparePush(root, authorisation string) (pushPrepared, int, error) {
	var prepared pushPrepared
	reason, err := pushAuthorisation(authorisation)
	if err != nil {
		return prepared, 2, err
	}
	// Preparation records the owner's instruction; consuming its script later
	// remains noninteractive. Admission MUST precede commit-session writes.
	if err := requirePushTerminal(root, authorisation); err != nil {
		return prepared, 2, err
	}
	derived, err := deriveDebt(root, "")
	if err != nil {
		return prepared, 3, err
	}
	if err := derived.pushRefusal(); err != nil {
		return prepared, 1, err
	}
	prepared.Applicable = derived.Target != pushTargetNotApplicable
	prepared.Target = derived.TargetSHA
	if !prepared.Applicable {
		// Outside the Ze checkout nothing is derived, so the push publishes
		// HEAD as it stands now and the script carries no re-check (AC-23).
		prepared.Target, err = commitOf(root, "HEAD")
		if err != nil {
			return prepared, 3, fmt.Errorf("read the HEAD this push publishes: %w", err)
		}
	}
	prepared.Remote, prepared.Branch, err = upstreamOf(root)
	if err != nil {
		return prepared, 3, err
	}
	session, err := lepath.CommitSession(root, "")
	if err != nil {
		return prepared, 3, err
	}
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o750); err != nil {
		return prepared, 3, err
	}
	prepared.Script, err = pushScriptPath(root, session)
	if err != nil {
		return prepared, exitCodeOrCouldNotRun(err), err
	}
	text := renderPushScript(root, session, reason, &prepared)
	full := filepath.Join(root, filepath.FromSlash(prepared.Script))
	if err := os.WriteFile(full, []byte(text), 0o750); err != nil { //nolint:gosec // the prepared push script is executed, so it needs the owner execute bit
		if info, statErr := os.Stat(full); statErr == nil && info.Size() == 0 {
			_ = os.Remove(full)
		}
		return prepared, 3, err
	}
	if err := os.Chmod(full, 0o750); err != nil { //nolint:gosec // the prepared push script is executed, so it needs the owner execute bit
		return prepared, 3, err
	}
	// Last, once the push is prepared: the lint refuses nothing, so a push
	// any step above refuses pays for none.
	prepared.Lint = pushLint(root, &prepared)
	prepared.PushCheck = pushCheckLine(root, &prepared)
	return prepared, 0, nil
}

// pushCheckLine answers what the last push check found about P: CLEAN or RED
// when its record judged P, NOT RUN with the command when it judged another
// commit or none. Like the lint it refuses nothing: the gates it ran are CI's,
// and a red is fixed before the script runs. Outside the Ze checkout no push
// check runs, so it says so.
func pushCheckLine(root string, prepared *pushPrepared) string {
	if !prepared.Applicable {
		return "NOT-APPLICABLE (" + notCheckoutDetail + ")"
	}
	return pushrecord.Line(root, prepared.Target)
}

// pushLint lints the lines the range the push publishes adds, from where P
// leaves the upstream to P, in an export of P. Like the create report it
// refuses nothing (ai/META-DECISIONS.md, "Ze is pre-release"): a finding is
// printed so it is fixed before CI meets it.
func pushLint(root string, prepared *pushPrepared) LintState {
	if !prepared.Applicable {
		return LintState{State: lintNotApplicable, Detail: notCheckoutDetail}
	}
	base, err := gitOutput(root, "merge-base", "@{u}", prepared.Target)
	if err != nil {
		return LintState{State: lintNotJudged,
			Detail: "where the published range leaves the upstream could not be read: " + lintLine(err.Error())}
	}
	return lintChange(context.Background(), root, strings.TrimSpace(base), prepared.Target, "", pushLintBound, "push-lint")
}

// requirePushTerminal is shared by root admission and the direct script writer.
// Both MUST call it before any session or startup writer runs.
func requirePushTerminal(root, authorisation string) error {
	return human.RequireAuthorization(root, "", "commit push", []string{authorisation})
}

// upstreamOf answers the remote and the remote branch ref HEAD's branch
// tracks. A detached HEAD and a branch with no upstream are refusals that
// name the fix, never a guess at a remote.
func upstreamOf(root string) (string, string, error) {
	branch, err := gitOutput(root, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", "", fmt.Errorf("push refused: HEAD is not on a branch (%w); check out the branch to push", err)
	}
	branch = strings.TrimSpace(branch)
	tracked, err := gitOutput(root, "for-each-ref", "--format=%(upstream:remotename)%00%(upstream:remoteref)", branch)
	if err != nil {
		return "", "", fmt.Errorf("push refused: read the upstream of %s: %w", branch, err)
	}
	remote, ref, _ := strings.Cut(strings.TrimSpace(tracked), "\x00")
	if remote == "" {
		return "", "", errors.New("push refused: " + branch + " has no upstream; name one with: git branch --set-upstream-to=origin/<branch>")
	}
	if ref == "" {
		return "", "", errors.New("push refused: " + branch + " has no upstream branch; name one with: git branch --set-upstream-to=origin/<branch>")
	}
	return remote, ref, nil
}

// pushScriptPath answers where this session's push-only script goes. A
// push-only script already there is prepared again in place, because P is
// chosen again. A commit script with a block not yet run refuses the push:
// its commit is not published, and the session would read the push as
// carrying it. A commit script whose every block ran is spent.
func pushScriptPath(root, session string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(root, "tmp", "commit-"+session+"-*.sh"))
	if err != nil {
		return "", err
	}
	slices.Sort(matches)
	reuse := ""
	for _, match := range matches {
		content, err := os.ReadFile(match) //nolint:gosec // the path is this session's commit artifact under the checkout root
		if err != nil {
			return "", err
		}
		text := string(content)
		if !strings.Contains(text, scriptMarker) {
			continue
		}
		relative, err := filepath.Rel(root, match)
		if err != nil {
			return "", err
		}
		relative = filepath.ToSlash(relative)
		if pushOnly(text) {
			if reuse == "" {
				reuse = relative
			}
			continue
		}
		if pending := pendingBlocks(root, text); len(pending) != 0 {
			return "", foundProblem(fmt.Errorf("push refused: %s holds commit block(s) %s not yet run, and an unrun commit is "+
				"not published; run it with: bash %s, then %s",
				relative, strings.Join(pending, ", "), relative, pushCommand))
		}
	}
	if reuse != "" {
		return reuse, nil
	}
	return allocateScript(root, session, pushTag)
}

// pushOnly answers whether a generated script is a push-only script: it
// carries the push marker and no commit block.
func pushOnly(text string) bool {
	if !strings.Contains(text, "\n"+pushMarker) {
		return false
	}
	return !strings.Contains(text, "\n"+blockMarker)
}

// pendingBlocks answers the tags of a commit script's blocks that have not
// run. A block deletes its message file once its commit lands (renderBlock),
// so a block whose message file still exists has not published.
func pendingBlocks(root, text string) []string {
	var pending []string
	tag := ""
	for line := range strings.SplitSeq(text, "\n") {
		if value, ok := strings.CutPrefix(line, blockMarker+" tag="); ok {
			tag, _, _ = strings.Cut(value, " ")
			continue
		}
		value, ok := strings.CutPrefix(line, "_ze_message=")
		if !ok {
			continue
		}
		words := parseShellWords(value)
		if len(words) != 1 {
			pending = append(pending, tag)
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(words[0]))); err == nil {
			pending = append(pending, tag)
		}
	}
	return pending
}

// renderPushScript writes the push-only script: no commit block, the
// re-derivation against P in the Ze checkout, then the push of P itself to
// the upstream branch. It never pushes the branch tip, so a commit that lands
// after preparation is not published (D-6).
func renderPushScript(root, session, reason string, prepared *pushPrepared) string {
	var page textbuf.Buffer
	page.Str(scriptHeader(root, prepared.Script, session))
	page.Str(markerLine(pushMarker, reason)).Byte('\n')
	page.Str(commentLine("Push " + prepared.Target + " to " + prepared.Remote + " " + prepared.Branch +
		". This script makes no commit.")).Byte('\n')
	if prepared.Applicable {
		page.Str("# The derivation again, against the prepared commit: a moved upstream, a rebase\n")
		page.Str("# that took the commit off the branch or an open person act stops the push here.\n")
		page.Str("if ! ").Str(debtStatusCommand).Str(prepared.Target).Str("; then\n")
		page.Str("  echo ").Str(shellQuote("ERROR: the push of " + shortSHA(prepared.Target) +
			" is refused by the re-check above, and nothing was pushed. Clear what it names, then prepare the push again with ./le commit push.")).
			Str(" >&2\n  exit 1\nfi\n")
	}
	page.Str("git push ").Str(shellQuote(prepared.Remote)).Byte(' ').
		Str(shellQuote(prepared.Target + ":" + prepared.Branch)).Byte('\n')
	return page.String()
}

// Text prints the lint of the published range and the last push check's
// verdict first, so a finding or a red is read before the script is run, then
// the script path and what the push carries.
func (p *pushPrepared) Text() string {
	var text textbuf.Buffer
	if p.Lint.State != "" {
		text.Str("lint=").Str(p.Lint.label("this push")).Byte('\n')
	}
	if p.PushCheck != "" {
		text.Str("push-check=").Str(p.PushCheck).Byte('\n')
	}
	text.Str("script=").Str(p.Script).Str("\npush=").Str(p.Target).Str(" -> ").Str(p.Remote).
		Byte(' ').Str(p.Branch).Byte('\n')
	if !p.Applicable {
		text.Str("verify=NOT-APPLICABLE (").Str(notCheckoutDetail).Str(")\n")
	}
	return text.String()
}

// debtStatus is the answer of `./le commit debt-status [commit <rev>]`.
type debtStatus struct {
	Applicable bool     `json:"applicable"`
	Owed       bool     `json:"owed"`
	Target     string   `json:"target,omitempty"`
	Items      []string `json:"items,omitempty"`
	Refusals   []string `json:"refusals,omitempty"`
}

// answerDebtStatus derives the debt for HEAD's choice of P, or for candidate,
// and answers the exit code: 0 nothing owed, 1 something owed, 3 cannot
// answer (the checkout, its upstream or git could not be read). Whether
// anything is owed is derivedDebt.owed, the one rule the
// create report and the session-start warning read too.
func answerDebtStatus(root, candidate string) (debtStatus, int, error) {
	derived, err := deriveDebt(root, candidate)
	if err != nil {
		return debtStatus{}, 3, err
	}
	status := debtStatus{
		Applicable: derived.Target != pushTargetNotApplicable,
		Target:     derived.TargetSHA, Refusals: derived.Refusals,
	}
	for _, item := range derived.Items {
		status.Items = append(status.Items, item.describe())
	}
	status.Owed = derived.owed()
	if status.Owed {
		return status, 1, nil
	}
	return status, 0, nil
}

// Text names the answer on its first line, then every reason it is owed.
func (s *debtStatus) Text() string {
	if !s.Applicable {
		return "push debt: not applicable (" + notCheckoutDetail + ")\n"
	}
	if !s.Owed {
		return "push debt: nothing owed; push target " + shortSHA(s.Target) + "\n"
	}
	var text textbuf.Buffer
	text.Str("push debt: owed\n  push target: ").Str(orNone(shortSHA(s.Target))).Byte('\n')
	for _, refusal := range s.Refusals {
		text.Str("  refused: ").Str(refusal).Byte('\n')
	}
	for _, item := range s.Items {
		text.Str("  ").Str(item).Byte('\n')
	}
	return text.String()
}

func orNone(value string) string {
	if value == "" {
		return "none"
	}
	return value
}

// debtWarningItemsMax bounds the items the session-start warning lists, so
// the hook's message stays one screen however much is owed.
const debtWarningItemsMax = 5

// DebtWarning answers the session-start warning over the derived debt: one
// line and at most five items under it (the reasons the push is refused, then
// the open person acts), or "" exactly when nothing is owed (derivedDebt.owed). An error is "cannot answer", and the caller MUST
// NOT read it as nothing owed.
func DebtWarning(root string) (string, error) {
	derived, err := deriveDebt(root, "")
	if err != nil {
		return "", err
	}
	if !derived.owed() {
		return "", nil
	}
	var text textbuf.Buffer
	text.Str("push debt: ").Str(derived.headline()).Str("; ").Str(pushCommand).Str(" refuses until they clear\n")
	lines := make([]string, 0, len(derived.Refusals)+len(derived.Items))
	lines = append(lines, derived.Refusals...)
	for _, item := range derived.Items {
		lines = append(lines, item.describe())
	}
	for index, line := range lines {
		if index == debtWarningItemsMax {
			text.Str("  ... and ").Str(strconv.Itoa(len(lines) - index)).Str(" more: ./le commit ").Str(keywordDebtStatus).Byte('\n')
			break
		}
		text.Str("  ").Str(line).Byte('\n')
	}
	return text.String(), nil
}

// debtReport is the create report's `debt=` value, one line: what is owed and
// why, from the same headline and the same owed predicate as the session-start
// warning. A derivation that cannot answer says so, and never reads as zero
// owed.
func debtReport(root string) string {
	derived, err := deriveDebt(root, "")
	if err != nil {
		return "cannot answer: " + commentSafe(err.Error())
	}
	if !derived.owed() {
		return "nothing owed"
	}
	report := derived.headline()
	if len(derived.Refusals) != 0 {
		report += "; " + strings.Join(derived.Refusals, "; ")
	}
	return commentSafe(report)
}

// headline counts what a derivation that owes something owes: the refusals,
// then the open person acts. A derivation with neither has no admissible push
// target, and says so rather than a count of zero.
func (d *derivedDebt) headline() string {
	parts := make([]string, 0, 2)
	if len(d.Refusals) != 0 {
		parts = append(parts, strconv.Itoa(len(d.Refusals))+" refusal(s)")
	}
	if len(d.Items) != 0 {
		parts = append(parts, strconv.Itoa(len(d.Items))+" person act(s) owed")
	}
	if len(parts) == 0 {
		return "no admissible push target"
	}
	return strings.Join(parts, ", ")
}

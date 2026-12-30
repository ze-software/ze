// Design: docs/architecture/web-interface.md -- Commit, discard, and pending-change handlers
// Overview: handler_config.go -- Config tree view handlers
// Related: sse.go -- SSE broker for live config change notifications

package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/aaa/httpsession"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// HandleConfigChanges returns a GET handler for /config/changes that returns
// the commit bar HTML reflecting current pending change count.
//
// It takes the authorizer because refreshCommitBar (assets/cli.js) calls this
// route on every page load and swaps the answer over #commit-bar. Without the
// gate a read-only session was handed the commit and discard buttons its page
// had withheld, one fetch after the page rendered.
//
// It opens the user's editor before counting. ChangeCount reads a cached
// editor only, so a page held open across a daemon restart or an idle eviction
// was answered an empty bar while the account's stored changes were pending.
// An editor that cannot open is refused, never counted as zero.
func HandleConfigChanges(mgr *EditorManager, renderer *Renderer, authorizer aaa.Authorizer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		if _, err := mgr.GetOrCreate(username); err != nil {
			http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
			return
		}

		count := mgr.ChangeCount(username)
		html := renderer.renderComponent("oob_save_ok", oobSaveOK(saveOK(r, authorizer, count)))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, writeErr := w.Write([]byte(html)); writeErr != nil {
			return
		}
	}
}

// handleConfigCommit returns a handler for /config/commit/.
// GET: shows the commit page with a diff of pending changes.
// POST: applies the user's pending changes via mgr.Commit.
//
// On successful commit redirects to /config/edit/ (config root); the
// production path with SSE broadcast and audit is
// HandleConfigCommitWithAuthorizerAndAudit below.
// On conflict, re-renders the commit page with conflict errors.
// HTMX requests receive HX-Redirect instead of an HTTP redirect.
func handleConfigCommit(mgr *EditorManager, renderer *Renderer) http.HandlerFunc {
	return handleConfigCommitWithAuthorizer(mgr, renderer, nil, nil)
}

// handleConfigCommitWithAuthorizer returns a handler for /config/commit/ that
// enforces profile-based RBAC on POST before committing the user's draft.
func handleConfigCommitWithAuthorizer(mgr *EditorManager, renderer *Renderer, broker *EventBroker, authorizer aaa.Authorizer) http.HandlerFunc {
	return HandleConfigCommitWithAuthorizerAndAudit(mgr, renderer, broker, authorizer, nil)
}

// HandleConfigCommitWithAuthorizerAndAudit returns a handler for /config/commit/
// that enforces profile-based RBAC and records successful commits.
func HandleConfigCommitWithAuthorizerAndAudit(mgr *EditorManager, renderer *Renderer, broker *EventBroker, authorizer aaa.Authorizer, recorder audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		if r.Method == http.MethodGet {
			handleCommitGet(w, mgr, renderer, username)
			return
		}

		if r.Method == http.MethodPost {
			if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigCommit) {
				return
			}
			handleCommitPost(w, r, mgr, renderer, username, broker, authorizer, recorder)
			return
		}

		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleCommitGet renders the commit page showing a diff of pending changes.
func handleCommitGet(w http.ResponseWriter, mgr *EditorManager, renderer *Renderer, username string) {
	diff, err := mgr.Diff(username)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	layoutData := LayoutData{
		Title:    "Commit Changes",
		ActiveUI: uiModeTokenFinder,
	}

	if diff != "" {
		layoutData.NotificationHTML = renderer.renderComponent("notification_pre", notificationPre(diff))
	}

	if err := renderer.RenderLayout(w, layoutData); err != nil {
		http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
	}
}

// commitModalData is the payload for the diff_modal_open fragment. It carries
// the pending diff, a merge-conflict report, or a commit error so each is shown
// inside the open review modal rather than dropped.
type commitModalData struct {
	Diff        string
	ChangeCount int
	// OffersCommit is true when the window shows pending changes for the
	// operator to commit. It is false when the window reports a commit that
	// failed, met a conflict or had nothing to commit. ChangeCount cannot tell
	// the two apart, because a failed commit keeps its changes pending.
	OffersCommit bool
}

// handleCommitPost runs `commit now` for the "Review & Commit" button through
// EditorManager.runCommit, the path the web terminal and the SSH editor take,
// so the daemon's confirmed-commit window and the commit validation apply to
// it (AC-18, AC-29). A refused commit, a conflict or nothing to commit
// re-renders the open modal with the reason; a commit that applied closes it
// and broadcasts a config-change SSE event. Its applied warnings are shown
// beside the success without keeping the review modal open for another commit.
//
// It takes the authorizer to answer the commit bar it writes back. The caller
// has already authorized this request for the same command canEdit reads, so
// the read-only branch cannot fire here today. Reading the gate rather than
// assuming it keeps the answer correct if those two commands ever differ.
func handleCommitPost(w http.ResponseWriter, r *http.Request, mgr *EditorManager, renderer *Renderer, username string, broker *EventBroker, authorizer aaa.Authorizer, recorder audit.Recorder) {
	detail, err := mgr.auditDiff(username)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// The modal holds no editor position, so a refusal's fixes are the root form.
	// Always pass the current committing request's socket peer address, never a
	// forwarded header or the address that opened the editor session.
	answer, err := mgr.runCommitFrom(username, contract.CommitRequest{Action: contract.CommitNow}, nil, r.RemoteAddr, sourceaccess.HTTPLocalAddr(r.Context()), sourceaccess.HTTPNetworkInstance(r.Context()))
	if err != nil {
		writeCommitFailure(w, r, mgr, renderer, username, err.Error())
		return
	}
	if answer.refusal != "" {
		writeCommitFailure(w, r, mgr, renderer, username, answer.refusal)
		return
	}

	if len(answer.conflicts) > 0 {
		// One renderer for every web surface, so the Commit button prints
		// each conflict's fix line as the terminal and the CLI bar do.
		msg := cli.ConflictsText(modalConflictsHeading, answer.conflicts)

		if r.Header.Get("HX-Request") == htmxRequestTrue {
			writeCommitModal(w, renderer, msg, mgr.ChangeCount(username))
			return
		}

		layoutData := LayoutData{
			Title:            "Commit Conflicts",
			NotificationHTML: renderer.renderComponent("notification_pre", notificationPre(msg)),
			ActiveUI:         uiModeTokenFinder,
		}

		if err := renderer.RenderLayout(w, layoutData); err != nil {
			http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
		}

		return
	}

	if !answer.applied {
		// Nothing pending: the modal says so and nothing is broadcast.
		if r.Header.Get("HX-Request") == htmxRequestTrue {
			writeCommitModal(w, renderer, answer.message, mgr.ChangeCount(username))
			return
		}
		htmxRedirect(w, r, "/")
		return
	}

	recordWebAudit(recorder, r, username, audit.ActionConfigCommit, detail)
	BroadcastConfigChange(broker, username, "committed")

	// Close the review modal and clear its commit bar. An advisory stays in
	// the existing notification bar, so feedback cannot invite a second apply.
	if r.Header.Get("HX-Request") == htmxRequestTrue {
		modal, renderErr := renderer.RenderDiffModal()
		if renderErr != nil {
			http.Error(w, "render error", http.StatusInternalServerError)

			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		bar := renderer.renderComponent("oob_save_ok", oobSaveOK(saveOK(r, authorizer, 0)))
		if _, writeErr := w.Write([]byte(modal)); writeErr != nil {
			return
		}
		if _, writeErr := w.Write([]byte(bar)); writeErr != nil {
			return
		}
		if answer.hasWarnings {
			writeCLINotification(w, renderer, answer.message, "info")
		}
		return
	}

	if answer.hasWarnings {
		// A redirect would discard the advisory body. Keep this successful
		// answer in the page content, outside the bar that later SSE updates.
		layoutData := LayoutData{
			Title:    "Commit Applied",
			Content:  renderer.renderComponent("notification_pre", notificationPre(answer.message)),
			ActiveUI: uiModeTokenFinder,
		}
		if err := renderer.RenderLayout(w, layoutData); err != nil {
			displayFailure := opererr.Wrap(err,
				"The commit applied, but its result page could not be displayed.",
				"The configuration has already changed, so check it before repeating the commit.",
				"Open "+mountedAddress(r, showPathPrefix))
			http.Error(w, displayFailure.Error(), http.StatusInternalServerError)
		}
		return
	}

	htmxRedirect(w, r, "/")
}

// writeCommitFailure answers a commit that failed or was refused. htmx drops
// non-2xx bodies, so a bare http.Error leaves the modal open with no feedback
// (F3): an HX request gets the open modal with the failure text, and any other
// client a 500 with the message.
func writeCommitFailure(w http.ResponseWriter, r *http.Request, mgr *EditorManager, renderer *Renderer, username, failure string) {
	var tb textbuf.Buffer
	if r.Header.Get("HX-Request") == htmxRequestTrue {
		writeCommitModal(w, renderer, tb.Str("Commit failed:\n").Str(failure).String(), mgr.ChangeCount(username))
		return
	}
	http.Error(w, tb.Str("commit: ").Str(failure).String(), http.StatusInternalServerError)
}

// writeCommitModal re-renders the open review modal with text, which says why
// the commit did not apply.
func writeCommitModal(w http.ResponseWriter, renderer *Renderer, text string, changes int) {
	modal, renderErr := renderer.draw(diffModalOpen(commitModalData{Diff: text, ChangeCount: changes}))
	if renderErr != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, writeErr := w.Write([]byte(modal)); writeErr != nil {
		return
	}
}

// handleConfigDiscard returns a POST handler for /config/discard/.
// It discards the user's pending changes and redirects to /config/edit/.
func handleConfigDiscard(mgr *EditorManager) http.HandlerFunc {
	return handleConfigDiscardWithAuthorizer(mgr, nil)
}

// handleConfigDiscardWithAuthorizer returns a POST handler for /config/discard/
// that enforces profile-based RBAC before discarding the user's draft.
func handleConfigDiscardWithAuthorizer(mgr *EditorManager, authorizer aaa.Authorizer) http.HandlerFunc {
	return HandleConfigDiscardWithAuthorizerAndAudit(mgr, authorizer, nil)
}

// HandleConfigDiscardWithAuthorizerAndAudit returns a POST handler for
// /config/discard/ that enforces profile-based RBAC and records successful discards.
func HandleConfigDiscardWithAuthorizerAndAudit(mgr *EditorManager, authorizer aaa.Authorizer, recorder audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !authorizeWebConfigMutation(w, r, authorizer, username, webCommandConfigDiscard) {
			return
		}

		if _, err := mgr.GetOrCreate(username); err != nil {
			var refusal *opererr.Error
			if existing, ok := errors.AsType[*opererr.Error](err); ok {
				refusal = existing
			} else {
				refusal = opererr.Wrap(err, "Cannot open your saved changes.", "Discard has not run, so your pending changes have been kept.", "Reload this page and press Discard again; if it still fails, ask an administrator to check the configuration store")
			}
			http.Error(w, refusal.Error(), http.StatusInternalServerError)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if err := r.ParseForm(); err != nil {
			http.Error(w, opererr.New("The discard form cannot be read.", "Nothing was discarded, because the submitted form is malformed or too large.", "Reload this page and press Discard again").Error(), http.StatusBadRequest)
			return
		}
		confirmed, err := submittedForce(r)
		if err != nil {
			http.Error(w, opererr.New("The confirmation of the discard is invalid.", "Nothing was discarded, because the form does not say whether you confirm it.", "Reload this page and press Discard again").Error(), http.StatusBadRequest)
			return
		}
		detail, err := mgr.discardDiff(username)
		if err != nil {
			http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
			return
		}
		outcome, err := mgr.DiscardPending(username, contract.DiscardRequest{Force: confirmed})
		if question, asked := errors.AsType[*contract.DiscardQuestion](err); asked {
			writeDiscardQuestion(w, r, question)
			return
		}
		if err != nil {
			http.Error(w, fmt.Sprintf("discard: %v", err), http.StatusInternalServerError)
			return
		}
		recordWebAudit(recorder, r, username, audit.ActionConfigDiscard, cli.WithDiscardAudit(detail, outcome.Taken))

		// Navigate back one level from where the user was.
		target := parentFromCurrentURL(r)
		if outcome.Warning != "" {
			writeDiscardWarning(w, r, outcome.Warning, target)
			return
		}
		htmxRedirect(w, r, target)
	}
}

// webForceField is the form field that confirms what Ze stopped.
const webForceField = "force"

// submittedForce answers whether the form of r confirms its action. An absent
// field confirms nothing. The caller MUST refuse the action on an error.
func submittedForce(r *http.Request) (bool, error) {
	selected := r.PostFormValue(webForceField)
	if selected == "" {
		return false, nil
	}
	return strconv.ParseBool(selected)
}

// discardQuestionFix is the fix of a question in the review overlay, whose form
// confirms the discard, so no command has to be typed.
const discardQuestionFix = "Tick the box below and press Discard, or press Cancel to keep everything"

// discardQuestionData is the payload of the question a discard was stopped
// with. Text comes from discardQuestionText. Action is empty for the Discard
// button; else Action, Path and Session are the form of the graphical action.
type discardQuestionData struct {
	Text                  string
	Action, Path, Session string
}

// discardWarningData is the payload of a discard that happened and could not
// finish everything. Target is the page to open next, without the prefix of the
// mount.
type discardWarningData struct {
	Warning, Target string
}

// discardQuestionText is the text of question for the review overlay.
func discardQuestionText(question *contract.DiscardQuestion) string {
	return question.Refusal(discardQuestionFix).Error()
}

// writeDiscardQuestion answers the Discard button with question in the review
// overlay. Nothing was discarded, so the caller MUST NOT write an audit row. A
// client without htmx gets the text, with the command to type.
func writeDiscardQuestion(w http.ResponseWriter, r *http.Request, question *contract.DiscardQuestion) {
	if r.Header.Get("HX-Request") != htmxRequestTrue {
		refusal := question.Refusal("") // It names the command to type.
		http.Error(w, refusal.Error(), http.StatusConflict)
		return
	}
	writeDiscardOverlay(r.Context(), w, discardQuestion(discardQuestionData{Text: discardQuestionText(question)}))
}

// writeDiscardWarning answers the Discard button after a discard that happened
// with a warning, which the usual redirect would lose.
func writeDiscardWarning(w http.ResponseWriter, r *http.Request, warning, target string) {
	if r.Header.Get("HX-Request") != htmxRequestTrue {
		var tb textbuf.Buffer
		writePlainText(w, tb.Str("changes discarded\nwarning: ").Str(warning).Byte('\n').String())
		return
	}
	writeDiscardOverlay(r.Context(), w, discardWarning(discardWarningData{Warning: warning, Target: target}))
}

func writePlainText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if _, err := w.Write([]byte(text)); err != nil {
		return
	}
}

// writeDiscardOverlay puts overlay in the place of the review overlay, whatever
// the target of the form that asked. The status is 200: a question is an answer,
// and htmx shows a failure as a toast. ctx MUST hold the mount of the page.
func writeDiscardOverlay(ctx context.Context, w http.ResponseWriter, overlay templ.Component) {
	var page bytes.Buffer
	if err := overlay.Render(ctx, &page); err != nil {
		var why textbuf.Buffer
		http.Error(w, opererr.New("The answer to your discard could not be displayed.",
			why.Str("Ze failed to draw it: ").Err(err).String(),
			"Reload this page to see what is still pending").Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Retarget", "#diff-modal")
	w.Header().Set("HX-Reswap", "outerHTML")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := page.WriteTo(w); err != nil {
		return
	}
}

// auditDetail answers the detail of an audit entry about the change r made. On
// the mount of another configuration file it starts with the name of that file,
// because no other field of an entry says which configuration changed.
func auditDetail(r *http.Request, detail string) string {
	mount, mounted := editorMountFrom(r.Context())
	if !mounted {
		return detail
	}
	if mount.file == "" {
		return detail
	}
	var named textbuf.Buffer
	return named.Str("configuration file ").Str(mount.file).Byte('\n').Str(detail).String()
}

func recordWebAudit(recorder audit.Recorder, r *http.Request, username, action, detail string) {
	if recorder == nil {
		return
	}
	if err := recorder.Record(audit.Entry{
		Actor:      username,
		RemoteAddr: r.RemoteAddr,
		Surface:    audit.Web,
		Action:     action,
		Detail:     auditDetail(r, detail),
		Outcome:    audit.OutcomeSuccess,
	}); err != nil {
		serverLogger.Warn("audit record failed", "code", "doctor-audit-record-failed", "action", action, "user", username, "error", err)
	}
}

// parentFromCurrentURL extracts the parent path from the HTMX HX-Current-URL
// header (or Referer). Used by handlers like discard that have no path in their
// own URL but need to navigate back one level from where the user was.
// Falls back to /config/edit/ if no usable URL is available.
//
// Both headers are supplied by the client, so the result is a redirect target
// only when it stays on this origin. A scheme-relative value ("//host/a/b")
// survives every step below unchanged, and a full URL with no path ("https://host")
// survives the scheme strip; both are rejected by isSameOriginPath rather than
// returned. Anything rejected falls back to configEditPath.
//
// On a mount with a prefix, that mount must also serve the page and its parent,
// and the answer has no prefix (EditorMount.parentPage).
func parentFromCurrentURL(r *http.Request) string {
	current := r.Header.Get("HX-Current-URL")
	if current == "" {
		current = r.Referer()
	}
	if mount, prefixed := prefixedMountFrom(r); prefixed {
		return mount.parentPage(httpsession.PathFromCurrentURL(current))
	}
	if current == "" {
		return configEditPath
	}

	// Strip scheme+host and fragment if present (HX-Current-URL is a full URL).
	current = httpsession.PathFromCurrentURL(current)

	// Strip trailing slash, then remove the last segment.
	current = strings.TrimSuffix(current, "/")
	if last := strings.LastIndex(current, "/"); last > 0 {
		if parent := current[:last+1]; isSameOriginPath(parent) {
			return parent
		}
	}

	return configEditPath
}

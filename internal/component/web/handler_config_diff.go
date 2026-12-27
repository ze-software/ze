// Design: docs/architecture/web-components.md -- the review modal of the pending changes
// Related: handler_config_commit.go -- the commit the modal leads to
// Related: editor_routes.go -- the rows that serve these handlers

package web

import (
	"net/http"

	"github.com/ze-software/ze/internal/core/opererr"
)

// handleConfigDiff answers the review modal, open, with the account's pending
// changes in it.
func handleConfigDiff(mgr *EditorManager, renderer *Renderer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, opererr.New("Sign in before reviewing pending changes.",
				"No authenticated browser session is available for this review.",
				"Open /login and sign in, then review the changes again").Error(), http.StatusUnauthorized)
			return
		}
		diff, err := mgr.Diff(username)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		count := mgr.ChangeCount(username)
		html, renderErr := renderer.RenderDiffModalOpen(diff, count)
		if renderErr != nil {
			writeDiffModalError(w, renderErr)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, writeErr := w.Write([]byte(html)); writeErr != nil {
			return
		}
	}
}

// handleConfigDiffClose answers the review modal closed and empty.
func handleConfigDiffClose(renderer *Renderer) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		html, renderErr := renderer.RenderDiffModal()
		if renderErr != nil {
			writeDiffModalError(w, renderErr)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, writeErr := w.Write([]byte(html)); writeErr != nil {
			return
		}
	}
}

// writeDiffModalError answers a review modal that could not be drawn. The
// template takes data the server built, so the cause is a defect of Ze and
// nothing the operator typed.
func writeDiffModalError(w http.ResponseWriter, cause error) {
	http.Error(w, opererr.New("The review window could not be drawn. Your pending changes are kept.",
		"Ze failed to render it: "+cause.Error(),
		"run ze request support archive and send it with this message to the Ze project").Error(), http.StatusInternalServerError)
}

// Design: docs/architecture/web-interface.md -- Per-User Editor: a newly opened editor resumes the account's web intent
// Related: ui_fixture_web_session.go -- the browser session helpers
// Related: register_web_session_fixtures.go -- registers both halves

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// What the resume fixtures stage: one saved and one unsaved browser change,
// so the restart has both kinds of intent to resume.
const (
	webResumeRouterID   = "10.0.0.66"
	webResumeHost       = "resumed-host"
	webResumeChanges    = 2
	webResumeSaveAction = "save"
)

// webResumeSession opens what both halves of the resume story use. The story
// is two fixtures, which a .ci runs around a daemon restart: webResumeStage
// before it, webResumeCommit against the daemon started next on the same
// store. Both take <ssh-port> <config> <web-url> and log the SSH account in
// through the browser login form.
func webResumeSession(ctx context.Context, args []string) ([]string, *webRecoveryClient, string, error) {
	if len(args) != 3 {
		return nil, nil, "", errors.New("usage: web-resume-after-restart-<stage|resume> <ssh-port> <config> <web-url>")
	}
	env, err := sessionEditorClientEnv(ctx, args[0], valueTestUser)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := newWebRecoveryClient(ctx, args[2])
	if err != nil {
		return nil, nil, "", err
	}
	token, err := webSessionLogin(client, valueTestUser)
	if err != nil {
		return nil, nil, "", err
	}
	return env, client, token, nil
}

// webResumeStage makes a saved and an unsaved browser change, checks the page
// counts both and the running configuration holds neither, and stops the
// daemon with `ze signal stop`.
func webResumeStage(ctx context.Context, args []string) error {
	env, client, token, err := webResumeSession(ctx, args)
	if err != nil {
		return err
	}
	if err := webSessionSet(client, token, "bgp", "router-id", webResumeRouterID); err != nil {
		return err
	}
	response := webSessionAction(client, token, webResumeSaveAction)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("save draft: HTTP %s: %s", webRecoveryStatusText(response.status), response.body)
	}
	if err := webSessionSet(client, token, "system", "host", webResumeHost); err != nil {
		return err
	}
	if err := webSessionPageCount(client, token, webResumeChanges); err != nil {
		return fmt.Errorf("before the restart: %w", err)
	}
	if err := webDiscardReviewCount(client, token, webResumeChanges); err != nil {
		return fmt.Errorf("before the restart: %w", err)
	}
	if err := webSessionRunningIs(ctx, env, nil, []string{webResumeRouterID, webResumeHost}); err != nil {
		return fmt.Errorf("staging committed something: %w", err)
	}
	return webSessionStopDaemon(ctx, env)
}

// webResumeCommit logs in to the restarted daemon, checks the review holds the
// same count before any page opened the editor, the page shows the same count
// and the review the same values, commits, and checks the running
// configuration now holds both changes.
func webResumeCommit(ctx context.Context, args []string) error {
	env, client, token, err := webResumeSession(ctx, args)
	if err != nil {
		return err
	}
	if err := webSessionRunningIs(ctx, env, nil, []string{webResumeRouterID, webResumeHost}); err != nil {
		return fmt.Errorf("the restart committed the pending changes: %w", err)
	}
	// The review comes first, before any page opened the editor: a page held
	// open across the restart reviews with no editor cached in the new daemon.
	if err := webDiscardReviewCount(client, token, webResumeChanges); err != nil {
		return fmt.Errorf("after the restart, before a page opened the editor: %w", err)
	}
	if err := webSessionPageCount(client, token, webResumeChanges); err != nil {
		return fmt.Errorf("after the restart: %w", err)
	}
	if err := webSessionReviewHolds(client, token, webResumeRouterID, webResumeHost); err != nil {
		return fmt.Errorf("after the restart: %w", err)
	}
	response := client.commit(token)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("commit the resumed changes: HTTP %s: %s", webRecoveryStatusText(response.status), response.body)
	}
	if strings.Contains(response.body, "Commit failed") {
		return fmt.Errorf("commit the resumed changes was refused: %s", response.body)
	}
	if err := webSessionRunningIs(ctx, env, []string{webResumeRouterID, webResumeHost}, nil); err != nil {
		return fmt.Errorf("the resumed commit: %w", err)
	}
	return webDiscardReviewCount(client, token, 0)
}

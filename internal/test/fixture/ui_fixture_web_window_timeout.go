// Design: docs/guide/config-editor.md -- Commit Confirmed: a web user's window, as every surface sees it
// Related: ui_fixture_web_session.go -- the browser session and its /events stream
// Related: plugin_fixture_session_editor.go -- the SSH session editor beside it
// Related: register_web_session_fixtures.go -- registers the driver

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// What the web window fixture writes and expects. The lines are the ones
// docs/guide/config-editor.md, "Commit Confirmed", promises the owner and the
// other users. webWindowAction is the action the "Apply with automatic
// rollback" form posts (component_graphical_actions.templ).
const (
	webWindowUser       = "alice"
	webWindowRouterID   = "10.0.0.77"
	webWindowBaseline   = "10.0.0.250"
	webWindowAction     = "confirmed"
	webWindowSeconds    = "30"
	webWindowCountdown  = "Confirm within"
	webWindowTimedOut   = "Timeout: configuration automatically rolled back"
	webWindowOtherUsers = "A confirmed commit by " + webWindowUser + " is pending"
)

// webConfirmedCommitTimeout lets a web user's confirmed commit time out and
// checks it on every surface that reports it: the web user's live-update
// stream (the notification bar's content) shows the countdown and then the
// timeout, an SSH user of another account sees the web user's window
// pending while it is open, and the daemon's running configuration holds the
// commit inside the window and the old value after it.
func webConfirmedCommitTimeout(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: web-confirmed-commit-timeout <ssh-port> <config> <web-url>")
	}
	env, err := sessionEditorClientEnv(ctx, args[0], valueTestUser)
	if err != nil {
		return err
	}
	client, err := newWebRecoveryClient(ctx, args[2])
	if err != nil {
		return err
	}
	token, err := webSessionLogin(client, webWindowUser)
	if err != nil {
		return err
	}
	// The stream is open before the commit, as a page the user holds is:
	// the notices go only to a user whose stream is connected.
	events, err := client.openEvents(token)
	if err != nil {
		return err
	}
	defer events.Close()

	if err := webSessionSet(client, token, "bgp", "router-id", webWindowRouterID); err != nil {
		return err
	}
	response := webSessionAction(client, token, webWindowAction, webRecoveryField{name: webSessionFieldSeconds, value: webWindowSeconds})
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("apply with automatic rollback: HTTP %s: %s", webRecoveryStatusText(response.status), response.body)
	}
	if !strings.Contains(response.body, "commit accept") {
		return fmt.Errorf("apply with automatic rollback did not open a window to accept: %s", response.body)
	}
	countdownAt, err := events.waitFor(ctx, webWindowCountdown)
	if err != nil {
		return fmt.Errorf("the web user's notification bar: %w", err)
	}
	if err := webSessionRunningIs(ctx, env, []string{webWindowRouterID}, nil); err != nil {
		return fmt.Errorf("inside the window: %w", err)
	}
	if err := sessionEditorRun(ctx, env, args[1], []sessionEditorStep{
		{verb: sessionEditorWait, text: webWindowOtherUsers},
	}); err != nil {
		return fmt.Errorf("the SSH user of another account while the web window is open: %w", err)
	}
	timedOutAt, err := events.waitFor(ctx, webWindowTimedOut)
	if err != nil {
		return fmt.Errorf("the web user's notification bar: %w", err)
	}
	if timedOutAt < countdownAt {
		return errors.New("the timeout reached the web user before the countdown did")
	}
	if err := webSessionRunningIs(ctx, env, []string{webWindowBaseline}, []string{webWindowRouterID}); err != nil {
		return fmt.Errorf("after the window timed out: %w", err)
	}
	return nil
}

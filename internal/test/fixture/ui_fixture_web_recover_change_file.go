// Design: docs/architecture/web-interface.md -- Per-User Editor: /config/recover on an unreadable change file
// Related: ui_fixture_web_session.go -- the browser session helpers
// Related: daemon_store.go -- openDaemonStore, the store the stopped daemon left
// Related: register_web_session_fixtures.go -- registers the three steps

package fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	editorcli "github.com/ze-software/ze/internal/component/cli"
)

// What the recovery fixtures stage and plant. webRecoverCorrupt is syntax the
// change-file parser refuses, the shape handler_config_recovery_test.go plants.
const (
	webRecoverOther        = "alice"
	webRecoverOtherRouter  = "10.0.0.71"
	webRecoverOwnHost      = "admin-pending"
	webRecoverBaselineID   = "10.0.0.250"
	webRecoverBaselineHost = "baseline-host"
	webRecoverCorrupt      = "set bgp { planted-unparseable-change"
	webRecoverPath         = "/config/recover"
)

// errWebRecoverUsage is the refusal of a step given other than
// <ssh-port> <config> <web-url>.
var errWebRecoverUsage = errors.New("usage: web-recover-change-file-<stage|recover> <ssh-port> <config> <web-url>")

// webRecoverStage gives two accounts pending browser changes, alice a
// router-id and admin a host, then stops the daemon with `ze signal stop`, so
// the next step can plant into the store the daemon no longer holds.
func webRecoverStage(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errWebRecoverUsage
	}
	env, err := sessionEditorClientEnv(ctx, args[0], valueTestUser)
	if err != nil {
		return err
	}
	client, err := newWebRecoveryClient(ctx, args[2])
	if err != nil {
		return err
	}
	for _, change := range []struct{ user, path, leaf, value string }{
		{webRecoverOther, namespaceBGP, "router-id", webRecoverOtherRouter},
		{valueTestUser, "system", "host", webRecoverOwnHost},
	} {
		token, err := webSessionLogin(client, change.user)
		if err != nil {
			return err
		}
		if err := webSessionSet(client, token, change.path, change.leaf, change.value); err != nil {
			return err
		}
		if err := webDiscardReviewCount(client, token, 1); err != nil {
			return fmt.Errorf("%s staged: %w", change.user, err)
		}
	}
	return webSessionStopDaemon(ctx, env)
}

// webRecoverPlant replaces admin's per-account change file with bytes its
// parser refuses, in the store of the stopped daemon: the change file is the
// one the editor reads (cli.ChangePath), not a path this fixture spells. It
// takes <config>.
func webRecoverPlant(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: web-recover-change-file-plant <config>")
	}
	configPath, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	store, err := openDaemonStore(os.Environ(), ".")
	if err != nil {
		return fmt.Errorf("open the stopped daemon's store: %w", err)
	}
	writeErr := store.WriteFile(editorcli.ChangePath(configPath, valueTestUser), []byte(webRecoverCorrupt), 0o600)
	if err := errors.Join(writeErr, store.Close()); err != nil {
		return fmt.Errorf("plant the unreadable change file: %w", err)
	}
	return nil
}

// webRecoverRecover runs against the daemon started on the planted store. The
// other account's pending change is reviewed before the recovery; the planted
// account's editor refuses to open and names the recovery; the recovery form
// asks to confirm exactly the planted bytes; confirming it opens the
// account's editor page with nothing pending, keeps the other account's
// pending change, and leaves the running configuration as it was.
func webRecoverRecover(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errWebRecoverUsage
	}
	env, err := sessionEditorClientEnv(ctx, args[0], valueTestUser)
	if err != nil {
		return err
	}
	configPath, err := filepath.Abs(args[1])
	if err != nil {
		return err
	}
	client, err := newWebRecoveryClient(ctx, args[2])
	if err != nil {
		return err
	}
	token, err := webSessionLogin(client, valueTestUser)
	if err != nil {
		return err
	}
	other, err := webSessionLogin(client, webRecoverOther)
	if err != nil {
		return err
	}
	// Read before the recovery, so a later loss is the recovery's and not the
	// restart's. No page opened this account's editor in the second daemon.
	if err := webDiscardReviewCount(client, other, 1); err != nil {
		return fmt.Errorf("the other account after the restart, before the recovery: %w", err)
	}
	if err := webRecoverRefusesToOpen(client, token, filepath.Base(editorcli.ChangePath(configPath, valueTestUser))); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(webRecoverCorrupt))
	fingerprint := hex.EncodeToString(sum[:])
	response := client.get(webRecoverPath, token)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("open %s: HTTP %s: %s", webRecoverPath, webRecoveryStatusText(response.status), response.body)
	}
	if !strings.Contains(response.body, fingerprint) {
		return fmt.Errorf("the recovery form does not ask to confirm the planted file (sha256 %s): %s", fingerprint, response.body)
	}
	response = client.post(webRecoverPath, []webRecoveryField{
		{name: "confirm", value: "discard"}, {name: "fingerprint", value: fingerprint},
	}, map[string]string{headerCookie: webDiscardCookiePrefix + token})
	if !webRecoveryStatusIs(response.status, http.StatusSeeOther) {
		return fmt.Errorf("confirm the recovery: HTTP %s: %s", webRecoveryStatusText(response.status), response.body)
	}
	if err := webSessionPageCount(client, token, 0); err != nil {
		return fmt.Errorf("the recovered account: %w", err)
	}
	if err := webDiscardReviewCount(client, token, 0); err != nil {
		return fmt.Errorf("the recovered account: %w", err)
	}
	if err := webDiscardReviewCount(client, other, 1); err != nil {
		return fmt.Errorf("the other account after the recovery: %w", err)
	}
	if err := webSessionReviewHolds(client, other, webRecoverOtherRouter); err != nil {
		return fmt.Errorf("the other account after the recovery: %w", err)
	}
	return webSessionRunningIs(ctx, env, []string{webRecoverBaselineID, webRecoverBaselineHost},
		[]string{webRecoverOtherRouter, webRecoverOwnHost})
}

// webRecoverRefusesToOpen checks the planted account's editor page refuses to
// open, names the retained change file, and points at the recovery form.
func webRecoverRefusesToOpen(client *webRecoveryClient, token, changeName string) error {
	response := client.get(webSessionShowPath, token)
	if !webRecoveryStatusIs(response.status, http.StatusInternalServerError) {
		return fmt.Errorf("open %s over the planted file: HTTP %s, want 500: %s", webSessionShowPath, webRecoveryStatusText(response.status), response.body)
	}
	if !strings.Contains(response.body, changeName) {
		return fmt.Errorf("the refusal does not name the change file %s: %s", changeName, response.body)
	}
	if !strings.Contains(response.body, `href="`+webRecoverPath+`"`) {
		return fmt.Errorf("the refusal does not link %s: %s", webRecoverPath, response.body)
	}
	return nil
}

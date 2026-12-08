package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// windowCommittedConfig is the config the window tests start from: bgp
// router-id and session asn local are mandatory (RFC 7950 Section 7.6.5).
const windowCommittedConfig = "bgp {\n\trouter-id 10.0.0.250\n\tsession {\n\t\tasn {\n\t\t\tlocal 64999\n\t\t}\n\t}\n}\n"

// nopRecorder persists nothing: these tests never restart the daemon.
type nopRecorder struct{}

func (nopRecorder) Save(confirm.Pending) error { return nil }
func (nopRecorder) Clear() error               { return nil }

// errWindowRecordSave is the store refusing a save of the window's record.
var errWindowRecordSave = errors.New("injected record save failure")

// laterSaveFailsRecorder persists nothing and fails its failFrom-th save and
// every one after it, counting the first save as 1. Its Save runs on the
// window's worker only.
type laterSaveFailsRecorder struct{ saved, failFrom int }

func (r *laterSaveFailsRecorder) Save(confirm.Pending) error {
	r.saved++
	if r.saved >= r.failFrom {
		return errWindowRecordSave
	}
	return nil
}
func (r *laterSaveFailsRecorder) Clear() error { return nil }

// newWindowEditorManager is a promoting manager wired to a daemon window whose
// revert is the hub's confirmRevert (confirm.StagedReloadRevert).
// The committed config carries the bgp leaves YANG marks mandatory, with values
// no test sets, so a commit that changes one bgp leaf passes validation and the
// window decides it.
func newWindowEditorManager(t *testing.T) (*EditorManager, *config.Schema, *confirm.Window) {
	t.Helper()
	return newWindowEditorManagerRecorded(t, nopRecorder{})
}

// newWindowEditorManagerRecorded is newWindowEditorManager whose window keeps
// its record in record. The window reverts through the running daemon's own
// function, confirm.StagedReloadRevert: the rollback is staged through the
// store's machine entry and accepted by the manager's commit reload, which
// promotes it. Only the unwind differs from the hub's: a failed clearing is
// joined to the refusal rather than reported as an unwind step.
func newWindowEditorManagerRecorded(t *testing.T, record confirm.Recorder) (*EditorManager, *config.Schema, *confirm.Window) {
	t.Helper()
	mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
	reload := func() error { return storage.PromoteCandidate(mgr.store, mgr.configPath) }
	revert := confirm.StagedReloadRevert(mgr.store, mgr.configPath, reload, func(refusal, cleanup error) error {
		return errors.Join(refusal, cleanup)
	})
	window := confirm.NewWindow(revert, record)
	t.Cleanup(window.Stop)
	mgr.SetConfirmWindow(func() *confirm.Window { return window })
	return mgr, schema, window
}

// webCommit types `commit <args>` into the web terminal as user.
func webCommit(schema *config.Schema, mgr *EditorManager, user string, args ...string) string {
	output := executeTerminalNav(schema, nil, mgr, user, nil, cliCommand{Verb: verbCommit, Args: args})
	return output
}

func requireCommitted(t *testing.T, mgr *EditorManager, want, lacks string) {
	t.Helper()
	committed, err := mgr.committedConfig()
	require.NoError(t, err)
	if want != "" {
		assert.Contains(t, string(committed), want)
	}
	if lacks != "" {
		assert.NotContains(t, string(committed), lacks)
	}
}

// TestWebTerminalCommitThroughDaemonWindow is item 4 of
// spec-session-editor-file-mode-parity: the web terminal commits through the
// daemon's confirmed-commit window, the one the SSH session editor uses.
//
// GOAL: a web user opens, extends, aborts and accepts a window, and the window
// refuses everyone else by its owner rules.
// METHOD: a promoting manager with a real confirm.Window whose revert promotes
// the rollback; each line goes through executeTerminalNav.
//
// VALIDATES: AC-13 (confirmed opens a window), AC-15 (accept keeps), AC-16
// (abort reverts), AC-18 (the window belongs to its user: commit now and
// commit confirmed refused for others, commit now refused for the owner),
// AC-23 (nested force adds and resets, abort reverts to before the first),
// AC-26 (verify applies nothing), from the web terminal.
// PREVENTS: the web terminal refusing confirmed as unsupported, or committing
// around a window another user owns.
func TestWebTerminalCommitThroughDaemonWindow(t *testing.T) {
	mgr, schema, window := newWindowEditorManager(t)

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.1"))
	require.Equal(t, terminalOutputCommitSuccessful, webCommit(schema, mgr, "alice", "now"))

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.2"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), "commit accept")
	requireCommitted(t, mgr, "10.0.0.2", "")
	status, open := window.Status()
	require.True(t, open, "commit confirmed opened the daemon window")
	assert.Equal(t, "alice", status.User)

	require.NoError(t, mgr.SetValue("bob", []string{"bgp", "session", "asn"}, "local", "65001"))
	assert.Contains(t, webCommit(schema, mgr, "bob", "now"), "a confirmed commit by alice")
	assert.Contains(t, webCommit(schema, mgr, "bob", "confirmed", "60"), "a confirmed commit by alice")
	assert.Contains(t, webCommit(schema, mgr, "bob", "accept"), "a confirmed commit by alice")
	requireCommitted(t, mgr, "", "65001")

	require.NoError(t, mgr.SetValue("alice", []string{"bgp", "session", "asn"}, "local", "65000"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "now"), confirm.ErrPending.Error())
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), confirm.ErrPending.Error())
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "30", "force"), "commit accept")
	requireCommitted(t, mgr, "65000", "")
	status, open = window.Status()
	require.True(t, open)
	assert.LessOrEqual(t, status.Left(), 30*time.Second, "the nested force reset the countdown")

	assert.Contains(t, webCommit(schema, mgr, "alice", "abort"), "rolled back")
	requireCommitted(t, mgr, "10.0.0.1", "10.0.0.2")
	requireCommitted(t, mgr, "", "65000")
	assert.Contains(t, mgr.ContentAtPath("alice", []string{"bgp"}), "10.0.0.1", "abort rebuilt alice's view")
	assert.Contains(t, webCommit(schema, mgr, "alice", "abort"), confirm.ErrNoWindow.Error())

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.3"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), "commit accept")
	assert.Contains(t, webCommit(schema, mgr, "alice", "accept"), "accepted")
	_, open = window.Status()
	assert.False(t, open, "commit accept closed the window")
	requireCommitted(t, mgr, "10.0.0.3", "")

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.4"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "verify"), "valid")
	assert.Equal(t, 1, mgr.ChangeCount("alice"), "commit verify applied the change")
	requireCommitted(t, mgr, "", "10.0.0.4")
}

// TestWebCommitConfirmedDeadlineNotRecordedIsApplied proves a web `commit
// confirmed` whose window could not record its post-apply deadline is
// answered as the commit it is: applied, its countdown shown, with the
// store's refusal as one warning that names `commit accept` and `commit abort`
// (ErrDeadlineNotRecorded's text) and then the store's error, on one line.
// METHOD: the recorder fails every save from the second on, so the record
// saved before the apply lands and the one after it fails
// (confirm.Window.applyArmed); the commit goes through runCommit, the path
// the terminal, the CLI bar and the commit modal share.
// PREVENTS: the web reporting a failed commit while the commit applied and
// its revert countdown runs.
func TestWebCommitConfirmedDeadlineNotRecordedIsApplied(t *testing.T) {
	mgr, _, window := newWindowEditorManagerRecorded(t, &laterSaveFailsRecorder{failFrom: 2})

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.2"))
	req := contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: 60}
	answer, err := mgr.runCommit("alice", req, nil)
	require.NoError(t, err, "a commit that applied is not answered as a failure")
	assert.True(t, answer.applied, "the answer is the applied one")
	assert.Contains(t, answer.message, terminalOutputCommitSuccessful)
	assert.Contains(t, answer.message, contract.ConfirmWithin(60))
	// One warning: the advice, then the store's error, with no line break
	// between them or after.
	require.Contains(t, answer.message,
		"(warning: "+confirm.ErrDeadlineNotRecorded.Error()+": "+errWindowRecordSave.Error()+")")
	_, warning, found := strings.Cut(answer.message, "(warning: ")
	require.True(t, found, "the answer carries the warning")
	assert.NotContains(t, warning, "\n", "the warning is one line")
	requireCommitted(t, mgr, "10.0.0.2", "")
	status, open := window.Status()
	require.True(t, open, "the window is open and counting down")
	assert.Equal(t, "alice", status.User)
}

// TestWebTerminalCommitConfirmedNeedsDaemonWindow proves a web editor with no
// daemon window refuses `commit confirmed` with the SSH editor's answer and
// applies nothing.
//
// VALIDATES: AC-29 (web): the refusal names what is missing.
// PREVENTS: a web commit confirmed that applies with no window to revert it.
func TestWebTerminalCommitConfirmedNeedsDaemonWindow(t *testing.T) {
	mgr, schema := newPromotingEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.5"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), "needs a daemon")
	requireCommitted(t, mgr, "", "10.0.0.5")
}

// TestWebTerminalCommitVerifyReportsInvalid proves `commit verify` runs the
// validator the commit runs: an invalid view is reported and nothing applies.
//
// VALIDATES: AC-26 (web): verify names the validation error.
// PREVENTS: a verify that answers "valid" without validating.
func TestWebTerminalCommitVerifyReportsInvalid(t *testing.T) {
	mgr, schema := newPromotingEditorManager(t)
	installPeerValidator(t, func(*config.Tree) error { return errors.New("peer check refused") })
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.6"))
	output := webCommit(schema, mgr, "alice", "verify")
	assert.Contains(t, output, "peer check refused")
	assert.NotContains(t, output, "valid;")
	assert.Equal(t, 1, mgr.ChangeCount("alice"))
	requireCommitted(t, mgr, "", "10.0.0.6")
}

// TestWebTerminalCommitRefusesWarnings is AC-29 of
// spec-session-editor-file-mode-parity for AC-12: the web terminal refuses a
// commit over validation warnings with the SSH editor's text, from the same
// code (cli.CommitRefusal), and `force` commits over them saying how many it
// skipped.
//
// VALIDATES: `commit now` and `commit confirmed 60` are refused listing the
// warning and naming their own forced form; nothing applies; the forced forms
// apply and report "skipping 1 warning(s)"; the forced confirmed commit opens
// the window.
// PREVENTS: a web commit that applies over warnings in silence, or a refusal
// worded differently from the SSH editor's.
func TestWebTerminalCommitRefusesWarnings(t *testing.T) {
	mgr, schema, window := newWindowEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"system", "authentication", "user", "bob"}, "password", "notahash"))

	output := webCommit(schema, mgr, "alice", "now")
	// One issue per line under the header, each indented.
	assert.Contains(t, output, "commit blocked: 0 error(s), 1 warning(s); 'commit now force' commits over the warnings\n  system.authentication.user.bob.password: ")
	assert.Contains(t, output, "bcrypt")
	requireCommitted(t, mgr, "", "notahash")

	output = webCommit(schema, mgr, "alice", "now", "force")
	assert.Contains(t, output, "commit now force: skipping 1 warning(s).")
	requireCommitted(t, mgr, "notahash", "")

	require.NoError(t, mgr.SetValue("alice", []string{"system", "authentication", "user", "carol"}, "password", "alsoplain"))
	output = webCommit(schema, mgr, "alice", "confirmed", "60")
	assert.Contains(t, output, "'commit confirmed 60 force' commits over the warnings")
	requireCommitted(t, mgr, "", "alsoplain")
	_, open := window.Status()
	assert.False(t, open, "a refused commit opens no window")

	output = webCommit(schema, mgr, "alice", "confirmed", "60", "force")
	assert.Contains(t, output, "commit confirmed 60 force: skipping")
	requireCommitted(t, mgr, "alsoplain", "")
	_, open = window.Status()
	assert.True(t, open, "the forced confirmed commit opens the window")
}

// TestWebTerminalCommitNothingPending: AC-29 parity with the SSH editor. With
// nothing pending, `commit now` does not say "commit successful" and
// `commit confirmed <seconds>` opens no window; both answer the shared words.
func TestWebTerminalCommitNothingPending(t *testing.T) {
	mgr, schema, window := newWindowEditorManager(t)

	assert.Equal(t, contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitNow}),
		webCommit(schema, mgr, "alice", "now"))
	assert.Equal(t, contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: 60}),
		webCommit(schema, mgr, "alice", "confirmed", "60"))
	_, open := window.Status()
	assert.False(t, open, "nothing pending opens no window")
}

// TestWebReviewCommitObeysDaemonWindow is review round 1 B1: the web
// "Review & Commit" button (POST /config/commit/) commits through the daemon
// window like every other editor, so it is refused while a window is open.
// PREVENTS: a commit the window's revert silently wipes at its deadline or at
// the owner's abort.
// METHOD: alice opens a window from the terminal; bob and alice then POST the
// review form; neither commit may reach the committed config, and each keeps
// its pending change.
func TestWebReviewCommitObeysDaemonWindow(t *testing.T) {
	mgr, schema, _ := newWindowEditorManager(t)
	renderer, err := NewRenderer()
	require.NoError(t, err)
	commitHandler := handleConfigCommit(mgr, renderer)

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.2"))
	assert.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), "commit accept")

	require.NoError(t, mgr.SetValue("bob", []string{"bgp", "session", "asn"}, "local", "65001"))
	rec := httptest.NewRecorder()
	commitHandler.ServeHTTP(rec, postConfigRequest(t, "/config/commit/", url.Values{}, "bob"))
	assert.NotEqual(t, http.StatusSeeOther, rec.Code, "another user's review commit is refused")
	assert.Contains(t, rec.Body.String(), "a confirmed commit by alice")
	requireCommitted(t, mgr, "", "65001")
	assert.Positive(t, mgr.ChangeCount("bob"), "the refused change stays pending")

	require.NoError(t, mgr.SetValue("alice", []string{"bgp", "session", "asn"}, "local", "65000"))
	rec = httptest.NewRecorder()
	commitHandler.ServeHTTP(rec, postConfigRequest(t, "/config/commit/", url.Values{}, "alice"))
	assert.NotEqual(t, http.StatusSeeOther, rec.Code, "the owner's review commit is refused too (AC-18 a)")
	assert.Contains(t, rec.Body.String(), "commit accept")
	requireCommitted(t, mgr, "", "65000")
}

// commitNow presses "Review & Commit" for user: the runCommit call
// handleCommitPost makes. A validation refusal comes back as an error, the way
// the handler shows it.
func commitNow(mgr *EditorManager, user string) (webCommitAnswer, error) {
	answer, err := mgr.runCommit(user, contract.CommitRequest{Action: contract.CommitNow}, nil)
	if err == nil && answer.refusal != "" {
		return answer, errors.New(answer.refusal)
	}
	return answer, err
}

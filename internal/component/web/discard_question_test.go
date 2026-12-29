// Design: docs/architecture/web-interface.md -- a discard that takes the changes of others asks first.
// Related: discard_snapshot_test.go -- the audit snapshot that a discard reads first

package web

import (
	"errors"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/test/golden"
)

const (
	discardAskConfig = "bgp {\n\trouter-id 192.0.2.1\n\tsession { asn { local 65000; } }\n\tgroup source { description original; }\n}\n"
	discardAskSecret = "synthetic-secret-b71d"
	discardAskLost   = "marie was not told"
)

func init() {
	webTemplGoldenSpec["component_discard_question.templ"] = []golden.Unit{
		{Name: "discardQuestion", Fixture: "component/discard_question", Variants: []golden.Variant{
			{Name: "button", Data: discardQuestion(discardQuestionData{Text: "marie changed <moved>"})},
			{Name: "graphical", Data: discardQuestion(discardQuestionData{
				Text: "marie changed <moved>", Action: graphicalDiscardPath, Path: "interface/dummy/moved",
			})},
		}},
		{Name: "discardConfirm", Fixture: "component/discard_confirm", Variants: []golden.Variant{{Data: discardConfirm()}}},
		{Name: "discardWarning", Fixture: "component/discard_warning", Variants: []golden.Variant{
			{Data: discardWarning(discardWarningData{Warning: discardAskLost, Target: "/show/bgp/"})},
		}},
		{Name: "discardModalClosed", Fixture: "component/discard_modal_closed", Variants: []golden.Variant{{Data: discardModalClosed()}}},
	}
}

// TakeDiscardAudit makes the test adapter a discardAuditEditor, as the adapter
// of the hub has to be.
func (a *testEditorAdapter) TakeDiscardAudit() string { return a.ed.TakeDiscardAudit() }

// forgetfulEditor has only the methods of the contract, so it is no
// discardAuditEditor.
type forgetfulEditor struct{ contract.Editor }

// warningEditor discards, and answers a warning.
type warningEditor struct{ contract.Editor }

func (e warningEditor) DiscardPending(request contract.DiscardRequest) (string, error) {
	if _, err := e.Editor.DiscardPending(request); err != nil {
		return "", err
	}
	return discardAskLost, nil
}

// discardAskCase is a configuration in which one account saved a rename of a
// group to moved, and marie then changed settings of moved.
type discardAskCase struct {
	mgr      *EditorManager
	schema   *config.Schema
	recorder audit.Recorder
	rows     func() []audit.Entry
	renamer  string // The session that made the entry.
}

func discardAskManager(t *testing.T, mgr *EditorManager, schema *config.Schema) *discardAskCase {
	t.Helper()
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	return &discardAskCase{mgr: mgr, schema: schema, recorder: recorder, rows: func() []audit.Entry {
		return recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	}}
}

func (c *discardAskCase) login(t *testing.T, user string) *cli.Editor {
	t.Helper()
	ed, err := cli.NewSessionEditor(cli.SessionEditorSpec{
		Store: c.mgr.store, ConfigPath: c.mgr.configPath, User: user, Origin: "ssh",
		Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck // test cleanup
	return ed
}

// discardAskStart makes the case. The rename is of the web user, or of an SSH
// session of bob.
func discardAskStart(t *testing.T, byWebUser bool) *discardAskCase {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(discardAskConfig), 0o600))
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	mgr := NewEditorManager(testConfigStore(t, configPath), configPath, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })
	c := discardAskManager(t, mgr, schema)
	if byWebUser {
		us, err := mgr.GetOrCreate("testuser")
		require.NoError(t, err)
		require.NoError(t, us.editor.RenameListEntry([]string{"bgp"}, "group", "source", []string{"moved"}))
		require.NoError(t, mgr.SaveDraft("testuser"))
		c.renamer = us.editor.SessionID()
	} else {
		bob := c.login(t, "bob")
		require.NoError(t, bob.RenameListEntry([]string{"bgp"}, "group", "source", []string{"moved"}))
		require.NoError(t, bob.SaveDraft())
		c.renamer = bob.SessionID()
	}
	marie := c.login(t, "marie")
	require.NoError(t, marie.SetValue([]string{"bgp", "group", "moved"}, "description", "<b>edge</b>"))
	require.NoError(t, marie.SetValue([]string{"bgp", "group", "moved", "connection", "md5"}, "password", discardAskSecret))
	return c
}

// stored answers a stored file, and nothing when it is not there.
func (c *discardAskCase) stored(t *testing.T, path string) string {
	t.Helper()
	text, err := c.mgr.store.ReadFile(path)
	if err != nil {
		require.ErrorIs(t, err, fs.ErrNotExist)
	}
	return string(text)
}

// files answers everything that is pending, of everybody.
func (c *discardAskCase) files(t *testing.T) string {
	t.Helper()
	path := c.mgr.configPath
	return strings.Join([]string{
		c.stored(t, cli.DraftPath(path)), c.stored(t, cli.ChangePath(path, "testuser")),
		c.stored(t, cli.ChangePath(path, "marie")), c.stored(t, cli.ChangePath(path, "bob")),
	}, "\n---\n")
}

// post sends form as htmx does, from a page of the hub's editor.
func (c *discardAskCase) post(t *testing.T, handler http.Handler, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	request := authedRequest(t, http.MethodPost, target, form)
	request.Header.Set("HX-Request", htmxRequestTrue)
	request = request.WithContext(withEditorMount(request.Context(), &EditorMount{}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// TestWebDiscardAsksInModal presses the Discard button and each graphical
// discard while marie has settings in the entry that would go, and then confirms.
//
// VALIDATES: the question comes first, with status 200, in the review overlay. It
// names marie, lists her change, escapes it, and shows no secret. It changes
// nothing, moves no page and writes no audit row. The same form with the
// checkbox discards, and writes one row, or none for the session of another.
// PREVENTS: a click that drops a colleague's work unasked, a question that htmx
// drops or shows as a failure, and an audit row for a discard that never ran.
func TestWebDiscardAsksInModal(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	for _, tc := range []struct {
		name, action string // An empty action is the Discard button.
		rows         int
	}{
		{name: "button", rows: 1},
		{name: "graphical all", action: verbDiscard, rows: 1},
		{name: "graphical path", action: graphicalDiscardPath, rows: 1},
		{name: "graphical session", action: graphicalDiscardSession, rows: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := discardAskStart(t, tc.action != graphicalDiscardSession)
			target, form := "/config/discard", url.Values{}
			var handler http.Handler = HandleConfigDiscardWithAuthorizerAndAudit(c.mgr, nil, c.recorder)
			if tc.action != "" {
				target = "/config/action"
				form = url.Values{"action": {tc.action}, "path": {"bgp/group/moved"}, "session": {c.renamer}}
				handler = HandleGraphicalAction(c.mgr, c.schema, renderer, nil, c.recorder, nil)
			}
			before := c.files(t)

			asked := c.post(t, handler, target, form)
			requireStatus(t, http.StatusOK, asked)
			body := asked.Body.String()
			assert.Equal(t, "#diff-modal", asked.Header().Get("HX-Retarget"))
			assert.Equal(t, "outerHTML", asked.Header().Get("HX-Reswap"))
			assert.Empty(t, asked.Header().Get("HX-Push-Url"))
			assert.Empty(t, asked.Header().Get("HX-Redirect"))
			assert.Contains(t, body, `class="diff-modal open"`)
			assert.Contains(t, body, `id="discard-confirm" name="force" value="true" required`)
			assert.Contains(t, body, "marie")
			assert.Contains(t, body, "&lt;b&gt;edge")
			assert.NotContains(t, body, "<b>edge")
			assert.NotContains(t, body, discardAskSecret)
			assert.Contains(t, body, discardQuestionFix)
			assert.NotContains(t, body, "discard force")
			assert.Equal(t, before, c.files(t), "a question changes nothing")
			assert.Empty(t, c.rows(), "a question is not audited")

			form.Set(webForceField, boolTrue)
			confirmed := c.post(t, handler, target, form)
			requireStatus(t, http.StatusOK, confirmed)
			assert.Empty(t, confirmed.Header().Get("HX-Retarget"))
			if tc.action == "" {
				assert.NotEmpty(t, confirmed.Header().Get("HX-Redirect"))
			} else {
				assert.Contains(t, confirmed.Body.String(), `id="diff-modal" class="diff-modal" hx-swap-oob="outerHTML"`)
			}
			assert.NotContains(t, c.stored(t, cli.ChangePath(c.mgr.configPath, "marie")), "moved")
			assert.NotContains(t, c.stored(t, cli.DraftPath(c.mgr.configPath)), "moved")
			require.Len(t, c.rows(), tc.rows)
			for _, row := range c.rows() {
				assert.Equal(t, "testuser", row.Actor)
				assert.Contains(t, row.Detail, "also discarded, of marie:\n")
				assert.Contains(t, row.Detail, "+ bgp group moved connection md5 password "+config.SecretDataPlaceholder)
				assert.NotContains(t, row.Detail, discardAskSecret)
			}
		})
	}
}

// TestWebDiscardButtonOutsideHTMX presses the button from a client that cannot
// show the overlay, and sends a confirmation that is neither yes nor no.
//
// VALIDATES: such a client gets the text with the command to type, and a bad
// confirmation is refused. Neither discards anything.
// PREVENTS: a question read as a success, and a garbled form read as a yes.
func TestWebDiscardButtonOutsideHTMX(t *testing.T) {
	c := discardAskStart(t, true)
	handler := HandleConfigDiscardWithAuthorizerAndAudit(c.mgr, nil, c.recorder)
	before := c.files(t)

	plain := httptest.NewRecorder()
	handler.ServeHTTP(plain, authedRequest(t, http.MethodPost, "/config/discard", nil))
	requireStatus(t, http.StatusConflict, plain)
	assert.Contains(t, plain.Body.String(), "\nfix: discard force all")
	assert.NotContains(t, plain.Body.String(), discardAskSecret)

	requireStatus(t, http.StatusBadRequest, c.post(t, handler, "/config/discard", url.Values{webForceField: {"perhaps"}}))
	assert.Equal(t, before, c.files(t))
	assert.Empty(t, c.rows())
}

// TestWebDiscardPrintsWhatToType discards the entry from the terminal and the
// CLI bar, at the root and below it, and then types the command that is printed.
//
// VALIDATES: the printed command works as it stands where it was printed. The
// audit row names what went and not the change that was kept.
// PREVENTS: a fix that the web reads relative to the page, so it names another
// path, and a row for `top discard` that lists every pending change.
func TestWebDiscardPrintsWhatToType(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	for _, position := range []struct{ name, path, typed, printed string }{
		{"root", "", "discard bgp group moved", "discard force bgp group moved"},
		{"below", "bgp", "discard group moved", "top discard force bgp group moved"},
	} {
		for _, surface := range []string{"terminal", "bar"} {
			t.Run(surface+"/"+position.name, func(t *testing.T) {
				c := discardAskStart(t, true)
				require.NoError(t, c.mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
				target := "/cli"
				var handler http.Handler = HandleCLICommandWithAuthorizerAndAudit(c.mgr, c.schema, renderer, nil, c.recorder)
				if surface == "terminal" {
					target = "/cli/terminal"
					handler = HandleCLITerminalWithDispatchAuthorizerAndAudit(c.mgr, c.schema, nil, nil, nil, c.recorder)
				}
				before := c.files(t)

				asked := c.post(t, handler, target, url.Values{webCommandField: {position.typed}, webPathField: {position.path}})
				requireStatus(t, http.StatusOK, asked)
				assert.Contains(t, asked.Body.String(), "fix: "+position.printed)
				assert.NotContains(t, asked.Body.String(), discardAskSecret)
				assert.Equal(t, before, c.files(t))
				assert.Empty(t, c.rows())

				confirmed := c.post(t, handler, target, url.Values{webCommandField: {position.printed}, webPathField: {position.path}})
				requireStatus(t, http.StatusOK, confirmed)
				assert.NotContains(t, c.stored(t, cli.ChangePath(c.mgr.configPath, "marie")), "moved")
				rows := c.rows()
				require.Len(t, rows, 1)
				assert.Contains(t, rows[0].Detail, "moved")
				assert.Contains(t, rows[0].Detail, "also discarded, of marie:\n")
				assert.Contains(t, rows[0].Detail, "<b>edge</b>")
				assert.NotContains(t, rows[0].Detail, discardAskSecret)
				assert.NotContains(t, rows[0].Detail, "192.0.2.99", "the row names no change that was kept")
				assert.Contains(t, c.mgr.ContentAtPath("testuser", []string{"bgp"}), "192.0.2.99")
			})
		}
	}
}

// TestWebDiscardClearsUnreadableDraft removes a draft that nobody can read, from
// the terminal and the CLI bar, at the root and below it.
//
// VALIDATES: `discard saved all` asks, and `discard force saved all` removes the
// draft and writes the row that the editor answers. No answer and no row holds
// anything of the damaged line.
// PREVENTS: a draft that only the SSH editor can clear, a row that is empty
// because no diff of such a draft exists, and a password in either.
func TestWebDiscardClearsUnreadableDraft(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	for _, position := range []struct{ name, path, printed string }{
		{"root", "", "discard force saved all"},
		{"below", "bgp", "top discard force saved all"},
	} {
		for _, surface := range []string{"terminal", "bar"} {
			t.Run(surface+"/"+position.name, func(t *testing.T) {
				mgr, _, _, _, _ := unreadWebEditor(t)
				c := discardAskManager(t, mgr, mgr.schema)
				target := "/cli"
				var handler http.Handler = HandleCLICommandWithAuthorizerAndAudit(mgr, mgr.schema, renderer, nil, c.recorder)
				if surface == "terminal" {
					target = "/cli/terminal"
					handler = HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, mgr.schema, nil, nil, nil, c.recorder)
				}
				draft := cli.DraftPath(mgr.configPath)
				before := c.stored(t, draft)

				asked := c.post(t, handler, target, url.Values{webCommandField: {unreadWebClear}, webPathField: {position.path}})
				requireStatus(t, http.StatusOK, asked)
				assert.Contains(t, asked.Body.String(), "fix: "+position.printed)
				assert.NotContains(t, asked.Body.String(), unreadWebSecret)
				assert.Equal(t, before, c.stored(t, draft))
				assert.Empty(t, c.rows())

				confirmed := c.post(t, handler, target, url.Values{webCommandField: {position.printed}, webPathField: {position.path}})
				requireStatus(t, http.StatusOK, confirmed)
				assert.NotContains(t, confirmed.Body.String(), unreadWebSecret)
				assert.Empty(t, c.stored(t, draft))
				rows := c.rows()
				require.Len(t, rows, 1)
				assert.True(t, strings.HasPrefix(rows[0].Detail, "cleared the unreadable saved draft "+draft+"; settings of: "), rows[0].Detail)
				assert.Contains(t, rows[0].Detail, "alice")
				assert.NotContains(t, rows[0].Detail, unreadWebSecret)
			})
		}
	}
}

// TestWebDiscardWritesItsRowWithoutAReview discards from the terminal and the CLI
// bar while the changes that are left cannot be reviewed. For the first two the
// change file of the user was damaged after the page opened.
//
// VALIDATES: `discard saved all`, `discard session <id>` and `discard` answer
// success and write their row, because none of them needs what is left.
// PREVENTS: an error for a discard that happened, with no row that says who did it.
func TestWebDiscardWritesItsRowWithoutAReview(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	damage := func(t *testing.T, c *discardAskCase) {
		t.Helper()
		_, err := c.mgr.GetOrCreate("testuser")
		require.NoError(t, err)
		require.NoError(t, c.mgr.store.WriteFile(cli.ChangePath(c.mgr.configPath, "testuser"), []byte(unreadWebLine), 0o600))
		_, err = c.mgr.Diff("testuser")
		require.Error(t, err, "the review has to fail, or this proves nothing")
	}
	for _, tc := range []struct {
		name  string
		start func(t *testing.T) (c *discardAskCase, line string)
		row   string
	}{
		{"saved", func(t *testing.T) (*discardAskCase, string) {
			t.Helper()
			mgr, _, _, _, _ := unreadWebEditor(t)
			c := discardAskManager(t, mgr, mgr.schema)
			damage(t, c)
			return c, "discard force saved all"
		}, "cleared the unreadable saved draft "},
		{"session", func(t *testing.T) (*discardAskCase, string) {
			t.Helper()
			c := discardAskStart(t, false)
			damage(t, c)
			return c, "discard force session " + c.renamer
		}, "discarded the pending changes of session "},
		{"all", func(t *testing.T) (*discardAskCase, string) {
			t.Helper()
			mgr := newTestEditorManager(t)
			require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
			us, err := mgr.GetOrCreate("testuser")
			require.NoError(t, err)
			us.editor = &reviewFailureEditor{Editor: us.editor, err: errors.New("no review")}
			return discardAskManager(t, mgr, mgr.schema), verbDiscard
		}, "192.0.2.99"},
	} {
		for _, surface := range []string{"terminal", "bar"} {
			t.Run(tc.name+"/"+surface, func(t *testing.T) {
				c, line := tc.start(t)
				target := "/cli"
				var handler http.Handler = HandleCLICommandWithAuthorizerAndAudit(c.mgr, c.schema, renderer, nil, c.recorder)
				if surface == "terminal" {
					target = "/cli/terminal"
					handler = HandleCLITerminalWithDispatchAuthorizerAndAudit(c.mgr, c.schema, nil, nil, nil, c.recorder)
				}
				response := c.post(t, handler, target, url.Values{webCommandField: {line}})
				requireStatus(t, http.StatusOK, response)
				rows := c.rows()
				require.Len(t, rows, 1)
				assert.Contains(t, rows[0].Detail, tc.row)
				assert.NotContains(t, rows[0].Detail, unreadWebSecret)
			})
		}
	}
}

// TestWebOverUnknownCommittedLine commits and discards while the committed
// configuration holds a line this build does not know.
//
// VALIDATES: AC-49 in the browser: `commit now` in the terminal, in the CLI bar and
// with the button names the line and how to correct it, and keeps the change. The
// discard of the path works, and writes its row.
// PREVENTS: the review that a commit and a discard read first failing on the line,
// so that the operator can do neither and is sent to `show doctor`.
func TestWebOverUnknownCommittedLine(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	mgr := newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
	text := "set bgp router-id 1.2.3.4\nset bgp session asn local 65000\nset bgp no-such-setting red\n"
	_, err = storage.RestoreConfig(mgr.store, mgr.configPath, []byte(text))
	require.NoError(t, err)
	c := discardAskManager(t, mgr, mgr.schema)
	terminal := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, mgr.schema, nil, nil, nil, c.recorder)
	bar := HandleCLICommandWithAuthorizerAndAudit(mgr, mgr.schema, renderer, nil, c.recorder)
	button := HandleConfigCommitWithAuthorizerAndAudit(mgr, renderer, nil, nil, c.recorder)
	commit := url.Values{webCommandField: {"commit now"}}
	for name, response := range map[string]*httptest.ResponseRecorder{
		"terminal": c.post(t, terminal, "/cli/terminal", commit),
		"bar":      c.post(t, bar, "/cli", commit),
		"button":   c.post(t, button, "/config/commit", url.Values{}),
	} {
		body := html.UnescapeString(response.Body.String())
		assert.Contains(t, body, "line 3: set bgp no-such-setting red", name)
		assert.Contains(t, body, " ze config import --name ", name)
		assert.Equal(t, 1, mgr.ChangeCount("testuser"), name)
	}

	response := c.post(t, terminal, "/cli/terminal", url.Values{webCommandField: {"discard bgp router-id"}})
	requireStatus(t, http.StatusOK, response)
	assert.Zero(t, mgr.ChangeCount("testuser"))
	assert.Len(t, c.rows(), 1)
}

// TestWebDiscardSavedNeedsAnAuditText asks an editor that cannot say what it
// removed.
//
// VALIDATES: `discard force saved all` is refused before the draft goes.
// PREVENTS: an adapter without TakeDiscardAudit, which removes the work of every
// user and leaves an empty audit row.
func TestWebDiscardSavedNeedsAnAuditText(t *testing.T) {
	mgr, _, _, _, _ := unreadWebEditor(t)
	c := discardAskManager(t, mgr, mgr.schema)
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	us.editor = forgetfulEditor{us.editor}
	before := c.stored(t, cli.DraftPath(mgr.configPath))

	_, err = mgr.DiscardPending("alice", contract.DiscardRequest{Saved: true, Force: true})
	require.ErrorContains(t, err, "cannot record in the audit log")
	assert.Equal(t, before, c.stored(t, cli.DraftPath(mgr.configPath)))
}

// TestWebDiscardSaysWhatItCannotList confirms a discard in an editor that cannot
// say what it took from others.
//
// VALIDATES: the row says that such changes are not listed. A discard that
// confirms nothing takes nothing from others, so its row does not say it.
// PREVENTS: a row that reads as complete while the changes of marie are missing.
func TestWebDiscardSaysWhatItCannotList(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(strconv.FormatBool(force), func(t *testing.T) {
			c := discardAskStart(t, force)
			require.NoError(t, c.mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
			us, err := c.mgr.GetOrCreate("testuser")
			require.NoError(t, err)
			us.editor = forgetfulEditor{us.editor}

			form := url.Values{webForceField: {strconv.FormatBool(force)}}
			response := c.post(t, HandleConfigDiscardWithAuthorizerAndAudit(c.mgr, nil, c.recorder), "/config/discard", form)
			requireStatus(t, http.StatusOK, response)
			rows := c.rows()
			require.Len(t, rows, 1)
			assert.Contains(t, rows[0].Detail, "192.0.2.99")
			assert.Equal(t, force, strings.Contains(rows[0].Detail, takenNotListed), rows[0].Detail)
		})
	}
}

// TestWebDiscardOtherSessionTyped types `discard session <id>` in the terminal
// and the CLI bar while marie has settings in the entry that would go.
//
// VALIDATES: it asks, and the command that it prints discards the session of bob
// and what marie has there. The user's own change stays pending.
// PREVENTS: an id that is read as a path, and a confirmation that the web does
// not take for another session.
func TestWebDiscardOtherSessionTyped(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	for _, surface := range []string{"terminal", "bar"} {
		t.Run(surface, func(t *testing.T) {
			c := discardAskStart(t, false)
			require.NoError(t, c.mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
			target := "/cli"
			var handler http.Handler = HandleCLICommandWithAuthorizerAndAudit(c.mgr, c.schema, renderer, nil, c.recorder)
			if surface == "terminal" {
				target = "/cli/terminal"
				handler = HandleCLITerminalWithDispatchAuthorizerAndAudit(c.mgr, c.schema, nil, nil, nil, c.recorder)
			}
			before := c.files(t)

			asked := c.post(t, handler, target, url.Values{webCommandField: {"discard session " + c.renamer}})
			requireStatus(t, http.StatusOK, asked)
			confirm := "discard force session " + c.renamer
			assert.Contains(t, asked.Body.String(), "fix: "+confirm)
			assert.Equal(t, before, c.files(t))

			confirmed := c.post(t, handler, target, url.Values{webCommandField: {confirm}})
			requireStatus(t, http.StatusOK, confirmed)
			assert.Contains(t, confirmed.Body.String(), "Discarded the pending changes of session "+c.renamer)
			rows := c.rows()
			require.Len(t, rows, 1)
			assert.Equal(t, "testuser", rows[0].Actor)
			assert.Contains(t, rows[0].Detail, "discarded the pending changes of session "+c.renamer+":\n")
			assert.Contains(t, rows[0].Detail, "also discarded, of marie:\n")
			assert.NotContains(t, rows[0].Detail, discardAskSecret)
			assert.NotContains(t, rows[0].Detail, "192.0.2.99", "the change of the user stays")
			assert.NotContains(t, c.stored(t, cli.DraftPath(c.mgr.configPath)), "moved")
			assert.NotContains(t, c.stored(t, cli.ChangePath(c.mgr.configPath, "marie")), "moved")
			assert.Contains(t, c.mgr.ContentAtPath("testuser", []string{"bgp"}), "192.0.2.99")
		})
	}
}

// TestWebDiscardShowsItsWarning discards through an editor that answers a
// warning.
//
// VALIDATES: the button shows the warning in the overlay, and the CLI bar shows
// it in its pane. The discard happened, so each writes its row.
// PREVENTS: a redirect that takes the user away from the only copy of it.
func TestWebDiscardShowsItsWarning(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	for _, surface := range []string{"button", "bar"} {
		t.Run(surface, func(t *testing.T) {
			mgr := newTestEditorManager(t)
			c := discardAskManager(t, mgr, mgr.schema)
			require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
			us, err := mgr.GetOrCreate("testuser")
			require.NoError(t, err)
			us.editor = warningEditor{us.editor}

			target, form := "/config/discard", url.Values{}
			var handler http.Handler = HandleConfigDiscardWithAuthorizerAndAudit(mgr, nil, c.recorder)
			if surface == "bar" {
				target, form = "/cli", url.Values{webCommandField: {verbDiscard}}
				handler = HandleCLICommandWithAuthorizerAndAudit(mgr, mgr.schema, renderer, nil, c.recorder)
			}
			response := c.post(t, handler, target, form)
			requireStatus(t, http.StatusOK, response)
			assert.Contains(t, response.Body.String(), discardAskLost)
			assert.Empty(t, response.Header().Get("HX-Redirect"))
			require.Len(t, c.rows(), 1)
			assert.Zero(t, mgr.ChangeCount("testuser"))
		})
	}
}

// TestDiscardQuestionKeepsItsText runs the wrappers that take no confirmation.
//
// VALIDATES: Discard and DiscardPath answer the question itself, which starts
// with what would be lost.
// PREVENTS: a prefix in front of it, and a wrapper that confirms by itself.
func TestDiscardQuestionKeepsItsText(t *testing.T) {
	c := discardAskStart(t, true)
	for name, err := range map[string]error{
		"all":  c.mgr.Discard("testuser"),
		"path": c.mgr.DiscardPath("testuser", []string{"bgp", "group", "moved"}),
	} {
		question, asked := errors.AsType[*contract.DiscardQuestion](err)
		require.True(t, asked, name)
		assert.Equal(t, question.Error(), err.Error(), name)
	}
}

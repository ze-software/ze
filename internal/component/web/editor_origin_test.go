// Design: docs/architecture/web-interface.md -- how the mount of another configuration file commits
// Related: editor_commit_scope.go -- the origin, the scope and the refused actions
// Related: handler_config_commit.go -- the audit entries of a mount

package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// A request of httptest comes from operatorAddress. elsewhereAddress is the only
// one an allow-from of these tests admits.
const (
	operatorAddress  = "192.0.2.1"
	elsewhereAddress = "203.0.113.9"
	pendingRouterID  = "10.0.0.9"
	actionRoute      = "/config/action"
	reviewRoute      = "/config/commit"
)

// serveCommits serves the editor of mgr to alice, through every route of a real
// mount: the mount of another file, or the hub's own.
func serveCommits(t *testing.T, mounted bool, mgr *EditorManager, schema *config.Schema, recorder audit.Recorder) http.Handler {
	t.Helper()
	renderer, err := NewRenderer()
	require.NoError(t, err)
	parts := EditorParts{Renderer: renderer, Schema: schema, Manager: mgr, Recorder: recorder, UIMode: UIModeFinder,
		Authenticate: func(next http.Handler) http.Handler { return AccountMiddleware("alice", next) }}
	if mounted {
		return serveMountOf(t, parts)
	}
	mount, mux := NewGeneralEditorMount(parts, everyHubHandler()), http.NewServeMux()
	for _, route := range mount.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}
	mux.Handle("/", mount.CatchAll())
	return mux
}

// postCommit sends form to route of the editor serveCommits serves.
func postCommit(t *testing.T, handler http.Handler, mounted bool, route string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	if mounted {
		route = otherPrefix + route
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, postConfigRequest(t, route, form, "alice"))
	return rec
}

// TestDeviceCommitUsesTheLocalOrigin excludes the operator from the web access
// list of the file, then verifies and commits by each form that commits.
//
// VALIDATES: AC-22 -- on the mount of another file both verify and commit have
// the origin of a local session, so the change applies. The hub's own editor
// refuses the same change of the hub's file in both.
// PREVENTS: a lockout check of this server that refuses the access list of
// another configuration, and a verify that disagrees with the commit after it.
// MUTATION: drop the test of m.file in commitOrigin.
func TestDeviceCommitUsesTheLocalOrigin(t *testing.T) {
	for name, commit := range map[string]struct {
		route string
		form  url.Values
	}{
		"review": {route: reviewRoute, form: url.Values{}},
		"now":    {route: actionRoute, form: url.Values{"action": {"now"}}},
		"forced": {route: actionRoute, form: url.Values{"action": {"now"}, "force": {"true"}}},
	} {
		for _, mounted := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " on another file", false: " on the hub's own"}[mounted], func(t *testing.T) {
				mgr, schema, _ := newWindowEditorManager(t)
				handler := serveCommits(t, mounted, mgr, schema, nil)
				// The hooks show the origin. A mount is never built with one.
				var verified, reloaded []sourceaccess.CommitOrigin
				mgr.SetLiveVerifyHook(func(origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
					verified = append(verified, origin)
					return nil, config.CheckCommitLockoutContent(origin, schema, windowCommittedConfig, candidate)
				})
				mgr.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
					reloaded = append(reloaded, origin)
					return storage.PromoteCandidate(mgr.store, mgr.configPath)
				})
				us, err := mgr.GetOrCreate("alice")
				require.NoError(t, err)
				us.editor.SetPreCommitValidate(func(string) error { return nil })
				require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", elsewhereAddress))

				verify := postCommit(t, handler, mounted, actionRoute, url.Values{"action": {"verify"}})
				require.Len(t, verified, 1, verify.Body.String())
				applied := postCommit(t, handler, mounted, commit.route, commit.form)

				if !mounted {
					assert.Equal(t, sourceaccess.SurfaceWeb, verified[0].Surface)
					assert.Equal(t, operatorAddress, verified[0].RemoteAddr.String())
					assert.Equal(t, http.StatusBadRequest, verify.Code)
					assert.Contains(t, verify.Body.String(), operatorAddress)
					assert.Contains(t, applied.Body.String(), operatorAddress)
					assert.Empty(t, reloaded)
					requireCommitted(t, mgr, "", elsewhereAddress)
					return
				}
				assert.Equal(t, sourceaccess.LocalCommitOrigin(), verified[0])
				assert.Equal(t, http.StatusOK, verify.Code, verify.Body.String())
				requireCommitted(t, mgr, elsewhereAddress, "")
				require.Len(t, reloaded, 1, applied.Body.String())
				assert.Equal(t, sourceaccess.LocalCommitOrigin().WithForce(commit.form.Get("force") != ""), reloaded[0])
			})
		}
	}
}

// TestDeviceMountHasNoAutomaticRollback asks the mount of another file for each
// action of a commit with automatic rollback, while alice has such a commit of
// the hub's own file open. The manager of the other file is given the hub's
// window on purpose.
//
// VALIDATES: AC-22 -- the server refuses all three with the reason, the other
// file and the hub's window stay as they were, and neither page nor answer
// draws the form, the two buttons or the hub's window. The hub's page draws
// all of them.
// PREVENTS: an accept or an abort on another file that ends the hub's window,
// and a promise of a rollback that nobody makes.
// MUTATION: answer nil from rollbackRefusal, or drop the test of m.file in
// daemonWindow.
func TestDeviceMountHasNoAutomaticRollback(t *testing.T) {
	hub, hubSchema, window := newWindowEditorManager(t)
	other, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
	hubHandler := serveCommits(t, false, hub, hubSchema, nil)
	handler := serveCommits(t, true, other, schema, nil)
	other.SetConfirmWindow(func() *confirm.Window { return window })

	require.NoError(t, hub.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
	opened := postCommit(t, hubHandler, false, actionRoute, url.Values{"action": {"confirmed"}, "seconds": {"3600"}})
	require.Equal(t, http.StatusOK, opened.Code, opened.Body.String())
	require.NoError(t, other.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))

	rollbackParts := []string{`id="graphical-commit-confirmed"`, `id="graphical-commit-accept"`,
		`id="graphical-commit-abort"`, `id="graphical-confirm-status"`}
	drawsNoRollback := func(t *testing.T, body string) {
		t.Helper()
		for _, part := range rollbackParts {
			assert.NotContains(t, body, part)
		}
		assert.Contains(t, body, `id="graphical-commit-now"`)
		assert.Contains(t, body, "This configuration file puts nothing back by itself.")
		assert.Contains(t, body, `hx-post="`+otherPrefix+actionRoute+`"`)
		assert.NotContains(t, body, `hx-post="`+actionRoute+`"`)
	}

	for name, form := range map[string]url.Values{
		"confirmed":        {"action": {"confirmed"}, "seconds": {"60"}},
		"confirmed forced": {"action": {"confirmed"}, "seconds": {"60"}, "force": {"true"}},
		"accept":           {"action": {"accept"}},
		"abort":            {"action": {"abort"}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := postCommit(t, handler, true, actionRoute, form)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, rec.Body.String(), "The configuration file test.conf has no commit with automatic rollback.")
			assert.Contains(t, rec.Body.String(), "the other configuration puts nothing back by itself")
			drawsNoRollback(t, rec.Body.String())

			assert.Equal(t, 1, other.ChangeCount("alice"), "the refused action must keep the candidate")
			requireCommitted(t, other, "10.0.0.250", pendingRouterID)
			state, open := window.Status()
			require.True(t, open, "the hub's window must stay open")
			assert.Equal(t, "alice", state.User)
			requireCommitted(t, hub, pendingRouterID, "")
		})
	}

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequestWithContext(t.Context(), http.MethodGet, otherPrefix+showPathPrefix, http.NoBody))
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	drawsNoRollback(t, page.Body.String())

	hubPage := httptest.NewRecorder()
	hubHandler.ServeHTTP(hubPage, httptest.NewRequestWithContext(t.Context(), http.MethodGet, showPathPrefix, http.NoBody))
	for _, part := range rollbackParts {
		assert.Contains(t, hubPage.Body.String(), part)
	}
}

// TestDeviceCommitLeavesTheHubsWindowOpen commits on the mount of another file
// by each form, while alice has a commit with automatic rollback of the hub's
// own file open. The manager of the other file is given the hub's window on
// purpose.
//
// VALIDATES: AC-22 -- the commit applies to the other file, and the hub's window
// stays open with the same owner and the same deadline.
// PREVENTS: a commit of another file that accepts the hub's pending commit, or
// that the hub's window refuses.
// MUTATION: drop the test of m.file in daemonWindow.
func TestDeviceCommitLeavesTheHubsWindowOpen(t *testing.T) {
	for name, commit := range map[string]struct {
		route string
		form  url.Values
	}{
		"review": {route: reviewRoute, form: url.Values{}},
		"now":    {route: actionRoute, form: url.Values{"action": {"now"}}},
		"forced": {route: actionRoute, form: url.Values{"action": {"now"}, "force": {"true"}}},
	} {
		t.Run(name, func(t *testing.T) {
			hub, hubSchema, window := newWindowEditorManager(t)
			other, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
			hubHandler := serveCommits(t, false, hub, hubSchema, nil)
			handler := serveCommits(t, true, other, schema, nil)
			other.SetConfirmWindow(func() *confirm.Window { return window })

			require.NoError(t, hub.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
			opened := postCommit(t, hubHandler, false, actionRoute, url.Values{"action": {"confirmed"}, "seconds": {"3600"}})
			before, open := window.Status()
			require.True(t, open, opened.Body.String())

			const otherPending = "10.0.0.12"
			require.NoError(t, other.SetValue("alice", []string{"bgp"}, "router-id", otherPending))
			applied := postCommit(t, handler, true, commit.route, commit.form)
			assert.Less(t, applied.Code, http.StatusBadRequest, applied.Body.String())
			requireCommitted(t, other, otherPending, "")

			after, open := window.Status()
			require.True(t, open, "the hub's window must stay open")
			assert.Equal(t, before, after)
			requireCommitted(t, hub, pendingRouterID, otherPending)
		})
	}
}

// scopedCommit is what the scope of a test saw of one commit.
type scopedCommit struct {
	account string
	// applied is true when the file changed while the commit ran.
	applied bool
	// written is what the commit answered, and stored the file after it.
	written, stored string
	err             error
}

// TestCommitScopeRunsOncePerCommit commits through the routes of a mount whose
// manager has a commit scope.
//
// VALIDATES: AC-25 -- each commit, forced or not, enters the scope once with the
// account of the request and runs inside it. The scope hears of a refused
// commit and of an empty one. A verify and a refused rollback never enter it.
// PREVENTS: a commit outside the scope, which nobody records or distributes, and
// one recorded for an account that did not make it.
// The scope gets the content that its own commit wrote, whatever another account
// committed since. A commit that panicked is never shown as one that applied.
// MUTATION: give the scope another account than username, answer "" in place of
// OriginalContent in commitWithOrigin, or start commitErr at nil in
// inCommitScope.
func TestCommitScopeRunsOncePerCommit(t *testing.T) {
	setup := func(t *testing.T) (*EditorManager, http.Handler) {
		t.Helper()
		mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
		return mgr, serveCommits(t, true, mgr, schema, nil)
	}
	now := url.Values{"action": {"now"}}
	committed := func(t *testing.T, mgr *EditorManager) string {
		t.Helper()
		content, err := mgr.committedConfig()
		require.NoError(t, err)
		return string(content)
	}

	t.Run("every commit enters it", func(t *testing.T) {
		mgr, handler := setup(t)
		var seen []scopedCommit
		mgr.SetCommitScope(func(account string, commit func() (string, error)) error {
			before := committed(t, mgr)
			written, err := commit()
			stored := committed(t, mgr)
			seen = append(seen, scopedCommit{account: account, applied: stored != before, written: written, stored: stored, err: err})
			return err
		})
		last := func(t *testing.T, count int) scopedCommit {
			t.Helper()
			require.Len(t, seen, count)
			assert.Equal(t, "alice", seen[count-1].account)
			return seen[count-1]
		}

		require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
		postCommit(t, handler, true, actionRoute, url.Values{"action": {"verify"}})
		postCommit(t, handler, true, actionRoute, url.Values{"action": {"confirmed"}, "seconds": {"60"}})
		require.Empty(t, seen)

		postCommit(t, handler, true, reviewRoute, url.Values{})
		reviewed := last(t, 1)
		assert.True(t, reviewed.applied)
		assert.NoError(t, reviewed.err)
		assert.Equal(t, reviewed.stored, reviewed.written)

		// A password that is no hash is a warning, which blocks until forced.
		require.NoError(t, mgr.SetValue("alice", []string{"system", "authentication", "user", "bob"}, "password", "notahash"))
		blocked := postCommit(t, handler, true, actionRoute, now)
		assert.Equal(t, http.StatusBadRequest, blocked.Code)
		refused := last(t, 2)
		assert.False(t, refused.applied)
		assert.Error(t, refused.err)
		assert.Empty(t, refused.written)

		postCommit(t, handler, true, actionRoute, url.Values{"action": {"now"}, "force": {"true"}})
		forced := last(t, 3)
		assert.True(t, forced.applied)
		assert.NoError(t, forced.err)
		assert.Equal(t, forced.stored, forced.written)

		postCommit(t, handler, true, actionRoute, now)
		empty := last(t, 4)
		assert.False(t, empty.applied)
		assert.Error(t, empty.err)
		assert.Empty(t, empty.written)
	})

	t.Run("each account hears what its own commit wrote", func(t *testing.T) {
		const bobRouterID = "10.0.0.10"
		mgr, handler := setup(t)
		wrote := map[string]string{}
		mgr.SetCommitScope(func(account string, commit func() (string, error)) error {
			written, err := commit()
			if account == "alice" {
				// bob commits before the scope of alice records her commit.
				require.NoError(t, mgr.SetValue("bob", []string{"bgp"}, "router-id", bobRouterID))
				_, bobErr := mgr.CommitNow("bob")
				require.NoError(t, bobErr)
			}
			wrote[account] = written
			return err
		})
		require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
		postCommit(t, handler, true, actionRoute, now)

		require.Len(t, wrote, 2)
		assert.Contains(t, wrote["alice"], pendingRouterID)
		assert.NotContains(t, wrote["alice"], bobRouterID)
		assert.Contains(t, wrote["bob"], bobRouterID)
		assert.Equal(t, committed(t, mgr), wrote["bob"])
	})

	for _, c := range []struct {
		name    string
		scope   CommitScope
		hook    func() error
		applied bool
		status  int
		says    string
	}{
		{name: "it refuses the commit", status: http.StatusBadRequest, says: "another commit is recorded",
			scope: func(string, func() (string, error)) error { return errors.New("another commit is recorded") }},
		{name: "it never runs the commit", status: http.StatusBadRequest, says: "Your changes were not committed.",
			scope: func(string, func() (string, error)) error { return nil }},
		{name: "it runs the commit twice", status: http.StatusOK, applied: true, says: "A second run of the same commit was refused.",
			scope: func(_ string, commit func() (string, error)) error {
				_, first := commit()
				written, second := commit()
				assert.Empty(t, written)
				return errors.Join(first, second)
			}},
		{name: "it recovers a panic of the commit", status: http.StatusBadRequest, says: "The commit did not finish.",
			hook: func() error { panic("injected") },
			scope: func(_ string, commit func() (string, error)) error {
				defer func() { assert.Equal(t, "injected", recover()) }()
				_, err := commit()
				return err
			}},
		{name: "it fails after the commit", status: http.StatusOK, applied: true, says: "warning: the record is not cleared",
			scope: func(_ string, commit func() (string, error)) error {
				if _, err := commit(); err != nil {
					return err
				}
				return errors.New("the record is not cleared")
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mgr, handler := setup(t)
			mgr.SetCommitScope(c.scope)
			mgr.SetCommitHook(c.hook)
			require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
			rec := postCommit(t, handler, true, actionRoute, now)
			assert.Equal(t, c.status, rec.Code)
			assert.Contains(t, rec.Body.String(), c.says)
			if c.applied {
				requireCommitted(t, mgr, pendingRouterID, "")
				return
			}
			requireCommitted(t, mgr, "10.0.0.250", pendingRouterID)
			assert.Equal(t, 1, mgr.ChangeCount("alice"))
		})
	}

	t.Run("it loses the refusal", func(t *testing.T) {
		mgr, handler := setup(t)
		mgr.SetCommitScope(func(_ string, commit func() (string, error)) error {
			if _, err := commit(); err == nil {
				t.Error("the commit must be refused")
			}
			return nil
		})
		require.NoError(t, mgr.SetValue("alice", []string{"system", "authentication", "user", "bob"}, "password", "notahash"))
		rec := postCommit(t, handler, true, actionRoute, now)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "commit blocked:")
		requireCommitted(t, mgr, "", "notahash")
	})
}

// TestAuditOfAMountNamesItsFile commits by both forms and discards, on the mount
// of another file and on the hub's own editor.
//
// VALIDATES: AC-22 -- the detail of each entry of another file starts with the
// name of the file, and that of the hub's own is the change alone.
// PREVENTS: a change of another file that the audit trail shows as one of the
// hub's configuration.
// MUTATION: record detail in place of auditDetail(r, detail) in recordWebAudit.
func TestAuditOfAMountNamesItsFile(t *testing.T) {
	for _, c := range []struct {
		name    string
		mounted bool
		starts  string
	}{{name: "another file", mounted: true, starts: "configuration file test.conf\n"}, {name: "the hub's own"}} {
		t.Run(c.name, func(t *testing.T) {
			mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
			recorder, err := audit.NewMemory(100)
			require.NoError(t, err)
			handler := serveCommits(t, c.mounted, mgr, schema, recorder)

			var commits []string
			for _, commit := range []struct {
				route, routerID string
				form            url.Values
			}{
				{route: actionRoute, routerID: pendingRouterID, form: url.Values{"action": {"now"}}},
				{route: reviewRoute, routerID: "10.0.0.10", form: url.Values{}},
			} {
				require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", commit.routerID))
				change, err := mgr.Diff("alice")
				require.NoError(t, err)
				require.Contains(t, change, commit.routerID)
				commits = append(commits, c.starts+change)
				postCommit(t, handler, c.mounted, commit.route, commit.form)
				requireCommitted(t, mgr, commit.routerID, "")
			}
			require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.11"))
			dropped, err := mgr.discardDiff("alice")
			require.NoError(t, err)
			require.Contains(t, dropped, "10.0.0.11")
			postCommit(t, handler, c.mounted, "/config/discard", url.Values{})

			details := func(action string) []string {
				var found []string
				for _, entry := range recorder.Query(audit.Filter{Action: action}) {
					assert.Equal(t, "alice", entry.Actor)
					found = append(found, entry.Detail)
				}
				return found
			}
			assert.ElementsMatch(t, commits, details(audit.ActionConfigCommit))
			assert.Equal(t, []string{c.starts + dropped}, details(audit.ActionConfigDiscard))
		})
	}
}

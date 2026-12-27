package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	_ "github.com/ze-software/ze/internal/component/bgp/yang" // Register BGP YANG for editor tests.
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/hub/yang"   // Required by ze-bgp-conf.yang.
	_ "github.com/ze-software/ze/internal/component/iface/yang" // Register interface YANG for scoped terminal tests.
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
)

// VALIDATES: AC-3 (edit command updates breadcrumb + content), AC-15 (POST /cli dispatches command).
// PREVENTS: CLI bar command parsing fails on simple input.
func TestCLIBarCommandParsing(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantVerb string
		wantArgs []string
	}{
		{
			name:     "simple verb",
			input:    "show",
			wantVerb: "show",
			wantArgs: nil,
		},
		{
			name:     "verb with args",
			input:    "edit bgp peer",
			wantVerb: "edit",
			wantArgs: []string{"bgp", "peer"},
		},
		{
			name:     "set with value",
			input:    "set remote-as 65002",
			wantVerb: "set",
			wantArgs: []string{"remote-as", "65002"},
		},
		{
			name:     "quoted argument",
			input:    `set description "my peer"`,
			wantVerb: "set",
			wantArgs: []string{"description", "my peer"},
		},
		{
			name:     "leading spaces",
			input:    "   show bgp",
			wantVerb: "show",
			wantArgs: []string{"bgp"},
		},
		{
			name:     "trailing spaces",
			input:    "top   ",
			wantVerb: "top",
			wantArgs: nil,
		},
		{
			name:     "empty input",
			input:    "",
			wantVerb: "",
			wantArgs: nil,
		},
		{
			name:     "whitespace only",
			input:    "   ",
			wantVerb: "",
			wantArgs: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := parseCLICommand(tt.input)
			assert.Equal(t, tt.wantVerb, cmd.Verb)
			if tt.wantArgs == nil {
				assert.Empty(t, cmd.Args)
			} else {
				assert.Equal(t, tt.wantArgs, cmd.Args)
			}
		})
	}
}

// VALIDATES: AC-2 (CLI bar prompt matches breadcrumb path).
// PREVENTS: Prompt format diverges from spec.
func TestCLIBarPromptSync(t *testing.T) {
	tests := []struct {
		name       string
		path       []string
		wantPrompt string
	}{
		{
			name:       "root",
			path:       nil,
			wantPrompt: "ze# ",
		},
		{
			name:       "single segment",
			path:       []string{"bgp"},
			wantPrompt: "ze[bgp]# ",
		},
		{
			name:       "nested path",
			path:       []string{"bgp", "peer", "192.168.1.1"},
			wantPrompt: "ze[bgp peer 192.168.1.1]# ",
		},
		{
			name:       "empty slice",
			path:       []string{},
			wantPrompt: "ze# ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatCLIPrompt(tt.path)
			assert.Equal(t, tt.wantPrompt, got)
		})
	}
}

// setupCLITest creates an EditorManager with a test config file for CLI handler tests.
// Returns the manager, its YANG schema and parsed fixture tree, and the renderer.
func setupCLITest(t *testing.T) (*EditorManager, *config.Schema, *config.Tree, *Renderer) {
	t.Helper()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	configContent := `bgp {
    router-id 1.2.3.4;
    session {
        asn {
            local 65001;
        }
    }
    peer fixture-peer {
        connection {
            local {
                ip auto;
            }
            remote {
                ip 192.168.1.1;
            }
        }
        session {
            asn {
                remote 65002;
            }
        }
    }
}
`
	require.NoError(t, os.WriteFile(configPath, []byte(configContent), 0o644))

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(configContent)
	require.NoError(t, err)
	store := testConfigStore(t, configPath)
	mgr := NewEditorManager(store, configPath, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })

	renderer, err := newHubRenderer()
	require.NoError(t, err)

	return mgr, schema, tree, renderer
}

func setupCLITerminalYANGTest(t *testing.T) (*EditorManager, *config.Schema, *config.Tree, string) {
	t.Helper()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(terminalScopedConfig), 0o644))

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(terminalScopedConfig)
	require.NoError(t, err)

	store := testConfigStore(t, configPath)
	mgr := NewEditorManager(store, configPath, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })

	return mgr, schema, tree, configPath
}

func runTerminalCommand(t *testing.T, handler http.HandlerFunc, command string) terminalResponse {
	t.Helper()

	body := url.Values{"command": {command}}
	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/terminal", body)
	handler.ServeHTTP(w, r)

	require.Equal(t, http.StatusOK, w.Code)

	var resp terminalResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp
}

func runTerminalCommandForm(t *testing.T, handler http.HandlerFunc, values url.Values) terminalResponse {
	t.Helper()

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/terminal", values)
	handler.ServeHTTP(w, r)

	require.Equal(t, http.StatusOK, w.Code)

	var resp terminalResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp
}

type fakeCommandCompleter struct {
	seenInput string
	items     []contract.Completion
}

func (f *fakeCommandCompleter) Complete(input string) []contract.Completion {
	f.seenInput = input
	return f.items
}

func (f *fakeCommandCompleter) CompleteChecked(input string) ([]contract.Completion, error) {
	return f.Complete(input), nil
}

func (*fakeCommandCompleter) Explain(string) (string, bool) {
	return "", false
}

// authedRequest creates a request with a username in context for handler tests.
func authedRequest(t *testing.T, method, target string, body url.Values) *http.Request {
	var r *http.Request
	if body != nil {
		r = httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	}

	r = r.WithContext(context.WithValue(r.Context(), ctxKeyUsername, "testuser"))

	return r
}

// VALIDATES: AC-3 (edit command updates breadcrumb + content).
// PREVENTS: Edit command returns error for valid schema path.
func TestCLIBarEditUpdatesContext(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"edit bgp"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)

	respBody := w.Body.String()
	assert.Contains(t, respBody, `id="content-area"`)
	assert.Contains(t, respBody, `id="breadcrumb-bar"`)
	assert.Contains(t, respBody, `id="cli-prompt"`)
	assert.Contains(t, respBody, "ze[bgp]# ")
	assert.Contains(t, respBody, "bgp")
}

// VALIDATES: AC-4 (set command updates value and returns notification).
// PREVENTS: Set command fails silently.
func TestCLIBarSetUpdatesNotification(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"set router-id 5.6.7.8"},
		"path":    {"bgp"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	r.Header.Set("HX-Request", "true")
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

// VALIDATES: AC-5 (show command renders config output).
// PREVENTS: Show command returns empty content.
func TestCLIBarShowRendersOutput(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	// Create a session first so ContentAtPath works.
	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"show"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `class="config-output"`)
}

// VALIDATES: AC-6 (top command clears context to root).
// PREVENTS: Top command returns non-root breadcrumb.
func TestCLIBarTopClearsContext(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"top"},
		"path":    {"bgp/peer"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "ze# ")
	assert.Contains(t, w.Body.String(), `id="content-area"`)
}

// VALIDATES: AC-7 (up command navigates to parent).
// PREVENTS: Up command does not change path.
func TestCLIBarUpNavigates(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"up"},
		"path":    {"bgp/peer"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	// Path was bgp/peer, after "up" should be bgp.
	assert.Contains(t, w.Body.String(), "ze[bgp]# ")
}

// VALIDATES: AC-8 (autocomplete returns candidates).
// PREVENTS: Autocomplete endpoint returns empty or errors.
func TestCLIBarAutocomplete(t *testing.T) {
	completer := newCompleter(t)

	handler := HandleCLIComplete(completer, nil, nil)

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodGet, "/cli/complete?input=ed", nil)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var items []struct {
		Text        string `json:"text"`
		Description string `json:"description"`
		Type        string `json:"type"`
	}
	err := json.NewDecoder(w.Body).Decode(&items)
	require.NoError(t, err)
	assert.NotEmpty(t, items, "autocomplete should return candidates for 'ed'")

	// "edit" should be among the completions.
	found := false
	for _, item := range items {
		if item.Text == "edit" {
			found = true
			break
		}
	}
	assert.True(t, found, "expected 'edit' in completions")
}

// VALIDATES: AC-10 (mode toggle switches to terminal mode).
// PREVENTS: Toggle returns error or wrong content.
func TestTerminalModeToggle(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLIModeToggle(mgr, schema, renderer)

	body := url.Values{
		"mode": {"terminal"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/mode", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `class="terminal-container"`)
	assert.Contains(t, w.Body.String(), `id="terminal-scrollback"`)
	assert.Contains(t, w.Body.String(), `id="terminal-input"`)
}

// VALIDATES: AC-12 (terminal endpoint returns JSON with output and feedback).
// PREVENTS: Terminal command returns wrong format.
func TestTerminalModeCommand(t *testing.T) {
	mgr, schema, tree, _ := setupCLITest(t)

	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)

	body := url.Values{
		"command": {"help"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/terminal", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")

	var resp terminalResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Contains(t, resp.Output, "commands:")
}

// TestTerminalModeOperationalSwitching verifies that the Web CLI mirrors the
// SSH CLI mode grammar: exit enters operational mode, configure returns to
// config mode, and run executes one operational command without switching.
//
// VALIDATES: web terminal implements exit/configure/run operational mode.
// PREVENTS: Web CLI being config-only while SSH supports operational mode.
func TestTerminalModeOperationalSwitching(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	var seen []string
	dispatch := func(_ context.Context, caller plugin.CallerIdentity, command string) (*plugin.Response, error) {
		seen = append(seen, command+"|"+caller.Username+"|"+caller.RemoteAddr)
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"namespaces":[{"namespace":"test","count":1}]}`)), nil
	}
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, dispatch, nil, nil)

	exitResp := runTerminalCommandForm(t, handler, url.Values{"command": {"exit"}, "mode": {"config"}})
	assert.Equal(t, terminalModeOperational, exitResp.Mode)
	assert.Equal(t, "ze> ", exitResp.Prompt)

	opsResp := runTerminalCommandForm(t, handler, url.Values{"command": {"show event namespaces | json"}, "mode": {"operational"}})
	assert.Equal(t, terminalModeOperational, opsResp.Mode)
	assert.Contains(t, opsResp.Output, `"namespace"`)
	assert.Equal(t, []string{"show event namespaces | json|testuser|192.0.2.1:1234"}, seen, "the terminal dispatches the line as typed")

	configResp := runTerminalCommandForm(t, handler, url.Values{"command": {"configure"}, "mode": {"operational"}})
	assert.Equal(t, terminalModeConfig, configResp.Mode)
	assert.Equal(t, "ze# ", configResp.Prompt)
	assert.Contains(t, configResp.Output, "bgp")

	runResp := runTerminalCommandForm(t, handler, url.Values{"command": {"run show event namespaces | json"}, "mode": {"config"}})
	assert.Equal(t, terminalModeConfig, runResp.Mode)
	assert.Contains(t, runResp.Output, `"namespace"`)
	assert.Len(t, seen, 2)
	assert.Equal(t, "show event namespaces | json|testuser|192.0.2.1:1234", seen[1], "run dispatches the line after it as typed")
}

// TestCLICompleteOperationalMode verifies that terminal mode requests command
// completions from the operational command tree.
//
// VALIDATES: operational mode and config-mode run completions match SSH mode behavior.
// PREVENTS: Tab completion staying config-only in the Web CLI.
func TestCLICompleteOperationalMode(t *testing.T) {
	mgr, schema, _, _ := setupCLITest(t)
	cmdComp := &fakeCommandCompleter{
		items: []contract.Completion{{Text: "show", ShortHelp: "show command", Type: "command"}},
	}
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), cmdComp, mgr, schema)

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodGet, "/cli/complete?input=sh&mode=operational", nil)
	handler.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "sh", cmdComp.seenInput)
	assert.Contains(t, w.Body.String(), `"show"`)

	w = httptest.NewRecorder()
	r = authedRequest(t, http.MethodGet, "/cli/complete?input=run+sh&mode=config", nil)
	handler.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "sh", cmdComp.seenInput)
}

// TestCLICompleteOperationalIncludesPluginCommand proves a plugin-registered
// command, once merged into the operational command tree, is offered by the web
// /cli/complete endpoint -- the real merge + real command completer + the exact
// production HTTP handler + the JSON contract the browser consumes.
//
// VALIDATES: AC-1 -- plugin commands appear in interactive (web) tab-completion.
// PREVENTS: plugin commands that dispatch but never surface in web completion
// (the gap this spec closes: the tree was built YANG-only).
func TestCLICompleteOperationalIncludesPluginCommand(t *testing.T) {
	mgr, schema, _, _ := setupCLITest(t)

	// A YANG-derived tree has a "show" grouping node; inject a plugin command
	// under it through command.MergeCommandPaths, as the `ze cli` client grafts
	// the rows of `system command list`.
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{}},
	}}
	command.MergeCommandPaths(tree, []command.CommandEntry{
		{Name: "show myplugin thing", ShortHelp: "A plugin command"},
	})
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), cli.NewCommandCompleter(tree), mgr, schema)

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodGet, "/cli/complete?input=show+myplugin+&mode=operational", nil)
	handler.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)

	var items []struct {
		Text        string `json:"text"`
		Description string `json:"description"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
	found := false
	for _, it := range items {
		if it.Text == "thing" && it.Description == "A plugin command" {
			found = true
		}
	}
	assert.True(t, found, "plugin command 'thing' missing from web completion: %s", w.Body.String())
}

// VALIDATES: integrated web CLI enforces profile RBAC before config mutations.
// PREVENTS: read-only web users bypassing /config/* guards through POST /cli.
func TestCLIBarRBACDeny(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)
	store := authz.NewStore()
	store.AddProfile(testReadOnlyProfile())
	store.AssignProfiles("testuser", []string{"read-only"})
	authorizer := authz.StoreAuthorizer{Store: store}
	handler := HandleCLICommandWithAuthorizer(mgr, schema, renderer, authorizer)

	body := url.Values{
		"command": {"set router-id 10.0.0.2"},
		"path":    {"bgp"},
	}
	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, 0, mgr.ChangeCount("testuser"))
}

// PREVENTS: terminal-mode web config commands bypassing profile RBAC.
func TestTerminalModeRBACDeny(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	store := authz.NewStore()
	store.AddProfile(testReadOnlyProfile())
	store.AssignProfiles("testuser", []string{"read-only"})
	authorizer := authz.StoreAuthorizer{Store: store}
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, authorizer, nil)

	body := url.Values{"command": {"set router-id 10.0.0.2"}}
	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/terminal", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, 0, mgr.ChangeCount("testuser"))
}

// Check both ways to enter the terminal and a client claiming it already did.
func TestWebConfigEntryDenied(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	store := authz.NewStore()
	store.AddProfile(testReadOnlyProfile())
	store.AssignProfiles("testuser", []string{"read-only"})
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, authz.StoreAuthorizer{Store: store}, nil)
	for _, form := range []url.Values{
		{"mode": {"operational"}, "command": {"configure"}},
		{"mode": {"operational"}, "command": {"edit bgp"}},
		{"mode": {"config"}, "command": {"show"}},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authedRequest(t, http.MethodPost, "/cli/terminal", form))
		assert.Equal(t, http.StatusForbidden, w.Code, form)
		assert.NotContains(t, w.Body.String(), "ze#")
	}

	// A denied editor doesn't end the user's operational session.
	dispatch := func(_ context.Context, caller plugin.CallerIdentity, command string) (*plugin.Response, error) {
		assert.Equal(t, "testuser", caller.Username)
		assert.Equal(t, "show version", command)
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"version":"allowed"}`)), nil
	}
	ops := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, dispatch, authz.StoreAuthorizer{Store: store}, nil)
	resp := runTerminalCommandForm(t, ops, url.Values{"mode": {"operational"}, "command": {"show version"}})
	assert.Equal(t, "ze> ", resp.Prompt)
	assert.Contains(t, resp.Output, "allowed")
}

func TestWebConfigEntrySessionPolicy(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)
	store := authz.NewStore()
	store.AddProfile(testReadOnlyProfile())
	store.AssignProfiles("testuser", []string{"read-only"})
	policy := authz.StoreAuthorizer{Store: store}
	page := HandleCLIPageHTTP(renderer, false, mgr)
	complete := HandleCLICompleteWithCommandCompleter(newCompleter(t), &fakeCommandCompleter{}, mgr, schema)
	stream := HandleCLITerminalStream(mgr, http.NotFoundHandler(), nil)
	for _, tc := range []struct {
		handler http.Handler
		url     string
		body    url.Values
	}{
		{page, "/cli?history=1&mode=config", nil},
		{page, "/cli?command=load", nil},
		{complete, "/cli/complete?mode=config&input=show", nil},
		{complete, "/cli/complete?mode=operational&input=edit+bgp", nil},
		{HandleCLIModeToggle(mgr, schema, renderer), "/cli/mode", url.Values{"mode": {"terminal"}}},
		{HandleCLICommand(mgr, schema, renderer), "/cli", url.Values{"command": {"show"}}},
		{stream, "/cli/stream", url.Values{"mode": {"config"}, "command": {"run show version"}}},
	} {
		method := http.MethodGet
		if tc.body != nil {
			method = http.MethodPost
		}
		r := authedRequest(t, method, tc.url, tc.body)
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, r.WithContext(plugin.WithCallerAuthorizer(r.Context(), policy)))
		assert.Equal(t, http.StatusForbidden, w.Code, tc.url)
	}
	r := authedRequest(t, http.MethodGet, "/cli", nil)
	w := httptest.NewRecorder()
	page.ServeHTTP(w, r.WithContext(plugin.WithCallerAuthorizer(r.Context(), policy)))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `id="cli-mode" class="is-hidden">operational<`)
}

// PREVENTS: terminal-mode web commits bypassing the unified audit trail.
func TestTerminalModeCommitAuditRecord(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "10.0.0.2"))
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, recorder)

	resp := runTerminalCommand(t, handler, "commit now")
	require.Equal(t, "commit successful", resp.Output)

	entries := recorder.Query(audit.Filter{Action: audit.ActionConfigCommit})
	require.Len(t, entries, 1)
	assert.Equal(t, "testuser", entries[0].Actor)
	assert.Equal(t, audit.Web, entries[0].Surface)
	assert.Contains(t, entries[0].Detail, "10.0.0.2")
}

// PREVENTS: terminal-mode web discards bypassing the unified audit trail.
func TestTerminalModeDiscardAuditRecord(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "10.0.0.2"))
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, recorder)

	resp := runTerminalCommand(t, handler, "discard")
	require.Equal(t, "changes discarded", resp.Output)

	entries := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, entries, 1)
	assert.Equal(t, "testuser", entries[0].Actor)
	assert.Equal(t, audit.Web, entries[0].Surface)
	assert.Contains(t, entries[0].Detail, "10.0.0.2")
}

// PREVENTS: Pipe operators broken or missing in the web CLI terminal.
// Covers every pipe filter type that ApplyPipeFilter and the web CLI handle.
func TestTerminalPipes(t *testing.T) {
	tests := []struct {
		name        string
		command     string
		wantErr     string
		wantContain string
		wantAbsent  string
	}{
		{
			name:        "format tree",
			command:     "show bgp | format tree",
			wantContain: "router-id",
			wantAbsent:  "interface",
		},
		{
			name:        "format config",
			command:     "show bgp | format config",
			wantContain: "set bgp",
			wantAbsent:  "interface",
		},
		{
			name:    "format unknown",
			command: "show | format bogus",
			wantErr: "unknown format: bogus",
		},
		{
			name:        "match filters lines",
			command:     "show bgp | match session",
			wantContain: "session",
			wantAbsent:  "router-id",
		},
		{
			name:        "head limits output",
			command:     "show bgp | head 2",
			wantContain: "router-id",
		},
		{
			name:    "head default (no arg)",
			command: "show bgp | head",
		},
		{
			name:    "tail limits output",
			command: "show bgp | tail 2",
		},
		{
			name:    "tail default (no arg)",
			command: "show bgp | tail",
		},
		{
			name:       "compare uses real diff",
			command:    "show bgp | compare",
			wantAbsent: "+ router-id",
		},
		{
			name:        "format tree then match",
			command:     "show bgp | format tree | match session",
			wantContain: "session",
		},
		{
			name:        "match then head",
			command:     "show bgp | match session | head 1",
			wantContain: "session",
		},
		{
			name:    "unknown pipe operator",
			command: "show bgp | nosuch",
			wantErr: "unknown pipe filter: nosuch",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
			_, err := mgr.GetOrCreate("testuser")
			require.NoError(t, err)

			handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)

			body := url.Values{"command": {tt.command}}
			w := httptest.NewRecorder()
			r := authedRequest(t, http.MethodPost, "/cli/terminal", body)
			handler.ServeHTTP(w, r)

			assert.Equal(t, http.StatusOK, w.Code)

			var resp terminalResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

			if tt.wantErr != "" {
				assert.Contains(t, resp.Output, tt.wantErr)
				return
			}
			assert.NotContains(t, resp.Output, "pipe error", "pipe must not error")
			if tt.wantContain != "" {
				assert.Contains(t, resp.Output, tt.wantContain)
			}
			if tt.wantAbsent != "" {
				assert.NotContains(t, resp.Output, tt.wantAbsent)
			}
		})
	}
}

// PREVENTS: compare verb and compare pipe ignoring the target argument.
func TestTerminalCompareTargets(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)

	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	// Make a change so compare has something to show.
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9"))

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)

	tests := []struct {
		name        string
		command     string
		wantContain string
		wantErr     string
	}{
		{
			name:        "compare defaults to confirmed",
			command:     "compare",
			wantContain: "router-id",
		},
		{
			name:        "compare confirmed shows diff",
			command:     "compare confirmed",
			wantContain: "router-id",
		},
		{
			name:    "compare saved without draft",
			command: "compare saved",
			wantErr: "no saved draft",
		},
		{
			name:        "show pipe compare confirmed",
			command:     "show bgp | compare",
			wantContain: "router-id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := url.Values{"command": {tt.command}}
			w := httptest.NewRecorder()
			r := authedRequest(t, http.MethodPost, "/cli/terminal", body)
			handler.ServeHTTP(w, r)

			assert.Equal(t, http.StatusOK, w.Code)

			var resp terminalResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

			if tt.wantErr != "" {
				assert.Contains(t, resp.Output, tt.wantErr)
				return
			}
			assert.Contains(t, resp.Output, tt.wantContain)
		})
	}
}

const terminalScopedConfig = `bgp {
    router-id 1.2.3.4;
    session {
        asn {
            local 65001;
        }
    }
}
interface {
    backend kernel;
    ethernet eth0 {
        mac {
            address 00:11:22:33:44:55;
        }
        description "committed uplink";
    }
}
`

// VALIDATES: terminal show renders the user's working tree and keeps show <path> scoped.
// PREVENTS: Web terminal show returning committed config or unrelated sections.
func TestTerminalShowUsesWorkingTreeAtPath(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9"))
	require.NoError(t, mgr.SetValue("testuser", []string{"interface", "ethernet", "eth0"}, "description", "working uplink"))

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)
	resp := runTerminalCommand(t, handler, "show bgp")

	assert.Contains(t, resp.Output, "9.9.9.9")
	assert.NotContains(t, resp.Output, "1.2.3.4")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "working uplink")
}

// VALIDATES: show <path> | compare confirmed/committed only diffs that path.
// PREVENTS: Path-scoped compare leaking unrelated top-level sections.
func TestTerminalCompareCommittedScopesToShowPath(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)

	require.NoError(t, mgr.SetValue("testuser", []string{"interface", "ethernet", "eth0"}, "description", "working uplink"))
	resp := runTerminalCommand(t, handler, "show bgp | compare confirmed")
	assert.Empty(t, resp.Output, "the shared CLI prunes an unchanged subtree")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "working uplink")

	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9"))
	resp = runTerminalCommand(t, handler, "show bgp | compare committed")
	assert.Contains(t, resp.Output, "router-id")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "working uplink")
}

// VALIDATES: show <path> | compare saved diffs the working tree against the saved draft at that path.
// PREVENTS: Saved-draft compare falling back to a full-tree diff.
func TestTerminalCompareSavedScopesToShowPath(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "8.8.8.8"))
	require.NoError(t, mgr.SetValue("testuser", []string{"interface", "ethernet", "eth0"}, "description", "draft uplink"))
	require.NoError(t, mgr.SaveDraft("testuser"))

	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9"))
	require.NoError(t, mgr.SetValue("testuser", []string{"interface", "ethernet", "eth0"}, "description", "working uplink"))

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)
	resp := runTerminalCommand(t, handler, "show bgp | compare saved")

	assert.Contains(t, resp.Output, "router-id")
	assert.Contains(t, resp.Output, "* router-id 9.9.9.9", "the shared tree diff marks the replacement value")
	assert.Contains(t, resp.Output, "9.9.9.9")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "uplink")

	resp = runTerminalCommand(t, handler, "show bgp | compare saved | format config")
	assert.Contains(t, resp.Output, "set bgp router-id")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "uplink")
	// Select the baseline independently: equality to this target is empty,
	// while the same working value still differs from committed.
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "8.8.8.8"))
	assert.Empty(t, runTerminalCommand(t, handler, "show bgp | compare saved").Output)
	assert.Contains(t, runTerminalCommand(t, handler, "show bgp | compare confirmed").Output, "8.8.8.8")

}

// VALIDATES: show <path> | compare rollback N diffs against rollback N at that path.
// PREVENTS: Rollback compare returning unsupported or diffing unrelated config.
func TestTerminalCompareRollbackScopesToShowPath(t *testing.T) {
	mgr, schema, tree, configPath := setupCLITerminalYANGTest(t)
	_, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)

	backupContent := strings.ReplaceAll(terminalScopedConfig, "1.2.3.4", "7.7.7.7")
	backupContent = strings.ReplaceAll(backupContent, "committed uplink", "rollback uplink")
	require.NoError(t, mgr.store.WriteVersion(configPath, []byte(backupContent), time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)))

	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9"))
	require.NoError(t, mgr.SetValue("testuser", []string{"interface", "ethernet", "eth0"}, "description", "working uplink"))

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)
	resp := runTerminalCommand(t, handler, "show bgp | compare rollback 1")

	assert.Contains(t, resp.Output, "router-id")
	assert.Contains(t, resp.Output, "* router-id 9.9.9.9", "the shared tree diff marks the replacement value")
	assert.Contains(t, resp.Output, "9.9.9.9")
	assert.NotContains(t, resp.Output, "interface")
	assert.NotContains(t, resp.Output, "uplink")
	// Select the baseline independently: equality to this target is empty,
	// while the same working value still differs from committed.
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "7.7.7.7"))
	assert.Empty(t, runTerminalCommand(t, handler, "show bgp | compare rollback 1").Output)
	assert.Contains(t, runTerminalCommand(t, handler, "show bgp | compare confirmed").Output, "7.7.7.7")

}

// VALIDATES: AC-13 (toggle back from terminal restores integrated mode).
// PREVENTS: Toggle back returns terminal content.
func TestIntegratedModeRestore(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLIModeToggle(mgr, schema, renderer)

	body := url.Values{
		"mode": {"integrated"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli/mode", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `id="content-area"`)
	// Should NOT contain terminal-specific content.
	assert.NotContains(t, w.Body.String(), `class="terminal-container"`)
}

// VALIDATES: AC-15 (unauthenticated requests rejected).
// PREVENTS: CLI endpoints accessible without auth.
func TestCLIBarRequiresAuth(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"show"},
	}

	w := httptest.NewRecorder()
	// No auth context.
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/cli", strings.NewReader(body.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// VALIDATES: Input validation (command too long is rejected).
// PREVENTS: Oversized commands cause resource exhaustion.
func TestCLIBarCommandTooLong(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	longCommand := strings.Repeat("a", maxCommandLength+1)
	body := url.Values{
		"command": {longCommand},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// VALIDATES: Unknown command returns error notification.
// PREVENTS: Unknown commands silently ignored.
func TestCLIBarUnknownCommand(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	body := url.Values{
		"command": {"foobar"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "unknown command: foobar")
}

// VALIDATES: Method not allowed on wrong HTTP method.
// PREVENTS: GET requests processed as POST.
func TestCLIBarMethodNotAllowed(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodGet, "/cli", nil)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
}

// VALIDATES: AC-14 (delete command removes value and redirects).
// PREVENTS: Delete command fails silently or does not call DeleteValue.
func TestCLIBarDelete(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	// First set a value so there is something to delete.
	err := mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err, "precondition: set value before delete")

	body := url.Values{
		"command": {"delete router-id"},
		"path":    {"bgp"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	// Non-HTMX delete redirects via htmxRedirect (303 See Other).
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Contains(t, w.Header().Get("Location"), "/config/edit/",
		"delete must redirect to config edit path")
}

// VALIDATES: AC-9 (commit command applies changes).
// PREVENTS: Commit command returns error for valid session with changes.
// TestTerminalModeCommitGrammar proves the web terminal parses the commit
// grammar every editor shares and refuses the old forms.
//
// VALIDATES: spec-session-editor-file-mode-parity AC-27, AC-28, AC-29 (web):
// `commit` alone names the subcommands, `commit force` is refused as a
// modifier, `force` on accept is refused, `confirm` is unknown, and only
// `commit now` applies; no refusal records a commit in the audit trail.
// PREVENTS: the web terminal committing on any text that starts with `commit`.
func TestTerminalModeCommitGrammar(t *testing.T) {
	mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "10.0.0.2"))
	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, recorder)

	refused := map[string]string{
		"commit":              "commit now",
		"commit bogus":        "commit verify",
		"commit force":        "modifier",
		"commit accept force": "takes no force",
		"commit accept":       "no confirmed commit is pending",
		"commit abort":        "no confirmed commit is pending",
		"confirm":             "unknown",
	}
	for input, want := range refused {
		resp := runTerminalCommand(t, handler, input)
		assert.Contains(t, resp.Output, want, input)
		assert.NotEqual(t, "commit successful", resp.Output, input)
	}
	assert.Equal(t, 1, mgr.ChangeCount("testuser"), "a refused commit applied the change")
	assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigCommit}), "a refused commit was audited")

	resp := runTerminalCommand(t, handler, "commit now")
	require.Equal(t, "commit successful", resp.Output)
	assert.Equal(t, 0, mgr.ChangeCount("testuser"))
}

func TestCLIBarCommit(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)

	handler := HandleCLICommand(mgr, schema, renderer)

	// Set a value so there are pending changes to commit.
	err := mgr.SetValue("testuser", []string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err, "precondition: set value before commit")
	assert.Equal(t, 1, mgr.ChangeCount("testuser"), "precondition: the edit must be pending")

	body := url.Values{
		"command": {"commit now"},
		"path":    {"bgp"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/config/edit/", w.Header().Get("Location"))
	assert.Zero(t, mgr.ChangeCount("testuser"), "the applied edit must no longer be pending")

	committed, err := mgr.committedConfig()
	require.NoError(t, err)
	tree, err := config.ParseTreeForValidation(string(committed))
	require.NoError(t, err, "the complete committed configuration must parse")
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	routerID, exists := bgp.Get("router-id")
	require.True(t, exists)
	assert.Equal(t, "5.6.7.8", routerID, "the requested edit must be published")
}

// TestCLIBarCommitRefusalIsAnError proves a commit the SSH editor's
// validation refuses reaches the CLI bar as an error notification carrying the
// refusal, and never as the redirect a successful commit answers with. Method:
// a password that is not a bcrypt hash is a validation warning, so a plain
// `commit now` is refused and the change stays pending.
func TestCLIBarCommitRefusalIsAnError(t *testing.T) {
	mgr, schema, _, renderer := setupCLITest(t)
	handler := HandleCLICommand(mgr, schema, renderer)

	require.NoError(t, mgr.SetValue("testuser", []string{"system", "authentication", "user", "bob"}, "password", "notahash"))
	changes := mgr.ChangeCount("testuser")

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", url.Values{"command": {"commit now"}})
	handler.ServeHTTP(w, r)

	require.Equal(t, http.StatusOK, w.Code, "a refused commit redirected as if it had committed")
	assert.Contains(t, w.Body.String(), "notification-error")
	assert.Contains(t, w.Body.String(), "commit blocked: ")
	assert.Equal(t, changes, mgr.ChangeCount("testuser"), "a refused commit applied the change")
}

// VALIDATES: AC-9 (discard command clears pending changes and redirects).
// PREVENTS: Discard command fails or does not redirect.
func TestCLIBarDiscard(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	handler := HandleCLICommand(mgr, schema, renderer)

	// Set a value so the user has a draft to discard.
	err = mgr.SetValue("testuser", []string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err, "precondition: set value before discard")

	body := url.Values{
		"command": {"discard"},
	}

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodPost, "/cli", body)
	handler.ServeHTTP(w, r)

	require.NotContains(t, w.Body.String(), "error:")
	assert.Zero(t, mgr.ChangeCount("testuser"))
	view, viewErr := mgr.viewTree("testuser")
	require.NoError(t, viewErr)
	value, present := view.GetContainer("bgp").Get("router-id")
	require.True(t, present)
	assert.Equal(t, "1.2.3.4", value)

	// Non-HTMX discard redirects via htmxRedirect (303 See Other).
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/config/edit/", w.Header().Get("Location"),
		"discard must redirect to config edit root")
}

// VALIDATES: buildConfigEditURL constructs correct URLs.
// PREVENTS: Malformed redirect URLs.
func TestBuildConfigEditURL(t *testing.T) {
	tests := []struct {
		name string
		path []string
		want string
	}{
		{name: "root", path: nil, want: "/config/edit/"},
		{name: "single", path: []string{"bgp"}, want: "/config/edit/bgp/"},
		{name: "nested", path: []string{"bgp", "peer"}, want: "/config/edit/bgp/peer/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, buildConfigEditURL(tt.path))
		})
	}
}

// TestCLICompleteSendsSummaryNotExplanation proves AC-5 on the web completion
// endpoint: the JSON `description` key carries the one-line summary the command
// node declares, and never the long explanation. The dropdown renders one line
// for each candidate (assets/cli.js, showCompletions), so an explanation there
// is a paragraph in a list row.
//
// It drives the production handler over the real command completer, because the
// JSON payload is built from whatever that completer answers.
//
// PREVENTS: a later edit routing Node.Description into the candidate line.
func TestCLICompleteSendsSummaryNotExplanation(t *testing.T) {
	mgr, schema, _, _ := setupCLITest(t)

	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"peer": {
				Name:        "peer",
				ShortHelp:   "Show one line for each peer.",
				Description: "The state column is the FSM state.\nThe counts are prefixes received.",
			},
		}},
	}}
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), cli.NewCommandCompleter(tree), mgr, schema)

	w := httptest.NewRecorder()
	r := authedRequest(t, http.MethodGet, "/cli/complete?input=show+&mode=operational", nil)
	handler.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)

	var items []struct {
		Text        string `json:"text"`
		Description string `json:"description"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))

	found := false
	for _, it := range items {
		if it.Text != "peer" {
			continue
		}
		found = true
		assert.Equal(t, "Show one line for each peer.", it.Description,
			"the candidate line carries the summary, verbatim")
		assert.NotContains(t, it.Description, "\n",
			"a candidate line is one line")
	}
	assert.True(t, found, "peer missing from web completion: %s", w.Body.String())
}

// newCompleter builds the CLI completer, and FAILS the test when the module set
// this test binary registers does not resolve.
func newCompleter(t testing.TB) *cli.Completer {
	t.Helper()
	completer, err := cli.NewCompleter()
	if err != nil {
		t.Fatalf("cli.NewCompleter: %v", err)
	}
	return completer
}

// TestWebCompletionPerUserTree proves AC-1 of the config-reference-completion
// spec: two web users whose candidate configs differ complete at the same time
// through ONE handler and ONE completer, the way the hub wires them, and each
// sees only the list keys of their own tree.
//
// Method: alice and bob each create different peers in their own session.
// Goroutines for both users then request `set bgp peer ` completion
// concurrently. Run under -race, a completer that stores the tree between calls
// is a data race; without -race, it hands one user the other's keys.
//
// PREVENTS: per-request state stored on the completer every user shares.
func TestWebCompletionPerUserTree(t *testing.T) {
	mgr, schema, _, _ := setupCLITest(t)
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), nil, mgr, schema)

	// Each user creates two peers of their own: a list holding a single entry
	// completes nothing (listKeyCompletions auto-selects it), whichever tree
	// the file seeded the session with.
	own := map[string]string{"alice": "alice-peer", "bob": "bob-peer"}
	for user, peer := range own {
		require.NoError(t, mgr.CreateEntry(user, []string{"bgp", "peer", peer}))
		require.NoError(t, mgr.CreateEntry(user, []string{"bgp", "peer", peer + "-2"}))
	}

	complete := func(user string) string {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/cli/complete?input=set+bgp+peer+", http.NoBody)
		r = r.WithContext(context.WithValue(r.Context(), ctxKeyUsername, user))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			return "status " + http.StatusText(w.Code)
		}
		return w.Body.String()
	}

	const rounds = 50
	var wg sync.WaitGroup
	failures := make(chan string, 2*rounds)
	for user, peer := range own {
		other := own["alice"]
		if user == "alice" {
			other = own["bob"]
		}
		wg.Go(func() {
			for range rounds {
				body := complete(user)
				if !strings.Contains(body, `"`+peer+`"`) {
					failures <- user + " missing own peer " + peer + ": " + body
					return
				}
				if strings.Contains(body, `"`+other+`"`) {
					failures <- user + " sees the other user's peer " + other + ": " + body
					return
				}
			}
		})
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}

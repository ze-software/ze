// Design: docs/architecture/web-interface.md -- Per-User Editor
// Related: cli_terminal.go -- terminalAuthCommand, the gate of a typed line
// Related: cli_editor.go -- executeTerminalEditorCommand
// Related: handler_config.go -- authorizeWebConfigMutation, the refusal

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// insertTerminalSet types each line, which the terminal has to accept.
func insertTerminalSet(t *testing.T, terminal http.HandlerFunc, lines ...string) {
	t.Helper()
	for _, line := range lines {
		answer := webTerminalLine(t, terminal, "", line)
		require.False(t, strings.HasPrefix(answer.Output, "error"), "%s: %q", line, answer.Output)
	}
}

// insertTerminalPeers makes the peers zulu, alpha and mike, in that order.
func insertTerminalPeers(t *testing.T, terminal http.HandlerFunc) {
	t.Helper()
	insertTerminalSet(t, terminal,
		"set bgp peer zulu description zulu",
		"set bgp peer alpha description alpha",
		"set bgp peer mike description mike")
}

// insertRequireOrder requires that the answer of show names the entries in the
// order given.
func insertRequireOrder(t *testing.T, terminal http.HandlerFunc, show string, entries ...string) {
	t.Helper()
	shown := webTerminalLine(t, terminal, "", show).Output
	last := -1
	for _, entry := range entries {
		at := strings.Index(shown, entry+" ")
		require.NotEqual(t, -1, at, "%s does not show %s:\n%s", show, entry, shown)
		assert.Greater(t, at, last, "%s shows %s too early, want the order %v:\n%s", show, entry, entries, shown)
		last = at
	}
}

// TestWebTerminalInsertListEntry moves a peer and a firewall term from the web
// terminal.
//
// VALIDATES: spec-config-list-entry-insert AC-13: the terminal answers the status
// line of the SSH editor and shows the new order, for a list whose order has no
// meaning (AC-1) and for one that is ordered by the user (AC-3).
// PREVENTS: a browser session that cannot move an entry the SSH editor moves.
func TestWebTerminalInsertListEntry(t *testing.T) {
	_, terminal := newYANGTerminal(t)
	insertTerminalPeers(t, terminal)
	const term = "set firewall table wan chain input term "
	insertTerminalSet(t, terminal,
		"set firewall table wan family inet",
		"set firewall table wan chain input type filter",
		"set firewall table wan chain input hook input",
		"set firewall table wan chain input priority 0",
		"set firewall table wan chain input policy accept",
		term+"a then accept", term+"b then accept", term+"c then accept")

	const peers, terms = "show bgp | format config", "show firewall | format config"
	insertRequireOrder(t, terminal, peers, "peer zulu", "peer alpha", "peer mike")
	insertRequireOrder(t, terminal, terms, "term a", "term b", "term c")

	moved := webTerminalLine(t, terminal, "", "insert bgp peer mike before zulu")
	assert.Equal(t, "Moved peer mike before zulu", moved.Output)
	insertRequireOrder(t, terminal, peers, "peer mike", "peer zulu", "peer alpha")

	moved = webTerminalLine(t, terminal, "", "insert firewall table wan chain input term c before a")
	assert.Equal(t, "Moved term c before a", moved.Output)
	insertRequireOrder(t, terminal, terms, "term c", "term a", "term b")
}

// refuseOnePermission allows every request but one of the permission it names.
type refuseOnePermission string

func (refused refuseOnePermission) Authorize(_, _, permission string, _ bool) bool {
	return permission != string(refused)
}

// TestInsertEntryPermission moves a peer from the web terminal as a user whose
// profile refuses `config add` and nothing else.
//
// VALIDATES: spec-config-list-entry-insert AC-13 and R-9: the terminal refuses the
// line, names `config add` and the way on, and records nothing. The same line moves
// the peer for a user who may add.
// PREVENTS: a browser session that moves an entry its user may not edit, and a
// refusal that does not say which permission is missing. TestInsertEntryPermission
// in internal/component/cli is the same proof for an SSH session.
func TestInsertEntryPermission(t *testing.T) {
	const move = "insert bgp peer mike before zulu"
	const peers = "show bgp | format config"

	for _, line := range []string{move, "top " + move} {
		t.Run(line, func(t *testing.T) {
			mgr, schema, tree, _ := setupCLITerminalYANGTest(t)
			limited := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil,
				refuseOnePermission(plugin.ConfigAuthAdd), nil)
			insertTerminalPeers(t, limited)
			pending := mgr.ChangeCount("testuser")
			require.Positive(t, pending)

			rec := httptest.NewRecorder()
			limited.ServeHTTP(rec, authedRequest(t, http.MethodPost, "/cli/terminal", url.Values{"command": {line}}))
			assert.Equal(t, http.StatusForbidden, rec.Code)
			assert.True(t, strings.HasPrefix(rec.Body.String(), "command restricted by access control: config add\n"), rec.Body.String())
			assert.Contains(t, rec.Body.String(), "\nfix: ")
			assert.Equal(t, pending, mgr.ChangeCount("testuser"), "a refused insert is pending")
			insertRequireOrder(t, limited, peers, "peer zulu", "peer alpha", "peer mike")

			allowed := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, tree, nil, nil, nil)
			assert.Equal(t, "Moved peer mike before zulu", webTerminalLine(t, allowed, "", line).Output)
			assert.Greater(t, mgr.ChangeCount("testuser"), pending, "the allowed insert is not pending")
			insertRequireOrder(t, allowed, peers, "peer mike", "peer zulu", "peer alpha")
		})
	}
}

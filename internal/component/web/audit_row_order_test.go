// Design: docs/guide/audit.md -- a row names every change that a commit applied or a discard dropped
// Related: editor.go -- auditDiff
// Related: cli_terminal.go -- terminalAuditContext, terminalAuditDetail
// Related: handler_config_commit.go -- handleCommitPost

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/audit"
)

const auditRowPeers = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 192.0.2.1
			}
			local {
				ip auto
			}
		}
		session {
			asn {
				remote 65001
			}
		}
	}
	peer peer2 {
		connection {
			remote {
				ip 192.0.2.2
			}
			local {
				ip auto
			}
		}
		session {
			asn {
				remote 65002
			}
		}
	}
}
`

// TestWebAuditRowNamesMoveInPlainList moves a peer, in a list whose order has no
// meaning, and then commits or discards from the browser.
//
// VALIDATES: the audit row names the move, also when it is the only change, for
// the terminal, the CLI bar and the Commit button. The review leaves it out.
// PREVENTS: an empty row for a commit or a discard that changed something.
func TestWebAuditRowNamesMoveInPlainList(t *testing.T) {
	const terminal, bar, button = "/cli/terminal", "/cli", "/config/commit/"
	for _, test := range []struct {
		name, route, command, action string
	}{
		{name: "terminal commit", route: terminal, command: "commit now", action: audit.ActionConfigCommit},
		{name: "terminal discard path", route: terminal, command: "discard bgp peer peer2", action: audit.ActionConfigDiscard},
		{name: "terminal discard all", route: terminal, command: "discard all", action: audit.ActionConfigDiscard},
		{name: "CLI bar commit", route: bar, command: "commit now", action: audit.ActionConfigCommit},
		{name: "CLI bar discard path", route: bar, command: "discard bgp peer peer2", action: audit.ActionConfigDiscard},
		{name: "Commit button", route: button, action: audit.ActionConfigCommit},
	} {
		t.Run(test.name, func(t *testing.T) {
			mgr, schema := newPromotingEditorManagerOver(t, auditRowPeers)
			recorder, err := audit.NewMemory(100)
			require.NoError(t, err)
			renderer, err := newHubRenderer()
			require.NoError(t, err)
			handlers := map[string]http.Handler{
				terminal: HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, nil, nil, adminWebAuthorizer(), recorder),
				bar:      HandleCLICommandWithAuthorizerAndAudit(mgr, schema, renderer, adminWebAuthorizer(), recorder),
				button:   HandleConfigCommitWithAuthorizerAndAudit(mgr, renderer, nil, adminWebAuthorizer(), recorder),
			}
			run := func(route, command string) string {
				w := httptest.NewRecorder()
				form := url.Values{"command": {command}, "mode": {terminalModeConfig}}
				handlers[route].ServeHTTP(w, postConfigRequest(t, route, form, "alice"))
				return w.Body.String()
			}

			run(terminal, "insert bgp peer peer2 before peer1")
			require.Equal(t, 1, mgr.ChangeCount("alice"))
			review, err := mgr.Diff("alice")
			require.NoError(t, err)
			require.Empty(t, review, "the review leaves the move out")

			answer := run(test.route, test.command)
			require.Zero(t, mgr.ChangeCount("alice"), answer)
			rows := recorder.Query(audit.Filter{Action: test.action})
			require.Len(t, rows, 1, answer)
			assert.Contains(t, rows[0].Detail, "~ insert bgp peer peer2 before peer1")
		})
	}
}

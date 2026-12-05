// Design: docs/architecture/web-interface.md — the web terminal runs the editor's display commands
// Related: editor.go — EditorManager.ConfigCommand
// Related: ../cli/validated_span.go — the lines of the validated text a view under a path prints

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
)

// hintContextConfig holds one peer with no local AS, at the peer or at bgp:
// the editor warns about the missing session/asn/local on the peer's
// `session {` line.
const hintContextConfig = `bgp {
	router-id 1.2.3.4
	peer edge {
		connection {
			remote {
				ip 192.0.2.1
			}
		}
		session {
			asn {
				remote 65001
			}
		}
	}
}
`

// hintMark is what the editor writes between a row and its hint.
const hintMark = "←"

// hintedStatements answers the rows of rows that carry a hint, each without
// its indentation.
func hintedStatements(rows []string) []string {
	var hinted []string
	for _, row := range rows {
		if strings.Contains(row, hintMark) {
			hinted = append(hinted, strings.TrimSpace(row))
		}
	}
	return hinted
}

// peerBlockRows answers the rows of output between the line that opens `peer
// edge` and the line that closes it.
func peerBlockRows(t *testing.T, output string) []string {
	t.Helper()
	rows := strings.Split(output, "\n")
	for i, row := range rows {
		statement := strings.TrimLeft(row, " \t")
		if !strings.HasPrefix(statement, "peer edge {") {
			continue
		}
		closing := row[:len(row)-len(statement)] + "}"
		for j := i + 1; j < len(rows); j++ {
			if rows[j] == closing {
				return rows[i+1 : j]
			}
		}
	}
	require.Failf(t, "no peer block", "the output prints no `peer edge` block:\n%s", output)
	return nil
}

// TestWebTerminalShowsHintsUnderAPath runs `show` through the web terminal's
// producer with a path, as the terminal does inside `edit bgp peer edge`.
//
// VALIDATES: the output of ConfigCommand with a Path carries the hint of the
// peer's missing local AS on the `session {` row, once, and its hinted rows
// are the rows the root `show` hints inside the peer's block.
// PREVENTS: the web terminal showing no hint inside a context, or a hint on
// another statement's row, while the root view shows the right one.
func TestWebTerminalShowsHintsUnderAPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(path, []byte(hintContextConfig), 0o600))
	store := testConfigStore(t, path)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	mgr := NewEditorManager(store, path, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })

	root, err := mgr.ConfigCommand("alice", contract.ConfigCommandRequest{Line: "show"})
	require.NoError(t, err)
	wanted := hintedStatements(peerBlockRows(t, root.Output))
	require.NotEmpty(t, wanted, "the root view hints a row of the peer:\n%s", root.Output)

	context := []string{"bgp", "peer", "edge"}
	answer, err := mgr.ConfigCommand("alice", contract.ConfigCommandRequest{Line: "show", Path: context})
	require.NoError(t, err)
	assert.Equal(t, context, answer.Path)
	assert.Equal(t, wanted, hintedStatements(strings.Split(answer.Output, "\n")),
		"the context hints the rows the root view hints in the peer:\n%s", answer.Output)

	var missing []string
	for row := range strings.SplitSeq(answer.Output, "\n") {
		if strings.Contains(row, "session/asn/local") {
			missing = append(missing, row)
		}
	}
	require.Len(t, missing, 1, "the missing local AS is hinted once:\n%s", answer.Output)
	assert.True(t, strings.HasPrefix(missing[0], "session {"), "the hint sits on the session row: %q", missing[0])
	assert.Contains(t, missing[0], hintMark)
}

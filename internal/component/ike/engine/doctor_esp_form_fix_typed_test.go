// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- one Child SA receives both ESP forms
// Related: doctor_esp_form_fast_path.go -- espFormOwnedTableAccept, the fix lines typed here

package engine

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const (
	espFixSetWhen = "set firewall table wan chain input term accept-esp when protocol esp\n"
	espFixSetThen = "set firewall table wan chain input term accept-esp then accept\n"
	espFixInsert  = "insert firewall table wan chain input term accept-esp before "
	espFixCommit  = "commit now"

	espFixSecond       = "set firewall table wan chain input term accept-esp-2"
	espFixInsertSecond = "insert firewall table wan chain input term accept-esp-2 before "
)

// espFixConfig is a firewall configuration whose chain input holds terms.
func espFixConfig(terms string) string {
	return `firewall {
  backend kernel
  table wan {
    family inet
    chain input {
      type filter
      hook input
      priority 0
      policy drop
      ` + terms + `
    }
  }
}
`
}

// ensureTestKernelFirewallBackend registers a stub "kernel" firewall backend for the
// test when no package linked in has one, so the editor's commit accepts the backend
// that espFixConfig names. The commit checks the name and never loads the backend.
func ensureTestKernelFirewallBackend(t *testing.T) {
	t.Helper()
	const kernel = "kernel"
	if slices.Contains(firewall.RegisteredBackends(), kernel) {
		return
	}
	require.NoError(t, firewall.RegisterBackend(kernel, func() (firewall.Backend, error) {
		return nil, errors.New("test stub kernel firewall backend")
	}))
	t.Cleanup(func() { require.NoError(t, firewall.UnregisterBackendForTest(kernel)) })
}

// espFixTables answers the tables the firewall builds from the configuration that is
// committed in store, as the engine hands them to the kernel.
func espFixTables(t *testing.T, store storage.Storage, path string) []firewall.Table {
	t.Helper()
	committed, err := cli.NewEditorWithStorage(store, path)
	require.NoError(t, err)
	defer func() { require.NoError(t, committed.Close()) }()
	section, err := json.Marshal(map[string]any{"firewall": committed.Tree().ToPluginMap()["firewall"]})
	require.NoError(t, err)
	tables, err := firewall.ParseFirewallConfig(string(section), policygroup.FromSection(map[string]any{}))
	require.NoError(t, err)
	return tables
}

// espFixInput answers the terms of chain input of table wan.
func espFixInput(t *testing.T, tables []firewall.Table) []firewall.Term {
	t.Helper()
	for i := range tables {
		for j := range tables[i].Chains {
			if tables[i].Name == "ze_wan" && tables[i].Chains[j].Name == "input" {
				return tables[i].Chains[j].Terms
			}
		}
	}
	require.Fail(t, "the firewall built no chain input in table ze_wan")
	return nil
}

// espFixType types each line of fix into the config editor, as an operator does who
// pastes them, and requires that the editor accepts it.
func espFixType(t *testing.T, store storage.Storage, path, fix string) {
	t.Helper()
	editor, err := cli.NewEditorWithStorage(store, path)
	require.NoError(t, err)
	editor.SetSession(cli.NewEditSession("alice", "ssh"))
	model, err := cli.NewModel(editor, cli.FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	defer func() { require.NoError(t, editor.Close()) }()
	defer func() { require.NoError(t, model.Close()) }()

	update := func(msg tea.Msg) tea.Cmd {
		next, command := model.Update(msg)
		updated, ok := next.(cli.Model)
		require.True(t, ok, "the editor answered %T", next)
		model = updated
		return command
	}
	for line := range strings.SplitSeq(fix, "\n") {
		model.SetInput(line)
		run := update(tea.KeyPressMsg{Code: tea.KeyEnter})
		require.NotNil(t, run, "Enter ran nothing for %q", line)
		update(run())
		require.NoError(t, model.Error(), "the editor refused %q", line)
	}
	require.Contains(t, model.StatusMessage(), "Session committed", "the last line commits: %+v", model.ValidationErrors())
}

// TestESPFormFixPlacesAcceptFirst types the fix lines of a blocked chain of Ze's own
// table into the config editor, and reads the chain the firewall then builds.
//
// VALIDATES: spec-config-list-entry-insert AC-20: the fix adds accept-esp, inserts it
// before the chain's first term, and commits. Every line is accepted as printed, the
// committed chain accepts ESP and nothing else in its first term, and the other terms keep
// their order, what they match and what they do. A chain with no term gets no insert. A
// term that accepts ESP alone is moved and not set again. An accept-esp that does
// something else is left alone, and the first free name after it is used. Once the first
// term accepts ESP, the fix changes no configuration.
// PREVENTS: a fix that leaves accept-esp behind the term that drops ESP, so the warning
// stays; a fix whose lines change nothing, or overwrite what an operator's accept-esp
// matches; and a fix line the editor refuses.
//
// Not covered: the check itself reads the chain from the kernel, on Linux only, so this
// test does not see the warning go.
func TestESPFormFixPlacesAcceptFirst(t *testing.T) {
	ensureTestKernelBackend(t)
	ensureTestKernelFirewallBackend(t)
	const drop = "term drop-esp { when { protocol esp; } then { drop; } }\n"
	const web = "term web { when { protocol tcp; } then { accept; } }\n"
	const accept = "term accept-esp { when { protocol esp; } then { accept; } }\n"
	const second = "term accept-esp-2 { when { protocol esp; } then { accept; } }\n"
	const narrow = "term accept-esp { when { source-address 192.0.2.1/32; protocol esp; } then { accept; } }\n"
	const other = "term accept-esp { when { protocol tcp; } then { accept; } }\n"

	for _, tc := range []struct {
		name  string
		terms string
		fix   string
		says  string
		want  []string
	}{
		{
			name:  "a term drops ESP",
			terms: drop + web,
			fix:   espFixSetWhen + espFixSetThen + espFixInsert + "drop-esp\n" + espFixCommit,
			says:  "to chain input, put it before the chain's first term drop-esp, so that no earlier term drops ESP, and commit it.",
			want:  []string{"accept-esp", "drop-esp", "web"},
		},
		{
			name:  "accept-esp stands behind the term that drops ESP",
			terms: drop + accept + web,
			fix:   espFixInsert + "drop-esp\n" + espFixCommit,
			says: "they take the term accept-esp, which accepts ESP, of chain input, " +
				"put it before the chain's first term drop-esp",
			want: []string{"accept-esp", "drop-esp", "web"},
		},
		{
			name:  "accept-esp stands first and accepts the ESP of one source",
			terms: narrow + drop,
			fix:   espFixSecond + " when protocol esp\n" + espFixSecond + " then accept\n" + espFixInsertSecond + "accept-esp\n" + espFixCommit,
			says:  "The chain's term accept-esp does something else than accept all ESP, so the lines leave it as it is.",
			want:  []string{"accept-esp-2", "accept-esp", "drop-esp"},
		},
		{
			name:  "accept-esp matches another protocol",
			terms: drop + other,
			fix:   espFixSecond + " when protocol esp\n" + espFixSecond + " then accept\n" + espFixInsertSecond + "drop-esp\n" + espFixCommit,
			says:  "they add the term accept-esp-2, which accepts ESP, to chain input",
			want:  []string{"accept-esp-2", "drop-esp", "accept-esp"},
		},
		{
			name:  "accept-esp-2 accepts ESP behind an accept-esp that does something else",
			terms: narrow + drop + second,
			fix:   espFixInsertSecond + "accept-esp\n" + espFixCommit,
			says:  "they take the term accept-esp-2, which accepts ESP, of chain input",
			want:  []string{"accept-esp-2", "accept-esp", "drop-esp"},
		},
		{
			name:  "accept-esp and accept-esp-2 both do something else",
			terms: narrow + "term accept-esp-2 { when { protocol esp; } then { drop; } }\n",
			fix: "set firewall table wan chain input term accept-esp-3 when protocol esp\n" +
				"set firewall table wan chain input term accept-esp-3 then accept\n" +
				"insert firewall table wan chain input term accept-esp-3 before accept-esp\n" + espFixCommit,
			says: "they add the term accept-esp-3, which accepts ESP, to chain input",
			want: []string{"accept-esp-3", "accept-esp", "accept-esp-2"},
		},
		{
			name: "a chain with no term, whose policy drops",
			fix:  espFixSetWhen + espFixSetThen + espFixCommit,
			says: "to chain input and commit it.",
			want: []string{"accept-esp"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.conf")
			store, err := storage.Create(filepath.Dir(path))
			require.NoError(t, err)
			defer func() { require.NoError(t, store.Close()) }()
			require.NoError(t, store.WriteFile(path, []byte(espFixConfig(tc.terms)), 0o600))

			before := firewall.LastApplied()
			t.Cleanup(func() { firewall.StoreLastApplied(before) })
			start := espFixTables(t, store, path)
			firewall.StoreLastApplied(start)

			how, fix := espFormOwnedTableAccept("inet", "ze_wan", "input")
			require.Equal(t, tc.fix, fix)
			assert.Contains(t, how, tc.says)

			espFixType(t, store, path, fix)

			applied := espFixTables(t, store, path)
			terms := espFixInput(t, applied)
			var names []string
			for i := range terms {
				names = append(names, terms[i].Name)
			}
			require.Equal(t, tc.want, names)
			assert.Equal(t, []firewall.Match{firewall.MatchProtocol{Protocol: "esp"}}, terms[0].Matches,
				"the first term matches ESP and nothing else")
			assert.Equal(t, []firewall.Action{firewall.Accept{}}, terms[0].Actions, "the first term accepts")
			assert.Zero(t, terms[0].NFProto, "the first term takes one address family alone")
			for _, was := range espFixInput(t, start) {
				at := slices.IndexFunc(terms, func(term firewall.Term) bool { return term.Name == was.Name })
				require.NotEqual(t, -1, at, "the fix removed term %s", was.Name)
				assert.Equal(t, was, terms[at], "the fix changed term %s", was.Name)
			}

			// Once the commit is applied, the first term accepts ESP, so no line changes
			// the configuration.
			firewall.StoreLastApplied(applied)
			how, fix = espFormOwnedTableAccept("inet", "ze_wan", "input")
			assert.Equal(t, "show firewall ruleset | limit name wan", fix)
			assert.Contains(t, how, "The first term of chain input, "+tc.want[0]+", accepts ESP in the table Ze applied, "+
				"so the configuration needs no change.")
		})
	}
}

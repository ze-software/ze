// Design: docs/guide/config-editor.md -- moving a list entry
// Related: model_commands_insert.go -- cmdInsertEntry and its refusals
// Related: model_commands_insert_path.go -- the refusals that name a wrong or missing word
// Related: completer_insert.go -- completeInsertPath

package cli

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const insertPeersConfig = `bgp {
  router-id 1.2.3.4;
  session { asn { local 65000; } }
  peer zulu { connection { remote { ip 192.0.2.1; } } session { asn { remote 65001; } } }
  peer alpha { connection { remote { ip 192.0.2.2; } } session { asn { remote 65002; } } }
  peer mike { connection { remote { ip 192.0.2.3; } } session { asn { remote 65003; } } }
}
`

// insertProbe declares every shape insert chooses between: a sequence that
// keeps repeated keys, a two-leaf key with a restricted second leaf, a
// leaf-list inside an entry and one under a keyless list.
const insertProbe = `module ze-insert-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:insert-probe";
  prefix probe;
  import ze-extensions { prefix ze; }
  container insert-probe {
    leaf-list label { type string; ordered-by user; }
    list hop {
      key "name";
      ordered-by user;
      ze:ordered;
      leaf name { type string; }
      leaf note { type string; }
      leaf-list member { type string; ordered-by user; }
    }
    list link {
      key "name zone";
      leaf name { type string; }
      leaf zone { type enumeration { enum blue; enum red; } }
      leaf note { type string; }
    }
    list hop-link {
      key "name zone";
      ordered-by user;
      ze:ordered;
      leaf name { type string; }
      leaf zone { type enumeration { enum blue; enum red; } }
      leaf note { type string; }
    }
    list update {
      leaf-list member { type string; ordered-by user; }
      list rule {
        key "name";
        leaf name { type string; }
        leaf note { type string; }
      }
    }
  }
}`

const insertProbeConfig = `insert-probe {
  label [ one two ];
  hop edge { note first; member [ one two ]; }
  hop edge { note second; }
  hop core { note third; }
  link a { zone blue; }
  link a { zone red; }
  link b { note only; }
  hop-link b { zone blue; }
  hop-link a { zone red; note first; }
  hop-link a { zone red; note second; }
  update { member [ one two ]; rule r1 { note x; } rule r2 { note y; } }
}
`

func newInsertModel(t *testing.T, content string) *Model {
	t.Helper()
	ed, err := NewLooseFileEditor(nil, writeTestConfig(t, content))
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	require.True(t, ed.treeValid, "the test configuration parses")
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	return &m
}

func newInsertProbeModel(t *testing.T) *Model {
	t.Helper()
	return newInsertProbeModelOf(t, insertProbeConfig)
}

// newInsertProbeModelOf is a model of content under the probe module.
func newInsertProbeModelOf(t *testing.T, content string) *Model {
	t.Helper()
	t.Cleanup(yangtest.UseModule(t, "ze-insert-probe-conf.yang", insertProbe))
	return newInsertModel(t, content)
}

// entryKeys answers the storage keys of list name under container, in order.
func entryKeys(ed *Editor, container, name string) []string {
	var keys []string
	for _, entry := range ed.tree.GetContainer(container).GetListOrdered(name) {
		keys = append(keys, entry.Key)
	}
	return keys
}

// TestEditorInsertListEntry moves a peer through the Editor in each mode.
//
// VALIDATES: spec-config-list-entry-insert AC-1, AC-2 in plain mode: the order
// changes, the editor is dirty and the saved file holds the new order. A session
// records the move as one pending change. A delta editor, which an API session has,
// refuses it (C-3), and the fix is the line that moves the entry in the
// configuration editor.
// PREVENTS: a move held in the tree alone, which the commit would lose without
// a word.
func TestEditorInsertListEntry(t *testing.T) {
	bgp := []string{"bgp"}
	start := []string{"zulu", "alpha", "mike"}

	t.Run("plain", func(t *testing.T) {
		configPath := writeTestConfig(t, insertPeersConfig)
		ed, err := NewLooseFileEditor(nil, configPath)
		require.NoError(t, err)
		defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

		require.Error(t, ed.InsertListEntry(bgp, "peer", "oscar", config.InsertBefore, "zulu"))
		require.ErrorIs(t, ed.InsertListEntry([]string{"bfd"}, "profile", "a", config.InsertBefore, "b"), errPathNotFound)
		assert.False(t, ed.Dirty(), "a refused move changes nothing")

		require.NoError(t, ed.InsertListEntry(bgp, "peer", "mike", config.InsertBefore, "zulu"))
		assert.Equal(t, []string{"mike", "zulu", "alpha"}, entryKeys(ed, "bgp", "peer"))
		assert.True(t, ed.Dirty())
		require.NoError(t, ed.InsertListEntry(bgp, "peer", "zulu", config.InsertAfter, "alpha"))
		_, err = ed.Save()
		require.NoError(t, err)

		saved, err := NewLooseFileEditor(nil, configPath)
		require.NoError(t, err)
		defer saved.Close() //nolint:errcheck,gosec // Best effort cleanup
		assert.Equal(t, []string{"mike", "alpha", "zulu"}, entryKeys(saved, "bgp", "peer"))
	})

	t.Run("session records", func(t *testing.T) {
		configPath := writeTestConfig(t, insertPeersConfig)
		store := newTestTreeStore(t, configPath)
		ed, err := NewEditorWithStorage(store, configPath)
		require.NoError(t, err)
		defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup
		session := NewEditSession("thomas", "ssh")
		ed.SetSession(session)

		require.Error(t, ed.InsertListEntry(bgp, "peer", "oscar", config.InsertBefore, "zulu"))
		assert.False(t, ed.Dirty(), "a refused move changes nothing")
		assert.Empty(t, ed.PendingChanges(session.ID))
		assert.False(t, store.Exists(ChangePath(configPath, session.User)), "no change file is written")

		require.NoError(t, ed.InsertListEntry(bgp, "peer", "mike", config.InsertBefore, "zulu"))
		assert.Equal(t, []string{"mike", "zulu", "alpha"}, entryKeys(ed, "bgp", "peer"))
		assert.True(t, ed.Dirty())
		pending := ed.PendingChanges(session.ID)
		require.Len(t, pending, 1)
		assert.Equal(t, config.PendingChangeInsert, pending[0].Kind)
		assert.Equal(t, string(contract.PendingChangeInsert), string(pending[0].Kind))
		assert.Equal(t, "bgp peer mike", pending[0].Path)
		assert.Equal(t, "before zulu", pending[0].Value)
		assert.True(t, store.Exists(ChangePath(configPath, session.User)))
	})

	t.Run("delta refuses", func(t *testing.T) {
		configPath := writeTestConfig(t, insertPeersConfig)
		ed := openDeltaEditor(t, newTestTreeStore(t, configPath), configPath)
		err := ed.InsertListEntry(bgp, "peer", "mike", config.InsertBefore, "zulu")
		require.ErrorContains(t, err, "insert refused: an API session cannot move an entry of peer.")
		assert.Equal(t, "fix: top insert bgp peer mike before zulu", lastLine(err.Error()))
		assert.ErrorContains(t, err, "it does not record a move, so the new order would be lost")
		assert.ErrorContains(t, err, "in the configuration editor, in the terminal or in the browser, and commit there")
		assert.NotContains(t, err.Error(), "delete")
		assert.Equal(t, start, entryKeys(ed, "bgp", "peer"))
		assert.False(t, ed.Dirty())
	})
}

// TestDeltaInsertEntryRecordsNothing asks an API session to move a firewall term, in a
// list where the order decides what the firewall does. The session goes on with another
// change, after another session added a term to that list and committed.
//
// VALIDATES: spec-config-list-entry-insert C-3: the refused move is in no record. The
// commit succeeds and publishes the other change, the term of the other session and the
// order as it was, read from the store by a new editor.
// PREVENTS: a refused move that the commit of the session applies, or that makes it
// drop the term that was added meanwhile.
func TestDeltaInsertEntryRecordsNothing(t *testing.T) {
	configPath := writeTestConfig(t, `firewall {
  table wan {
    family inet
    chain input {
      type filter
      hook input
      priority 0
      policy accept
      term a { then { accept; } }
      term b { then { accept; } }
      term c { then { accept; } }
    }
  }
}
`)
	store := newTestTreeStore(t, configPath)
	ed, other := openDeltaEditor(t, store, configPath), openDeltaEditor(t, store, configPath)
	chain := []string{"firewall", "table", "wan", "chain", "input"}

	require.Error(t, ed.InsertListEntry(chain, "term", "c", config.InsertBefore, "a"))
	assert.Empty(t, ed.deltaOps, "the refused move is recorded")

	require.NoError(t, other.CreateEntry(slices.Concat(chain, []string{"term", "d"})))
	require.NoError(t, other.SetValue(slices.Concat(chain, []string{"term", "d", "then"}), "accept", "true"))
	origin := sourceaccess.LocalCommitOrigin()
	_, err := other.CommitDelta(origin, nil)
	require.NoError(t, err)
	require.NoError(t, ed.SetValue(slices.Concat(chain, []string{"term", "b", "then"}), "counter", "true"))
	_, err = ed.CommitDelta(origin, nil)
	require.NoError(t, err)

	committed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer committed.Close() //nolint:errcheck,gosec // Best effort cleanup
	list := committed.WalkPath(chain)
	require.NotNil(t, list)
	var terms []string
	for _, term := range list.GetListOrdered("term") {
		terms = append(terms, term.Key)
	}
	assert.Equal(t, []string{"a", "b", "c", "d"}, terms)
	for name, leaf := range map[string]string{"b": "counter", "d": "accept"} {
		then := committed.WalkPath(slices.Concat(chain, []string{"term", name, "then"}))
		require.NotNil(t, then, name)
		got, _ := then.Get(leaf)
		assert.Equal(t, "true", got, name+" "+leaf)
	}
	assertNoChangeFiles(t, store, configPath)
}

// TestInsertFormChosenBySchema types insert on each kind of path.
//
// VALIDATES: spec-config-list-entry-insert A-4, AC-6: a path that ends at a list
// entry moves the entry, and a leaf-list keeps its form at the top, inside an
// entry and under a keyless list.
// PREVENTS: a member read as an entry, or an entry address read as a member.
func TestInsertFormChosenBySchema(t *testing.T) {
	m := newInsertProbeModel(t)
	probe := m.editor.tree.GetContainer("insert-probe")
	for _, tc := range []struct {
		line, status string
		members      func() []string
		want         []string
	}{
		{
			"insert insert-probe hop core before edge", "Moved hop core before edge",
			func() []string { return entryKeys(m.editor, "insert-probe", "hop") },
			[]string{"core", "edge", "edge#1"},
		},
		{
			"insert insert-probe label three before two", "Inserted three into label before two",
			func() []string { return probe.GetMultiValues("label") },
			[]string{"one", "three", "two"},
		},
		{
			"insert insert-probe hop edge member zero first", "Inserted zero into member first",
			func() []string { return probe.GetList("hop")["edge"].GetMultiValues("member") },
			[]string{"zero", "one", "two"},
		},
		{
			"insert insert-probe update member three last", "Inserted three into member last",
			func() []string { return probe.GetListOrdered("update")[0].Value.GetMultiValues("member") },
			[]string{"one", "two", "three"},
		},
	} {
		result, err := m.dispatchCommand(tc.line)
		require.NoError(t, err, tc.line)
		assert.Equal(t, tc.status, result.statusMessage)
		assert.True(t, result.refreshConfig, tc.line)
		assert.True(t, result.revalidate, tc.line)
		assert.Equal(t, tc.want, tc.members(), tc.line)
	}
}

// TestInsertEntryKeySpelledLikeAPosition moves an entry whose key is `before`,
// and moves others beside it.
//
// VALIDATES: spec-config-list-entry-insert AC-1, AC-2: the position is the word
// behind the address of the entry moved, whatever the keys are.
// PREVENTS: a position found by searching the line for the first or the last
// `before`, which reads one of these keys as the position.
func TestInsertEntryKeySpelledLikeAPosition(t *testing.T) {
	const content = `insert-probe {
  hop zulu { note first; }
  hop before { note second; }
  hop alpha { note third; }
}
`
	for _, tc := range []struct {
		move string
		want []string
	}{
		{"before after alpha", []string{"zulu", "alpha", "before"}},
		{"before before zulu", []string{"before", "zulu", "alpha"}},
		{"zulu after before", []string{"before", "zulu", "alpha"}},
		{"alpha before before", []string{"zulu", "alpha", "before"}},
	} {
		t.Run(tc.move, func(t *testing.T) {
			m := newInsertProbeModelOf(t, content)
			require.Equal(t, []string{"zulu", "before", "alpha"}, entryKeys(m.editor, "insert-probe", "hop"))
			result, err := m.dispatchCommand("insert insert-probe hop " + tc.move)
			require.NoError(t, err)
			assert.Equal(t, "Moved hop "+tc.move, result.statusMessage)
			assert.Equal(t, tc.want, entryKeys(m.editor, "insert-probe", "hop"))
			note, _ := m.editor.tree.GetContainer("insert-probe").GetList("hop")["before"].Get("note")
			assert.Equal(t, "second", note, "the entry keeps its payload")
		})
	}
}

// TestInsertEntryAwayFromTheRoot moves a peer from below the root.
//
// VALIDATES: spec-config-list-entry-insert AC-1, AC-2: a line typed inside a
// container, inside the entry it moves, or behind `top` moves the entry the
// same line moves when it is typed whole at the root.
// PREVENTS: a relative line that is refused, or read from the root.
func TestInsertEntryAwayFromTheRoot(t *testing.T) {
	inPeer := []string{"bgp", "peer", "mike"}
	for _, tc := range []struct {
		name    string
		context []string
		line    string
		status  string
		want    []string
	}{
		{"inside the container", []string{"bgp"}, "insert peer mike before zulu", "Moved peer mike before zulu", []string{"mike", "zulu", "alpha"}},
		{"inside the entry", inPeer, "insert before zulu", "Moved peer mike before zulu", []string{"mike", "zulu", "alpha"}},
		{"inside the entry, after", inPeer, "insert after zulu", "Moved peer mike after zulu", []string{"zulu", "mike", "alpha"}},
		{"behind top", inPeer, "top insert bgp peer alpha before zulu", "Moved peer alpha before zulu", []string{"alpha", "zulu", "mike"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newInsertModel(t, insertPeersConfig)
			m.contextPath = tc.context
			result, err := m.dispatchCommand(tc.line)
			require.NoError(t, err)
			assert.Equal(t, tc.status, result.statusMessage)
			assert.Equal(t, tc.want, entryKeys(m.editor, "bgp", "peer"))
			assert.True(t, m.editor.Dirty())
		})
	}
}

// TestInsertEntryQuotedKey moves an entry whose key holds a space, and types
// the fix line of each refusal back.
//
// VALIDATES: spec-config-list-entry-insert AC-1, AC-5: a quoted word is one key,
// and a fix line quotes a key that needs it, so the line runs as printed.
// PREVENTS: a fix that names `north exit` as two words, which is refused too.
func TestInsertEntryQuotedKey(t *testing.T) {
	const content = `insert-probe {
  hop zulu { note first; }
  hop alpha { note second; }
  hop "north exit" { note third; }
}
`
	hops := func(m *Model) []string { return entryKeys(m.editor, "insert-probe", "hop") }
	start := []string{"zulu", "alpha", "north exit"}

	for _, tc := range []struct {
		name string
		line string
		fix  string // the fix line of the refusal, empty when line runs
		want []string
	}{
		{
			"moved", `insert insert-probe hop "north exit" before zulu`, "",
			[]string{"north exit", "zulu", "alpha"},
		},
		{
			"as the reference", `insert insert-probe hop zulu after "north exit"`, "",
			[]string{"alpha", "north exit", "zulu"},
		},
		{
			"a fix moves it", `insert insert-probe hop "north exit"`,
			`insert insert-probe hop "north exit" before zulu`,
			[]string{"north exit", "zulu", "alpha"},
		},
		{
			"a fix corrects it", `insert insert-probe hop "north exitt" before alpha`,
			`insert insert-probe hop "north exit" before alpha`,
			[]string{"zulu", "north exit", "alpha"},
		},
		{
			"a fix places beside it", "insert insert-probe hop zulu last",
			`insert insert-probe hop zulu after "north exit"`,
			[]string{"alpha", "north exit", "zulu"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newInsertProbeModelOf(t, content)
			require.Equal(t, start, hops(m))
			_, err := m.dispatchCommand(tc.line)
			if tc.fix != "" {
				require.Error(t, err)
				assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()))
				assert.Equal(t, start, hops(m), "a refused move changes nothing")
				_, err = m.dispatchCommand(tc.fix)
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, hops(m))
		})
	}
}

// TestInsertEntryRefusals types each move the editor refuses.
//
// VALIDATES: spec-config-list-entry-insert AC-5: each refusal names the word at
// fault and ends with the line to type, framed for the operator's position; the
// configuration keeps its content.
// PREVENTS: a refusal that half applies, or a fix line that is refused too.
func TestInsertEntryRefusals(t *testing.T) {
	inPeer := []string{"bgp", "peer", "mike"}
	for _, tc := range []struct {
		name         string
		context      []string
		line         string
		problem, fix string
	}{
		{"no position", nil, "insert bgp peer mike", "does not say where peer mike goes", "insert bgp peer mike before zulu"},
		{"first", nil, "insert bgp peer mike first", "first does not place an entry of peer", "insert bgp peer mike before zulu"},
		{"last", nil, "insert bgp peer mike last", "last does not place an entry of peer", "insert bgp peer mike after alpha"},
		{"another word", nil, "insert bgp peer mike beside zulu", `"beside" stands where before or after belongs`, "insert bgp peer mike before zulu"},
		{"no reference", nil, "insert bgp peer mike after", "does not name the entry peer mike goes after", "insert bgp peer mike after zulu"},
		{"a word too many", nil, "insert bgp peer mike before zulu alpha", `"alpha" follows the address of peer zulu`, "insert bgp peer mike before zulu"},
		{"entry misspelled", nil, "insert bgp peer mikee before zulu", "peer mikee is not in the configuration", "insert bgp peer mike before zulu"},
		{"entry absent", nil, "insert bgp peer oscar before zulu", "peer oscar is not in the configuration", "insert bgp peer <name> before zulu"},
		{"reference misspelled", nil, "insert bgp peer mike before zulus", "peer zulus is not in the configuration", "insert bgp peer mike before zulu"},
		{"never beside itself", nil, "insert bgp peer mike before mikee", "peer mikee is not in the configuration", "insert bgp peer mike before <name>"},
		{"the same entry", nil, "insert bgp peer mike before mike", "names peer mike twice", "insert bgp peer mike before zulu"},
		{"a leaf", nil, "insert bgp router-id 5.6.7.8 last", "not a leaf-list and names no list entry", "insert <list path> <entry> before <entry>"},
		{"keyless", nil, "insert bgp peer mike update nlri ipv4/unicast before ipv4/multicast", "the entries of nlri cannot be moved", "delete bgp peer mike update"},
		{"relative", []string{"bgp"}, "insert peer mike", "does not say where peer mike goes", "insert peer mike before zulu"},
		{"behind top", inPeer, "top insert bgp peer mike", "does not say where peer mike goes", "top insert bgp peer mike before zulu"},
		{"inside the entry", inPeer, "insert before", "does not name the entry peer mike goes before", "top insert bgp peer mike before zulu"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newInsertModel(t, insertPeersConfig)
			m.contextPath = tc.context
			before := m.editor.WorkingContent()
			_, err := m.dispatchCommand(tc.line)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.problem)
			assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()))
			assert.Equal(t, before, m.editor.WorkingContent())
			assert.Equal(t, []string{"zulu", "alpha", "mike"}, entryKeys(m.editor, "bgp", "peer"))
			assert.False(t, m.editor.Dirty())
		})
	}
}

const insertChainConfig = `firewall {
  table wan {
    family inet
    chain input {
      type filter
      hook input
      priority 0
      policy accept
      term a { then { accept; } }
      term b { then { accept; } }
      term c { then { accept; } }
    }
  }
}
`

// TestInsertNamesTheWrongWord types lines whose path or position holds a wrong
// or a missing word.
//
// VALIDATES: spec-config-list-entry-insert AC-5: the refusal names the word at
// fault, and the fix is the typed line with that word corrected, a word the
// operator has to choose being a placeholder.
// PREVENTS: a wrong word below an entry answered with a move of that entry,
// which the operator never named, and a bare usage line.
func TestInsertNamesTheWrongWord(t *testing.T) {
	inPeer := []string{"bgp", "peer", "mike"}
	inTerm := []string{"firewall", "table", "wan", "chain", "input", "term", "c"}
	for _, tc := range []struct {
		name         string
		context      []string
		line         string
		problem, fix string
	}{
		{
			"a node below the entry", nil, "insert bgp peer mike filtr import filters x first",
			`"filtr" names nothing inside bgp peer mike`, "insert bgp peer mike filter import filters x first",
		},
		{
			"a node below the entry, relative", inPeer, "insert filtr import filters x first",
			`"filtr" names nothing inside bgp peer mike`, "insert filter import filters x first",
		},
		{
			"a node further below the entry", nil, "insert bgp peer mike filter imprt filters x first",
			`"imprt" names nothing inside bgp peer mike filter`, "insert bgp peer mike filter import filters x first",
		},
		{
			"a list below the entry", nil, "insert firewall table wan chain input trem c before a",
			`"trem" names nothing inside firewall table wan chain input`,
			"insert firewall table wan chain input term c before a",
		},
		{
			"the list name left out", nil, "insert firewall table wan chain input c before a",
			`"c" stands where the name of a list belongs`, "insert firewall table wan chain input term c before a",
		},
		{
			"the list name and the position left out", nil, "insert firewall table wan chain input c",
			`"c" stands where the name of a list belongs`, "insert firewall table wan chain input term c before <name>",
		},
		{
			"a sibling of the entry edited", inTerm, "insert term a before b",
			`"term" names nothing inside firewall table wan chain input term c`,
			"top insert firewall table wan chain input term a before b",
		},
		{
			"a key alone inside another entry", inPeer, "insert alpha before zulu",
			`"alpha" names nothing inside bgp peer mike`, "top insert bgp peer alpha before zulu",
		},
		{
			"the whole path inside a context", []string{"bgp"}, "insert bgp peer mike before zulu",
			`"bgp" names nothing inside bgp`, "top insert bgp peer mike before zulu",
		},
		{
			"an unknown word below the entry", nil, "insert bgp peer mike qqqqq import filters x first",
			`"qqqqq" names nothing inside bgp peer mike`, "insert bgp peer mike <name> import filters x first",
		},
		{
			"an unknown last word", nil, "insert bgp peer mike oscar",
			`"oscar" names nothing inside bgp peer mike`, "insert bgp peer mike before <name>",
		},
		{
			"the position misspelled", nil, "insert bgp peer mike aftr alpha",
			`"aftr" stands where before or after belongs`, "insert bgp peer mike after alpha",
		},
		{
			"the position left out", nil, "insert bgp peer mike zulu",
			"does not say whether peer mike goes before or after peer zulu", "insert bgp peer mike <before|after> zulu",
		},
		{
			"the entry left out", nil, "insert bgp peer after zulu",
			"does not name the entry of peer that goes after peer zulu", "insert bgp peer <name> after zulu",
		},
		{
			"the list misspelled", nil, "insert bgp pier mike before zulu",
			`"pier" names nothing inside bgp`, "insert bgp peer mike before zulu",
		},
		{
			"the list misspelled behind top", inPeer, "top insert bgp pier mike before zulu",
			`"pier" names nothing inside bgp`, "top insert bgp peer mike before zulu",
		},
		{
			"the list misspelled, no position", nil, "insert bgp pier mike",
			`"pier" names nothing inside bgp`, "insert bgp peer mike before <name>",
		},
		{
			"a list alone", nil, "insert bgp peer",
			"insert does not name an entry of peer", "insert bgp peer <name> before <name>",
		},
		{
			"a list alone, relative", []string{"bgp"}, "insert peer",
			"insert does not name an entry of peer", "insert peer <name> before <name>",
		},
		{
			"a container alone", nil, "insert bgp",
			"insert names no list entry and no leaf-list inside bgp", "insert bgp <list path> <entry> before <entry>",
		},
		{
			"the first word unknown", nil, "insert qqqqq mike before zulu",
			`"qqqqq" names nothing at the top of the configuration`, "insert <name> mike before zulu",
		},
		{
			"nothing", nil, "insert",
			"insert names no list entry and no leaf-list at the top", "insert <list path> <entry> before <entry>",
		},
		{
			"nothing, inside an entry", inPeer, "insert",
			"does not say where peer mike goes", "top insert bgp peer mike before <name>",
		},
		{
			"a leaf alone", nil, "insert bgp router-id",
			"router-id is not a leaf-list and names no list entry", "insert <list path> <entry> before <entry>",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newInsertModel(t, insertPeersConfig+insertChainConfig)
			m.contextPath = tc.context
			before := m.editor.WorkingContent()
			_, err := m.dispatchCommand(tc.line)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.problem)
			assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()))
			assert.Equal(t, before, m.editor.WorkingContent())
			assert.Equal(t, []string{"zulu", "alpha", "mike"}, entryKeys(m.editor, "bgp", "peer"))
			assert.False(t, m.editor.Dirty())
		})
	}
}

// TestInsertNamesTheWrongWordOfALeafList types wrong words around a leaf-list.
//
// VALIDATES: spec-config-list-entry-insert AC-5, AC-6: a misspelled word below a
// keyless list is corrected, and a line that reaches a leaf-list and holds no
// position keeps its usage line.
// PREVENTS: a misspelled leaf-list answered with the delete of its keyless list.
func TestInsertNamesTheWrongWordOfALeafList(t *testing.T) {
	m := newInsertProbeModel(t)
	before := m.editor.WorkingContent()
	for _, tc := range []struct{ line, problem, fix string }{
		{
			"insert insert-probe update membr three last", `"membr" names nothing inside insert-probe update`,
			"insert insert-probe update member three last",
		},
		{
			"insert insert-probe labl", `"labl" names nothing inside insert-probe`,
			"insert insert-probe label <value> <first|last>",
		},
		{
			"insert insert-probe labl two", `"labl" names nothing inside insert-probe`,
			"insert insert-probe label two <first|last>",
		},
		{
			"insert insert-probe label first", "does not name the value to place in label",
			"insert insert-probe label <value> first",
		},
		{
			"insert insert-probe label three four first", `"four" stands where the position belongs`,
			"insert insert-probe label three <first|last>",
		},
	} {
		_, err := m.dispatchCommand(tc.line)
		require.ErrorContains(t, err, tc.problem, tc.line)
		assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()), tc.line)
	}
	_, err := m.dispatchCommand("insert insert-probe label three")
	require.ErrorIs(t, err, errUsageInsertPathValueFirstlastbeforeRef)
	assert.Equal(t, before, m.editor.WorkingContent())
	assert.False(t, m.editor.Dirty())
}

// TestInsertFixSkipsARefusedAddress asks for the last place of a list whose
// last entry has a generated address its key leaf refuses.
//
// VALIDATES: spec-config-list-entry-insert AC-5: a fix line holds no address
// the list refuses.
// PREVENTS: a fix that names `a zone red#1`, which the enumeration refuses.
func TestInsertFixSkipsARefusedAddress(t *testing.T) {
	m := newInsertProbeModel(t)
	require.Equal(t, []string{"b zone blue", "a zone red", "a zone red#1"}, entryKeys(m.editor, "insert-probe", "hop-link"))
	_, err := m.dispatchCommand("insert insert-probe hop-link b zone blue last")
	require.ErrorContains(t, err, "last does not place an entry of hop-link")
	assert.Equal(t, "fix: insert insert-probe hop-link b zone blue after <name> [zone <zone>]", lastLine(err.Error()))
}

// TestInsertEntryUnaddressedLists refuses a move where no word names an entry.
//
// VALIDATES: spec-config-list-entry-insert AC-5: a keyless list, a keyed list
// under one and an inline list are refused by name, with the delete that starts
// the only reordering they take.
// PREVENTS: a word after such a list read as the key of an entry.
func TestInsertEntryUnaddressedLists(t *testing.T) {
	m := newInsertProbeModel(t)
	for _, tc := range []struct{ line, problem string }{
		{"insert insert-probe update r1 before r2", "the entries of update cannot be moved"},
		{"insert insert-probe update rule r1 before r2", "the entries of rule cannot be moved"},
	} {
		_, err := m.dispatchCommand(tc.line)
		require.ErrorContains(t, err, tc.problem)
		require.ErrorContains(t, err, "update has no key")
		assert.Equal(t, "fix: delete insert-probe update", lastLine(err.Error()))
	}

	m.editor.schema = config.NewSchema()
	m.editor.schema.Define("route", config.InlineList(config.TypeString, config.Field("metric", config.Leaf(config.TypeString))))
	_, err := m.cmdInsert([]string{"route", "r1", "before", "r2"})
	require.ErrorContains(t, err, "route is written inline")
	assert.Equal(t, "fix: delete route", lastLine(err.Error()))
}

// TestInsertEntryMultiKeyList moves entries that share their first key value.
//
// VALIDATES: spec-config-list-entry-insert AC-12: the full key names the entry,
// and a short, long, repeated or refused key word is answered with the full
// form.
// PREVENTS: a move of another entry with the same first value.
func TestInsertEntryMultiKeyList(t *testing.T) {
	m := newInsertProbeModel(t)
	links := func() []string { return entryKeys(m.editor, "insert-probe", "link") }
	start := []string{"a zone blue", "a zone red", "b"}
	require.Equal(t, start, links())

	for _, tc := range []struct{ line, problem, fix string }{
		{
			"insert insert-probe link a before b", "link a is not in the configuration",
			"insert insert-probe link a [zone <zone>] before b",
		},
		{
			"insert insert-probe link b before a", "link a is not in the configuration",
			"insert insert-probe link b before a [zone <zone>]",
		},
		{
			"insert insert-probe link b before a zone red note", `"note" follows the address of link a zone red`,
			"insert insert-probe link b before a zone red",
		},
		{
			"insert insert-probe link b before a zone red zone blue", "zone is given twice",
			"insert insert-probe link b before a [zone <zone>]",
		},
		{
			"insert insert-probe link a zone red zone blue before b", "zone is given twice",
			"insert insert-probe link a [zone <zone>] before <name> [zone <zone>]",
		},
		{
			"insert insert-probe link b before a zone green", `"green" is not an accepted value`,
			"insert insert-probe link b before a zone <blue|red>",
		},
		{
			"insert insert-probe link a zone green before b", `"green" is not an accepted value`,
			"insert insert-probe link a zone <blue|red> before b",
		},
	} {
		_, err := m.dispatchCommand(tc.line)
		require.ErrorContains(t, err, tc.problem, tc.line)
		assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()), tc.line)
		assert.Equal(t, start, links(), tc.line)
	}

	result, err := m.dispatchCommand("insert insert-probe link b before a zone red")
	require.NoError(t, err)
	assert.Equal(t, "Moved link b before a zone red", result.statusMessage)
	assert.Equal(t, []string{"a zone blue", "b", "a zone red"}, links())
	_, err = m.dispatchCommand("insert insert-probe link a zone blue after a zone red")
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a zone red", "a zone blue"}, links())
}

// TestInsertEntryMultiKeySaved moves entries of a list whose key has two leaves, in a
// session, and follows the order from the screen to the committed file.
//
// VALIDATES: spec-config-list-entry-insert A-1 and AC-12 for a key of several leaves:
// the draft of two saves and the committed file show the order of the screen, also
// for an entry that the session made.
// PREVENTS: a recorded move that names an entry by its first key value alone, and one
// that a save or a commit loses.
func TestInsertEntryMultiKeySaved(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{
			"beside one of two that share a first value",
			[]string{"insert insert-probe link b before a zone red"},
			[]string{"a zone blue", "b", "a zone red"},
		},
		{
			"before the one with the same first value",
			[]string{"insert insert-probe link a zone red before a zone blue"},
			[]string{"a zone red", "a zone blue", "b"},
		},
		{
			"made in the session",
			[]string{"set insert-probe link c zone red note made", "insert insert-probe link c zone red after a zone blue"},
			[]string{"a zone blue", "c zone red", "a zone red", "b"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(yangtest.UseModule(t, "ze-insert-probe-conf.yang", insertProbe))
			ed := openInsertSession(t, insertProbeConfig)
			m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
			require.NoError(t, err)
			require.Equal(t, []string{"a zone blue", "a zone red", "b"}, entryKeys(ed, "insert-probe", "link"))
			for _, line := range tc.lines {
				_, err := m.dispatchCommand(line)
				require.NoError(t, err, line)
			}
			insertRequireSaved(t, ed, tc.want, "insert-probe", "link")
			insertRequireCommitted(t, ed, tc.want, "insert-probe", "link")
		})
	}
}

// TestInsertEntryRepeatedKey moves entries of a list that holds one key twice.
//
// VALIDATES: spec-config-list-entry-insert AC-23 in plain mode: the typed key
// moves the entry written first, the generated address moves the repeat and
// serves as a reference, and the status line shows the address.
// PREVENTS: a move of the other entry written under the same key.
func TestInsertEntryRepeatedKey(t *testing.T) {
	for _, tc := range []struct {
		line, status string
		want         []string
	}{
		{"insert insert-probe hop edge after core", "Moved hop edge after core", []string{"edge#1", "core", "edge"}},
		{"insert insert-probe hop edge#1 after core", "Moved hop edge#1 after core", []string{"edge", "core", "edge#1"}},
		{"insert insert-probe hop core before edge#1", "Moved hop core before edge#1", []string{"edge", "core", "edge#1"}},
	} {
		t.Run(tc.line, func(t *testing.T) {
			m := newInsertProbeModel(t)
			require.Equal(t, []string{"edge", "edge#1", "core"}, entryKeys(m.editor, "insert-probe", "hop"))
			result, err := m.dispatchCommand(tc.line)
			require.NoError(t, err)
			assert.Equal(t, tc.status, result.statusMessage)
			assert.Equal(t, tc.want, entryKeys(m.editor, "insert-probe", "hop"))
			hops := m.editor.tree.GetContainer("insert-probe").GetList("hop")
			note, _ := hops["edge#1"].Get("note")
			assert.Equal(t, "second", note, "the repeat keeps its payload")
		})

		// A saved file can give the repeats new addresses, so the notes tell which
		// entry stands where.
		t.Run("session: "+tc.line, func(t *testing.T) {
			t.Cleanup(yangtest.UseModule(t, "ze-insert-probe-conf.yang", insertProbe))
			ed := openInsertSession(t, insertProbeConfig)
			m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
			require.NoError(t, err)
			result, err := m.dispatchCommand(tc.line)
			require.NoError(t, err)
			assert.Equal(t, tc.status, result.statusMessage)
			assert.Equal(t, tc.want, entryKeys(ed, "insert-probe", "hop"))
			notes := func(tree *config.Tree) []string {
				var stood []string
				for _, hop := range tree.GetContainer("insert-probe").GetListOrdered("hop") {
					note, _ := hop.Value.Get("note")
					stood = append(stood, note)
				}
				return stood
			}
			want := notes(ed.tree)
			require.NoError(t, ed.SaveDraft())
			assert.Equal(t, want, notes(draftMarkerSaved(t, ed)), "the draft")
			savedDraftCommit(t, ed, false)
			assert.Equal(t, want, notes(committedLoadTree(t, ed, ed.originalPath)), "the committed file")
		})
	}
}

// TestInsertCompletionOffersOnlyTargets completes a path word where the schema
// also holds plain leaves.
//
// VALIDATES: spec-config-list-entry-insert AC-14: Tab offers the containers,
// lists and leaf-lists an insert path goes through or ends at, and the key
// leaves that go on with an entry address.
// PREVENTS: Tab offering a plain leaf, which insert refuses, and a filter that
// takes the key leaves or the values of a leaf-list with it.
func TestInsertCompletionOffersOnlyTargets(t *testing.T) {
	complete := func(m *Model, input string, context ...string) []string {
		return completionTexts(m.completer.Complete(m.editor.Tree(), input, context))
	}

	peers := newInsertModel(t, insertPeersConfig)
	assert.Contains(t, complete(peers, "insert "), "bgp")
	assert.Contains(t, complete(peers, "insert bgp "), "peer")
	assert.Contains(t, complete(peers, "set bgp ro"), "router-id", "set takes a plain leaf")
	assert.NotContains(t, complete(peers, "insert bgp "), "router-id")
	assert.NotContains(t, complete(peers, "insert bgp ro"), "router-id")
	assert.NotContains(t, complete(peers, "insert ro", "bgp"), "router-id")
	assert.Empty(t, complete(peers, "insert bgp router-id "), "a plain leaf leads to no target")

	probe := newInsertProbeModel(t)
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"insert insert-probe ", []string{"hop", "hop-link", "label", "link", "update"}},
		{"insert insert-probe hop edge ", []string{"before", "after", "member"}},
		{"insert insert-probe hop edge mem", []string{"member"}},
		{"insert insert-probe hop edge no", []string{}},
		{"insert insert-probe link a ", []string{"zone"}},
		{"insert insert-probe link a zo", []string{"zone"}},
		{"insert insert-probe link a no", []string{}},
		{"insert insert-probe link a zone ", []string{"blue", "red"}},
		{"insert insert-probe link a zone r", []string{"red"}},
		{"insert insert-probe link a zone red ", []string{"before", "after"}},
	} {
		assert.Equal(t, tc.want, complete(probe, tc.input), tc.input)
	}
	values := complete(probe, "insert insert-probe label ")
	assert.NotEmpty(t, values, "a leaf-list takes a value")
	assert.Equal(t, complete(probe, "set insert-probe label "), values)
}

// TestInsertListCompletion completes both forms of insert, word by word.
//
// VALIDATES: spec-config-list-entry-insert AC-14: entry keys, then before and
// after, then the other entries; a leaf-list takes first and last too.
// PREVENTS: Tab offering a new key, the wildcard, the moved entry as its own
// reference, or a position the form refuses.
func TestInsertListCompletion(t *testing.T) {
	complete := func(m *Model, input string, context ...string) []string {
		return completionTexts(m.completer.Complete(m.editor.Tree(), input, context))
	}

	peers := newInsertModel(t, insertPeersConfig)
	assert.Equal(t, []string{"zulu", "alpha", "mike"}, complete(peers, "insert bgp peer "))
	assert.Equal(t, []string{"zulu", "alpha", "mike"}, complete(peers, "insert peer ", "bgp"))
	assert.Equal(t, []string{"mike"}, complete(peers, "insert bgp peer mi"))
	assert.Empty(t, complete(peers, "insert bgp peer oscar"), "insert creates no entry")
	entry := complete(peers, "insert bgp peer mike ")
	require.GreaterOrEqual(t, len(entry), 2)
	assert.Equal(t, []string{"before", "after"}, entry[:2])
	assert.NotContains(t, entry, "first")
	assert.NotContains(t, entry, "last")
	assert.Contains(t, complete(peers, "insert bgp peer mike bef"), "before")
	assert.Equal(t, []string{"zulu", "alpha"}, complete(peers, "insert bgp peer mike before "))
	assert.Equal(t, []string{"alpha"}, complete(peers, "insert bgp peer mike after al"))
	assert.Empty(t, complete(peers, "insert bgp peer mike before zulu "))
	assert.Empty(t, complete(peers, "insert bgp peer mike beside "))

	// The position is inside the entry, which is then the one that moves.
	inside := complete(peers, "insert ", "bgp", "peer", "mike")
	require.GreaterOrEqual(t, len(inside), 2)
	assert.Equal(t, []string{"before", "after"}, inside[:2])
	assert.Equal(t, entry, inside, "Tab offers what it offers behind the whole path")
	assert.Equal(t, []string{"zulu", "alpha"}, complete(peers, "insert before ", "bgp", "peer", "mike"))
	assert.Equal(t, []string{"alpha"}, complete(peers, "insert after al", "bgp", "peer", "mike"))
	assert.Empty(t, complete(peers, "insert before zulu ", "bgp", "peer", "mike"))

	probe := newInsertProbeModel(t)
	positions := []string{"before", "after", "first", "last"}
	assert.Equal(t, positions, complete(probe, "insert insert-probe label two "))
	assert.Equal(t, []string{"one"}, complete(probe, "insert insert-probe label two before "))
	assert.Empty(t, complete(probe, "insert insert-probe label two first "))
	assert.Equal(t, positions, complete(probe, "insert insert-probe hop edge member two "))
	assert.Equal(t, []string{"a", "b"}, complete(probe, "insert insert-probe link "), "a shared first value is offered once")
	assert.Contains(t, complete(probe, "insert insert-probe link a "), "zone")
	assert.NotContains(t, complete(probe, "insert insert-probe link a "), "before", "no entry is stored under link a alone")
	assert.NotContains(t, complete(probe, "insert insert-probe link a "), "after")
	for _, held := range []string{"link a zone red ", "link a zone blue ", "link b "} {
		assert.Subset(t, complete(probe, "insert insert-probe "+held), []string{"before", "after"}, held)
	}
	assert.NotContains(t, complete(peers, "insert bgp peer oscar "), "before", "insert moves an entry that exists")
	assert.Equal(t, []string{"a", "b"}, complete(probe, "insert insert-probe link a zone red before "))
	assert.Equal(t, []string{"zone"}, complete(probe, "insert insert-probe link b before a "))
	assert.Equal(t, []string{"zone"}, complete(probe, "insert insert-probe link b before a zo"))
}

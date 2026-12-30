// VALIDATES: spec-session-editor-file-mode-parity AC-1, AC-3, AC-4, AC-5 at the
// editor: a session load records the difference as per-leaf change entries,
// deletes for a replace, and nothing for refused input.
// PREVENTS: a session load that bypasses write-through, records unchanged
// leaves, drops the deletes a replace implies, or writes half a load.

package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// loadSessionTwoPeers is validBGPConfig with a second peer, so a replace has a
// list entry to delete.
const loadSessionTwoPeers = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 1.1.1.1
			}
		}
		session {
			asn {
				remote 65001
			}
		}
		timer { receive-hold-time 90; }
	}
	peer peer2 {
		connection {
			remote {
				ip 2.2.2.2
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

// newLoadSessionEditor opens a session editor over content for user thomas.
func newLoadSessionEditor(t *testing.T, content string) (*Editor, *EditSession, string) {
	t.Helper()
	configPath := writeTestConfig(t, content)
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	session := NewEditSession("thomas", "ssh")
	ed.SetSession(session)
	return ed, session, configPath
}

// parseLoadInput parses hierarchical input rooted at the schema root.
func parseLoadInput(t *testing.T, ed *Editor, input string) *config.Tree {
	t.Helper()
	tree, err := config.NewParser(ed.schema).Parse(input)
	require.NoError(t, err)
	return tree
}

// committedLoadTree reopens the committed config.
func committedLoadTree(t *testing.T, ed *Editor, configPath string) *config.Tree {
	t.Helper()
	committed, err := NewEditorWithStorage(ed.store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { committed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	return committed.tree
}

// TestSessionLoadMergeEmitsPerLeafEntries verifies AC-1 and R-6 at the editor:
// a merge records one set per added or changed leaf, none for a leaf equal to
// the session value, and the commit applies them.
func TestSessionLoadMergeEmitsPerLeafEntries(t *testing.T) {
	ed, session, configPath := newLoadSessionEditor(t, validBGPConfig)
	loaded := parseLoadInput(t, ed, `bgp {
	router-id 5.6.7.8
	session { asn { local 65000; } }
	peer peer1 { timer { receive-hold-time 120; } }
}`)

	require.NoError(t, ed.LoadMerge(nil, loaded))

	assert.ElementsMatch(t, []string{
		"set bgp router-id",
		"set bgp peer peer1 timer receive-hold-time",
	}, pendingKinds(ed, session.ID))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	bgp := committedLoadTree(t, ed, configPath).GetContainer("bgp")
	routerID, _ := bgp.Get("router-id")
	assert.Equal(t, "5.6.7.8", routerID)
	hold, _ := bgp.GetList("peer")["peer1"].GetContainer("timer").Get("receive-hold-time")
	assert.Equal(t, "120", hold)
}

// TestSessionLoadReplaceEmitsDeletes verifies AC-3 and AC-4 at the editor: an
// absolute replace records a delete for an omitted leaf and a delete-entry for
// an omitted list entry; a replace at a context path touches nothing outside it.
func TestSessionLoadReplaceEmitsDeletes(t *testing.T) {
	ed, session, configPath := newLoadSessionEditor(t, loadSessionTwoPeers)
	loaded := parseLoadInput(t, ed, validBGPConfig)
	peer1 := loaded.GetContainer("bgp").GetList("peer")["peer1"]
	peer1.RemoveContainer("timer")

	require.NoError(t, ed.LoadReplace(nil, loaded))

	assert.ElementsMatch(t, []string{
		"delete bgp peer peer1 timer",
		"delete bgp peer peer2",
	}, pendingKinds(ed, session.ID))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	peers := committedLoadTree(t, ed, configPath).GetContainer("bgp").GetList("peer")
	assert.Nil(t, peers["peer2"])
	assert.Nil(t, peers["peer1"].GetContainer("timer"), "the omitted timer container is deleted")

	// AC-4: replace at bgp peer peer1 with a body that changes the remote ip
	// and omits the session container; router-id outside it is untouched.
	context := []string{"bgp", "peer", "peer1"}
	body := parseLoadInput(t, ed, `bgp { peer peer1 { connection { remote { ip 9.9.9.9; } } } }`).
		GetContainer("bgp").GetList("peer")["peer1"]

	require.NoError(t, ed.LoadReplace(context, body))

	assert.ElementsMatch(t, []string{
		"set bgp peer peer1 connection remote ip",
		"delete bgp peer peer1 session",
	}, pendingKinds(ed, session.ID))
	routerID, _ := ed.tree.GetContainer("bgp").Get("router-id")
	assert.Equal(t, "1.2.3.4", routerID)
}

// TestSessionLoadRefusesBadInputAtomically verifies AC-5 and R-4 at the editor:
// a load whose tree the schema refuses at the context writes nothing.
func TestSessionLoadRefusesBadInputAtomically(t *testing.T) {
	ed, session, configPath := newLoadSessionEditor(t, validBGPConfig)
	before, readErr := ed.store.ReadFile(ChangePath(configPath, session.User))
	_ = readErr //nolint:errcheck // no change file yet is the expected state
	loaded := parseLoadInput(t, ed, `bgp { router-id 5.6.7.8; }`)

	err := ed.LoadMerge([]string{"bgp", "nosuch"}, loaded)
	require.Error(t, err)

	after, _ := ed.store.ReadFile(ChangePath(configPath, session.User)) //nolint:errcheck // compared below
	assert.Equal(t, string(before), string(after))
	assert.Empty(t, pendingKinds(ed, session.ID))
	routerID, _ := ed.tree.GetContainer("bgp").Get("router-id")
	assert.Equal(t, "1.2.3.4", routerID)
}

// loadIfaceAddresses is an interface block whose unit 0 ipv4 address, a
// bracket-syntax leaf-list (ze:syntax "bracket"), holds addrs. The unit
// carries a description so it survives a load that deletes the address.
func loadIfaceAddresses(addrs string) string {
	return `interface {
	ethernet eth9 {
		unit 0 {
			description lab;
			ipv4 {
				address [ ` + addrs + ` ];
			}
		}
	}
}
`
}

// committedIfaceAddresses answers the committed unit 0 ipv4 address members.
func committedIfaceAddresses(t *testing.T, ed *Editor, configPath string) []string {
	t.Helper()
	eth := committedLoadTree(t, ed, configPath).GetContainer("interface").GetList("ethernet")["eth9"]
	require.NotNil(t, eth, "interface ethernet eth9 must survive the commit")
	unit := eth.GetList("unit")["0"]
	require.NotNil(t, unit)
	// Every parser stores a bracket leaf-list as members plus the scalar
	// mirror, so the member store answers here whatever format the commit wrote.
	// A load that deletes the address leaves no ipv4 container at all.
	ipv4 := unit.GetContainer("ipv4")
	if ipv4 == nil {
		return nil
	}
	return ipv4.GetSlice("address")
}

// loadIfaceIPv4 answers the unit 0 ipv4 container of tree.
func loadIfaceIPv4(t *testing.T, tree *config.Tree) *config.Tree {
	t.Helper()
	eth := tree.GetContainer("interface").GetList("ethernet")["eth9"]
	require.NotNil(t, eth)
	unit := eth.GetList("unit")["0"]
	require.NotNil(t, unit)
	return unit.GetContainer("ipv4")
}

// requireBracketStoresAgree fails unless every reader of the address
// leaf-list in ipv4 answers want: the member store, ToMap (what a plugin
// receives), the scalar mirror and the serialized text (what a commit writes).
func requireBracketStoresAgree(t *testing.T, ed *Editor, ipv4 *config.Tree, want []string) {
	t.Helper()
	assert.ElementsMatch(t, want, ipv4.GetSlice("address"), "member store")
	assert.ElementsMatch(t, want, ipv4.ToMap()["address"], "ToMap")
	scalar, ok := ipv4.Get("address")
	require.True(t, ok)
	assert.ElementsMatch(t, want, strings.Fields(scalar), "scalar mirror")
	assert.Contains(t, config.SerializeSet(ed.tree, ed.schema), "ipv4 address [ "+scalar+" ]")
}

// TestLoadMergeBracketTwiceBeforeCommit verifies that two merges of a bracket
// leaf-list with no commit between keep every member, in a session and in
// file mode, and that every reader of the leaf-list agrees between them.
//
// VALIDATES: [a], merge [b], merge [c] -> [a b c]; ToMap, GetSlice, the
// scalar and the serializer answer the same members after each write.
// PREVENTS: the second merge unioning against the member store the first
// merge left stale (it wrote the scalar only), which silently dropped b.
func TestLoadMergeBracketTwiceBeforeCommit(t *testing.T) {
	want := []string{"192.0.2.1/24", "192.0.2.2/30", "192.0.2.3/30"}

	ed, _, configPath := newLoadSessionEditor(t, validBGPConfig+loadIfaceAddresses("192.0.2.1/24"))
	require.NoError(t, ed.LoadMerge(nil, parseLoadInput(t, ed, loadIfaceAddresses("192.0.2.2/30"))))
	requireBracketStoresAgree(t, ed, loadIfaceIPv4(t, ed.tree), want[:2])
	require.NoError(t, ed.LoadMerge(nil, parseLoadInput(t, ed, loadIfaceAddresses("192.0.2.3/30"))))
	requireBracketStoresAgree(t, ed, loadIfaceIPv4(t, ed.tree), want)
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.ElementsMatch(t, want, committedIfaceAddresses(t, ed, configPath))

	filePath := writeTestConfig(t, validBGPConfig+loadIfaceAddresses("192.0.2.1/24"))
	file, err := NewEditorWithStorage(newTestTreeStore(t, filePath), filePath)
	require.NoError(t, err)
	t.Cleanup(func() { file.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	require.NoError(t, file.LoadMerge(nil, parseLoadInput(t, file, loadIfaceAddresses("192.0.2.2/30"))))
	require.NoError(t, file.LoadMerge(nil, parseLoadInput(t, file, loadIfaceAddresses("192.0.2.3/30"))))
	requireBracketStoresAgree(t, file, loadIfaceIPv4(t, file.tree), want)
}

// TestLoadBracketSetFormat verifies that a set-format load treats a bracket
// leaf-list exactly as a hierarchical one: a merge adds members, and a
// replace with the configuration's own text changes nothing.
//
// VALIDATES: merge `set ... address [ b ]` over [a] -> [a b]; replace with
// SerializeSet of the configuration records no change.
// PREVENTS: the set parser storing the bracket as a scalar only, so a merge
// replaced the list and a replace recorded a delete and a set for a leaf that
// did not change.
func TestLoadBracketSetFormat(t *testing.T) {
	ed, session, configPath := newLoadSessionEditor(t, validBGPConfig+loadIfaceAddresses("192.0.2.1/24"))

	unchanged, err := ed.ParseLoad(config.SerializeSet(ed.tree, ed.schema), nil)
	require.NoError(t, err)
	require.NoError(t, ed.LoadReplace(nil, unchanged))
	assert.Empty(t, pendingKinds(ed, session.ID), "a replace with the configuration itself changes nothing")

	loaded, err := ed.ParseLoad("set interface ethernet eth9 unit 0 ipv4 address [ 192.0.2.2/30 ]\n", nil)
	require.NoError(t, err)
	require.NoError(t, ed.LoadMerge(nil, loaded))
	want := []string{"192.0.2.1/24", "192.0.2.2/30"}
	requireBracketStoresAgree(t, ed, loadIfaceIPv4(t, ed.tree), want)
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.ElementsMatch(t, want, committedIfaceAddresses(t, ed, configPath))
}

// TestLoadMergeBracketLeafList verifies that a load merges a bracket-syntax
// leaf-list, which the boot parser accepts, instead of refusing it.
//
// VALIDATES: a merge adds the loaded members to the ones the configuration
// holds; a replace leaves exactly the loaded members; a replace whose input
// omits the leaf-list deletes it.
// PREVENTS: `load file absolute merge` refusing `virtual-address [ 203.0.113.1 ]`
// (and every other bracket leaf-list) with "holds several values in a leaf kind
// load cannot apply member by member" while the same file boots.
func TestLoadMergeBracketLeafList(t *testing.T) {
	ed, _, configPath := newLoadSessionEditor(t, validBGPConfig+loadIfaceAddresses("192.0.2.1/24"))

	require.NoError(t, ed.LoadMerge(nil, parseLoadInput(t, ed, loadIfaceAddresses("192.0.2.2/30"))))
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.ElementsMatch(t, []string{"192.0.2.1/24", "192.0.2.2/30"}, committedIfaceAddresses(t, ed, configPath))

	require.NoError(t, ed.LoadReplace(nil, parseLoadInput(t, ed, validBGPConfig+loadIfaceAddresses("198.51.100.1/24"))))
	result, err = ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, []string{"198.51.100.1/24"}, committedIfaceAddresses(t, ed, configPath))

	replaced := parseLoadInput(t, ed, validBGPConfig+loadIfaceAddresses("198.51.100.1/24"))
	replaced.GetContainer("interface").GetList("ethernet")["eth9"].GetList("unit")["0"].GetContainer("ipv4").Delete("address")
	require.NoError(t, ed.LoadReplace(nil, replaced))
	result, err = ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Empty(t, committedIfaceAddresses(t, ed, configPath))
}

// TestParseAtContext verifies config.Parser.ParseAt, the parse a relative
// load runs: a fragment is checked against the context node's children and
// answered rooted at the context; a keyword the context does not hold and a
// context the schema does not know are refused by name.
func TestParseAtContext(t *testing.T) {
	ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
	context := []string{"bgp", "peer", "peer1"}

	body, err := config.NewParser(ed.schema).ParseAt(`connection { remote { ip 9.9.9.9; } }`, context)
	require.NoError(t, err)
	ip, ok := body.GetContainer("connection").GetContainer("remote").Get("ip")
	require.True(t, ok)
	assert.Equal(t, "9.9.9.9", ip)

	_, err = config.NewParser(ed.schema).ParseAt(`router-id 5.6.7.8;`, context)
	require.Error(t, err, "router-id is a bgp leaf, not a peer leaf")
	assert.Contains(t, err.Error(), "unknown keyword: router-id")

	_, err = config.NewParser(ed.schema).ParseAt(`ip 1.1.1.1;`, []string{"bgp", "nosuch"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown context path: bgp nosuch")
}

// loadTwoEdits is a merge that changes two leaves at two depths, so a load
// that applies them one at a time has a middle to fail in: router-id first,
// because loadTree applies a node's leaves before it descends.
const loadTwoEdits = `bgp { router-id 5.6.7.8; peer peer1 { connection { remote { ip 7.7.7.7; } } } }`

// loadState is what a load must leave unchanged when it fails: the session's
// change file on disk, the editor's tree, and its pending changes.
type loadState struct {
	changeFile string
	tree       string
	pending    []string
	dirty      bool
}

func captureLoadState(t *testing.T, ed *Editor, configPath string, session *EditSession) loadState {
	t.Helper()
	state := loadState{tree: config.Serialize(ed.tree, ed.schema), dirty: ed.Dirty()}
	if session == nil {
		return state
	}
	data, err := ed.store.ReadFile(ChangePath(configPath, session.User))
	if err != nil {
		require.ErrorIs(t, err, fs.ErrNotExist)
	}
	state.changeFile = string(data)
	state.pending = pendingKinds(ed, session.ID)
	return state
}

// errChangeMedium is the write failure failingChangeWriteStore injects.
var errChangeMedium = errors.New("change file medium failure")

// failingChangeWriteStore fails every locked write whose bytes hold marker,
// so a test can fail the write that carries one particular edit of a load.
type failingChangeWriteStore struct {
	storage.Storage
	marker []byte
}

func (s *failingChangeWriteStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &failingChangeWriteGuard{WriteGuard: guard, marker: s.marker}, nil
}

type failingChangeWriteGuard struct {
	storage.WriteGuard
	marker []byte
}

func (g *failingChangeWriteGuard) WriteFile(name string, data []byte, mode fs.FileMode) error {
	if bytes.Contains(data, g.marker) {
		return errChangeMedium
	}
	return g.WriteGuard.WriteFile(name, data, mode)
}

// TestLoadRefusedMidwayLeavesCandidateUnchanged verifies that a load is all
// or nothing (R-4): the input carries a valid router-id change, then a remote
// ip holding two values, which load refuses after router-id is applied. The
// session change file, the tree and the pending changes stay as they were, in
// session and in file mode alike, and the error says the candidate is unchanged.
func TestLoadRefusedMidwayLeavesCandidateUnchanged(t *testing.T) {
	for _, mode := range []string{"session", "file"} {
		t.Run(mode, func(t *testing.T) {
			ed, session, configPath := newLoadSessionEditor(t, validBGPConfig)
			if mode == "file" {
				ed.SetSession(nil)
				session = nil
			}
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"), "a pending edit the failed load must keep")
			before := captureLoadState(t, ed, configPath, session)

			loaded := parseLoadInput(t, ed, loadTwoEdits)
			remote := loaded.GetContainer("bgp").GetList("peer")["peer1"].GetContainer("connection").GetContainer("remote")
			remote.AddMultiValueMember("ip", "8.8.8.8")

			err := ed.LoadMerge(nil, loaded)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "candidate unchanged")
			assert.Equal(t, before, captureLoadState(t, ed, configPath, session))
		})
	}
}

// TestLoadWriteFailureLeavesCandidateUnchanged verifies that an I/O failure
// in a session load leaves the candidate as it was: the change-file write
// carrying the second edit (the remote ip) fails, and neither the first edit
// nor the second reaches the change file or the tree.
func TestLoadWriteFailureLeavesCandidateUnchanged(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := &failingChangeWriteStore{Storage: newTestTreeStore(t, configPath), marker: []byte("7.7.7.7")}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	session := NewEditSession("thomas", "ssh")
	ed.SetSession(session)
	before := captureLoadState(t, ed, configPath, session)

	err = ed.LoadMerge(nil, parseLoadInput(t, ed, loadTwoEdits))
	require.ErrorIs(t, err, errChangeMedium)
	assert.Contains(t, err.Error(), "candidate unchanged")
	assert.Equal(t, before, captureLoadState(t, ed, configPath, session))
}

// countingIOStore counts the locked reads and writes of the change file and
// the locked reads of the committed config file.
type countingIOStore struct {
	storage.Storage
	change       string
	config       string
	changeReads  int
	changeWrites int
	configReads  int
}

func (s *countingIOStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &countingIOGuard{WriteGuard: guard, store: s}, nil
}

type countingIOGuard struct {
	storage.WriteGuard
	store *countingIOStore
}

func (g *countingIOGuard) ReadFile(name string) ([]byte, error) {
	switch name {
	case g.store.change:
		g.store.changeReads++
	case g.store.config:
		g.store.configReads++
	}
	return g.WriteGuard.ReadFile(name)
}

func (g *countingIOGuard) WriteFile(name string, data []byte, mode fs.FileMode) error {
	if name == g.store.change {
		g.store.changeWrites++
	}
	return g.WriteGuard.WriteFile(name, data, mode)
}

// TestSessionLoadLargeInputBatched verifies A-3 without a clock: a session
// load of 1250 new peers, the 5000 leaves A-3 names, records every leaf as
// its own change entry and every new peer as its create-entry (shown as the
// value-less `set bgp peer <name>`, docs/architecture/config/
// change-file-structural-ops.md), yet reads the change file and the committed
// config at most once and writes the change file exactly once. A load that re-read either file for
// each leaf did work that grew with the square of the input (1000 peers took
// about 50s). The time is logged for the record, never asserted.
func TestSessionLoadLargeInputBatched(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	session := NewEditSession("thomas", "ssh")
	store := &countingIOStore{
		Storage: newTestTreeStore(t, configPath),
		change:  ChangePath(configPath, session.User),
		config:  configPath,
	}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	ed.SetSession(session)

	const peers = 1250
	var input strings.Builder
	input.WriteString("bgp {\n")
	for i := range peers {
		octet := strconv.Itoa(i%250 + 1)
		third := strconv.Itoa(i/250 + 1)
		input.WriteString("peer big" + strconv.Itoa(i) + " { connection { remote { ip 10." + third + "." + octet + ".1; } local { ip 10." + third + "." + octet + ".2; } } session { asn { remote 65001; } } timer { receive-hold-time 90; } }\n")
	}
	input.WriteString("}\n")
	loaded := parseLoadInput(t, ed, input.String())
	store.changeReads, store.changeWrites, store.configReads = 0, 0, 0

	start := time.Now()
	require.NoError(t, ed.LoadMerge(nil, loaded))
	t.Logf("load of %d peers took %s", peers, time.Since(start))

	assert.LessOrEqual(t, store.changeReads, 1, "the change file is read at most once per load")
	assert.Equal(t, 1, store.changeWrites, "the change file is written once per load")
	assert.LessOrEqual(t, store.configReads, 1, "the committed config is read at most once per load")
	pending := ed.PendingChanges(session.ID)
	assert.Len(t, pending, peers*5, "one change entry per loaded leaf and one per created peer")
	created := 0
	for i := range pending {
		if pending[i].Kind == config.PendingChangeSet && pending[i].Value == "" && strings.Count(pending[i].Path, " ") == 2 {
			created++
		}
	}
	assert.Equal(t, peers, created, "each new peer is recorded once as its own creation")
}

// TestSessionLoadMultiLeafKeyEntry loads entries of a list whose key names several
// leaves into a session that already holds one of them, and commits.
//
// VALIDATES: a merge and a replace add, change and keep such an entry under its
// whole address, a key leaf spelled at its default included, and record no change
// for the leaves of the address.
// PREVENTS: a load, and with it a rollback, refused because the whole key is read
// as the first value of the key.
func TestSessionLoadMultiLeafKeyEntry(t *testing.T) {
	const before = `bfd {
	single-hop-session fe80::a { interface zbl0; shutdown true; }
	single-hop-session fe80::c { interface zbl0; }
}
`
	const input = `bfd {
	single-hop-session fe80::a { interface zbl0; shutdown false; }
	single-hop-session fe80::b { interface zbl0; }
	single-hop-session fe80::b { interface zbl1; network-instance default; shutdown true; }
}
`
	for _, replace := range []bool{false, true} {
		t.Run("replace "+strconv.FormatBool(replace), func(t *testing.T) {
			ed, session, configPath := newLoadSessionEditor(t, before)
			loaded := parseLoadInput(t, ed, input)
			keys := []string{"fe80::a interface zbl0", "fe80::b interface zbl0", "fe80::b interface zbl1"}
			changes := []string{
				"set bfd single-hop-session fe80::a interface zbl0 shutdown",
				"set bfd single-hop-session fe80::b interface zbl0",
				"set bfd single-hop-session fe80::b interface zbl1",
				"set bfd single-hop-session fe80::b interface zbl1 shutdown",
			}
			var err error
			if replace {
				err = ed.LoadReplace(nil, loaded)
				changes = append(changes, "delete bfd single-hop-session fe80::c interface zbl0")
			} else {
				err = ed.LoadMerge(nil, loaded)
				keys = append(keys, "fe80::c interface zbl0")
			}
			require.NoError(t, err)
			assert.Equal(t, keys, sessionKeys(t, ed))
			assert.ElementsMatch(t, changes, pendingKinds(ed, session.ID))

			savedDraftCommit(t, ed, false)
			sessions := committedLoadTree(t, ed, configPath).GetContainer("bfd").GetList("single-hop-session")
			require.Len(t, sessions, len(keys))
			for key, want := range map[string]string{"fe80::a interface zbl0": "false", "fe80::b interface zbl1": "true"} {
				require.NotNil(t, sessions[key], key)
				shutdown, _ := sessions[key].Get("shutdown")
				assert.Equal(t, want, shutdown, key)
			}
			link, _ := sessions["fe80::b interface zbl1"].Get("interface")
			assert.Equal(t, "zbl1", link)
		})
	}
}

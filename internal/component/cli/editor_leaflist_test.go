package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// leafListSeedConfig seeds a valid config with an existing leaf-list so
// delete/idempotency tests start from committed members.
const leafListSeedConfig = validBGPConfig + `
system {
	conntrack {
		module [ ftp ]
	}
}
`

// committedModules parses the committed config file and returns the
// conntrack module members from the multi-value store (the store every
// serializer reads). Reading through a fresh parse proves the change
// survives a restart.
func committedModules(t *testing.T, store storage.Storage, configPath string) []string {
	t.Helper()
	data, err := store.ReadFile(configPath)
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, _, err := config.NewSetParser(schema).ParseWithMeta(stripSchemaStamp(string(data)))
	require.NoError(t, err)
	system := tree.GetContainer("system")
	require.NotNil(t, system, "committed config should contain the system container")
	conntrack := system.GetContainer("conntrack")
	require.NotNil(t, conntrack, "committed config should contain the system conntrack container")
	return conntrack.GetSlice("module")
}

// committedModuleState re-reads the committed config and returns the full
// ordered member view (including deactivated members, tagged), for tests that
// must observe per-member deactivation surviving commit.
func committedModuleState(t *testing.T, store storage.Storage, configPath string) []config.MemberState {
	t.Helper()
	data, err := store.ReadFile(configPath)
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, _, err := config.NewSetParser(schema).ParseWithMeta(stripSchemaStamp(string(data)))
	require.NoError(t, err)
	system := tree.GetContainer("system")
	require.NotNil(t, system, "committed config should contain the system container")
	conntrack := system.GetContainer("conntrack")
	require.NotNil(t, conntrack, "committed config should contain the system conntrack container")
	return conntrack.GetMultiValuesState("module")
}

// stripSchemaStamp drops the leading "# ze-schema:" comment line so the
// set parser sees only set/delete lines.
func stripSchemaStamp(content string) string {
	if strings.HasPrefix(content, "# ze-schema:") {
		if _, rest, found := strings.Cut(content, "\n"); found {
			return rest
		}
	}
	return content
}

// newLeafListSessionEditor creates a tree-backed editor with an active session.
func newLeafListSessionEditor(t *testing.T, seed string) (*Editor, string) {
	t.Helper()
	configPath := writeTestConfig(t, seed)
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSession("thomas", "local"))
	return ed, configPath
}

// TestMemberReplayIgnoresNonmemberKinds preserves the no-op result of named
// nonmember operations and the zero value without changing the tree.
func TestMemberReplayIgnoresNonmemberKinds(t *testing.T) {
	for _, kind := range []config.StructuralOpType{
		"", config.StructuralOpRename, config.StructuralOpDeleteEntry,
		config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
	} {
		t.Run(string(kind), func(t *testing.T) {
			ed, _ := newLeafListSessionEditor(t, leafListSeedConfig)
			before := config.Serialize(ed.tree, ed.schema)
			op := config.StructuralOp{
				Type: kind, ParentPath: config.EditTokens{"system", "conntrack"}, ListName: "module", NewKey: "ftp",
			}
			require.NoError(t, applyMemberOp(ed.tree, ed.schema, op))
			assert.Equal(t, before, config.Serialize(ed.tree, ed.schema))
		})
	}
}

// TestMemberWriteThroughRejectsNonmemberKinds keeps unsupported named
// operations and zero from reaching the file-writing and dirty-state suffix.
func TestMemberWriteThroughRejectsNonmemberKinds(t *testing.T) {
	for _, kind := range []config.StructuralOpType{
		"", config.StructuralOpRename, config.StructuralOpDeleteEntry,
		config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
	} {
		t.Run(string(kind), func(t *testing.T) {
			ed, configPath := newLeafListSessionEditor(t, leafListSeedConfig)
			before := config.Serialize(ed.tree, ed.schema)
			ed.draftSaved = true
			err := ed.writeThroughMemberOp([]string{"system", "conntrack"}, kind, "module", "ftp", "", "")
			require.ErrorContains(t, err, "unsupported member op")
			assert.Equal(t, before, config.Serialize(ed.tree, ed.schema))
			assert.False(t, ed.dirty.Load())
			assert.True(t, ed.draftSaved)
			_, readErr := ed.store.ReadFile(ChangePath(configPath, "thomas"))
			require.Error(t, readErr, "rejected operation must not create a change file")
		})
	}
}

// TestSessionLeafListSetCommits is the AC-1 regression for Bug B: a session
// `set system conntrack module sip` used to report "0 change(s) applied"
// because writeThroughSet stored the value in the scalar map while every
// leaf-list serializer reads the multi-value map.
//
// VALIDATES: AC-1 "Session committed: 1 change(s) applied; change file
// non-empty; committed config contains module sip in the
// multi-value store; survives restart".
// PREVENTS: leaf-list session edits silently dropped at serialize/commit.
func TestSessionLeafListSetCommits(t *testing.T) {
	ed, configPath := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))

	changeData, err := ed.store.ReadFile(ChangePath(configPath, "thomas"))
	require.NoError(t, err, "change file should exist after write-through")
	assert.Contains(t, string(changeData), "sip",
		"change file must contain the leaf-list member (was empty before the fix)")

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied, "leaf-list set must count as an applied change")

	members := committedModules(t, ed.store, configPath)
	assert.Equal(t, []string{"sip"}, members,
		"committed config must hold the member in the multi-value store")
}

// TestSessionLeafListAddMember verifies JunOS-style add-member semantics.
//
// VALIDATES: AC-2 "BOTH members present after commit (add-member, not replace)".
// PREVENTS: second `set` replacing the whole leaf-list.
func TestSessionLeafListAddMember(t *testing.T) {
	ed, configPath := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "tftp"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 2, result.Applied, "each added member counts as one change")

	members := committedModules(t, ed.store, configPath)
	assert.ElementsMatch(t, []string{"sip", "tftp"}, members,
		"both members must survive commit (add-member, not replace)")
}

// TestSessionLeafListAddMemberPreservesExisting: adding a member must not
// drop members already committed before the session started.
//
// VALIDATES: AC-2 add-member against a non-empty committed leaf-list.
// PREVENTS: commit replacing the committed list with only the session's members.
func TestSessionLeafListAddMemberPreservesExisting(t *testing.T) {
	ed, configPath := newLeafListSessionEditor(t, leafListSeedConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	members := committedModules(t, ed.store, configPath)
	assert.ElementsMatch(t, []string{"ftp", "sip"}, members,
		"committed member must be preserved alongside the new one")
}

// TestSessionLeafListSetIdempotent: setting the same member twice must not
// duplicate it (matches non-session insert semantics, which reject dups).
//
// VALIDATES: AC-3 "Idempotent: member not duplicated".
// PREVENTS: unbounded duplicate growth from repeated set commands.
func TestSessionLeafListSetIdempotent(t *testing.T) {
	ed, configPath := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	members := committedModules(t, ed.store, configPath)
	assert.Equal(t, []string{"sip"}, members, "duplicate set must not duplicate the member")
}

// TestSessionLeafListDeleteMember: deleting one member removes only that
// member.
//
// VALIDATES: AC-4 "Only that member removed; the other remains".
// PREVENTS: member delete wiping the whole leaf-list.
func TestSessionLeafListDeleteMember(t *testing.T) {
	seed := validBGPConfig + `
system {
	conntrack {
		module [ ftp sip ]
	}
}
`
	ed, configPath := newLeafListSessionEditor(t, seed)

	require.NoError(t, ed.deleteLeafListValue([]string{"system", "conntrack"}, "module", "sip"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	members := committedModules(t, ed.store, configPath)
	assert.Equal(t, []string{"ftp"}, members,
		"only the deleted member is removed; the other remains")
}

// TestScalarLeafStillCommits is the AC-6 control case: scalar leaves keep
// working through the same session commit path.
//
// VALIDATES: AC-6 "set bgp router-id 9.9.9.9, commit still Applied=1".
// PREVENTS: leaf-list support regressing scalar write-through/commit.
func TestScalarLeafStillCommits(t *testing.T) {
	ed, configPath := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied)

	data, err := ed.store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "router-id 9.9.9.9")
}

// TestLeafListConflictDetection: two sessions adding DIFFERENT members to
// the same leaf-list is not a conflict (members are independent); one
// session deleting the member another session adds IS a live conflict.
//
// VALIDATES: AC-7 "no false stale conflict for non-overlapping members;
// real conflict surfaced where it exists".
// PREVENTS: add-member sessions blocking each other spuriously.
func TestLeafListConflictDetection(t *testing.T) {
	configPath := writeTestConfig(t, leafListSeedConfig)

	store := newTestTreeStore(t, configPath)
	edA, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edA.Close() //nolint:errcheck // test cleanup
	edA.SetSession(NewEditSession("alice", "local"))

	edB, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edB.Close() //nolint:errcheck // test cleanup
	edB.SetSession(NewEditSession("bob", "local"))

	// Non-overlapping members: no conflict in either direction.
	require.NoError(t, edA.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, edB.SetValue([]string{"system", "conntrack"}, "module", "tftp"))
	conflicts, err := edA.detectConflicts()
	require.NoError(t, err)
	assert.Empty(t, conflicts, "different members must not conflict")
	conflicts, err = edB.detectConflicts()
	require.NoError(t, err)
	assert.Empty(t, conflicts, "different members must not conflict")

	resultA, err := edA.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, resultA.Conflicts, "no stale conflict for non-overlapping members")

	resultB, err := edB.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, resultB.Conflicts, "no stale conflict for non-overlapping members")

	members := committedModules(t, store, configPath)
	assert.ElementsMatch(t, []string{"ftp", "sip", "tftp"}, members,
		"both sessions' members and the seed member must all be committed")

	// Same member, opposing intents on a committed member: live conflict.
	// Bob re-asserts the seed member while Alice deletes it.
	require.NoError(t, edB.SetValue([]string{"system", "conntrack"}, "module", "ftp"))
	require.NoError(t, edA.deleteLeafListValue([]string{"system", "conntrack"}, "module", "ftp"))
	conflicts, err = edA.detectConflicts()
	require.NoError(t, err)
	assert.NotEmpty(t, conflicts, "set vs delete of the same member must conflict")
}

// TestDiscardPathPreservesOtherSessionMembers: a partial discard of one
// session's added member must remove only that member from the shared
// per-user change tree. Delete(leafName) wiped the whole leaf-list, so the
// other session's member survived only via the serializer's orphan-intent
// fallback, which emitted its set line twice (member path + writeDeleteMetaLines).
//
// VALIDATES: member-aware removal in DiscardSessionPath partial discard.
// PREVENTS: same-user sibling sessions' members degrading to duplicated
// orphan lines in the change file after a partial discard.
func TestDiscardPathPreservesOtherSessionMembers(t *testing.T) {
	configPath := writeTestConfig(t, leafListSeedConfig)

	store := newTestTreeStore(t, configPath)
	edA, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edA.Close() //nolint:errcheck // test cleanup
	edA.SetSession(NewEditSession("thomas", "local"))

	edB, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edB.Close() //nolint:errcheck // test cleanup
	// Different origin: session IDs embed user@origin%start-second, so two
	// same-origin sessions created in the same second would collide.
	edB.SetSession(NewEditSession("thomas", "ssh"))

	require.NoError(t, edA.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, edB.SetValue([]string{"system", "conntrack"}, "module", "tftp"))

	require.NoError(t, edA.DiscardSessionPath([]string{"system", "conntrack", "module"}))

	changeData, err := store.ReadFile(ChangePath(configPath, "thomas"))
	require.NoError(t, err)
	content := string(changeData)
	assert.NotContains(t, content, "sip",
		"discarded member must leave the change file")
	assert.Equal(t, 1, strings.Count(content, "set system conntrack module tftp"),
		"sibling session's member must survive in the tree exactly once, not as a duplicated orphan line")

	result, err := edB.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	members := committedModules(t, store, configPath)
	assert.ElementsMatch(t, []string{"ftp", "tftp"}, members,
		"commit after sibling discard must apply only the surviving member")
}

// TestCommitSessionCandidateAppliesLeafList: the transactional (candidate)
// commit path applies leaf-list members too — this is the path SSH commits
// take once the reload notifier is wired.
//
// VALIDATES: leaf-list survives the CommitSessionCandidate apply loop.
// PREVENTS: fixing only the bare CommitSession path.
func TestCommitSessionCandidateAppliesLeafList(t *testing.T) {
	ed, _ := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))

	result, content, err := ed.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied)
	assert.Contains(t, content, "module sip",
		"candidate content must contain the leaf-list member")
}

// twoSessionsAddOneMember opens two editors of one account whose logins are a
// minute apart. The first adds module sip and saves its draft, as a
// refused commit leaves it. The second then adds the same member.
func twoSessionsAddOneMember(t *testing.T) (first, second *Editor, configPath string) {
	t.Helper()
	configPath = writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)
	start := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	open := func(at time.Time) *Editor {
		ed, err := NewEditorWithStorage(store, configPath)
		require.NoError(t, err)
		t.Cleanup(func() { _ = ed.Close() })
		ed.SetSession(NewEditSessionAt("thomas", "ssh", at))
		return ed
	}
	first, second = open(start), open(start.Add(time.Minute))
	require.NoError(t, first.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, first.SaveDraft())
	require.NoError(t, second.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	return first, second, configPath
}

// TestCommitKeepsAMemberAnotherSessionAdded: the draft holds a member that
// another session added, and this session adds it too. The commit applies it.
//
// VALIDATES: the member is in the candidate and in the count.
// PREVENTS: a commit that leaves the member out and reports success.
// MUTATION (by reasoning, not run): write the line of the first owner only in
// writeLeafListMemberLines, and the draft has no change of the second session,
// so Applied is 0 and the candidate is empty.
func TestCommitKeepsAMemberAnotherSessionAdded(t *testing.T) {
	_, second, _ := twoSessionsAddOneMember(t)

	result, content, err := second.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts, "two sessions that add one member agree")
	assert.Equal(t, 1, result.Applied)
	assert.Contains(t, content, "module sip")
}

// TestDiscardLeavesAMemberAnotherSessionAdded: both sessions saved the same
// member. The first discards all its changes, and the second still commits it.
//
// VALIDATES: a discard takes only the ownership of its own session.
// PREVENTS: a discard that takes the saved change of another session with it.
// MUTATION (by reasoning, not run): write the line of the first owner only in
// writeLeafListMemberLines, and the discard removes the one entry the draft
// has, so the second commit applies nothing.
func TestDiscardLeavesAMemberAnotherSessionAdded(t *testing.T) {
	first, second, configPath := twoSessionsAddOneMember(t)
	require.NoError(t, second.SaveDraft())
	require.NoError(t, first.DiscardSessionPath(nil))

	result, err := second.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied)
	assert.Equal(t, []string{"sip"}, committedModules(t, second.store, configPath))
}

// TestSessionLeafListInsertDeactivate: insert/deactivate/activate work in
// session mode (previously refused with errInsertNotSupportedInSessionMode
// and friends) and persist through commit with exact member order.
//
// VALIDATES: AC-5 "insert/deactivate/activate on a leaf-list works in
// session mode; persists through commit".
// PREVENTS: session editors silently lacking ordered leaf-list operations.
func TestSessionLeafListInsertDeactivate(t *testing.T) {
	seed := validBGPConfig + `
system {
	conntrack {
		module [ ftp sip ]
	}
}
`
	ed, configPath := newLeafListSessionEditor(t, seed)

	require.NoError(t, ed.InsertLeafListValue([]string{"system", "conntrack"}, "module", "tftp", config.InsertFirst, ""),
		"insert must work in session mode")
	require.NoError(t, ed.DeactivateLeafListValue([]string{"system", "conntrack"}, "module", "sip"),
		"deactivate must work in session mode")

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	members := committedModules(t, ed.store, configPath)
	assert.Equal(t, []string{"tftp", "ftp"}, members,
		"active members survive commit in order (deactivated member excluded from effective view)")
	assert.Equal(t, []config.MemberState{
		{Value: "tftp"}, {Value: "ftp"}, {Value: "sip", Inactive: true},
	}, committedModuleState(t, ed.store, configPath),
		"insert position and per-member deactivation must survive commit exactly")

	require.NoError(t, ed.ActivateLeafListValue([]string{"system", "conntrack"}, "module", "sip"),
		"activate must work in session mode")
	result, err = ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	members = committedModules(t, ed.store, configPath)
	assert.Equal(t, []string{"tftp", "ftp", "sip"}, members,
		"activation must restore the member in place")
}

// TestSessionLeafListPendingDiffMatchesCommit: what the pending view shows
// is exactly what commit applies — one pending change per member.
//
// VALIDATES: AC-11 "what the + diff shows is exactly what commit applies".
// PREVENTS: 'shows value but applies 0' mismatch between diff and commit.
func TestSessionLeafListPendingDiffMatchesCommit(t *testing.T) {
	ed, _ := newLeafListSessionEditor(t, validBGPConfig)

	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "sip"))
	require.NoError(t, ed.SetValue([]string{"system", "conntrack"}, "module", "tftp"))

	pending := ed.PendingChanges(ed.session.ID)
	require.Len(t, pending, 2, "each member must appear as its own pending change")
	values := []string{pending[0].Value, pending[1].Value}
	assert.ElementsMatch(t, []string{"sip", "tftp"}, values)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, len(pending), result.Applied,
		"commit must apply exactly the pending changes the diff showed")
}

// newListSends answers the members of the community list of group in tree, a
// deactivated one marked with "!", and nil when tree has no such container.
func newListSends(ed *Editor, tree *config.Tree, group string) []string {
	parent := walkPath(tree, ed.schema, savedReuseCommunity(group))
	if parent == nil {
		return nil
	}
	var members []string
	for _, state := range parent.GetMultiValuesState("send") {
		if state.Inactive {
			members = append(members, "!"+state.Value)
			continue
		}
		members = append(members, state.Value)
	}
	return members
}

// newListEditor opens a session over a committed group first that has no community
// list, and no group fresh.
func newListEditor(t *testing.T) *Editor {
	t.Helper()
	ed := savedReplayEditor(t)
	require.NoError(t, ed.SetValue([]string{"bgp", "group", "first"}, "description", "no community"))
	savedReplayCommit(t, ed)
	return ed
}

func newListSet(t *testing.T, ed *Editor, group, member string) {
	t.Helper()
	require.NoError(t, ed.SetValue(savedReuseCommunity(group), "send", member))
}

func newListInsert(t *testing.T, ed *Editor, group, member, position string) {
	t.Helper()
	require.NoError(t, ed.InsertLeafListValue(savedReuseCommunity(group), "send", member, position, ""))
}

func newListDelete(t *testing.T, ed *Editor, group, member string) {
	t.Helper()
	require.NoError(t, ed.DeleteByPath(append(savedReuseCommunity(group), "send", member)))
}

// TestInsertAfterSetInNewList inserts a member in a leaf-list whose container only
// settings of the session made, in a committed group and in a new one.
//
// VALIDATES: the view, the draft after two saves and both commits hold the same
// members in the same order, also under the new name of a rename and a copy.
// PREVENTS: an insert that takes the last setting of its container, so that a save
// drops the members from the draft and no commit, forced or not, can publish them.
func TestInsertAfterSetInNewList(t *testing.T) {
	bgp := []string{"bgp"}
	both := []string{"extended", "large"}
	setAndInsert := func(t *testing.T, ed *Editor, group string) {
		t.Helper()
		newListSet(t, ed, group, "large")
		newListInsert(t, ed, group, "extended", config.InsertFirst)
	}
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed *Editor, group string)
		want []string
		at   func(group string) []string // The groups that hold want, nil for the edited one.
	}{
		{name: "set, insert", want: both, edit: setAndInsert},
		{name: "set, insert, deactivate", want: []string{"extended", "!large"}, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			setAndInsert(t, ed, group)
			require.NoError(t, ed.DeactivateLeafListValue(savedReuseCommunity(group), "send", "large"))
		}},
		{name: "set, save, insert last", want: []string{"large", "extended"}, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListSet(t, ed, group, "large")
			draftMarkerSave(t, ed, 1)
			newListInsert(t, ed, group, "extended", config.InsertLast)
		}},
		{name: "set, delete, insert another", want: []string{"extended"}, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListSet(t, ed, group, "large")
			newListDelete(t, ed, group, "large")
			newListInsert(t, ed, group, "extended", config.InsertFirst)
		}},
		{name: "set, delete, insert it again", want: []string{"large", "standard"}, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListSet(t, ed, group, "large")
			newListDelete(t, ed, group, "large")
			newListSet(t, ed, group, "standard")
			newListInsert(t, ed, group, "large", config.InsertFirst)
		}},
		{name: "rename", want: both, at: func(string) []string { return []string{"moved"} }, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			setAndInsert(t, ed, group)
			require.NoError(t, ed.RenameListEntry(bgp, "group", group, []string{"moved"}))
		}},
		{name: "rename, then insert", want: both, at: func(string) []string { return []string{"moved"} }, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListSet(t, ed, group, "large")
			require.NoError(t, ed.RenameListEntry(bgp, "group", group, []string{"moved"}))
			newListInsert(t, ed, "moved", "extended", config.InsertFirst)
		}},
		{name: "copy", want: both, at: func(group string) []string { return []string{group, "twin"} }, edit: func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			setAndInsert(t, ed, group)
			require.NoError(t, ed.CopyListEntry(bgp, "group", group, []string{"twin"}))
		}},
	} {
		for _, group := range []string{"first", "fresh"} {
			t.Run(tc.name+"/"+group, func(t *testing.T) {
				staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
					ed := newListEditor(t)
					tc.edit(t, ed, group)
					at := []string{group}
					if tc.at != nil {
						at = tc.at(group)
					}
					requireWant := func(where string, tree *config.Tree) {
						t.Helper()
						for _, name := range at {
							assert.Equal(t, tc.want, newListSends(ed, tree, name), "%s: group %s", where, name)
						}
					}
					requireWant("view", ed.tree)
					draftMarkerSave(t, ed, saves)
					if saves > 0 {
						requireWant("view after the save", ed.tree)
						tree, present, err := ed.savedDraftToShow()
						require.NoError(t, err)
						require.True(t, present)
						requireWant("draft", tree)
						assert.Empty(t, ed.SaveNotice(), "everything fits")
					}
					requireWant("commit", creationReviewCommit(t, ed, staged))
				})
			})
		}
	}
}

// TestInsertOutlivesSettingBesideIt sets a leaf of a new node, inserts a member of a
// leaf-list beside it, and then takes the leaf out.
//
// VALIDATES: the inserted member is in the draft and in both commits, and the leaf is
// not. A discard of the whole entry leaves nothing pending.
// PREVENTS: an insert with no place left once the setting that made its node is gone,
// which no commit passes, forced or not.
func TestInsertOutlivesSettingBesideIt(t *testing.T) {
	entry := savedReuseDummy("n")
	node := append(savedReuseDummy("n"), "unit", "0", "ipv4")
	forwarding := append(slices.Clone(node), "forwarding")
	for name, remove := range map[string]func(ed *Editor) error{
		"deleted":   func(ed *Editor) error { return ed.DeleteByPath(forwarding) },
		"discarded": func(ed *Editor) error { return ed.DiscardSessionPath(forwarding) },
	} {
		for _, before := range []int{0, 1} {
			t.Run(map[int]string{0: name, 1: name + " after a save"}[before], func(t *testing.T) {
				staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
					ed := savedReplayEditor(t)
					require.NoError(t, ed.SetValue(node, "forwarding", "true"))
					require.NoError(t, ed.InsertLeafListValue(node, "address", "192.0.2.1/24", config.InsertFirst, ""))
					draftMarkerSave(t, ed, before)
					require.NoError(t, remove(ed))
					requireAddress := func(where string, tree *config.Tree) {
						t.Helper()
						ipv4 := walkPath(tree, ed.schema, node)
						require.NotNil(t, ipv4, where)
						assert.Equal(t, []string{"192.0.2.1/24"}, ipv4.GetMultiValues("address"), where)
						_, set := ipv4.Get("forwarding")
						assert.False(t, set, where)
					}
					requireAddress("view", ed.tree)
					draftMarkerSave(t, ed, saves)
					if saves > 0 {
						tree, _, err := ed.savedDraftToShow()
						require.NoError(t, err)
						requireAddress("draft", tree)
						assert.Empty(t, ed.SaveNotice(), "everything fits")
					}
					requireAddress("commit", creationReviewCommit(t, ed, staged))
				})
			})
		}
	}
	t.Run("the entry discarded", func(t *testing.T) {
		for _, saves := range []int{0, 1} {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(node, "forwarding", "true"))
			require.NoError(t, ed.InsertLeafListValue(node, "address", "192.0.2.1/24", config.InsertFirst, ""))
			draftMarkerSave(t, ed, saves)
			require.NoError(t, ed.DiscardSessionPath(entry))
			savedReuseRequireSeed(t, ed)
		}
	})
}

// TestInsertAgainAfterDeleteOfNewMember adds a member to a committed list, deletes
// it and adds it again, by an insert and by a set that is recorded as one.
//
// VALIDATES: the commit holds the member where the view shows it.
// PREVENTS: the delete of the first one, which every replay runs after the insert,
// taking the inserted member out without a word.
func TestInsertAgainAfterDeleteOfNewMember(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed *Editor)
		want []string
	}{
		{"insert", func(t *testing.T, ed *Editor) {
			newListSet(t, ed, "first", "large")
			newListDelete(t, ed, "first", "large")
			newListInsert(t, ed, "first", "large", config.InsertFirst)
		}, []string{"large", "standard"}},
		{"set beside an insert", func(t *testing.T, ed *Editor) {
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
			newListSet(t, ed, "first", "large")
			newListDelete(t, ed, "first", "large")
			newListSet(t, ed, "first", "large")
		}, []string{"extended", "standard", "large"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := savedReuseSeedGroups(t)
				tc.edit(t, ed)
				draftMarkerSave(t, ed, saves)
				assert.Equal(t, tc.want, newListSends(ed, ed.tree, "first"), "view")
				assert.Equal(t, tc.want, newListSends(ed, creationReviewCommit(t, ed, staged), "first"), "commit")
			})
		})
	}
}

// TestDiscardAfterSetAndInsertInNewList discards the members of a list that a set
// and an insert made, at once and one after the other.
//
// VALIDATES: with the last member goes the creation of the container, saved or not:
// nothing is pending, and the commit holds neither the list nor a new group.
// While one member is left it is committed.
// PREVENTS: a creation line that stays without a purpose and commits an empty group.
func TestDiscardAfterSetAndInsertInNewList(t *testing.T) {
	for _, group := range []string{"first", "fresh"} {
		for _, tc := range []struct {
			name    string
			members []string // What is discarded, nil for the whole list at once.
			want    []string
		}{
			{name: "the list"},
			{name: "each member", members: []string{"large", "extended"}},
			{name: "one member", members: []string{"large"}, want: []string{"extended"}},
		} {
			t.Run(group+"/"+tc.name, func(t *testing.T) {
				staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
					ed := newListEditor(t)
					newListSet(t, ed, group, "large")
					newListInsert(t, ed, group, "extended", config.InsertFirst)
					draftMarkerSave(t, ed, saves)

					list := append(savedReuseCommunity(group), "send")
					if tc.members == nil {
						require.NoError(t, ed.DiscardSessionPath(list))
					}
					for _, member := range tc.members {
						require.NoError(t, ed.DiscardSessionPath(append(slices.Clone(list), member)))
					}
					if tc.want == nil {
						assert.Empty(t, ed.PendingChanges(ed.session.ID))
					}
					assert.Equal(t, tc.want, newListSends(ed, ed.tree, group), "view")
					// With nothing pending there is nothing to stage.
					tree := creationReviewCommit(t, ed, staged && tc.want != nil)
					assert.Equal(t, tc.want, newListSends(ed, tree, group), "commit")
					if group == "fresh" && tc.want == nil {
						assert.Nil(t, walkPath(tree, ed.schema, []string{"bgp", "group", group}))
					}
				})
			})
		}
	}
}

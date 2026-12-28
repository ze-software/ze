package estate

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"

	// The configuration of a hub needs the settings of the plugins in the schema.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	labelConfigPath = "config.conf"
	accountAlice    = "alice"
	accountBob      = "bob"
	blockCentral    = "central"
	blockBackup     = "backup"

	edgeSecret = "edge-device-secret-of-at-least-32-characters"
	coreSecret = "core-device-secret-of-at-least-32-characters"

	// labelConfig declares edge-01 on two server blocks and core-01 on one.
	labelConfig = `bus { hub {
	server central { ip 127.0.0.1; port 14502; secret "central-plugin-secret-of-32-characters";
		client edge-01 { secret "` + edgeSecret + `"; label site { value lon; } }
		client core-01 { secret "` + coreSecret + `"; }
	}
	server backup { ip 127.0.0.1; port 14503; secret "backup-plugin-secret-of-32-characters-";
		client edge-01 { secret "` + edgeSecret + `"; label site { value lon; } }
	}
} }
`
)

// labelEditor is the editor of one account, as the hub adapts it for the web.
type labelEditor struct{ *cli.Editor }

func (editor labelEditor) SetSession(session contract.EditSession) {
	editor.Editor.SetSession(cli.NewEditSession(session.User, session.Origin))
}

func (editor labelEditor) Tree() any { return editor.Editor.Tree() }

func (labelEditor) ListBackups() ([]contract.BackupInfo, error) {
	return nil, errors.New("no label edit lists the backups")
}

func (labelEditor) SessionChanges(string) []contract.SessionChange { return nil }

func (editor labelEditor) PendingChanges(sessionID string) []contract.PendingChange {
	held := editor.Editor.PendingChanges(sessionID)
	changes := make([]contract.PendingChange, len(held))
	for i := range held {
		changes[i] = contract.PendingChange{
			User: held[i].User, Kind: contract.PendingChangeKind(held[i].Kind), Path: held[i].Path,
			Previous: held[i].Previous, Value: held[i].Value,
			OldPath: held[i].OldPath, NewPath: held[i].NewPath, Member: held[i].Member,
		}
	}

	return changes
}

// labelHub is a hub with a stored configuration, the web editor over it, and
// the devices its registry lists. The configuration it runs is the committed one.
type labelHub struct {
	store   storage.Storage
	manager *web.EditorManager
	listed  *scriptedHub
	// opened holds the last editor opened.
	opened *labelEditor
}

func newLabelHub(t *testing.T) *labelHub {
	t.Helper()

	return newLabelHubOf(t, labelConfig)
}

// newLabelHubOf is newLabelHub over another stored configuration.
func newLabelHubOf(t *testing.T, text string) *labelHub {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile(labelConfigPath, []byte(text), 0o600))

	hub := &labelHub{store: store, listed: listing(t, connected(deviceEdge), neverConnected(deviceCore))}
	hub.restart(t)

	return hub
}

// restart opens a new editor manager over the same store, as a hub that starts
// again does.
func (hub *labelHub) restart(t *testing.T) {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	hub.opened = nil
	hub.manager = web.NewEditorManager(hub.store, labelConfigPath, schema,
		func(any, string) (contract.Editor, error) {
			editor, err := cli.NewIsolatedEditorWithStorage(hub.store, labelConfigPath)
			if err != nil {
				return nil, err
			}
			editor.SetPreCommitValidate(func(candidate string) error {
				tree, err := config.ParseTreeForValidation(candidate)
				if err != nil {
					return err
				}
				_, err = config.ExtractHubConfig(tree)

				return err
			})
			hub.opened = &labelEditor{Editor: editor}

			return hub.opened, nil
		},
		func(username, origin string) contract.EditSession {
			session := cli.NewEditSession(username, origin)

			return contract.EditSession{User: session.User, Origin: session.Origin, ID: session.ID}
		})
}

// labelRights is an authorizer that allows the edit permissions it lists.
type labelRights []string

func (rights labelRights) Authorize(_, _, command string, isReadOnly bool) bool {
	return !isReadOnly && slices.Contains(rights, command)
}

// labelCaller is the viewer of one request to a labelHub.
type labelCaller struct {
	*scriptedHub
	hub      *labelHub
	t        *testing.T
	identity plugin.CallerIdentity
}

func (caller labelCaller) Identity() plugin.CallerIdentity { return caller.identity }

func (caller labelCaller) MayEdit(command string) bool {
	return web.CallerMayEdit(caller.identity, command)
}

func (caller labelCaller) Editors() *web.EditorManager { return caller.hub.manager }

func (caller labelCaller) AcceptedConfig() *config.Tree {
	tree, err := config.ParseTreeForValidation(caller.hub.committed(caller.t))
	require.NoError(caller.t, err)

	return tree
}

// caller answers a viewer that authorizer judges. Nil allows everything.
func (hub *labelHub) caller(t *testing.T, authorizer plugin.Authorizer) labelCaller {
	t.Helper()

	return labelCaller{scriptedHub: hub.listed, hub: hub, t: t, identity: plugin.CallerIdentity{
		Username: accountAlice, RemoteAddr: "192.0.2.1:4000", Authorizer: authorizer,
	}}
}

// committed answers the text of the committed configuration.
func (hub *labelHub) committed(t *testing.T) string {
	t.Helper()
	text, err := storage.ReadActiveConfig(hub.store, labelConfigPath)
	require.NoError(t, err)

	return string(text)
}

// labels answers the labels the committed configuration gives a device in one
// block, or nil when the block does not declare it.
func (hub *labelHub) labels(t *testing.T, block, device string) map[string]string {
	t.Helper()
	tree, err := config.ParseTreeForValidation(hub.committed(t))
	require.NoError(t, err)
	_, clients := clientEntries(tree)
	client := clients[clientEntry{server: block, device: device}]
	if client == nil {
		return nil
	}
	labels := map[string]string{}
	for _, label := range client.GetListOrdered(wordLabel) {
		labels[label.Key], _ = label.Value.Get(leafValue)
	}

	return labels
}

// bobCommits makes and commits a change of another account, in a manager of its
// own, so the editor of alice keeps the view it opened with.
func (hub *labelHub) bobCommits(t *testing.T, change func(*web.EditorManager)) {
	t.Helper()
	manager, opened := hub.manager, hub.opened
	hub.restart(t)
	change(hub.manager)
	require.NotNil(t, hub.opened)
	result, err := hub.opened.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	require.NotZero(t, result.Applied)
	hub.manager, hub.opened = manager, opened
}

// apiRemovesEdge removes edge-01 from both blocks with a commit through the API.
// Such a commit asks nobody about the changes others have pending. An editor's
// commit asks first, and forced it takes those changes away.
func (hub *labelHub) apiRemovesEdge(t *testing.T) {
	t.Helper()
	api, err := cli.NewEditorWithStorage(hub.store, labelConfigPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, api.Close()) })
	api.EnableDeltaTracking()
	for _, block := range []string{blockCentral, blockBackup} {
		require.NoError(t, api.DeleteByPath(clientPath(block, deviceEdge)))
	}
	_, err = api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
	require.Nil(t, hub.labels(t, blockCentral, deviceEdge))
	require.Nil(t, hub.labels(t, blockBackup, deviceEdge))
}

// clientPath answers the path of a device in one block, with more words after it.
func clientPath(block, device string, more ...string) []string {
	return append([]string{"bus", "hub", wordServer, block, wordClient, device}, more...)
}

// bobDeactivates deactivates each path and commits.
func (hub *labelHub) bobDeactivates(t *testing.T, paths ...[]string) {
	t.Helper()
	hub.bobCommits(t, func(manager *web.EditorManager) {
		for _, path := range paths {
			_, err := manager.ApplyActivation(accountBob, path, false)
			require.NoError(t, err)
		}
	})
}

// pending answers how many changes alice has waiting.
func (hub *labelHub) pending(t *testing.T) int {
	t.Helper()
	count, err := pendingChanges(hub.caller(t, nil))
	require.NoError(t, err)

	return count
}

func setLabel(key, value string) labelChange {
	return setting{label: fleetui.Label{Key: key, Value: value}}
}

// TestLabelEditStagesEveryBlock sets one label and removes another on a device
// two server blocks declare, and commits each.
//
// VALIDATES: AC-5. The edit waits on both blocks and changes nothing until the
// commit, which the agreement of the blocks lets through. An edit that would
// change nothing is skipped with its reason.
// PREVENTS: a label staged on the first block alone, which no commit accepts.
// MUTATION: entriesToEdit answering held[:1].
func TestLabelEditStagesEveryBlock(t *testing.T) {
	hub := newLabelHub(t)
	alice := hub.caller(t, nil)
	before := hub.committed(t)

	edit, err := stageLabels(t.Context(), alice, []string{deviceEdge, deviceEdge}, setLabel("role", "edge"))
	require.NoError(t, err)
	assert.Equal(t, fleetui.LabelEdit{Staged: []string{deviceEdge}}, edit)
	assert.Equal(t, 2, hub.pending(t))
	assert.Equal(t, before, hub.committed(t))

	again, err := stageLabels(t.Context(), alice, []string{deviceEdge}, setLabel("role", "edge"))
	require.NoError(t, err)
	assert.Empty(t, again.Staged)
	require.Len(t, again.Skipped, 1)
	assert.Contains(t, again.Skipped[0].Reason, "already has this value")

	result, err := hub.opened.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	removed, err := stageLabels(t.Context(), alice, []string{deviceEdge, deviceCore}, removal{key: "site"})
	require.NoError(t, err)
	assert.Equal(t, []string{deviceEdge}, removed.Staged)
	assert.Equal(t, []fleetui.LabelSkip{{Device: deviceCore, Reason: "It has no label site."}}, removed.Skipped)
	result, err = hub.opened.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	for _, block := range []string{blockCentral, blockBackup} {
		assert.Equal(t, map[string]string{"role": "edge"}, hub.labels(t, block, deviceEdge), block)
	}
}

// TestLabelEditSkipsRemovedDevice edits devices of which one is gone, one the
// operator is removing, and one a block declares since his changes started.
//
// VALIDATES: AC-5. Each is skipped with its own reason, the rest is staged, and
// no client entry is created. With nothing pending, the edit takes in what
// others committed.
// PREVENTS: an edit that brings a removed device back as an entry with a label
// and no secret.
// MUTATION: the visible check removed from planLabels; the first loop of
// entriesToEdit removed; RefreshCommittedView removed from EditCandidate.
func TestLabelEditSkipsRemovedDevice(t *testing.T) {
	hub := newLabelHub(t)
	alice := hub.caller(t, nil)
	hub.listed = listing(t, neverConnected(deviceCore))
	gone := hub.caller(t, nil)

	edit, err := stageLabels(t.Context(), gone, []string{deviceEdge, deviceCore, deviceAbsent}, setLabel("role", "x"))
	require.NoError(t, err)
	assert.Equal(t, []string{deviceCore}, edit.Staged)
	assert.Equal(t, []fleetui.LabelSkip{
		{Device: deviceEdge, Reason: skipNotDeclared}, {Device: deviceAbsent, Reason: skipNotDeclared},
	}, edit.Skipped)
	assert.Equal(t, 1, hub.pending(t))

	bobDeclares := func(device, secret string) {
		hub.bobCommits(t, func(manager *web.EditorManager) {
			require.NoError(t, manager.SetValue(accountBob,
				[]string{"bus", "hub", wordServer, blockBackup, wordClient, device}, "secret", secret))
		})
	}
	bobDeclares(deviceCore, coreSecret)
	edit, err = stageLabels(t.Context(), alice, []string{deviceCore}, setLabel("role", "y"))
	require.NoError(t, err)
	assert.Equal(t, []fleetui.LabelSkip{{Device: deviceCore, Reason: skipOlderStart}}, edit.Skipped)

	require.NoError(t, hub.manager.DiscardPath(accountAlice, []string{"bus"}))
	edit, err = stageLabels(t.Context(), alice, []string{deviceCore}, setLabel("role", "y"))
	require.NoError(t, err)
	assert.Equal(t, []string{deviceCore}, edit.Staged)
	assert.Equal(t, 2, hub.pending(t), "both blocks, the new one included")

	require.NoError(t, hub.manager.DiscardPath(accountAlice, []string{"bus"}))
	for _, block := range []string{blockCentral, blockBackup} {
		require.NoError(t, hub.manager.DeleteByPath(accountAlice, []string{"bus", "hub", wordServer, block, wordClient}, deviceCore))
	}
	edit, err = stageLabels(t.Context(), alice, []string{deviceCore}, setLabel("role", "z"))
	require.NoError(t, err)
	assert.Equal(t, []fleetui.LabelSkip{{Device: deviceCore, Reason: skipOwnRemoval}}, edit.Skipped)
}

// TestLabelEditRefusedForReadOnly asks every question as an account that may
// edit nothing, then as one that may set and not delete.
//
// VALIDATES: AC-5. Each question needs the permission the web editor asks for
// the same change. A refusal wraps ErrUnauthorized, and comes before the hub is
// asked or an editor is opened.
// PREVENTS: a read-only account that stages a change, or fills the editor slots.
// MUTATION: mayChange removed from one of the functions, or asked for the wrong
// permission.
func TestLabelEditRefusedForReadOnly(t *testing.T) {
	hub := newLabelHub(t)
	reader := hub.caller(t, labelRights{})
	devices := []string{deviceEdge}

	for name, ask := range map[string]func() error{
		"set":     func() error { _, err := stageLabels(t.Context(), reader, devices, setLabel("a", "b")); return err },
		"remove":  func() error { _, err := stageLabels(t.Context(), reader, devices, removal{key: "site"}); return err },
		"pending": func() error { _, err := pendingChanges(reader); return err },
		"drop":    func() error { _, err := dropUndeclared(reader); return err },
	} {
		err := ask()
		require.ErrorIs(t, err, fleetui.ErrUnauthorized, name)
		_ = requireOperatorError(t, err)
	}
	assert.Empty(t, hub.listed.asked)
	assert.Nil(t, hub.opened, "no editor was opened")

	setter := hub.caller(t, labelRights{plugin.ConfigAuthSet})
	_, err := stageLabels(t.Context(), setter, devices, setLabel("role", "edge"))
	require.NoError(t, err)
	_, err = stageLabels(t.Context(), setter, devices, removal{key: "site"})
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

// TestLabelEditRefusedWhole asks for edits the configuration cannot hold, for
// more devices than an estate has, and on a Ze without a configuration.
//
// VALIDATES: each is an operator error or a skipped device, and nothing is
// pending after it.
// PREVENTS: a bad label staged on some devices, which then blocks the commit.
// MUTATION: the loop over judgeValue removed from EditCandidate; the LabelsMax
// check removed from setting.skip.
func TestLabelEditRefusedWhole(t *testing.T) {
	hub := newLabelHub(t)
	alice := hub.caller(t, nil)
	for name, change := range map[string]labelChange{
		"no value": setLabel("role", ""), "no key": setLabel("", "x"), "bad key": setLabel("Bad Key", "x"),
	} {
		_, err := stageLabels(t.Context(), alice, []string{deviceEdge}, change)
		assert.Equal(t, "The label was not changed.", requireOperatorError(t, err).Problem(), name)
		assert.Zero(t, hub.pending(t), name)
	}

	_, err := stageLabels(t.Context(), alice, make([]string, fleetui.DevicesMax+1), setLabel("role", "x"))
	assert.Contains(t, requireOperatorError(t, err).Problem(), "more than the")

	full := config.NewTree()
	for i := range fleetui.LabelsMax {
		label := config.NewTree()
		label.Set(leafValue, "x")
		full.AddListEntry(wordLabel, "key-"+string(rune('a'+i/26))+string(rune('a'+i%26)), label)
	}
	assert.Contains(t, setLabel("role", "x").skip([]*config.Tree{full}), "the most a device can have")
	assert.Empty(t, setLabel("key-aa", "y").skip([]*config.Tree{full}), "a label it has can still change")

	_, err = stageLabels(t.Context(), unconfigured{alice}, []string{deviceEdge}, setLabel("role", "x"))
	assert.Contains(t, requireOperatorError(t, err).Problem(), "runs no configuration")
	_, err = dropUndeclared(unconfigured{alice})
	assert.Contains(t, requireOperatorError(t, err).Problem(), "runs no configuration")
}

// unconfigured is a viewer of a Ze that runs no configuration.
type unconfigured struct{ labelCaller }

func (unconfigured) AcceptedConfig() *config.Tree { return nil }

// TestDeactivatedClientStaysDeclared deactivates one client, or the server block
// around it, and labels the device there.
//
// VALIDATES: a review drops no label edit of an entry the committed
// configuration holds deactivated, though the running configuration lacks it. A
// label edit of the device lands on that entry too.
// PREVENTS: a review that loses the operator's edit, and a block that disagrees
// with the others once somebody activates it again.
// MUTATION: candidateView parsing the committed text with
// config.ParseTreeForValidation.
func TestDeactivatedClientStaysDeclared(t *testing.T) {
	for name, path := range map[string][]string{
		"client": clientPath(blockBackup, deviceEdge),
		"server": {"bus", "hub", wordServer, blockBackup},
	} {
		t.Run(name, func(t *testing.T) {
			hub := newLabelHub(t)
			hub.bobDeactivates(t, path)
			require.Nil(t, hub.labels(t, blockBackup, deviceEdge), "the running configuration lacks it")
			require.NotNil(t, hub.labels(t, blockCentral, deviceEdge))

			alice := hub.caller(t, nil)
			require.NoError(t, hub.manager.SetValue(accountAlice, clientPath(blockBackup, deviceEdge, wordLabel, "role"), leafValue, "x"))
			require.Equal(t, 1, hub.pending(t))
			dropped, err := dropUndeclared(alice)
			require.NoError(t, err)
			assert.Empty(t, dropped)
			assert.Equal(t, 1, hub.pending(t))

			edit, err := stageLabels(t.Context(), alice, []string{deviceEdge}, setLabel("rack", "r1"))
			require.NoError(t, err)
			assert.Equal(t, fleetui.LabelEdit{Staged: []string{deviceEdge}}, edit)
			assert.Equal(t, 3, hub.pending(t), "both blocks have the new label")
		})
	}
}

// TestDeactivatedLabelIsSaidSo sets and removes a label that both blocks hold
// deactivated. The editor writes no such label, but a file can hold one.
//
// VALIDATES: a set is skipped with the reason that the label is deactivated,
// whether the value is the one it has or another. A removal is staged.
// PREVENTS: "already has this value" for a label the device does not have, and a
// new value staged on a label that stays deactivated.
// MUTATION: labelOf answering labelActive for a deactivated label.
func TestDeactivatedLabelIsSaidSo(t *testing.T) {
	hub := newLabelHubOf(t, strings.ReplaceAll(labelConfig, "label site {", "inactive: label site {"))
	require.NotContains(t, hub.labels(t, blockCentral, deviceEdge), "site")
	alice := hub.caller(t, nil)

	for _, value := range []string{"lon", "par"} {
		edit, err := stageLabels(t.Context(), alice, []string{deviceEdge}, setLabel("site", value))
		require.NoError(t, err)
		assert.Empty(t, edit.Staged, value)
		require.Len(t, edit.Skipped, 1, value)
		assert.Contains(t, edit.Skipped[0].Reason, "Its label site is deactivated", value)
		assert.Zero(t, hub.pending(t), value)
	}

	removed, err := stageLabels(t.Context(), alice, []string{deviceEdge}, removal{key: "site"})
	require.NoError(t, err)
	assert.Equal(t, []string{deviceEdge}, removed.Staged)
	assert.Equal(t, 2, hub.pending(t))

	client, label := config.NewTree(), config.NewTree()
	label.Set(leafValue, "lon")
	label.SetLeafInactive(leafValue, true)
	client.AddListEntry(wordLabel, "site", label)
	_, state := labelOf(client, "site")
	assert.Equal(t, labelDeactivated, state, "a deactivated value is no label either")
}

// TestReviewDropsEditsOfRemovedDevices labels two devices, changes another
// setting, and lets a commit through the API remove one device before the review.
//
// VALIDATES: R-3. The label edits of the removed device go and it is named
// once. Every other change stays, and then commits. An account that may not
// discard is refused, with nothing dropped.
// PREVENTS: a commit that somebody else's removal keeps blocked.
// MUTATION: the declared check removed from dropUndeclared, or its discard of
// the whole client list.
func TestReviewDropsEditsOfRemovedDevices(t *testing.T) {
	hub := newLabelHub(t)
	alice := hub.caller(t, nil)
	_, err := stageLabels(t.Context(), alice, []string{deviceEdge, deviceCore}, setLabel("role", "x"))
	require.NoError(t, err)
	require.NoError(t, hub.manager.SetValue(accountAlice, []string{"bus", "hub", wordServer, blockCentral}, "port", "14509"))

	dropped, err := dropUndeclared(alice)
	require.NoError(t, err)
	assert.Empty(t, dropped, "every device is still declared")
	require.Equal(t, 4, hub.pending(t))

	hub.apiRemovesEdge(t)
	_, err = dropUndeclared(hub.caller(t, labelRights{plugin.ConfigAuthCommit}))
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	assert.Equal(t, 4, hub.pending(t))

	dropped, err = dropUndeclared(alice)
	require.NoError(t, err)
	assert.Equal(t, []string{deviceEdge}, dropped)
	assert.Equal(t, 2, hub.pending(t))

	result, err := hub.opened.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Nil(t, hub.labels(t, blockCentral, deviceEdge))
	assert.Equal(t, map[string]string{"role": "x"}, hub.labels(t, blockCentral, deviceCore))
}

// TestReviewKeepsEditsOfDeviceAddedInSameCandidate labels a device the operator
// adds, and one he renames, in the same candidate.
//
// VALIDATES: R-3. Neither is in the committed configuration, and both keep their
// labels, because he has another change pending for each.
// PREVENTS: a new device committed without the labels the operator gave it.
// MUTATION: pendingEdits.touches answering false.
func TestReviewKeepsEditsOfDeviceAddedInSameCandidate(t *testing.T) {
	hub := newLabelHub(t)
	clients := []string{"bus", "hub", wordServer, blockCentral}
	added := append(slices.Clone(clients), wordClient, "new-01")
	require.NoError(t, hub.manager.SetValue(accountAlice, added, "secret", coreSecret))
	require.NoError(t, hub.manager.SetValue(accountAlice, append(slices.Clone(added), wordLabel, "site"), leafValue, "par"))
	require.NoError(t, hub.manager.RenameListEntry(accountAlice, clients, wordClient, deviceCore, []string{"core-02"}))
	require.NoError(t, hub.manager.SetValue(accountAlice,
		append(slices.Clone(clients), wordClient, "core-02", wordLabel, "site"), leafValue, "ams"))
	before := hub.pending(t)

	dropped, err := dropUndeclared(hub.caller(t, nil))
	require.NoError(t, err)
	assert.Empty(t, dropped)
	assert.Equal(t, before, hub.pending(t))
}

// TestDirectCommitOfRemovedDeviceLabelRefused commits a label edit of a removed
// device with no review before it, as /config/commit opened directly does.
//
// VALIDATES: R-3. A changed and a new label are each a conflict. Forced, each is
// refused for the client without a secret. Every refusal names the client, and
// the committed configuration stays as it was.
// PREVENTS: a commit that declares a removed device again.
// MUTATION: the secret check removed from extractHubServerConfig.
func TestDirectCommitOfRemovedDeviceLabelRefused(t *testing.T) {
	for name, test := range map[string]struct {
		key, value string
		forced     bool
	}{
		"changed label":         {key: "site", value: "par"},
		"changed label, forced": {key: "site", value: "par", forced: true},
		"new label":             {key: "role", value: "edge"},
		"new label, forced":     {key: "role", value: "edge", forced: true},
	} {
		t.Run(name, func(t *testing.T) {
			hub := newLabelHub(t)
			_, err := stageLabels(t.Context(), hub.caller(t, nil), []string{deviceEdge}, setLabel(test.key, test.value))
			require.NoError(t, err)
			hub.apiRemovesEdge(t)
			before := hub.committed(t)

			commit := hub.opened.CommitSession
			if test.forced {
				commit = hub.opened.CommitSessionForce
			}
			result, err := commit()
			if test.forced {
				require.ErrorContains(t, err, deviceEdge)
				assert.ErrorContains(t, err, "secret required")
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, result.Conflicts)
				assert.Contains(t, result.Conflicts[0].Path, deviceEdge)
			}
			assert.Equal(t, before, hub.committed(t))
		})
	}
}

// TestPendingCountOpensEditorFirst counts the changes of an account whose
// editor is not open, as after a restart.
//
// VALIDATES: AC-5. The stored changes are counted.
// PREVENTS: a bar that says nothing is pending while the next commit applies
// what was stored.
// MUTATION: PendingCount without its GetOrCreate.
func TestPendingCountOpensEditorFirst(t *testing.T) {
	hub := newLabelHub(t)
	_, err := stageLabels(t.Context(), hub.caller(t, nil), []string{deviceEdge}, setLabel("role", "edge"))
	require.NoError(t, err)

	hub.restart(t)
	require.Nil(t, hub.opened)
	assert.Equal(t, 2, hub.pending(t))
}

// TestPendingBarShowsEditorError counts over an editor that cannot open, and on
// pages served without one.
//
// VALIDATES: AC-5. Each is an operator error, for the drop too.
// PREVENTS: a count of 0 for changes nobody could read.
// MUTATION: PendingCount answering ChangeCount after a failed GetOrCreate.
func TestPendingBarShowsEditorError(t *testing.T) {
	hub := newLabelHub(t)
	hub.manager = web.NewEditorManager(hub.store, labelConfigPath, nil,
		func(any, string) (contract.Editor, error) { return nil, errors.New("the store is closed") },
		func(string, string) contract.EditSession { return contract.EditSession{} })
	alice := hub.caller(t, nil)
	_, err := pendingChanges(alice)
	assert.Contains(t, requireOperatorError(t, err).Error(), "the store is closed")
	_, err = dropUndeclared(alice)
	_ = requireOperatorError(t, err)

	hub.manager = nil
	_, err = pendingChanges(alice)
	assert.Contains(t, requireOperatorError(t, err).Problem(), "cannot edit the configuration here")
}

// TestLabelPartWithoutViewerRefuses asks the part with no request behind it.
//
// VALIDATES: every method answers ErrUnauthorized.
// PREVENTS: an edit in the candidate of nobody.
// MUTATION: a method that goes on after ViewerOf failed.
func TestLabelPartWithoutViewerRefuses(t *testing.T) {
	_, err := labelsPart{}.SetLabel(t.Context(), nil, fleetui.Label{})
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	_, err = labelsPart{}.RemoveLabel(t.Context(), nil, "site")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	_, err = labelsPart{}.PendingChanges(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	_, err = labelsPart{}.DropUndeclaredLabelEdits(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

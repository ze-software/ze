// Design: docs/architecture/fleet-interface.md -- the label edits of a hub
// Related: register.go -- registers the part
// Related: estate.go -- declaredDevices, which says which devices the viewer may edit
// Related: ../viewer.go -- the viewer, whose rights and candidate every edit uses
// Related: ../../editor_candidate.go -- the web editor's side of an edit, a count and a drop

package estate

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// reviewPage is where the viewer sees, commits and discards what is pending.
const reviewPage = "/config/commit/"

// The words of the path "bus hub server <server> client <device> label <key>",
// whose leaf value holds the label.
const (
	wordServer = "server"
	wordClient = "client"
	wordLabel  = "label"
	leafValue  = "value"

	// clientPathTokens and labelPathTokens count the words of the path of a
	// client entry, and the fewest of a path that names one of its labels.
	clientPathTokens = 6
	labelPathTokens  = clientPathTokens + 2
)

// The reasons a device is left alone. A page shows each as it is.
const (
	skipNotDeclared = "This hub no longer declares it, or your profile does not show it."
	skipOwnRemoval  = "Your pending changes remove it from the configuration."
	skipOlderStart  = "A server block declares it since you started your pending changes. Commit or discard them, then edit its label again."
)

// labelViewer is what the label edits ask the viewer of a request. A
// fleetui.Viewer is one.
type labelViewer interface {
	commandRunner
	Identity() plugin.CallerIdentity
	MayEdit(command string) bool
	Editors() *web.EditorManager
	AcceptedConfig() *config.Tree
}

// labelsPart is the label edit part of a hub (fleetui.LabelEditPart). It holds
// no account: each edit goes to the candidate of the request's viewer, and is
// committed by the web editor alone. Safe for concurrent use.
type labelsPart struct{}

// SetLabel stages label on each device the viewer may see, on every server
// block that declares it.
func (labelsPart) SetLabel(ctx context.Context, devices []string, label fleetui.Label) (fleetui.LabelEdit, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.LabelEdit{}, err
	}

	return stageLabels(ctx, viewer, devices, setting{label: label})
}

// RemoveLabel stages the removal of the label key from each device the viewer
// may see, on every server block that declares it.
func (labelsPart) RemoveLabel(ctx context.Context, devices []string, key string) (fleetui.LabelEdit, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.LabelEdit{}, err
	}

	return stageLabels(ctx, viewer, devices, removal{key: key})
}

// PendingChanges counts the viewer's pending changes over an opened editor.
func (labelsPart) PendingChanges(ctx context.Context) (int, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return 0, err
	}

	return pendingChanges(viewer)
}

// DropUndeclaredLabelEdits drops the viewer's label edits of client entries
// somebody else removed, and names their devices.
func (labelsPart) DropUndeclaredLabelEdits(ctx context.Context) ([]string, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return dropUndeclared(viewer)
}

// labelChange is one label edit: a setting or a removal.
type labelChange interface {
	// permission is what the viewer needs, as for the same line typed.
	permission() string
	// skip answers why the client entries of one device need no edit, or cannot
	// take one, and empty when they can.
	skip(entries []*config.Tree) string
	// edit answers the edit of one client entry, and false when that entry
	// already is as asked.
	edit(entry clientEntry, client *config.Tree) (contract.Edit, bool)
}

// setting sets one label key to a value.
type setting struct{ label fleetui.Label }

func (setting) permission() string { return plugin.ConfigAuthSet }

func (change setting) skip(clients []*config.Tree) string {
	missing := false
	for _, client := range clients {
		value, state := labelOf(client, change.label.Key)
		switch state {
		case labelActive:
			missing = missing || value != change.label.Value
		case labelDeactivated:
			// A set leaves the label deactivated, so it would change nothing the
			// device has.
			return "Its label " + change.label.Key + " is deactivated, so the device does not have it. " +
				"Activate the label in the configuration editor, then set its value."
		case labelAbsent:
			missing = true
			if len(client.GetListOrdered(wordLabel)) >= fleetui.LabelsMax {
				return textbuf.New().Str("It has ").Int(fleetui.LabelsMax).Str(" labels, the most a device can have.").Slice()
			}
		default:
			panic("BUG: a label in no known state")
		}
	}
	if missing {
		return ""
	}

	return "Its label " + change.label.Key + " already has this value."
}

func (change setting) edit(entry clientEntry, client *config.Tree) (contract.Edit, bool) {
	value, state := labelOf(client, change.label.Key)
	if state == labelActive && value == change.label.Value {
		return contract.Edit{}, false
	}

	return contract.Edit{
		Path: append(entry.path(), wordLabel, change.label.Key), Leaf: leafValue, Value: change.label.Value,
	}, true
}

// removal removes one label key, a deactivated label included.
type removal struct{ key string }

func (removal) permission() string { return plugin.ConfigAuthDelete }

func (change removal) skip(clients []*config.Tree) string {
	for _, client := range clients {
		if _, state := labelOf(client, change.key); state != labelAbsent {
			return ""
		}
	}

	return "It has no label " + config.QuoteIfNeeded(change.key) + "."
}

func (change removal) edit(entry clientEntry, client *config.Tree) (contract.Edit, bool) {
	if _, state := labelOf(client, change.key); state == labelAbsent {
		return contract.Edit{}, false
	}

	return contract.Edit{Path: append(entry.path(), wordLabel, change.key), Delete: true}, true
}

// labelState says whether a client entry holds a label, and whether the device
// has it. The zero value is no state.
type labelState uint8

const (
	_ labelState = iota
	labelAbsent
	labelActive
	// labelDeactivated is a label the configuration holds and the device lacks.
	labelDeactivated
)

// labelOf answers the label key of one client entry. value is empty when the
// entry holds no such label.
func labelOf(client *config.Tree, key string) (value string, state labelState) {
	for _, label := range client.GetListOrdered(wordLabel) {
		if label.Key != key {
			continue
		}
		value, _ = label.Value.Get(leafValue)
		if label.Value.IsInactive() {
			return value, labelDeactivated
		}
		if label.Value.IsLeafInactive(leafValue) {
			return value, labelDeactivated
		}
		return value, labelActive
	}

	return "", labelAbsent
}

// clientEntry names one client entry of one server block. Several blocks can
// declare one device, and their labels must agree.
type clientEntry struct{ server, device string }

// path answers the path of the entry, the caller's own.
func (entry clientEntry) path() []string {
	path := make([]string, 0, labelPathTokens)

	return append(path, "bus", "hub", wordServer, entry.server, wordClient, entry.device)
}

// clientEntries answers the client entries tree declares, by device. The blocks
// of a device stand in the order of the configuration.
func clientEntries(tree *config.Tree) (blocks map[string][]clientEntry, clients map[clientEntry]*config.Tree) {
	blocks, clients = map[string][]clientEntry{}, map[clientEntry]*config.Tree{}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return blocks, clients
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return blocks, clients
	}
	for _, server := range hub.GetListOrdered(wordServer) {
		for _, client := range server.Value.GetListOrdered(wordClient) {
			entry := clientEntry{server: server.Key, device: client.Key}
			blocks[client.Key] = append(blocks[client.Key], entry)
			clients[entry] = client.Value
		}
	}

	return blocks, clients
}

// pendingEdits is what the viewer's pending changes hold, split at the label
// edits.
type pendingEdits struct {
	// labeled holds each client entry with a pending label edit, once.
	labeled []clientEntry
	// others holds the path of every other change.
	others [][]string
}

// readPending splits the viewer's pending changes. The editor quotes every
// path it answers, so one that does not parse is a defect of Ze.
func readPending(pending []contract.PendingChange) pendingEdits {
	var edits pendingEdits
	for i := range pending {
		for _, path := range changedPaths(&pending[i]) {
			tokens, err := config.ParseEditPath(path)
			if err != nil {
				panic("BUG: a pending change has an invalid path: " + err.Error())
			}
			if len(tokens) == 0 {
				// A move the editor answers with one side only names nothing here.
				continue
			}
			entry, label := labelEditOf(tokens)
			if !label {
				edits.others = append(edits.others, tokens)
				continue
			}
			if !slices.Contains(edits.labeled, entry) {
				edits.labeled = append(edits.labeled, entry)
			}
		}
	}

	return edits
}

// changedPaths answers the paths change changes. A copy leaves its source as it
// was.
func changedPaths(change *contract.PendingChange) []string {
	// Every kind but the two that move an entry changes its Path.
	//exhaustive:ignore
	switch change.Kind {
	case contract.PendingChangeRename:
		return []string{change.OldPath, change.NewPath}
	case contract.PendingChangeCopy:
		return []string{change.NewPath}
	default:
		return []string{change.Path}
	}
}

// labelEditOf answers the client entry whose label path names, and false for a
// path that names no label.
func labelEditOf(path []string) (clientEntry, bool) {
	if len(path) < labelPathTokens {
		return clientEntry{}, false
	}
	entry := clientEntry{server: path[3], device: path[5]}
	if !hasPrefix(path, append(entry.path(), wordLabel)) {
		return clientEntry{}, false
	}

	return entry, true
}

// touches reports whether a change that is no label edit is at, above or under
// entry. The viewer then creates, moves, changes or removes that entry himself.
func (edits *pendingEdits) touches(entry clientEntry) bool {
	at := entry.path()

	return slices.ContainsFunc(edits.others, func(path []string) bool {
		return hasPrefix(path, at) || hasPrefix(at, path)
	})
}

// hasPrefix reports whether path starts with prefix.
func hasPrefix(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}

// stageLabels stages change on each of the named devices the viewer may see.
func stageLabels(ctx context.Context, viewer labelViewer, devices []string, change labelChange) (fleetui.LabelEdit, error) {
	if err := mayChange(viewer, change.permission()); err != nil {
		return fleetui.LabelEdit{}, err
	}
	if len(devices) > fleetui.DevicesMax {
		return fleetui.LabelEdit{}, tooManyNamed(len(devices))
	}
	if viewer.AcceptedConfig() == nil {
		return fleetui.LabelEdit{}, noConfigurationToLabel()
	}
	estate, err := declaredDevices(ctx, viewer)
	if err != nil {
		return fleetui.LabelEdit{}, err
	}
	visible := make(map[string]struct{}, len(estate))
	for i := range estate {
		visible[estate[i].Name] = struct{}{}
	}

	var result fleetui.LabelEdit
	err = viewer.Editors().EditCandidate(viewer.Identity().Username, func(view *web.CandidateView) ([]contract.Edit, error) {
		var edits []contract.Edit
		result, edits = planLabels(devices, visible, change, view)
		return edits, nil
	})
	if err != nil {
		return fleetui.LabelEdit{}, labelsNotStaged(err)
	}

	return result, nil
}

// planLabels decides the edits of each named device, in the order of the names.
// A device stands in the result once, however often it is named.
func planLabels(devices []string, visible map[string]struct{}, change labelChange, view *web.CandidateView) (result fleetui.LabelEdit, edits []contract.Edit) {
	pending := readPending(view.Pending)
	declared, _ := clientEntries(view.Committed)
	held, clients := clientEntries(view.Candidate)

	seen := make(map[string]struct{}, len(devices))
	for _, device := range devices {
		if _, twice := seen[device]; twice {
			continue
		}
		seen[device] = struct{}{}

		reason := skipNotDeclared
		var entries []clientEntry
		if _, shown := visible[device]; shown {
			entries, reason = entriesToEdit(declared[device], held[device], &pending)
		}
		trees := make([]*config.Tree, 0, len(entries))
		for _, entry := range entries {
			trees = append(trees, clients[entry])
		}
		if reason == "" {
			reason = change.skip(trees)
		}
		if reason != "" {
			result.Skipped = append(result.Skipped, fleetui.LabelSkip{Device: device, Reason: reason})
			continue
		}

		for i, entry := range entries {
			if edit, needed := change.edit(entry, trees[i]); needed {
				edits = append(edits, edit)
			}
		}
		result.Staged = append(result.Staged, device)
	}

	return result, edits
}

// entriesToEdit answers the client entries of one device an edit lands on, or
// why there is none. declared are those of the committed configuration, and held
// those of the viewer's candidate, which can be older. Both hold the deactivated
// entries: a block that is activated again must agree with the others. No answer
// names an entry the candidate lacks, because an edit there would create it.
func entriesToEdit(declared, held []clientEntry, pending *pendingEdits) (entries []clientEntry, reason string) {
	for _, entry := range declared {
		if slices.Contains(held, entry) {
			continue
		}
		if !pending.touches(entry) {
			return nil, skipOlderStart
		}
	}
	for _, entry := range held {
		if !slices.Contains(declared, entry) {
			if !pending.touches(entry) {
				// Somebody removed this block's entry since the candidate opened.
				continue
			}
		}
		entries = append(entries, entry)
	}
	if len(entries) > 0 {
		return entries, ""
	}
	if len(declared) == 0 {
		return nil, skipNotDeclared
	}

	return nil, skipOwnRemoval
}

// pendingChanges counts the changes of a viewer who may commit them. Nobody
// else's editor is opened.
func pendingChanges(viewer labelViewer) (int, error) {
	if err := mayChange(viewer, plugin.ConfigAuthCommit); err != nil {
		return 0, err
	}

	return viewer.Editors().PendingCount(viewer.Identity().Username)
}

// dropUndeclared drops the viewer's label edits of each client entry that the
// committed configuration does not hold and that he is not adding himself. A
// deactivated entry is held: the running configuration lacks it, and nobody
// removed it. It names their devices in order. The permission to discard is
// asked only when there is something to drop, so an account without it can still
// review.
func dropUndeclared(viewer labelViewer) ([]string, error) {
	if err := mayChange(viewer, plugin.ConfigAuthCommit); err != nil {
		return nil, err
	}
	if viewer.AcceptedConfig() == nil {
		return nil, noConfigurationToLabel()
	}

	var dropped []string
	err := viewer.Editors().DropPending(viewer.Identity().Username, func(view *web.CandidateView) ([][]string, error) {
		_, declared := clientEntries(view.Committed)
		edits := readPending(view.Pending)
		var paths [][]string
		for _, entry := range edits.labeled {
			if _, kept := declared[entry]; kept {
				continue
			}
			if edits.touches(entry) {
				continue
			}
			paths = append(paths, entry.path())
			dropped = append(dropped, entry.device)
		}
		if len(paths) == 0 {
			return nil, nil
		}

		return paths, mayChange(viewer, plugin.ConfigAuthDiscard)
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(dropped)

	return slices.Compact(dropped), nil
}

// mayChange answers nil when the viewer may run command on the configuration
// and this Ze has an editor to run it in.
func mayChange(viewer labelViewer, command string) error {
	if !viewer.MayEdit(command) {
		return opererr.Wrap(fleetui.ErrUnauthorized, "Your authorization profile does not allow `"+command+"`.",
			"The labels of a device are part of the hub's configuration, so nothing was changed",
			"ask an administrator for a profile whose edit section allows `"+command+"`")
	}
	if viewer.Editors() == nil {
		return opererr.New("The fleet interface cannot edit the configuration here.",
			"These pages are served without the hub's configuration editor, so nothing was changed.",
			"open /fleet/ on a running hub")
	}

	return nil
}

// noConfigurationToLabel is the refusal of a Ze that has accepted no
// configuration, as one started with ze start --web-only.
func noConfigurationToLabel() error {
	return opererr.New("This Ze runs no configuration, so it has no device to label.",
		"The devices and their labels are declared under bus hub server in the running configuration. Nothing was changed.",
		"ze start --web 3443")
}

// tooManyNamed is the refusal of more names than an estate holds.
func tooManyNamed(count int) error {
	return opererr.New(
		textbuf.New().Str("The label edit names ").Int(int64(count)).Str(" devices, more than the ").
			Int(fleetui.DevicesMax).Str(" an estate holds.").Slice(),
		"A selection that large was not made by the devices table, so nothing was changed.",
		"open /fleet/estate/devices/ and select the devices again")
}

// labelsNotStaged is the refusal of a label edit the editor did not take. The
// editor takes all of it or nothing.
func labelsNotStaged(cause error) error {
	return opererr.Wrap(cause, "The label was not changed.",
		"The configuration editor refused the change, so it is staged on none of the selected devices",
		"correct the label, or open "+reviewPage+" to see what is pending")
}

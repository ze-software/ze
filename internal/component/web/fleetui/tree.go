// Design: docs/architecture/fleet-interface.md -- the estate tree, computed from labels
// Related: derive.go -- the device views the tree groups
// Related: url.go -- GroupLevel, the path of a group node in an address
// Related: register_devices.go -- the tree levels that read a registry field
// Related: table_part.go -- the part a level names, and what became of it
//
// The tree is computed, never stored. A tree view is an ordered list of level
// keys, and each key is one level of the tree: the devices that share a value
// for the key form one node. A key is a label key, unless a tree level is
// registered under that name, which then reads a field of the device, as the
// software version and the display state do. The devices that lack the key of
// a level sit under one node of their own, listed last.
//
// A level names the part of the data source it reads. While that part gives no
// answer, nobody knows which device lacks the key, so the level has one node: it
// has the address of the node of the devices that lack the key, it holds every
// device, and it shows the name of the level with the state of the part. An
// address that names a value of such a level is refused with an error of its own
// (groupUntoldError), because nobody knows the members of that group.

package fleetui

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The label keys the built-in tree views group on.
const (
	labelSite = "site"
	labelRole = "role"
)

// TreeViewDefault is the name of the tree view of an address that names
// none.
const TreeViewDefault = "site-role"

// ErrTreeViewUnknown means an address names a tree view the hub does not
// have.
var ErrTreeViewUnknown = errors.New("no such tree view")

// BuiltinTreeViews answers the tree views every hub has without any
// configuration: by site then role, by role, by software version, by state.
// The first is the default view.
func BuiltinTreeViews() []TreeView {
	return []TreeView{
		{Name: TreeViewDefault, Title: "Site, then role", Levels: []string{labelSite, labelRole}},
		{Name: labelRole, Title: "Role", Levels: []string{labelRole}},
		{Name: fieldVersion, Title: devicesWordSoftware, Levels: []string{fieldVersion}},
		{Name: fieldState, Title: devicesWordState, Levels: []string{fieldState}},
	}
}

// treeViewsWith answers the tree views of a hub that declares declared: the
// built-in views, each replaced in its place by the declared view of its name,
// then the other declared views in their order. Every place that lists or finds
// a view reads this set, so one name never stands for two views.
func treeViewsWith(declared []TreeView) []TreeView {
	views := BuiltinTreeViews()
	for _, view := range declared {
		at := slices.IndexFunc(views, func(held TreeView) bool { return held.Name == view.Name })
		if at < 0 {
			views = append(views, view)
			continue
		}
		views[at] = view
	}

	return views
}

// ResolveTreeView answers the tree view an address names, among the built-in
// views and the views the hub declares (treeViewsWith). ParseViewParams answers
// TreeViewDefault for an address with no view parameter, so name is never
// empty for a parsed address. A name neither set holds is refused with an
// error wrapping ErrTreeViewUnknown that lists the views.
func ResolveTreeView(name string, declared []TreeView) (TreeView, error) {
	views := treeViewsWith(declared)
	names := make([]string, 0, len(views))
	for _, view := range views {
		if view.Name == name {
			return view, nil
		}
		names = append(names, view.Name)
	}

	problem := textbuf.New().Str("This hub has no tree view named ").Quoted(name).Str(".").Slice()
	fix := textbuf.New().Str("choose one of: ").Join(names, ", ").Slice()

	return TreeView{}, opererr.Wrap(ErrTreeViewUnknown, problem,
		"The tree cannot be grouped by a view that does not exist, so it was not changed.", fix)
}

// TreeLevel is one level of a tree that reads a field of the device where a
// plain level reads a label. Register one with MustRegisterTreeLevel.
type TreeLevel struct {
	// Key is the level's name in a tree view and in a group address. It
	// takes precedence over a label of the same key.
	Key string
	// Value answers the value a device has for the level, or false for a
	// device that has none. While the part gives no answer it MUST answer false
	// for every device.
	Value func(view *DeviceView) (string, bool)
	// part is the part of the data source Value reads. It is required.
	part *rowPart[DeviceView]
	// Compare orders the nodes of the level by their values. A nil Compare
	// orders them as text.
	Compare func(a, b string) int
	// Title answers what a node of the level shows for a value. A nil Title
	// shows the value itself.
	Title func(value string) string
}

// treeLevelRegistry holds the registered tree levels. The zero value is an
// empty registry, ready for use. Safe for concurrent use.
type treeLevelRegistry struct {
	mu     sync.RWMutex
	levels map[string]TreeLevel
}

// treeLevels is the tree level registry of this build.
var treeLevels treeLevelRegistry

// bugTreeLevel is what a refused registration of this file names.
const bugTreeLevel = "the tree level"

// treeSubject is the set a tree level joins, as a refused registration names
// it.
const treeSubject = "the estate tree"

// MustRegisterTreeLevel adds a tree level that reads a field of the device.
// Call it from init() in a register file. It panics on a level with no key, no
// value function or no part, and on a key already registered: each is a defect
// of the build's composition.
func MustRegisterTreeLevel(level TreeLevel) {
	if level.Key == "" {
		registrationBug(bugTreeLevel, level.Key, treeSubject, bugUnnamed)
	}
	if level.Value == nil {
		registrationBug(bugTreeLevel, level.Key, treeSubject, "has no value function")
	}
	if level.part == nil {
		registrationBug(bugTreeLevel, level.Key, treeSubject, bugNoPart)
	}

	treeLevels.mu.Lock()
	defer treeLevels.mu.Unlock()

	if _, held := treeLevels.levels[level.Key]; held {
		registrationBug(bugTreeLevel, level.Key, treeSubject, bugTwice)
	}
	if treeLevels.levels == nil {
		treeLevels.levels = make(map[string]TreeLevel)
	}
	treeLevels.levels[level.Key] = level
}

// levelRegistered reports whether key names a registered tree level, one
// that reads a field of the device, rather than a level that reads the label
// of that key.
func levelRegistered(key string) bool {
	treeLevels.mu.RLock()
	defer treeLevels.mu.RUnlock()

	_, registered := treeLevels.levels[key]

	return registered
}

// levelOf answers the level a key names: the registered level of that key,
// or the level that reads the label of that key. The labels come with the
// devices, from the estate part.
func levelOf(key string) TreeLevel {
	treeLevels.mu.RLock()
	level, registered := treeLevels.levels[key]
	treeLevels.mu.RUnlock()

	if registered {
		return level
	}

	return TreeLevel{
		Key:   key,
		Value: func(view *DeviceView) (string, bool) { return view.Label(key) },
		part:  deviceFromEstate,
	}
}

// missing answers what the one node of the level shows while its part gave no
// answer, the key and the state of the part, or nil when the part answered.
// views are the devices of the estate. With no device it answers nil: the tree
// then has no node that could claim anything, and says that no device is
// declared.
func (level *TreeLevel) missing(views []DeviceView) *Shown {
	return level.missingIn(nil, views)
}

// missingIn is missing reading batch status from snapshot when non-nil.
func (level *TreeLevel) missingIn(snapshot *Snapshot, views []DeviceView) *Shown {
	state := level.part.missingIn(snapshot, views)
	if state == nil {
		return nil
	}
	named := state.named(level.Key)

	return &named
}

// compare orders two values of the level.
func (level *TreeLevel) compare(a, b string) int {
	if level.Compare == nil {
		return strings.Compare(a, b)
	}

	return level.Compare(a, b)
}

// title answers what a node shows for one value of the level.
func (level *TreeLevel) title(value string) string {
	if level.Title == nil {
		return value
	}

	return level.Title(value)
}

// holds reports whether a device belongs under the node a group level names. A
// level with no value holds every device while its part gives no answer.
func (group GroupLevel) holds(view *DeviceView) bool {
	level := levelOf(group.Key)
	value, present := level.Value(view)
	if group.Missing {
		return !present
	}

	return present && value == group.Value
}

// Tree is the estate grouped by one tree view.
type Tree struct {
	View TreeView
	// Root is the estate itself. Its children are the nodes of the first
	// level, or it holds the devices when the view has no level.
	Root TreeNode
}

// TreeNode is one row of the tree that is not a device: the estate, or the
// devices that share the values of one branch.
type TreeNode struct {
	// Level is the last level of the node's path. It is the zero value for
	// the root.
	Level GroupLevel
	// Title is what the row shows: the estate's name, the value the devices
	// share, or "(no <key>)" for the devices that lack the key. It is the key
	// alone while Missing is set.
	Title string
	// Missing is what the row shows in place of Title while the part of the
	// level gave no answer, or nil. The node then holds every device its parent
	// holds.
	Missing *Shown
	// Path is the node's path from the root, one level per tree level, as a
	// group address carries it. It is empty for the root.
	Path []GroupLevel
	// Connected counts the connected devices below the node, over Total.
	Connected int
	Total     int
	// Attention reports that a device below the node is not healthy. The
	// row's count then takes the warning color.
	Attention bool
	// AlarmsDegraded reports that the estate alarm list is incomplete.
	AlarmsDegraded bool
	// Children holds the nodes of the next level, ordered by the level, the
	// node of the devices that lack the key last.
	Children []TreeNode
	// Devices holds the device rows of a node of the last level, in name
	// order.
	Devices []TreeDevice
}

// TreeDevice is one device row of the tree.
type TreeDevice struct {
	Name  string
	State DisplayState
	// AlarmsOpen is the number the row's badge shows when it is not zero.
	AlarmsOpen int
	// AlarmsDegraded reports that the estate alarm list is incomplete.
	AlarmsDegraded bool
	// Busy reports that a task targets the device, so a spinner replaces
	// the row's state icon.
	Busy bool
}

// BuildTree groups views into the tree of one view, under a root named after
// the estate. It refuses a view with more than TreeLevelsMax levels.
func BuildTree(estate string, view TreeView, views []DeviceView) (Tree, error) {
	return buildTreeIn(nil, estate, view, views)
}

// buildTreeIn is BuildTree reading batch status from snapshot when non-nil.
func buildTreeIn(snapshot *Snapshot, estate string, view TreeView, views []DeviceView) (Tree, error) {
	if len(view.Levels) > TreeLevelsMax {
		problem := textbuf.New().Str("The tree view ").Quoted(view.Name).Str(" has more levels than a tree can hold.").Slice()

		return Tree{}, opererr.New(problem,
			"A tree deeper than the limit cannot be shown, so the tree was not built.",
			"remove levels from the tree view until it has "+textbuf.StringInt(TreeLevelsMax)+" or fewer")
	}

	levels := make([]builtLevel, 0, len(view.Levels))
	for _, key := range view.Levels {
		level := levelOf(key)
		levels = append(levels, builtLevel{TreeLevel: level, untold: level.missingIn(snapshot, views)})
	}

	members := make([]*DeviceView, len(views))
	for index := range views {
		members[index] = &views[index]
	}

	tree := Tree{View: view, Root: TreeNode{Title: estate}}
	buildNode(&tree.Root, members, levels)

	return tree, nil
}

// builtLevel is one level of the tree being built.
type builtLevel struct {
	TreeLevel
	// untold is what the one node of the level shows while its part gave no
	// answer, or nil.
	untold *Shown
}

// buildNode fills one node from the devices below it, then builds its
// children for the next level. It recurses once per level of the view, and
// BuildTree refuses a view deeper than TreeLevelsMax, so the depth is bounded
// by that constant.
func buildNode(node *TreeNode, members []*DeviceView, levels []builtLevel) {
	node.Total = len(members)
	for _, member := range members {
		if member.Device.Connection.Connected {
			node.Connected++
		}
		if member.State != DisplayStateHealthy {
			node.Attention = true
		}
		if member.AlarmsDegraded {
			node.AlarmsDegraded = true
		}
	}

	if len(levels) == 0 {
		node.Devices = treeDevices(members)
		return
	}

	level := &levels[0]
	branches := branchesOf(members, &level.TreeLevel)

	node.Children = make([]TreeNode, len(branches))
	for index := range branches {
		branch := &branches[index]
		child := &node.Children[index]

		child.Level = GroupLevel{Key: level.Key, Value: branch.value, Missing: branch.missing}
		child.Title = level.title(branch.value)
		if branch.missing {
			child.Title = lackingTitle(level.Key)
		}
		if level.untold != nil {
			child.Title = level.Key
			child.Missing = level.untold
		}
		child.Path = append(slices.Clone(node.Path), child.Level)

		buildNode(child, branch.members, levels[1:])
	}
}

// lackingTitle answers what the node of the devices that lack a key shows. It is
// true only when the part of the level answered.
func lackingTitle(key string) string {
	return "(no " + key + ")"
}

// branch is the devices that share one value of a level, or that lack it.
type branch struct {
	value   string
	missing bool
	members []*DeviceView
}

// branchesOf splits members by their value for level, in the order of the
// level, with the branch of the devices that lack the level last.
func branchesOf(members []*DeviceView, level *TreeLevel) []branch {
	valued := make(map[string][]*DeviceView)
	var lacking []*DeviceView

	for _, member := range members {
		value, present := level.Value(member)
		if present {
			valued[value] = append(valued[value], member)
			continue
		}
		lacking = append(lacking, member)
	}

	values := slices.SortedFunc(maps.Keys(valued), level.compare)

	branches := make([]branch, 0, len(values)+1)
	for _, value := range values {
		branches = append(branches, branch{value: value, members: valued[value]})
	}
	if len(lacking) > 0 {
		branches = append(branches, branch{missing: true, members: lacking})
	}

	return branches
}

// treeDevices answers the device rows of members, in name order.
func treeDevices(members []*DeviceView) []TreeDevice {
	rows := make([]TreeDevice, 0, len(members))
	for _, member := range members {
		rows = append(rows, TreeDevice{
			Name:           member.Device.Name,
			State:          member.State,
			AlarmsOpen:     member.alarms(),
			AlarmsDegraded: member.AlarmsDegraded,
			Busy:           member.busy(),
		})
	}
	slices.SortFunc(rows, func(a, b TreeDevice) int { return cmp.Compare(a.Name, b.Name) })

	return rows
}

// Find answers the node at path, which is the path of a group address. The
// empty path is the root. A path the tree does not hold is refused with an
// error wrapping ErrObjectUnknown.
func (tree *Tree) Find(path []GroupLevel) (*TreeNode, error) {
	node := &tree.Root
	for _, level := range path {
		child, held := node.child(level)
		if !held {
			return nil, groupUnknown(path)
		}
		node = child
	}

	return node, nil
}

// child answers the child of the node at one level, or false.
func (node *TreeNode) child(level GroupLevel) (*TreeNode, bool) {
	for index := range node.Children {
		if node.Children[index].Level == level {
			return &node.Children[index], true
		}
	}

	return nil, false
}

// GroupDevices answers the devices of the group node at path, in the order of
// views: the devices that hold every level of the path. A group node exists
// only while it holds a device, so a path no device holds is refused with an
// error wrapping ErrObjectUnknown, as is the empty path.
//
// A path that names a value of a level whose part gave no answer is refused with
// an error wrapping errGroupUntold: nobody knows its members, so it answers none.
// views MUST be the devices of the whole estate.
func GroupDevices(views []DeviceView, path []GroupLevel) ([]DeviceView, error) {
	return groupDevicesIn(nil, views, path)
}

// groupDevicesIn is GroupDevices reading batch status from snapshot when non-nil.
func groupDevicesIn(snapshot *Snapshot, views []DeviceView, path []GroupLevel) ([]DeviceView, error) {
	if len(path) == 0 {
		return nil, groupUnknown(path)
	}
	if untold := groupUntoldIn(snapshot, views, path); untold != nil {
		// The levels that did answer still tell that no device can be there.
		for index := range views {
			if holdsEvery(&views[index], untold.node) {
				return nil, untold
			}
		}

		return nil, groupUnknown(path)
	}

	held := make([]DeviceView, 0, len(views))
	for index := range views {
		if holdsEvery(&views[index], path) {
			held = append(held, views[index])
		}
	}
	if len(held) == 0 {
		return nil, groupUnknown(path)
	}

	return held, nil
}

// holdsEvery reports whether a device belongs under every level of path.
func holdsEvery(view *DeviceView, path []GroupLevel) bool {
	for _, level := range path {
		if !level.holds(view) {
			return false
		}
	}

	return true
}

// untoldKeysIn answers the keys of the levels of path whose part gave no
// answer, reading batch status from snapshot when non-nil, in the order of
// path. A level of path with no value holds every device while its key is among
// them, and the devices that lack the key otherwise. views MUST be the devices
// of the whole estate.
func untoldKeysIn(snapshot *Snapshot, views []DeviceView, path []GroupLevel) []string {
	var keys []string
	for index := range path {
		level := levelOf(path[index].Key)
		if _, unanswered := level.part.unansweredIn(snapshot, views); unanswered {
			keys = append(keys, level.Key)
		}
	}

	return keys
}

// errGroupUntold means a group address names a value of a level whose part gave
// no answer, so nobody can tell which devices are in the group.
var errGroupUntold = errors.New("nobody can tell which devices are in the group")

// groupUntoldError is the refusal of a group whose members nobody can tell. It
// wraps an operator error that wraps errGroupUntold.
type groupUntoldError struct {
	refusal error
	// state is the state of the part that would have told the members, and cause
	// its error, or nil for a part this hub does not have.
	state Shown
	cause error
	// node is the path of the group with no value for the levels nobody can
	// tell. That group holds every device the refused one can hold.
	node []GroupLevel
}

// Error answers the words of the refusal.
func (untold *groupUntoldError) Error() string {
	return untold.refusal.Error()
}

// Unwrap answers the operator error.
func (untold *groupUntoldError) Unwrap() error {
	return untold.refusal
}

// groupUntoldIn answers the refusal of a path that names a value of a level
// whose part gave no answer, reading batch status from snapshot when non-nil,
// or nil when every value of the path can be told. The refusal names the first
// such part.
func groupUntoldIn(snapshot *Snapshot, views []DeviceView, path []GroupLevel) *groupUntoldError {
	var untold *groupUntoldError
	facts := ""
	node := slices.Clone(path)

	for index := range path {
		if path[index].Missing {
			continue
		}
		level := levelOf(path[index].Key)
		state, unanswered := level.part.unansweredIn(snapshot, views)
		if !unanswered {
			continue
		}
		node[index] = GroupLevel{Key: path[index].Key, Missing: true}
		if untold == nil {
			untold = &groupUntoldError{state: *state.missing(), cause: state.failed()}
			facts = level.part.facts
		}
	}
	if untold == nil {
		return nil
	}

	open := Address{Kind: ObjectGroup, Group: node, Tab: TabDashboard}
	untold.node = node
	untold.refusal = partRefused(errGroupUntold, textbuf.New().Str("The group ").Quoted(groupName(path)), facts, untold.cause,
		"Without these facts nobody can tell which devices are in the group, so none is shown and nothing was done.",
		"open "+open.String()+" for every device the group can hold")

	return untold
}

// groupName answers a group path as a refusal names it.
func groupName(path []GroupLevel) string {
	name := textbuf.New()
	for index, level := range path {
		if index > 0 {
			name.Str(", ")
		}
		name.Str(level.Key)
		if !level.Missing {
			name.Str(groupSeparator).Str(level.Value)
		}
	}

	return name.String()
}

// groupUnknown is the refusal for a group path no device of the estate holds.
func groupUnknown(path []GroupLevel) error {
	problem := textbuf.New().Str("No device of the estate is in the group ").Quoted(groupName(path)).Str(".").Slice()

	return opererr.Wrap(ErrObjectUnknown, problem,
		"A group exists only while a device carries its labels, so there is nothing to show.",
		"open "+fleetPath)
}

// FilterTree answers the devices the tree filter keeps: those whose name or
// any label value holds text, ignoring case. The tree built from them keeps
// their ancestors and nothing else. The empty text keeps every device.
func FilterTree(views []DeviceView, text string) []DeviceView {
	needle := strings.ToLower(strings.TrimSpace(text))

	kept := make([]DeviceView, 0, len(views))
	for index := range views {
		if views[index].contains(needle) {
			kept = append(kept, views[index])
		}
	}

	return kept
}

// Design: docs/architecture/fleet-interface.md -- the estate tree of the sidebar and its two fragments
// Related: tree.go -- BuildTree and FilterTree, which group the devices
// Related: shell_view.go -- TreePaneView and TreeRowView
// Related: tree.templ -- the markup of the tree
//
// The tree is built for every page from the snapshot of its request. The
// rows down to the second level are drawn. The children of a deeper
// row are left out and load when the operator first expands it, unless the
// row leads to the selected node, or a filter is at work: a filter draws
// everything it keeps, expanded.
//
// What one answer draws is bounded, whatever the size of the estate. When the
// second level alone has more than treeEagerRowsMax rows, it loads on expansion
// too, and a filter that keeps more devices than that leaves its rows closed. A
// row with more than treeBranchRowsMax rows under it holds them in range rows,
// which load on expansion as any deep row does.

package fleetui

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// treeEagerDepth is the depth down to which rows are always drawn: the
// estate is at depth zero, so this is the second level under it.
const treeEagerDepth = 2

// The bounds of what one tree answer draws.
const (
	// treeEagerRowsMax is the most rows of the second level drawn before they are
	// asked for, and the most devices a filter draws expanded.
	treeEagerRowsMax = 200
	// treeBranchRowsMax is the most rows drawn directly under one row. Past it
	// they stand in range rows of this many each.
	treeBranchRowsMax = 100
	// treeOpenKeysMax is the most open rows a tree request may name, and
	// treeOpenRowsMax the most rows drawn under them. A row past either is left
	// closed, and the script loads it on its own.
	treeOpenKeysMax = 64
	treeOpenRowsMax = 1000
)

// paramOpen names, once per row, the rows a tree request wants drawn open.
const paramOpen = "open"

// treeOpenKeys reads the keys of the rows the browser shows open. They are compared
// with the keys of the tree, so one that names no row opens nothing.
func treeOpenKeys(query url.Values) map[string]struct{} {
	keys := query[paramOpen]
	if len(keys) == 0 {
		return nil
	}

	open := make(map[string]struct{}, min(len(keys), treeOpenKeysMax))
	for _, key := range keys[:min(len(keys), treeOpenKeysMax)] {
		open[key] = struct{}{}
	}

	return open
}

// The keys of the rows that are not group nodes.
const (
	treeKeyEstate = "estate"
	treeKeyDevice = "device/"
)

// treeBuild holds what every row of one tree is built against.
type treeBuild struct {
	request *PageRequest
	// selected is the path of the selected group node, or of the node the
	// selected device sits under. It means nothing while selects is false.
	selected []GroupLevel
	// device is the name of the selected device, or empty.
	device string
	// selects reports that the address selects a row at all: the estate, a
	// group node or a device.
	selects bool
	// node reports that the selected row is the estate or a group node,
	// the one at selected.
	node bool
	// expandAll reports that a filter is at work, which draws every row it
	// keeps, expanded.
	expandAll bool
	// filter is the text that narrowed the tree. A row whose children are left
	// out asks for them under it.
	filter string
	// eagerDepth is the depth down to which rows are drawn.
	eagerDepth int
	// openRows is how many more rows may be drawn under the rows the request
	// asked to have open.
	openRows int
}

// openAsked reports whether the request asked to have the row key drawn open, and
// room is left for the rows directly under it, of which there are count.
func (build *treeBuild) openAsked(key string, count int) bool {
	if _, asked := build.request.treeOpen[key]; !asked {
		return false
	}
	drawn := min(count, treeBranchRowsMax)
	if drawn > build.openRows {
		return false
	}
	build.openRows -= drawn

	return true
}

// eagerDepthOf answers the depth down to which the rows of the tree under root are
// drawn: treeEagerDepth, or one level less when that level has too many rows.
func eagerDepthOf(root *TreeNode) int {
	rows := 0
	for index := range root.Children {
		rows += len(root.Children[index].Children) + len(root.Children[index].Devices)
	}
	if rows > treeEagerRowsMax {
		return treeEagerDepth - 1
	}

	return treeEagerDepth
}

// newTreeBuild reads which row of the tree the request selects. selects is
// false for an address that names no page.
//
// root is the root of the tree the rows come from, and filter the text that
// narrowed it.
func newTreeBuild(request *PageRequest, root *TreeNode, filter string, selects bool) *treeBuild {
	build := &treeBuild{
		request: request, filter: filter, eagerDepth: eagerDepthOf(root),
		expandAll: filter != "" && root.Total <= treeEagerRowsMax, openRows: treeOpenRowsMax,
	}
	if !selects {
		return build
	}

	address := request.Address

	switch address.Kind {
	case ObjectEstate:
		build.selects = true
		build.node = true
	case ObjectGroup:
		build.selects = true
		build.node = true
		build.selected = address.Group
	case ObjectDevice:
		view, err := FindDevice(request.Snapshot.Views, address.Device)
		if err != nil {
			// The address names a device the estate does not hold: no
			// row is selected, and the page shows the not-found state.
			return build
		}
		build.selects = true
		build.device = address.Device
		build.selected = devicePath(request, view)
	case ObjectTasks, ObjectAdmin:
		// Neither is a row of the tree.
	case ObjectUnspecified:
		panic(bugAddressKind)
	default:
		panic(bugAddressKind)
	}

	return build
}

// leads reports whether the node at path is the selected node or one of its
// ancestors, or the node the selected device sits under.
func (build *treeBuild) leads(path []GroupLevel) bool {
	if !build.selects {
		return false
	}
	if len(path) > len(build.selected) {
		return false
	}

	return slices.Equal(path, build.selected[:len(path)])
}

// opens reports whether the node at path is drawn expanded: the estate
// always, every node under a filter, and the nodes on the way to the selected
// row.
func (build *treeBuild) opens(path []GroupLevel) bool {
	if len(path) == 0 {
		return true
	}
	if build.expandAll {
		return true
	}
	if !build.leads(path) {
		return false
	}
	if len(path) < len(build.selected) {
		return true
	}

	// The node is the one at the selected path. It opens for the device it
	// holds, and stays as it was when it is the selected row itself.
	return build.device != ""
}

// nodeKey answers the key of a group node: the tail of its address, which
// the tree branch fragment reads back.
func nodeKey(path []GroupLevel) string {
	if len(path) == 0 {
		return treeKeyEstate
	}

	return Address{Kind: ObjectGroup, Group: path, Tab: TabDashboard}.objectPath()
}

// nodeBusy reports whether a task targets a device below node. It recurses
// once per level of the tree view, which BuildTree bounds by TreeLevelsMax.
func nodeBusy(node *TreeNode) bool {
	for index := range node.Devices {
		if node.Devices[index].Busy {
			return true
		}
	}
	for index := range node.Children {
		if nodeBusy(&node.Children[index]) {
			return true
		}
	}

	return false
}

// nodeRow builds the row of the estate or of a group node, at depth levels
// below the estate. It recurses once per level of the tree view, which
// BuildTree bounds by TreeLevelsMax.
func (build *treeBuild) nodeRow(node *TreeNode, depth int) TreeRowView {
	request := build.request

	address := estateAddress(request)
	icon := iconEstate
	if depth > 0 {
		address = groupAddress(request, node.Path)
		icon = iconGroup
	}
	title := Own(node.Title)
	if node.Missing != nil {
		title = *node.Missing
	}

	degradedAlarms, degradedNote := alarmsDegraded(request)
	row := TreeRowView{
		Key:                nodeKey(node.Path),
		Title:              title,
		Href:               address.String(),
		Icon:               ObjectIconView{Icon: icon},
		Busy:               nodeBusy(node),
		Count:              textbuf.New().Int(int64(node.Connected)).Byte('/').Int(int64(node.Total)).Slice(),
		Attention:          node.Attention,
		AlarmsDegraded:     degradedAlarms,
		AlarmsDegradedNote: degradedNote,
		Expandable:         node.Total > 0,
		Expanded:           build.opens(node.Path),
		Menu:               objectMenu(request, address, title.Words()),
	}
	if !row.Expanded {
		row.Expanded = build.openAsked(row.Key, len(node.Children)+len(node.Devices))
	}
	if build.node {
		row.Selected = build.selects && slices.Equal(node.Path, build.selected)
	}

	if !row.Expandable {
		return row
	}

	// The children of a deep row that is drawn closed are left out. The
	// script loads them when the operator first expands the row.
	if depth >= build.eagerDepth {
		if !row.Expanded {
			row.LazyURL = build.branchLink(row.Key)
			return row
		}
	}

	row.Children = build.childRows(node, depth)

	return row
}

// branchLink answers the address of the rows under the row key, in the tree the
// filter narrowed.
func (build *treeBuild) branchLink(key string) string {
	page := estateAddress(build.request)
	page.View.Filter = build.filter

	return FragmentLink(fragmentTreeBranch, page, key)
}

// childRows builds the rows under node: its group nodes, then its devices, or the
// range rows that hold them when they are more than treeBranchRowsMax.
func (build *treeBuild) childRows(node *TreeNode, depth int) []TreeRowView {
	count := len(node.Children) + len(node.Devices)
	if count <= treeBranchRowsMax {
		return build.rowsBetween(node, depth, 0, count)
	}

	rows := make([]TreeRowView, 0, (count+treeBranchRowsMax-1)/treeBranchRowsMax)
	for from := 0; from < count; from += treeBranchRowsMax {
		rows = append(rows, build.rangeRow(node, depth, from, min(from+treeBranchRowsMax, count)))
	}

	return rows
}

// rowsBetween builds the rows under node from the one at from up to the one
// before to, counted over its group nodes, then its devices.
func (build *treeBuild) rowsBetween(node *TreeNode, depth, from, to int) []TreeRowView {
	groups := len(node.Children)

	rows := make([]TreeRowView, 0, to-from)
	for index := from; index < to; index++ {
		if index < groups {
			rows = append(rows, build.nodeRow(&node.Children[index], depth+1))
			continue
		}
		rows = append(rows, build.deviceRow(&node.Devices[index-groups]))
	}

	return rows
}

// rangeRow builds the row that stands for the rows under node from from up to the
// one before to. It is named after its first and its last one, links to the
// devices table of node, and is drawn open when it holds the selected row or one
// that leads to it.
func (build *treeBuild) rangeRow(node *TreeNode, depth, from, to int) TreeRowView {
	groups := len(node.Children)
	nameAt := func(index int) string {
		if index < groups {
			child := &node.Children[index]
			if child.Missing != nil {
				return child.Missing.Words()
			}

			return child.Title
		}

		return node.Devices[index-groups].Name
	}

	table := Address{Kind: ObjectEstate, Tab: devicesTab, View: linkView(build.request)}
	// The range is of every device, so no default filter may narrow the table.
	table.View.FilterCleared = true
	if len(node.Path) > 0 {
		table.Kind, table.Group = ObjectGroup, node.Path
		table.View.FilterCleared = false
	}
	degradedAlarms, degradedNote := alarmsDegraded(build.request)

	row := TreeRowView{
		Key:                rangeKey(node.Path, from/treeBranchRowsMax+1),
		Title:              Own(nameAt(from) + " to " + nameAt(to-1)),
		Href:               table.String(),
		Icon:               ObjectIconView{Icon: iconGroup},
		AlarmsDegraded:     degradedAlarms,
		AlarmsDegradedNote: degradedNote,
		Expandable:         true,
		Expanded:           build.expandAll,
	}
	connected, total := 0, 0
	for index := from; index < to; index++ {
		if index < groups {
			child := &node.Children[index]
			connected += child.Connected
			total += child.Total
			row.Busy = row.Busy || nodeBusy(child)
			row.Attention = row.Attention || child.Attention
			row.Expanded = row.Expanded || build.leads(child.Path)
			continue
		}
		device := &node.Devices[index-groups]
		total++
		// A device is offline exactly while it is not connected (DeviceDisplayState).
		if device.State != DisplayStateOffline {
			connected++
		}
		row.Busy = row.Busy || device.Busy
		row.Attention = row.Attention || device.State != DisplayStateHealthy
		row.Expanded = row.Expanded || device.Name == build.device
	}
	row.Count = textbuf.New().Int(int64(connected)).Byte('/').Int(int64(total)).Slice()

	if !row.Expanded {
		row.Expanded = build.openAsked(row.Key, to-from)
	}
	if !row.Expanded {
		row.LazyURL = build.branchLink(row.Key)
		return row
	}
	row.Children = build.rowsBetween(node, depth, from, to)

	return row
}

// rangeKey answers the key of the range row number of the node at path: the
// address of the node with the number as its page. The tree branch fragment reads
// it back.
func rangeKey(path []GroupLevel, number int) string {
	address := Address{Kind: ObjectEstate, Tab: TabDashboard}
	if len(path) > 0 {
		address.Kind, address.Group = ObjectGroup, path
	}

	return address.objectPath() + "?" + paramPage + "=" + textbuf.StringInt(int64(number))
}

// deviceRow builds the row of one device.
func (build *treeBuild) deviceRow(device *TreeDevice) TreeRowView {
	address := deviceAddress(build.request, device.Name)
	degradedAlarms, degradedNote := alarmsDegraded(build.request)

	return TreeRowView{
		Key:                treeKeyDevice + device.Name,
		Title:              Own(device.Name),
		Href:               address.String(),
		Icon:               ObjectIconView{Icon: iconDevice, Status: DisplayStatus(device.State), Marked: true},
		Busy:               device.Busy,
		Alarms:             device.AlarmsOpen,
		AlarmsDegraded:     degradedAlarms,
		AlarmsDegradedNote: degradedNote,
		Selected:           build.device == device.Name,
		Menu:               objectMenu(build.request, address, device.Name),
	}
}

// buildTree groups the devices the filter keeps under the tree view of the
// request.
func buildTree(request *PageRequest, filter string) (Tree, error) {
	views := request.Snapshot.Views
	if filter != "" {
		views = FilterTree(views, filter)
	}

	return buildTreeIn(request.Snapshot, request.Snapshot.Estate.Name, request.treeView, views)
}

// treeRowsView builds the tree narrowed by filter, which is the text of the
// filter box as typed. selects is false for an address that names no page.
func treeRowsView(request *PageRequest, filter string, selects bool) (TreeRowsView, error) {
	text := strings.TrimSpace(filter)

	tree, err := buildTree(request, text)
	if err != nil {
		return TreeRowsView{}, err
	}

	build := newTreeBuild(request, &tree.Root, text, selects)

	return TreeRowsView{
		ViewName: request.treeView.Name,
		Missing:  request.treeViewMissing,
		Rows:     []TreeRowView{build.nodeRow(&tree.Root, 0)},
		Filter:   text,
		Empty:    tree.Root.Total == 0,
	}, nil
}

// treePaneView builds the Estate tab of the sidebar with its unfiltered
// tree. The filter box starts empty on every page: the filter narrows the
// tree in place and is no part of an address.
func treePaneView(request *PageRequest, selects bool) (TreePaneView, error) {
	rows, err := treeRowsView(request, "", selects)
	if err != nil {
		return TreePaneView{}, err
	}

	effective := request.Address
	if request.resolvedAddress != nil {
		effective = *request.resolvedAddress
	}

	declared, _ := request.Snapshot.TreeViews.Value()
	views := treeViewsWith(declared)
	options := make([]TreeViewOptionView, 0, len(views))
	for _, view := range views {
		target := effective
		target.View.TreeView = view.Name
		options = append(options, TreeViewOptionView{
			Title:    view.Title,
			Href:     target.String(),
			Selected: view.Name == request.treeView.Name,
		})
	}

	return TreePaneView{Options: options, Missing: request.Snapshot.TreeViews.missing(), Rows: rows}, nil
}

// treeFragment answers the tree narrowed by the text of the filter box,
// which the fragment address carries as its item.
func treeFragment(_ context.Context, request *PageRequest, item string) (templ.Component, error) {
	rows, err := treeRowsView(request, item, true)
	if err != nil {
		return nil, err
	}

	return treeRows(rows), nil
}

// branchUnknown is the refusal for a tree row key that names no group node.
func branchUnknown(key string) error {
	problem := textbuf.New().Str("The estate tree has no branch ").Quoted(key).Str(".").Slice()

	return opererr.Wrap(ErrObjectUnknown, problem,
		"The branch was asked for by a key no row of the tree carries, so it has no rows to show.",
		"open "+fleetPath)
}

// treeBranchFragment answers the rows under one group node, or under one range row
// of a node, for a row whose children were left out of the tree. The fragment
// address carries the row's key as its item, and the text that narrowed the tree
// as its filter.
func treeBranchFragment(_ context.Context, request *PageRequest, item string) (templ.Component, error) {
	target, err := url.Parse(fleetPath + item)
	if err != nil {
		return nil, branchUnknown(item)
	}

	branch, err := ParseAddress(target)
	if err != nil {
		return nil, branchUnknown(item)
	}
	ranged := target.Query().Has(paramPage)
	if branch.Kind != ObjectGroup {
		if branch.Kind != ObjectEstate {
			return nil, branchUnknown(item)
		}
		// The rows of the estate itself load by range only.
		if !ranged {
			return nil, branchUnknown(item)
		}
	}
	if branch.Kind == ObjectGroup {
		if _, err := groupDevicesIn(request.Snapshot, request.Snapshot.Views, branch.Group); err != nil {
			// The row can have been drawn while a part answered that gives no answer
			// now. The tree then has no node with a value, which does not mean that no
			// device has the value. GroupDevices tells the two apart, as it does for
			// the page of the group.
			return nil, err
		}
	}

	filter := strings.TrimSpace(request.Address.View.Filter)
	tree, err := buildTree(request, filter)
	if err != nil {
		return nil, err
	}

	node, err := tree.Find(branch.Group)
	if err != nil {
		return nil, err
	}

	build := newTreeBuild(request, &tree.Root, filter, true)
	depth := len(branch.Group)
	if !ranged {
		return treeBranch(TreeRowsView{Rows: build.childRows(node, depth)}), nil
	}

	count := len(node.Children) + len(node.Devices)
	if branch.View.Page > (count+treeBranchRowsMax-1)/treeBranchRowsMax {
		return nil, branchUnknown(item)
	}
	from := (branch.View.Page - 1) * treeBranchRowsMax

	return treeBranch(TreeRowsView{Rows: build.rowsBetween(node, depth, from, min(from+treeBranchRowsMax, count))}), nil
}

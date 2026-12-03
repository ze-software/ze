// Design: docs/architecture/web-workbench-pages.md -- BGP Peers table page
// Related: workbench_table.go -- Reusable table component
// Related: workbench_detail.go -- Reusable detail panel component
// Related: page_interfaces.go -- Sibling page (pattern reference)

package web

import (
	"html/template"
	"net/http"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpPeerPathPrefix is the base path for per-peer show/edit/action URLs
// (e.g. /show/bgp/peer/<name>/...).
const bgpPeerPathPrefix = "/show/bgp/peer/"

// peerEntry holds extracted fields for one BGP peer from the config tree.
type peerEntry struct {
	Name     string
	RemoteIP string
	RemoteAS string
	LocalAS  string
	Group    string
	Families string
	Disabled bool
	EditURL  string
}

// asnText renders a stored AS number in the configured notation.
//
// The tree holds the decimal form whatever the operator typed
// (config.NormalizeLeafValue). A config table would otherwise show 65546 beside
// a route table showing 1.10. A value that names no AS number is shown as it is
// stored. This is a view, and hiding an unreadable value would tell the
// operator less than showing it.
func asnText(stored string) string {
	number, err := asn.Parse(stored)
	if err != nil {
		return stored
	}
	return asn.Text(number, asn.Configured())
}

// collectPeers walks the config tree and returns all BGP peers from both
// standalone bgp/peer and grouped bgp/group/*/peer locations.
func collectPeers(viewTree *config.Tree) []peerEntry {
	if viewTree == nil {
		return nil
	}
	bgpTree := viewTree.GetContainer(segBGP)
	if bgpTree == nil {
		return nil
	}

	var peers []peerEntry

	// Standalone peers at bgp/peer
	for _, entry := range bgpTree.GetListOrdered(bgpPeerSegment) {
		pe := extractPeerEntry(entry.Key, entry.Value, "")
		peers = append(peers, pe)
	}

	// Grouped peers at bgp/group/*/peer
	for _, groupEntry := range bgpTree.GetListOrdered(bgpGroupSegment) {
		groupName := groupEntry.Key
		groupTree := groupEntry.Value
		if groupTree == nil {
			continue
		}
		for _, peerItem := range groupTree.GetListOrdered(bgpPeerSegment) {
			pe := extractPeerEntry(peerItem.Key, peerItem.Value, groupName)
			peers = append(peers, pe)
		}
	}

	return peers
}

// extractPeerEntry reads relevant fields from one peer's config sub-tree.
func extractPeerEntry(name string, peerTree *config.Tree, group string) peerEntry {
	pe := peerEntry{
		Name:  name,
		Group: group,
	}
	if peerTree == nil {
		return pe
	}

	// connection/remote/ip
	if conn := peerTree.GetContainer("connection"); conn != nil {
		if remote := conn.GetContainer("remote"); remote != nil {
			if ip, ok := remote.Get("ip"); ok {
				pe.RemoteIP = ip
			}
		}
	}

	// session/asn/local and session/asn/remote
	if sess := peerTree.GetContainer("session"); sess != nil {
		if asnTree := sess.GetContainer("asn"); asnTree != nil {
			if local, ok := asnTree.Get("local"); ok {
				pe.LocalAS = asnText(local)
			}
			if remote, ok := asnTree.Get("remote"); ok {
				pe.RemoteAS = asnText(remote)
			}
		}

		// Collect families from session/family list
		families := sess.GetListOrdered("family")
		names := make([]string, 0, len(families))
		for _, f := range families {
			names = append(names, f.Key)
		}
		pe.Families = textbuf.Join(names, ", ")
	}

	// Disabled state: check if the peer is explicitly disabled.
	// In Ze, a deactivated list entry has an inactive marker.
	// For v1 we treat all configured peers as enabled.
	pe.Disabled = false

	// Build edit URL
	var tb textbuf.Buffer
	if group == "" {
		pe.EditURL = tb.Str(showPathPrefix).Str(encodeConfigPath([]string{segBGP, bgpPeerSegment, name})).Byte('/').String()
	} else {
		pe.EditURL = tb.Str(showPathPrefix).Str(encodeConfigPath([]string{segBGP, bgpGroupSegment, group, bgpPeerSegment, name})).Byte('/').String()
	}

	return pe
}

// Peer state display strings for rows without a live summary.
const (
	peerStateConfigured = "Configured"
	peerStateDisabled   = "Disabled"
)

// peerFlagFromState computes the flag using live FSM state when available.
func peerFlagFromState(pe peerEntry, state string) (string, string) {
	if pe.Disabled {
		return "D", flagClassGrey
	}
	if sessionState, ok := fsmstate.FromText(state); ok {
		if sessionState == fsmstate.Established {
			return "E", flagClassGreen
		}
		if sessionState == fsmstate.Idle {
			return "I", flagClassRed
		}
		return "A", flagClassRed
	}
	switch state {
	case "":
		return "I", flagClassRed
	case peerStateConfigured:
		return "C", flagClassGreen
	default:
		// Keep the fallback flag for an unrecognized state from the dispatcher.
		return "A", flagClassYellow
	}
}

// buildBGPPeersTableData constructs a WorkbenchTableData from a list
// of peer entries. filterGroup restricts the table to peers in that group.
// live provides operational state from "show bgp" (nil when unavailable).
func buildBGPPeersTableData(peers []peerEntry, filterGroup string, live map[string]bgpSummaryPeer) WorkbenchTableData {
	columns := []WorkbenchTableColumn{
		{Key: colName, Label: labelName, Sortable: true},
		{Key: "remote-ip", Label: labelRemoteIP, Sortable: true},
		{Key: colRemoteAS, Label: labelRemoteAS, Sortable: true},
		{Key: "local-as", Label: "Local AS", Sortable: true},
		{Key: "group", Label: "Group", Sortable: true},
		{Key: colState, Label: labelState},
		{Key: segFamilies, Label: labelFamilies},
	}

	var rows []WorkbenchTableRow
	for _, pe := range peers {
		if filterGroup != "" && pe.Group != filterGroup {
			continue
		}

		state := peerStateConfigured
		if pe.Disabled {
			state = peerStateDisabled
		}
		if op, ok := live[pe.Name]; ok {
			state = op.State
		}

		flags, flagClass := peerFlagFromState(pe, state)

		cells := []string{
			pe.Name,
			valueOrDash(pe.RemoteIP),
			valueOrDash(pe.RemoteAS),
			valueOrDash(pe.LocalAS),
			valueOrDash(pe.Group),
			state,
			valueOrDash(pe.Families),
		}

		actions := []WorkbenchRowAction{
			{Label: labelEdit, URL: pe.EditURL},
		}

		// Row-level operational tools (dispatch through /tools/related/run).
		// The tool_id and context_path are sent; the server resolves the
		// actual command from the YANG ze:related annotations.
		if pe.RemoteIP != "" {
			var tb textbuf.Buffer
			actions = append(actions,
				WorkbenchRowAction{
					Label:  labelDetail,
					HxPost: "/tools/related/run",
					Class:  "inspect",
				},
				WorkbenchRowAction{
					Label:   "Teardown",
					HxPost:  "/tools/related/run",
					Class:   wbToolDanger,
					Confirm: tb.Reset().Str("Tear down BGP session with ").Str(pe.Name).Str(" (").Str(pe.RemoteIP).Str(")?").String(),
				},
			)
		}

		rows = append(rows, WorkbenchTableRow{
			Key:       pe.Name,
			URL:       pe.EditURL,
			Flags:     flags,
			FlagClass: flagClass,
			Cells:     cells,
			Actions:   actions,
		})
	}

	emptyMsg := "No BGP peers configured."
	if filterGroup != "" {
		var tb textbuf.Buffer
		emptyMsg = tb.Str("No peers in group ").Str(strconv.Quote(filterGroup)).Byte('.').String()
	}

	addURL := bgpPeerPathPrefix
	if filterGroup != "" {
		var tb textbuf.Buffer
		addURL = tb.Str(showPathPrefix).Str(encodeConfigPath([]string{segBGP, bgpGroupSegment, filterGroup, bgpPeerSegment})).Byte('/').String()
	}

	return WorkbenchTableData{
		Title:        "BGP Peers",
		AddURL:       addURL,
		AddLabel:     "Add Peer",
		Columns:      columns,
		Rows:         rows,
		EmptyMessage: emptyMsg,
		EmptyHint:    "Add a BGP peer to begin exchanging routes.",
	}
}

// handleBGPPeersPage renders the BGP peers table within the workbench.
func handleBGPPeersPage(renderer *Renderer, r *http.Request, viewTree *config.Tree, filterGroup string, dispatch CommandDispatcher) template.HTML {
	peers := collectPeers(viewTree)
	live := fetchBGPSummaryPeers(r, dispatch)
	tableData := buildBGPPeersTableData(peers, filterGroup, live)
	return renderer.renderComponent("workbench_table", workbenchTable(tableData))
}

// buildBGPPeerDetailData constructs a WorkbenchDetailData for a single peer.
func buildBGPPeerDetailData(renderer *Renderer, pe peerEntry) WorkbenchDetailData {
	configHTML := buildPeerConfigHTML(renderer, pe)
	statusHTML := buildPeerStatusHTML(renderer, pe)
	actionsHTML := buildPeerActionsHTML(renderer, pe)

	tabs := []WorkbenchDetailTab{
		{Key: tabConfig, Label: "Config", Content: configHTML, Active: true},
		{Key: tabStatus, Label: labelStatus, Content: statusHTML},
		{Key: "actions", Label: "Actions", Content: actionsHTML},
	}

	closeURL := bgpPeerPathPrefix
	if pe.Group != "" {
		var tb textbuf.Buffer
		closeURL = tb.Str(showPathPrefix).Str(encodeConfigPath([]string{segBGP, bgpGroupSegment, pe.Group, bgpPeerSegment})).Byte('/').String()
	}

	return WorkbenchDetailData{
		Title:    pe.Name,
		Tabs:     tabs,
		CloseURL: closeURL,
	}
}

// peerActionsData is what peerDetailActions renders. ContextPath addresses the
// peer in the config tree and both buttons carry it to the tool runner. A peer
// with no remote address reaches no session, so HasRemoteIP withholds them.
type peerActionsData struct {
	Name        string
	ContextPath string
	HasRemoteIP bool
}

// peerToolVals is the hx-vals payload naming the tool a button runs and the
// peer it runs against.
func peerToolVals(toolID, contextPath string) string {
	var tb textbuf.Buffer

	return tb.Str(`{"tool_id":`).Quoted(toolID).Str(`,"context_path":`).Quoted(contextPath).Byte('}').String()
}

// peerTeardownConfirm is the question teardown asks before it drops a session.
func peerTeardownConfirm(name string) string {
	var tb textbuf.Buffer

	return tb.Str("Tear down BGP session with ").Str(name).Byte('?').String()
}

func buildPeerConfigHTML(renderer *Renderer, pe peerEntry) template.HTML {
	rows := []detailKV{
		{Key: labelName, Value: pe.Name},
		{Key: "Remote IP", Value: valueOrDash(pe.RemoteIP)},
		{Key: "Remote AS", Value: valueOrDash(pe.RemoteAS)},
		{Key: "Local AS", Value: valueOrDash(pe.LocalAS)},
		{Key: "Group", Value: valueOrDash(pe.Group)},
		{Key: labelFamilies, Value: valueOrDash(pe.Families)},
	}

	return renderer.renderComponent("peer_detail_config", detailKVSection(rows))
}

func buildPeerStatusHTML(renderer *Renderer, pe peerEntry) template.HTML {
	state := peerStateConfigured
	if pe.Disabled {
		state = peerStateDisabled
	}

	rows := []detailKV{
		{Key: "State", Value: state},
		{Key: labelUptime, Value: "--"},
		{Key: "Prefixes Received", Value: "--"},
		{Key: "Messages In", Value: "--"},
		{Key: "Messages Out", Value: "--"},
		{Key: "Last Error", Value: "--"},
	}

	return renderer.renderComponent("peer_detail_status", peerDetailStatus(rows))
}

func buildPeerActionsHTML(renderer *Renderer, pe peerEntry) template.HTML {
	contextPath := encodeConfigPath([]string{segBGP, bgpPeerSegment, pe.Name})
	if pe.Group != "" {
		contextPath = encodeConfigPath([]string{segBGP, bgpGroupSegment, pe.Group, bgpPeerSegment, pe.Name})
	}

	return renderer.renderComponent("peer_detail_actions", peerDetailActions(peerActionsData{
		Name:        pe.Name,
		ContextPath: contextPath,
		HasRemoteIP: pe.RemoteIP != "",
	}))
}

// valueOrDash returns v if non-empty, "-" otherwise.
func valueOrDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

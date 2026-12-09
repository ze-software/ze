// Design: docs/architecture/web-workbench-pages.md -- BGP Summary page
// Related: workbench_table.go -- Reusable table component
// Related: page_bgp_peers.go -- Peer page (sibling)

package web

import (
	"encoding/json"
	"html/template"
	"net/http"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpSummaryPeer holds per-peer operational data from "show bgp". State is
// the lower-case session FSM name.
type bgpSummaryPeer struct {
	State  string
	Uptime string
	MsgIn  string
	MsgOut string
}

// fetchBGPSummaryPeers dispatches "show bgp" and returns a map
// keyed by peer name. Returns nil when dispatch is unavailable or errors.
func fetchBGPSummaryPeers(r *http.Request, dispatch CommandDispatcher) map[string]bgpSummaryPeer {
	if dispatch == nil {
		return nil
	}
	username := GetUsernameFromRequest(r)
	rendered, err := dispatch.JSON(r.Context(), plugin.CallerIdentity{Username: username, RemoteAddr: r.RemoteAddr}, "show bgp")
	defer rendered.TransportComplete()
	output := rendered.Output
	if err != nil || output == "" {
		return nil
	}
	var record struct {
		Peers []struct {
			Peer     string `json:"peer"`
			Name     string `json:"name"`
			State    string `json:"state"`
			Uptime   string `json:"uptime"`
			UpdatesR uint64 `json:"updates-received"`
			UpdatesS uint64 `json:"updates-sent"`
			KAR      uint64 `json:"keepalives-received"`
			KAS      uint64 `json:"keepalives-sent"`
		} `json:"peers"`
	}
	if json.Unmarshal([]byte(output), &record) != nil {
		return nil
	}
	m := make(map[string]bgpSummaryPeer, len(record.Peers))
	for _, p := range record.Peers {
		key := p.Peer
		if key == "" {
			key = p.Name
		}
		m[key] = bgpSummaryPeer{
			State:  p.State,
			Uptime: p.Uptime,
			MsgIn:  textbuf.StringUint(p.UpdatesR + p.KAR),
			MsgOut: textbuf.StringUint(p.UpdatesS + p.KAS),
		}
	}
	return m
}

// buildBGPSummaryTableData constructs a summary table from the config tree's
// peer listing, enriched with live operational data when available.
func buildBGPSummaryTableData(viewTree *config.Tree, live map[string]bgpSummaryPeer) WorkbenchTableData {
	columns := []WorkbenchTableColumn{
		{Key: colName, Label: labelPeer, Sortable: true},
		{Key: "remote-ip", Label: labelRemoteIP, Sortable: true},
		{Key: colRemoteAS, Label: labelRemoteAS, Sortable: true},
		{Key: colState, Label: labelState, Sortable: true},
		{Key: "uptime", Label: labelUptime},
		{Key: "messages-in", Label: "Msg In"},
		{Key: "messages-out", Label: "Msg Out"},
	}

	peers := collectPeers(viewTree)
	rows := make([]WorkbenchTableRow, 0, len(peers))
	for _, pe := range peers {
		state := peerStateConfigured
		uptime := "--"
		msgIn := "--"
		msgOut := "--"

		if pe.Disabled {
			state = peerStateDisabled
		}

		if op, ok := live[pe.Name]; ok {
			state = op.State
			uptime = op.Uptime
			msgIn = op.MsgIn
			msgOut = op.MsgOut
		}

		flags, flagClass := peerFlagFromState(pe, state)

		rows = append(rows, WorkbenchTableRow{
			Key:       pe.Name,
			URL:       pe.EditURL,
			Flags:     flags,
			FlagClass: flagClass,
			Cells: []string{
				pe.Name,
				valueOrDash(pe.RemoteIP),
				valueOrDash(pe.RemoteAS),
				state,
				uptime,
				msgIn,
				msgOut,
			},
		})
	}

	return WorkbenchTableData{
		Title:        "BGP Summary",
		Columns:      columns,
		Rows:         rows,
		EmptyMessage: "No BGP peers configured.",
		EmptyHint:    "Add peers to see the BGP summary.",
	}
}

// handleBGPSummaryPage renders the BGP summary table within the workbench.
func handleBGPSummaryPage(renderer *Renderer, r *http.Request, viewTree *config.Tree, dispatch CommandDispatcher) template.HTML {
	live := fetchBGPSummaryPeers(r, dispatch)
	tableData := buildBGPSummaryTableData(viewTree, live)
	return renderer.renderComponent("workbench_table", workbenchTable(tableData))
}

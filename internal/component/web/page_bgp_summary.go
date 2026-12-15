// Design: docs/architecture/web-workbench-pages.md -- BGP Summary page
// Design: docs/architecture/api/commands.md -- the show bgp | summary record this page reads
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

// bgpSummaryPeer holds per-peer operational data from "show bgp peer". State is
// the lower-case session FSM name.
type bgpSummaryPeer struct {
	State  string
	Uptime string
	MsgIn  string
	MsgOut string
}

// fetchBGPSummaryPeers dispatches "show bgp peer", which answers the peer rows
// as a list, and returns a map keyed by each row's configured `name`. Returns
// nil when dispatch is unavailable or errors.
func fetchBGPSummaryPeers(r *http.Request, dispatch CommandDispatcher) map[string]bgpSummaryPeer {
	if dispatch == nil {
		return nil
	}
	username := GetUsernameFromRequest(r)
	rendered, err := dispatch.JSON(r.Context(), plugin.CallerIdentity{Username: username, RemoteAddr: r.RemoteAddr}, "show bgp peer")
	defer rendered.TransportComplete()
	output := rendered.Output
	if err != nil || output == "" {
		return nil
	}
	// A figure the row does not carry decodes to nil, so the table shows it as
	// unknown rather than as a zero the producer never sent: a configured peer
	// with no session carries no uptime and no message counts.
	var rows []struct {
		Name     string  `json:"name"`
		State    string  `json:"state"`
		Uptime   *string `json:"uptime"`
		UpdatesR *uint64 `json:"updates-received"`
		UpdatesS *uint64 `json:"updates-sent"`
		KAR      *uint64 `json:"keepalives-received"`
		KAS      *uint64 `json:"keepalives-sent"`
	}
	if json.Unmarshal([]byte(output), &rows) != nil {
		return nil
	}
	m := make(map[string]bgpSummaryPeer, len(rows))
	for _, p := range rows {
		m[p.Name] = bgpSummaryPeer{
			State:  p.State,
			Uptime: summaryText(p.Uptime),
			MsgIn:  summaryMessageTotal(p.UpdatesR, p.KAR),
			MsgOut: summaryMessageTotal(p.UpdatesS, p.KAS),
		}
	}
	return m
}

// summaryUnknown is the cell of a figure the summary table has no value for:
// a peer with no live row, or a figure its live row does not carry.
const summaryUnknown = "--"

// summaryText is a text figure of a live row, or summaryUnknown when the row
// does not carry it.
func summaryText(value *string) string {
	if value == nil {
		return summaryUnknown
	}
	return *value
}

// summaryMessageTotal is the UPDATE and KEEPALIVE count of one direction. It
// is unknown when the row lacks either count: a sum over a missing count
// would present a partial total as the whole.
func summaryMessageTotal(updates, keepalives *uint64) string {
	if updates == nil {
		return summaryUnknown
	}
	if keepalives == nil {
		return summaryUnknown
	}
	return textbuf.StringUint(*updates + *keepalives)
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
		uptime := summaryUnknown
		msgIn := summaryUnknown
		msgOut := summaryUnknown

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

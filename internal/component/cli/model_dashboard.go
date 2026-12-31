// Design: docs/architecture/api/commands.md — dashboard session lifecycle.
// Overview: model.go — editor model and update loop.
// Related: model_dashboard_sort.go — sort column enum and sort logic.
// Related: model_dashboard_render.go — dashboard rendering.

package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// dashboardPollInterval is how often the dashboard refreshes data.
//
// One second is what an operator watching a session expects: uptime counts up
// the way a clock does. At two seconds it advanced in visible jumps, because
// nothing between polls is interpolated.
//
// The rate column does not depend on this value. updateRates divides by the
// MEASURED time between two snapshots, and holds the previous rate when that
// measure is under half a second.
//
// A shorter interval therefore changes how often a rate is recomputed. It
// never changes what the rate reports.
const dashboardPollInterval = 1 * time.Second

// DashboardFactory creates a dashboard polling function.
// The returned function calls commandExecutor("show bgp") and returns the JSON:
// the dashboard reads the speaker figures beside the peer rows, which only
// bare `show bgp` answers.
// Type alias of contract.DashboardFactory so ssh, web, and hub use the same type.
type DashboardFactory = contract.DashboardFactory

// ViewKeyDashboard is the registry/factory key for the bgp-monitor dashboard
// live view. Consumers inject a DashboardFactory under this key via SetViewFactory.
const ViewKeyDashboard = "dashboard"

// dashboardTickMsg triggers a dashboard data poll.
type dashboardTickMsg struct{}

// dashboardDataMsg carries the result of a poll.
type dashboardDataMsg struct {
	data string
	err  error
}

func (dashboardTickMsg) isViewMsg() {}
func (dashboardDataMsg) isViewMsg() {}

// dashboardPeer holds per-peer data parsed from the summary RPC response.
type dashboardPeer struct {
	Address string
	// RemoteAS is an asn.Number, not a uint32, because the daemon writes it in
	// the notation bgp/as-notation selected. Under asdot it is the string
	// "1.10", which a uint32 field fails to decode, and the failure takes the
	// whole peer list with it. The Number keeps that spelling, so the
	// dashboard shows what the daemon rendered rather than deriving a
	// notation of its own.
	RemoteAS           asn.Number
	State              string
	StateReason        string
	NextRetry          time.Time
	Uptime             string
	UpdatesReceived    uint32
	UpdatesSent        uint32
	KeepalivesReceived uint32
	KeepalivesSent     uint32
	EORReceived        uint32
	EORSent            uint32
}

// dashboardSnapshot holds the parsed summary RPC response.
type dashboardSnapshot struct {
	RouterID         string
	LocalAS          asn.Number
	Uptime           string
	PeersConfigured  int
	PeersEstablished int
	Peers            []dashboardPeer
}

// parseDashboardSnapshot parses the JSON output of bare "show bgp" via
// commandExecutor: the whole BGP data, {"router-id": ..., "peers": [...]},
// the speaker figures and every configured peer's row as siblings.
func parseDashboardSnapshot(data string) (*dashboardSnapshot, error) {
	var raw struct {
		RouterID         string     `json:"router-id"`
		LocalAS          asn.Number `json:"local-as"`
		Uptime           string     `json:"uptime"`
		PeersConfigured  int        `json:"peers-configured"`
		PeersEstablished int        `json:"peers-established"`
		Peers            []struct {
			Address            string     `json:"address"`
			RemoteAS           asn.Number `json:"remote-as"`
			State              string     `json:"state"`
			StateReason        string     `json:"state-reason"`
			NextRetry          time.Time  `json:"next-retry"`
			Uptime             string     `json:"uptime"`
			UpdatesReceived    uint32     `json:"updates-received"`
			UpdatesSent        uint32     `json:"updates-sent"`
			KeepalivesReceived uint32     `json:"keepalives-received"`
			KeepalivesSent     uint32     `json:"keepalives-sent"`
			EORReceived        uint32     `json:"eor-received"`
			EORSent            uint32     `json:"eor-sent"`
		} `json:"peers"`
	}

	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, fmt.Errorf("parse summary: %w", err)
	}

	snap := &dashboardSnapshot{
		RouterID:         raw.RouterID,
		LocalAS:          raw.LocalAS,
		Uptime:           raw.Uptime,
		PeersConfigured:  raw.PeersConfigured,
		PeersEstablished: raw.PeersEstablished,
		Peers:            make([]dashboardPeer, len(raw.Peers)),
	}
	for i, p := range raw.Peers {
		snap.Peers[i] = dashboardPeer{
			Address:            p.Address,
			RemoteAS:           p.RemoteAS,
			State:              p.State,
			StateReason:        p.StateReason,
			NextRetry:          p.NextRetry,
			Uptime:             p.Uptime,
			UpdatesReceived:    p.UpdatesReceived,
			UpdatesSent:        p.UpdatesSent,
			KeepalivesReceived: p.KeepalivesReceived,
			KeepalivesSent:     p.KeepalivesSent,
			EORReceived:        p.EORReceived,
			EORSent:            p.EORSent,
		}
	}

	return snap, nil
}

// peerRateEntry tracks per-peer counter and timestamp for rate computation.
//
// The rate is held as the NUMBER measured, and the table formats it where it
// prints it. It used to be held as the formatted string alone, which left the
// Rate column sortable only by a stand-in. The sort ordered it by
// updates-received, so two peers with one counter and two rates came out in an
// order the column contradicted.
type peerRateEntry struct {
	counter   uint32
	timestamp time.Time
	// value is updates per second over the last measured interval, and
	// measured says whether one has been taken yet. A peer seen once, and a
	// peer whose counter went backwards, have no rate rather than a rate of
	// zero. The table prints "--" for both, and the sort orders them after
	// every peer that has one.
	value    float64
	measured bool
}

// dashboardState holds the dashboard's mutable state.
type dashboardState struct {
	snapshot     *dashboardSnapshot
	sortColumn   dashboardSortColumn
	sortAsc      bool
	selectedAddr string // peer address for selection persistence
	selectedIdx  int
	lastPollTime time.Time
	pollError    string
	detailAddr   string         // non-empty when in detail view
	detailData   map[string]any // extended peer detail from RPC
	showHelp     bool           // help overlay visible
	poller       func() (string, error)
	rates        map[string]*peerRateEntry
}

// updateRates computes per-peer update rates from counter diffs between polls.
func (ds *dashboardState) updateRates(snap *dashboardSnapshot, now time.Time) {
	if ds.rates == nil {
		ds.rates = make(map[string]*peerRateEntry)
	}

	// Build set of current peers for cleanup.
	currentPeers := make(map[string]bool, len(snap.Peers))
	for i := range snap.Peers {
		addr := snap.Peers[i].Address
		currentPeers[addr] = true
		counter := snap.Peers[i].UpdatesReceived

		prev, exists := ds.rates[addr]
		if !exists {
			// First time seeing this peer.
			ds.rates[addr] = &peerRateEntry{
				counter:   counter,
				timestamp: now,
			}
			continue
		}

		elapsed := now.Sub(prev.timestamp).Seconds()
		if elapsed < 0.5 {
			// Too short interval, keep previous rate, update counter.
			prev.counter = counter
			continue
		}

		if counter < prev.counter {
			// Counter decreased (peer restart). Reset baseline.
			prev.counter = counter
			prev.timestamp = now
			prev.value = 0
			prev.measured = false
			continue
		}

		diff := counter - prev.counter
		prev.counter = counter
		prev.timestamp = now
		prev.value = float64(diff) / elapsed
		prev.measured = true
	}

	// Remove entries for peers that disappeared.
	for addr := range ds.rates {
		if !currentPeers[addr] {
			delete(ds.rates, addr)
		}
	}
}

// peerRate returns the formatted rate string for a peer, or "--" if unknown.
func (ds *dashboardState) peerRate(addr string) string {
	value, measured := ds.rateValue(addr)
	if !measured {
		return "--"
	}
	return fmt.Sprintf("%.1f/s", value)
}

// rateValue answers the update rate measured for a peer, and whether one has
// been measured. It is what the Rate column sorts on, so the order the column
// shows is the order of the numbers it prints.
func (ds *dashboardState) rateValue(addr string) (float64, bool) {
	entry, known := ds.rates[addr]
	if !known || !entry.measured {
		return 0, false
	}
	return entry.value, true
}

// resolveSelectedIndex finds the index of the selected peer in the given slice.
// If the selected peer is not found, returns 0.
func (ds *dashboardState) resolveSelectedIndex(peers []dashboardPeer) int {
	for i, p := range peers {
		if p.Address == ds.selectedAddr {
			return i
		}
	}
	return 0
}

// sortedPeers returns the peer rows in the order the table shows them, which is
// the only order the selection index means anything in.
func (ds *dashboardState) sortedPeers() []dashboardPeer {
	if ds.snapshot == nil {
		return nil
	}
	return sortDashboardPeers(ds.snapshot.Peers, ds.sortColumn, ds.sortAsc, ds.rateValue)
}

// followSelection keeps the highlight on the peer it was on after the table has
// been re-ordered or refreshed.
//
// The index is a position in the sorted table. A new sort column, a reversed
// direction, and a peer that came or went each move the peer but not the index.
// An index left alone puts the highlight on a different peer until the next poll
// resolves it again. An Enter inside that second opens a session the operator
// never pointed at.
func (ds *dashboardState) followSelection() {
	peers := ds.sortedPeers()
	if len(peers) == 0 {
		return
	}
	ds.selectedIdx = ds.resolveSelectedIndex(peers)
	ds.selectedAddr = peers[ds.selectedIdx].Address
}

// moveSelection moves the highlight by delta rows of the sorted table. It
// records the peer it landed on, so the next poll finds it again wherever the
// refreshed data puts it.
func (ds *dashboardState) moveSelection(delta int) {
	peers := ds.sortedPeers()
	if len(peers) == 0 {
		return
	}
	ds.selectedIdx = min(max(ds.selectedIdx+delta, 0), len(peers)-1)
	ds.selectedAddr = peers[ds.selectedIdx].Address
}

// dashboardFactory returns the injected DashboardFactory, or nil when none is
// registered or the stored value is the wrong type (fail-closed).
func (m *Model) dashboardFactory() DashboardFactory {
	raw, present := m.ViewFactory(ViewKeyDashboard)
	if !present {
		return nil
	}
	f, ok := raw.(DashboardFactory)
	if !ok {
		return nil
	}
	return f
}

// activeDashboard returns the active dashboard state, or nil when the active
// view is not the dashboard.
func (m *Model) activeDashboard() *dashboardState {
	if v, ok := m.activeView.(*dashboardView); ok {
		return v.st
	}
	return nil
}

// isDashboardCommand reports whether input is the bare `monitor bgp`, the one
// line that opens the dashboard. Any word after it (a pipe operation such as
// `| limit peer <sel>`, the default selector's word, a retired filter
// spelling) narrows or refuses the BGP event stream, which the dashboard
// cannot show, so such a line falls through to the stream route that judges
// it and applies its limits.
func isDashboardCommand(input string) bool {
	words := strings.Fields(input)
	return len(words) == 2 && words[0] == "monitor" && words[1] == "bgp"
}

// startDashboard enters dashboard mode.
func (m *Model) startDashboard() tea.Cmd {
	factory := m.dashboardFactory()
	if factory == nil {
		m.statusMessage = "dashboard not available (no daemon connection)"
		return nil
	}

	poller, err := factory()
	if err != nil {
		m.setError(err)
		return nil
	}

	m.activeView = &dashboardView{st: &dashboardState{
		sortAsc: true,
		poller:  poller,
		rates:   make(map[string]*peerRateEntry),
	}}

	// Do initial poll immediately.
	return m.dashboardPollCmd()
}

// stopDashboard exits dashboard mode.
func (m *Model) stopDashboard() {
	if m.activeView != nil {
		m.activeView.release()
		m.activeView.closeAccounting()
	}
	m.activeView = nil
	m.statusMessage = "dashboard stopped"
}

// dashboardPollCmd returns a tea.Cmd that polls for data.
func (m *Model) dashboardPollCmd() tea.Cmd {
	ds := m.activeDashboard()
	if ds == nil || ds.poller == nil {
		return nil
	}
	poller := ds.poller
	return func() tea.Msg {
		data, err := poller()
		return dashboardDataMsg{data: data, err: err}
	}
}

// dashboardScheduleTick returns a tea.Cmd that schedules the next poll.
func (m Model) dashboardScheduleTick() tea.Cmd {
	return m.tick(dashboardPollInterval, dashboardTickMsg{})
}

// handleDashboardData processes a poll result.
func (m Model) handleDashboardData(msg dashboardDataMsg) (tea.Model, tea.Cmd) {
	if m.activeDashboard() == nil {
		return m, nil
	}

	now := time.Now()
	m.activeDashboard().lastPollTime = now

	if msg.err != nil {
		m.activeDashboard().pollError = msg.err.Error()
		return m, m.dashboardScheduleTick()
	}

	m.activeDashboard().pollError = ""
	snap, err := parseDashboardSnapshot(msg.data)
	if err != nil {
		var tb textbuf.Buffer
		m.activeDashboard().pollError = tb.Str("parse error: ").Err(err).String()
		return m, m.dashboardScheduleTick()
	}

	m.activeDashboard().updateRates(snap, now)
	m.activeDashboard().snapshot = snap

	// Update selected index after data refresh.
	if snap != nil && len(snap.Peers) > 0 {
		m.activeDashboard().followSelection()

		// If in detail view and peer disappeared, return to table.
		// Otherwise refresh detail data.
		if m.activeDashboard().detailAddr != "" {
			found := false
			for _, p := range snap.Peers {
				if p.Address == m.activeDashboard().detailAddr {
					found = true
					break
				}
			}
			if found {
				m.fetchPeerDetail(m.activeDashboard().detailAddr)
			} else {
				m.activeDashboard().detailAddr = ""
				m.activeDashboard().detailData = nil
				m.statusMessage = "peer disconnected"
			}
		}
	}

	return m, m.dashboardScheduleTick()
}

// handleDashboardKey handles keyboard input in dashboard mode.
// Returns true if the key was handled.
func (m *Model) handleDashboardKey(keyStr string) bool {
	if m.activeDashboard() == nil {
		return false
	}

	ds := m.activeDashboard()

	// Help overlay: ? toggles, any other key dismisses.
	if ds.showHelp {
		ds.showHelp = false
		return true
	}

	// Detail view: Esc or Backspace returns to table.
	if ds.detailAddr != "" {
		switch keyStr {
		case keyEsc, "backspace":
			ds.detailAddr = ""
			ds.detailData = nil
		case "q", "ctrl+c":
			m.stopDashboard()
		case "?":
			ds.showHelp = true
		}
		return true // Absorb all keys in detail view.
	}

	// Peer table view.
	switch keyStr {
	case "q", "ctrl+c", "esc":
		m.stopDashboard()
	case "?":
		ds.showHelp = true
	case "s":
		ds.sortColumn = ds.sortColumn.next()
		ds.followSelection()
	case "S":
		ds.sortAsc = !ds.sortAsc
		ds.followSelection()
	case "j", "down":
		ds.moveSelection(1)
	case "k", "up":
		ds.moveSelection(-1)
	case keyEnter:
		peers := ds.sortedPeers()
		if ds.selectedIdx < len(peers) {
			ds.detailAddr = peers[ds.selectedIdx].Address
			ds.detailData = nil
			m.fetchPeerDetail(ds.detailAddr)
		}
	}

	return true // Absorb all keys in dashboard mode.
}

// fetchPeerDetail fetches extended peer info via commandExecutor.
// Results are stored in ds.detailData for rendering.
func (m *Model) fetchPeerDetail(addr string) {
	if m.commandExecutor == nil || m.activeDashboard() == nil {
		return
	}
	var tb textbuf.Buffer
	data, err := m.commandExecutor(tb.Str("show bgp peer | limit ip ").Str(addr).String())
	if data.TransportComplete != nil {
		defer data.TransportComplete()
	}
	if err != nil {
		m.activeDashboard().pollError = err.Error()
		return
	}
	detail, err := parsePeerDetail(data.Text, addr)
	if err != nil {
		m.activeDashboard().pollError = err.Error()
		return
	}
	m.activeDashboard().detailData = detail
}

// parsePeerDetail extracts the detail map for a specific peer from the RPC response.
// `show bgp peer` answers the peer rows themselves, a list:
// [{"address": "<ip>", "name": "<name>", ...}], each row the peer's full tree.
// It refuses an answer that is not a list of peer rows, and one that holds no
// row for addr, so the caller never reads either as a peer with no detail.
func parsePeerDetail(data, addr string) (map[string]any, error) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		return nil, fmt.Errorf("peer %s detail: the answer of show bgp peer is not a list of peer rows: %w", addr, err)
	}
	for _, row := range rows {
		if rowAddr, ok := row["address"].(string); ok && rowAddr == addr {
			return row, nil
		}
	}
	return nil, fmt.Errorf("peer %s detail: show bgp peer has no row for this peer, "+
		"it may have been removed from the configuration; press Esc to return to the peer table", addr)
}

// renderDashboard renders the full dashboard screen.
func (m Model) renderDashboard() string {
	ds := m.activeDashboard()
	if ds == nil {
		return ""
	}

	var sb textbuf.Buffer
	width := m.altContentWidth()

	// Help overlay replaces everything.
	if ds.showHelp {
		return renderDashboardHelp()
	}

	// Header (2 lines).
	sb.Str(renderDashboardHeader(ds.snapshot, width)).Byte('\n')

	// Peer table or detail view.
	if ds.detailAddr == "" {
		peers := ds.sortedPeers()
		tableHeight := max(1, m.height-3) // header(1) + footer(1) + separator(1)
		sb.Str(renderDashboardPeerTable(peers, ds, ds.sortColumn, ds.sortAsc, width, tableHeight))
	} else {
		sb.Str(renderDashboardDetail(ds))
	}

	sb.Byte('\n')

	// Footer (1 line).
	lastUpdate := ""
	if !ds.lastPollTime.IsZero() {
		ago := time.Since(ds.lastPollTime).Truncate(time.Second)
		var tb3 textbuf.Buffer
		lastUpdate = tb3.Str(ago.String()).Str(" ago").String()
	}
	sb.Str(renderDashboardFooter(lastUpdate, width))

	return sb.String()
}

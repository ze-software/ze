package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"
)

// VALIDATES: AC-12 -- dashboard parses summary JSON into header + peer data.
// PREVENTS: malformed JSON silently accepted or fields dropped.
func TestDashboardParseSnapshot(t *testing.T) {
	input := `{
  "router-id": "1.2.3.4",
  "local-as": 65000,
  "uptime": "1h30m0s",
  "peers-configured": 2,
  "peers-established": 1,
  "peers": [
    {
      "address": "10.0.0.1",
      "remote-as": 65001,
      "state": "established",
      "uptime": "1h0m0s",
      "updates-received": 100,
      "updates-sent": 50,
      "keepalives-received": 200,
      "keepalives-sent": 200,
      "eor-received": 1,
      "eor-sent": 1
    },
    {
      "address": "10.0.0.2",
      "remote-as": 65002,
      "state": "active",
      "peer-state": "passive",
      "uptime": "0s",
      "updates-received": 0,
      "updates-sent": 0,
      "keepalives-received": 0,
      "keepalives-sent": 0,
      "eor-received": 0,
      "eor-sent": 0
    }
  ]
}`
	snap, err := parseDashboardSnapshot(input)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if snap.RouterID != "1.2.3.4" {
		t.Errorf("router-id: got %q, want %q", snap.RouterID, "1.2.3.4")
	}
	if snap.LocalAS.Value() != 65000 {
		t.Errorf("local-as: got %d, want 65000", snap.LocalAS.Value())
	}
	if snap.Uptime != "1h30m0s" {
		t.Errorf("uptime: got %q, want %q", snap.Uptime, "1h30m0s")
	}
	if snap.PeersConfigured != 2 {
		t.Errorf("peers-configured: got %d, want 2", snap.PeersConfigured)
	}
	if snap.PeersEstablished != 1 {
		t.Errorf("peers-established: got %d, want 1", snap.PeersEstablished)
	}
	if len(snap.Peers) != 2 {
		t.Fatalf("peers: got %d, want 2", len(snap.Peers))
	}

	p := snap.Peers[0]
	if p.Address != "10.0.0.1" {
		t.Errorf("peer[0].address: got %q", p.Address)
	}
	if p.RemoteAS.Value() != 65001 {
		t.Errorf("peer[0].remote-as: got %d", p.RemoteAS.Value())
	}
	if p.State != "established" {
		t.Errorf("peer[0].state: got %q", p.State)
	}
	if p.UpdatesReceived != 100 {
		t.Errorf("peer[0].updates-received: got %d", p.UpdatesReceived)
	}
	if p.UpdatesSent != 50 {
		t.Errorf("peer[0].updates-sent: got %d", p.UpdatesSent)
	}
}

// VALIDATES: AC-13 -- rate column displays updates/sec from counter diffs.
// PREVENTS: rate computation using wrong formula or wrong time base.
func TestDashboardRateComputation(t *testing.T) {
	ds := &dashboardState{}

	// First poll: rate should be "--" (no previous data).
	now := time.Now()
	snap1 := &dashboardSnapshot{
		Peers: []dashboardPeer{
			{Address: "10.0.0.1", UpdatesReceived: 100},
			{Address: "10.0.0.2", UpdatesReceived: 200},
		},
	}
	ds.updateRates(snap1, now)

	r1 := ds.peerRate("10.0.0.1")
	if r1 != "--" {
		t.Errorf("first poll rate: got %q, want %q", r1, "--")
	}

	// Second poll: 10 updates in 2 seconds = 5.0/s.
	later := now.Add(2 * time.Second)
	snap2 := &dashboardSnapshot{
		Peers: []dashboardPeer{
			{Address: "10.0.0.1", UpdatesReceived: 110},
			{Address: "10.0.0.2", UpdatesReceived: 220},
		},
	}
	ds.updateRates(snap2, later)

	r2 := ds.peerRate("10.0.0.1")
	if r2 != "5.0/s" {
		t.Errorf("second poll rate: got %q, want %q", r2, "5.0/s")
	}
	r3 := ds.peerRate("10.0.0.2")
	if r3 != "10.0/s" {
		t.Errorf("second poll rate for peer2: got %q, want %q", r3, "10.0/s")
	}
}

// VALIDATES: AC-15 -- counter decrease shows "--", baseline reset.
// PREVENTS: negative rate displayed on peer restart.
func TestDashboardRateCounterDecrease(t *testing.T) {
	ds := &dashboardState{}

	now := time.Now()
	snap1 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 500}},
	}
	ds.updateRates(snap1, now)

	// Second poll: normal increase.
	later := now.Add(2 * time.Second)
	snap2 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 510}},
	}
	ds.updateRates(snap2, later)

	r1 := ds.peerRate("10.0.0.1")
	if r1 != "5.0/s" {
		t.Errorf("normal rate: got %q, want %q", r1, "5.0/s")
	}

	// Third poll: counter decreased (peer restarted).
	evenLater := later.Add(2 * time.Second)
	snap3 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 5}},
	}
	ds.updateRates(snap3, evenLater)

	r2 := ds.peerRate("10.0.0.1")
	if r2 != "--" {
		t.Errorf("counter decrease rate: got %q, want %q", r2, "--")
	}

	// Fourth poll: counter increasing again from new baseline.
	muchLater := evenLater.Add(2 * time.Second)
	snap4 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 15}},
	}
	ds.updateRates(snap4, muchLater)

	r3 := ds.peerRate("10.0.0.1")
	if r3 != "5.0/s" {
		t.Errorf("post-reset rate: got %q, want %q", r3, "5.0/s")
	}
}

// VALIDATES: Rate computation -- short interval skips computation.
// PREVENTS: artificial rate spikes from sub-second jitter.
func TestDashboardRateShortInterval(t *testing.T) {
	ds := &dashboardState{}

	now := time.Now()
	snap1 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 100}},
	}
	ds.updateRates(snap1, now)

	// Second poll with normal interval.
	later := now.Add(2 * time.Second)
	snap2 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 110}},
	}
	ds.updateRates(snap2, later)

	r1 := ds.peerRate("10.0.0.1")
	if r1 != "5.0/s" {
		t.Errorf("normal rate: got %q, want %q", r1, "5.0/s")
	}

	// Third poll with very short interval (< 0.5s): should keep previous rate.
	shortLater := later.Add(200 * time.Millisecond)
	snap3 := &dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 112}},
	}
	ds.updateRates(snap3, shortLater)

	r2 := ds.peerRate("10.0.0.1")
	if r2 != "5.0/s" {
		t.Errorf("short interval rate: got %q, want %q (should keep previous)", r2, "5.0/s")
	}
}

// VALIDATES: AC-4, AC-5 -- sort column cycles and direction reverses.
// PREVENTS: wrong sort order or column cycle sequence.
func TestDashboardSortPeers(t *testing.T) {
	peers := []dashboardPeer{
		{Address: "10.0.0.3", RemoteAS: asn.Of(65003), State: "established", UpdatesReceived: 50},
		{Address: "10.0.0.1", RemoteAS: asn.Of(65001), State: "active", UpdatesReceived: 200},
		{Address: "10.0.0.2", RemoteAS: asn.Of(65002), State: "established", UpdatesReceived: 100},
	}

	// Sort by address ascending.
	sorted := sortDashboardPeers(peers, sortColumnAddress, true, noRates)
	if sorted[0].Address != "10.0.0.1" || sorted[1].Address != "10.0.0.2" || sorted[2].Address != "10.0.0.3" {
		t.Errorf("sort by address asc: got %s, %s, %s", sorted[0].Address, sorted[1].Address, sorted[2].Address)
	}

	// Sort by address descending.
	sorted = sortDashboardPeers(peers, sortColumnAddress, false, noRates)
	if sorted[0].Address != "10.0.0.3" {
		t.Errorf("sort by address desc: first got %s, want 10.0.0.3", sorted[0].Address)
	}

	// Sort by ASN ascending.
	sorted = sortDashboardPeers(peers, sortColumnASN, true, noRates)
	if sorted[0].RemoteAS.Value() != 65001 {
		t.Errorf("sort by ASN asc: first got %d, want 65001", sorted[0].RemoteAS.Value())
	}

	// Sort by updates-received descending.
	sorted = sortDashboardPeers(peers, sortColumnRx, false, noRates)
	if sorted[0].UpdatesReceived != 200 {
		t.Errorf("sort by Rx desc: first got %d, want 200", sorted[0].UpdatesReceived)
	}

	// Test column cycling.
	col := sortColumnAddress
	for _, expected := range []dashboardSortColumn{
		sortColumnASN, sortColumnState, sortColumnReason, sortColumnUptime,
		sortColumnRx, sortColumnTx, sortColumnRate, sortColumnAddress,
	} {
		col = col.next()
		if col != expected {
			t.Errorf("cycle: got %d, want %d", col, expected)
		}
	}
}

// VALIDATES: AC-11 -- selection preserved by peer address across re-sort.
// PREVENTS: selection jumping to wrong peer after data refresh.
func TestDashboardSelectionPersistence(t *testing.T) {
	ds := &dashboardState{
		selectedAddr: "10.0.0.2",
	}
	peers := []dashboardPeer{
		{Address: "10.0.0.3"},
		{Address: "10.0.0.1"},
		{Address: "10.0.0.2"},
	}

	idx := ds.resolveSelectedIndex(peers)
	if idx != 2 {
		t.Errorf("selection index: got %d, want 2 (10.0.0.2 is at index 2)", idx)
	}

	// After re-sort, peer order changes.
	resorted := []dashboardPeer{
		{Address: "10.0.0.1"},
		{Address: "10.0.0.2"},
		{Address: "10.0.0.3"},
	}
	idx2 := ds.resolveSelectedIndex(resorted)
	if idx2 != 1 {
		t.Errorf("after resort index: got %d, want 1", idx2)
	}

	// If selected peer disappears, clamp to 0.
	gone := []dashboardPeer{
		{Address: "10.0.0.1"},
		{Address: "10.0.0.3"},
	}
	idx3 := ds.resolveSelectedIndex(gone)
	if idx3 != 0 {
		t.Errorf("peer gone index: got %d, want 0", idx3)
	}
}

// VALIDATES: AC-12 -- header shows AS, router-id, uptime, peers established/total.
// PREVENTS: header missing required fields.
func TestDashboardRenderHeader(t *testing.T) {
	snap := &dashboardSnapshot{
		RouterID:         "1.2.3.4",
		LocalAS:          asn.Of(65000),
		Uptime:           "2h30m0s",
		PeersConfigured:  3,
		PeersEstablished: 2,
	}

	header := renderDashboardHeader(snap, 120)
	for _, want := range []string{"65000", "1.2.3.4", "2h30m0s", "2/3"} {
		if !strings.Contains(header, want) {
			t.Errorf("header missing %q in: %s", want, header)
		}
	}

	// The header states BGP facts only. It used to carry the CLI's own poll
	// status on a second line, which read as a statement about the sessions.
	if strings.Contains(header, "connected") {
		t.Errorf("header states the poll status, which is not a BGP fact: %s", header)
	}
	if lines := strings.Count(header, "\n"); lines != 0 {
		t.Errorf("header is %d lines, want 1: %q", lines+1, header)
	}

	// Nil snapshot.
	nilHeader := renderDashboardHeader(nil, 120)
	if !strings.Contains(nilHeader, "waiting for data") {
		t.Errorf("nil snapshot header: got %q", nilHeader)
	}
}

// VALIDATES: AC-1 -- peer table displays all columns with correct data.
// PREVENTS: columns missing or showing wrong data.
func TestDashboardRenderPeerTable(t *testing.T) {
	peers := []dashboardPeer{
		{Address: "10.0.0.1", RemoteAS: asn.Of(65001), State: "established", Uptime: "1h0m0s", UpdatesReceived: 100, UpdatesSent: 50},
		{Address: "10.0.0.2", RemoteAS: asn.Of(65002), State: "active", Uptime: "0s", UpdatesReceived: 0, UpdatesSent: 0},
	}
	ds := &dashboardState{
		selectedAddr: "10.0.0.1",
		rates:        map[string]*peerRateEntry{"10.0.0.1": {value: 5.0, measured: true}, "10.0.0.2": {}},
	}

	table := renderDashboardPeerTable(peers, ds, sortColumnAddress, true, 120, 0)
	for _, want := range []string{"10.0.0.1", "65001", "Established", "1h0m0s", "100", "50", "5.0/s"} {
		if !strings.Contains(table, want) {
			t.Errorf("table missing %q", want)
		}
	}
	// Sort indicator should be present on Peer column.
	if !strings.Contains(table, "Peer") {
		t.Errorf("table missing Peer header")
	}
}

// TestDashboardUnknownStateReason renders reasons the dashboard has no code for.
//
// VALIDATES: filter-data-wait, address-wait, and a reason no Ze version has, are
// shown as written.
// PREVENTS: a new reason emptying the column or failing the dashboard.
//
// MUTATION: rename the state-reason key that parseDashboardSnapshot reads, and
// no reason is shown.
func TestDashboardUnknownStateReason(t *testing.T) {
	for _, reason := range []string{"filter-data-wait", "address-wait", "reason-of-tomorrow"} {
		snapshot, err := parseDashboardSnapshot(`{"peers":[{"address":"192.0.2.1","remote-as":65001,` +
			`"state":"idle","peer-state":"idle-hold","uptime":"0s","state-reason":"` + reason + `"}]}`)
		if err != nil {
			t.Fatalf("%s: parse: %v", reason, err)
		}
		table := renderDashboardPeerTable(snapshot.Peers, &dashboardState{snapshot: snapshot}, sortColumnAddress, true, 120, 0)
		if !strings.Contains(zzAnsiRe.ReplaceAllString(table, ""), reason) {
			t.Errorf("the table does not show %s: %q", reason, table)
		}
	}
}

// VALIDATES: the dashboard renders the session FSM and the stable reason from
// show bgp, with a countdown for a future retry.
// PREVENTS: displaying lifecycle strings, raw reason text, or expired retries.
func TestDashboardRendersFSMStateAndReason(t *testing.T) {
	const input = `{"peers":[
		{"address":"192.0.2.1","remote-as":65001,"state":"idle","peer-state":"connecting","uptime":"0s",
		 "state-reason":"connect-refused","reason-detail":"dial tcp: connection refused",
		 "next-retry":"2026-12-03T12:30:12Z"},
		{"address":"192.0.2.2","remote-as":65001,"state":"idle","peer-state":"connecting","uptime":"0s",
		 "state-reason":"connect-timeout","next-retry":"2026-12-03T12:29:59Z"},
		{"address":"192.0.2.3","remote-as":65001,"state":"idle","peer-state":"idle-hold","uptime":"0s",
		 "state-reason":"operator-shutdown","reason-detail":"private maintenance note"},
		{"address":"192.0.2.4","remote-as":65001,"state":"established","peer-state":"established",
		 "state-reason":"none","uptime":"1h0m0s"},
		{"address":"192.0.2.5","remote-as":65001,"state":"idle","peer-state":"connecting","uptime":"0s",
		 "state-reason":"notification-received","next-retry":"2026-12-03T12:31:00Z"},
		{"address":"192.0.2.6","remote-as":65001,"state":"opensent","peer-state":"connecting","uptime":"0s",
		 "state-reason":"bfd-wait"},
		{"address":"192.0.2.7","remote-as":65001,"state":"openconfirm","peer-state":"connecting","uptime":"0s",
		 "state-reason":"bfd-wait"}
	]}`
	snapshot, err := parseDashboardSnapshot(input)
	if err != nil {
		t.Fatalf("parse show bgp: %v", err)
	}
	ds := &dashboardState{
		snapshot:     snapshot,
		lastPollTime: time.Date(2026, time.December, 3, 12, 30, 0, 0, time.UTC),
	}
	const width = 120
	table := renderDashboardPeerTable(snapshot.Peers, ds, sortColumnAddress, true, width, 0)
	lines := strings.Split(zzAnsiRe.ReplaceAllString(table, ""), "\n")

	want := []struct {
		state  string
		reason string
		uptime string
	}{
		{"Idle", "connect-refused (retry 12s)", "0s"},
		{"Idle", "connect-timeout", "0s"},
		{"Idle", "operator-shutdown", "0s"},
		{"Established", "none", "1h0m0s"},
		{"Idle", "notification-received (retry 60s)", "0s"},
		{"OpenSent", "bfd-wait", "0s"},
		{"OpenConfirm", "bfd-wait", "0s"},
	}
	if len(lines) != len(want)+1 {
		t.Fatalf("table has %d lines, want a header and %d rows: %q", len(lines), len(want), table)
	}
	for _, line := range lines {
		if len(line) > width {
			t.Errorf("table line is %d columns wide, want at most %d: %q", len(line), width, line)
		}
	}
	stateStart := strings.Index(lines[0], "State")
	if stateStart < 0 {
		t.Fatalf("State column missing: %q", lines[0])
	}
	reasonStart := strings.Index(lines[0], "Reason")
	if reasonStart <= stateStart {
		t.Fatalf("Reason column missing or preceding State: %q", lines[0])
	}
	uptimeStart := strings.Index(lines[0], "Uptime")
	if uptimeStart <= reasonStart {
		t.Fatalf("Uptime column missing or preceding Reason: %q", lines[0])
	}
	for i, peer := range want {
		row := lines[i+1]
		if len(row) <= uptimeStart {
			t.Fatalf("row %d ends before its Uptime cell: %q", i+1, row)
		}
		if got := strings.TrimSpace(row[stateStart:reasonStart]); got != peer.state {
			t.Errorf("row %d State = %q, want %q", i+1, got, peer.state)
		}
		if got := strings.TrimSpace(row[reasonStart:uptimeStart]); got != peer.reason {
			t.Errorf("row %d Reason = %q, want %q", i+1, got, peer.reason)
		}
		if !strings.HasPrefix(row[uptimeStart:], peer.uptime+" ") {
			t.Errorf("row %d Uptime is misaligned: %q", i+1, row)
		}
	}
}

// VALIDATES: the Reason column keeps the complete countdown on an 80-column
// terminal, accounting for the margin in the full-screen view.
func TestDashboardReasonFitsNarrowTerminal(t *testing.T) {
	const contentWidth = 79
	snapshot, err := parseDashboardSnapshot(`{"peers":[{
		"address":"192.0.2.1","remote-as":65001,"state":"idle","peer-state":"connecting",
		"state-reason":"notification-received","next-retry":"2026-12-03T12:31:00Z"
	}]}`)
	if err != nil {
		t.Fatalf("parse show bgp: %v", err)
	}
	poll := time.Date(2026, time.December, 3, 12, 30, 0, 0, time.UTC)
	ds := &dashboardState{snapshot: snapshot, lastPollTime: poll}
	table := renderDashboardPeerTable(snapshot.Peers, ds, sortColumnAddress, true, contentWidth, 0)
	plain := zzAnsiRe.ReplaceAllString(table, "")
	for _, want := range []string{"Reason", "notification-received (retry 60s)"} {
		if !strings.Contains(plain, want) {
			t.Errorf("narrow table is missing %q: %q", want, plain)
		}
	}
	for line := range strings.SplitSeq(plain, "\n") {
		if len(line) > contentWidth {
			t.Errorf("narrow table line is %d columns wide, want at most %d: %q",
				len(line), contentWidth, line)
		}
	}
}

// VALIDATES: AC-14 -- zero peers shows empty table with message.
// PREVENTS: crash or blank screen on zero peers.
func TestDashboardRenderZeroPeers(t *testing.T) {
	ds := &dashboardState{rates: map[string]*peerRateEntry{}}
	table := renderDashboardPeerTable(nil, ds, sortColumnAddress, true, 120, 0)
	if !strings.Contains(table, "no peers configured") {
		t.Errorf("zero peers: got %q", table)
	}
}

// VALIDATES: AC-17 -- columns dropped at narrow terminal widths.
// PREVENTS: table overflowing narrow terminal.
func TestDashboardRenderNarrowTerminal(t *testing.T) {
	// Full width: all 8 columns visible.
	fullCols := visibleColumns(120)
	if len(fullCols) != 8 {
		t.Errorf("full width: got %d columns, want 8", len(fullCols))
	}

	// Narrow: should drop some columns.
	narrowCols := visibleColumns(50)
	if len(narrowCols) >= 7 {
		t.Errorf("narrow (50 cols): got %d columns, want fewer than 7", len(narrowCols))
	}

	// Very narrow: should keep at minimum Peer.
	tinyCols := visibleColumns(20)
	if len(tinyCols) < 1 {
		t.Fatalf("tiny width: got 0 columns")
	}
	if tinyCols[0].col.String() != "Peer" {
		t.Errorf("tiny width: first column is %q, want Peer", tinyCols[0].col.String())
	}

	// Verify Peer is always kept in narrow columns.
	hasPeer := false
	for _, c := range narrowCols {
		if c.col == sortColumnAddress {
			hasPeer = true
		}
	}
	if !hasPeer {
		t.Error("narrow columns dropped Peer")
	}

	// Footer renders without panic at narrow width.
	footer := renderDashboardFooter("2s ago", 40)
	if footer == "" {
		t.Error("footer empty at narrow width")
	}

	// Counter formatting.
	if got := formatCounter(1234567); got != "1,234,567" {
		t.Errorf("formatCounter(1234567): got %q, want %q", got, "1,234,567")
	}
	if got := formatCounter(42); got != "42" {
		t.Errorf("formatCounter(42): got %q, want %q", got, "42")
	}
}

// VALIDATES: AC-4,AC-5,AC-6,AC-7,AC-8,AC-9,AC-10 -- key handling in dashboard.
// PREVENTS: keys not working or wrong navigation behavior.
func TestDashboardKeyHandling(t *testing.T) {
	snap := &dashboardSnapshot{
		Peers: []dashboardPeer{
			{Address: "10.0.0.1"},
			{Address: "10.0.0.2"},
			{Address: "10.0.0.3"},
		},
	}
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.activeView = &dashboardView{st: &dashboardState{
		snapshot: snap,
		sortAsc:  true,
		rates:    map[string]*peerRateEntry{},
	}}

	// j moves selection down.
	m.handleDashboardKey("j")
	if m.activeDashboard().selectedIdx != 1 {
		t.Errorf("j: selectedIdx got %d, want 1", m.activeDashboard().selectedIdx)
	}

	// k moves selection up.
	m.handleDashboardKey("k")
	if m.activeDashboard().selectedIdx != 0 {
		t.Errorf("k: selectedIdx got %d, want 0", m.activeDashboard().selectedIdx)
	}

	// k at top stays at 0.
	m.handleDashboardKey("k")
	if m.activeDashboard().selectedIdx != 0 {
		t.Errorf("k at top: selectedIdx got %d, want 0", m.activeDashboard().selectedIdx)
	}

	// s cycles sort column.
	if m.activeDashboard().sortColumn != sortColumnAddress {
		t.Fatalf("initial sort column: got %d, want %d", m.activeDashboard().sortColumn, sortColumnAddress)
	}
	m.handleDashboardKey("s")
	if m.activeDashboard().sortColumn != sortColumnASN {
		t.Errorf("s: sort column got %d, want %d", m.activeDashboard().sortColumn, sortColumnASN)
	}

	// S reverses sort direction.
	m.handleDashboardKey("S")
	if m.activeDashboard().sortAsc {
		t.Error("S: sort should be descending")
	}

	// Enter enters detail view.
	m.handleDashboardKey("enter")
	if m.activeDashboard().detailAddr == "" {
		t.Error("enter: should be in detail view")
	}

	// Esc in detail view returns to table.
	m.handleDashboardKey("esc")
	if m.activeDashboard().detailAddr != "" {
		t.Errorf("esc in detail: detailAddr should be empty, got %q", m.activeDashboard().detailAddr)
	}

	// Esc in table view exits dashboard.
	m.handleDashboardKey("esc")
	if m.activeDashboard() != nil {
		t.Error("esc in table: dashboard should be nil")
	}
}

// VALIDATES: AC-16 -- poll failure shows error, preserves last good data.
// PREVENTS: dashboard crash or blank screen on poll error.
func TestDashboardPollFailure(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.activeView = &dashboardView{st: &dashboardState{
		sortAsc: true,
		rates:   map[string]*peerRateEntry{},
		snapshot: &dashboardSnapshot{
			RouterID:         "1.2.3.4",
			LocalAS:          asn.Of(65000),
			PeersConfigured:  1,
			PeersEstablished: 1,
			Peers: []dashboardPeer{
				{Address: "10.0.0.1", State: "established"},
			},
		},
	}}

	// Simulate poll failure.
	result, _ := m.handleDashboardData(dashboardDataMsg{err: fmt.Errorf("connection refused")})
	m, _ = result.(Model) //nolint:errcheck // test assertion follows

	if m.activeDashboard().pollError == "" {
		t.Error("poll error should be set")
	}
	if !strings.Contains(m.activeDashboard().pollError, "connection refused") {
		t.Errorf("poll error: got %q", m.activeDashboard().pollError)
	}
	// Last good data should be preserved.
	if m.activeDashboard().snapshot == nil {
		t.Error("snapshot should be preserved after poll failure")
	}
	if m.activeDashboard().snapshot.RouterID != "1.2.3.4" {
		t.Errorf("preserved snapshot router-id: got %q", m.activeDashboard().snapshot.RouterID)
	}
}

// VALIDATES: AC-8 -- detail view auto-refreshes on poll tick.
// PREVENTS: stale detail view data.
func TestDashboardDetailAutoRefresh(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.activeView = &dashboardView{st: &dashboardState{
		sortAsc:    true,
		rates:      map[string]*peerRateEntry{},
		detailAddr: "10.0.0.1",
		snapshot: &dashboardSnapshot{
			Peers: []dashboardPeer{
				{Address: "10.0.0.1", State: "established", UpdatesReceived: 100},
			},
		},
	}}

	// Simulate poll with updated data while in detail view.
	newData := `{"router-id":"1.2.3.4","local-as":65000,"uptime":"1h","peers-configured":1,"peers-established":1,"peers":[{"address":"10.0.0.1","remote-as":65001,"state":"established","uptime":"1h","updates-received":200,"updates-sent":0,"keepalives-received":0,"keepalives-sent":0,"eor-received":0,"eor-sent":0}]}`
	result, _ := m.handleDashboardData(dashboardDataMsg{data: newData})
	m, _ = result.(Model) //nolint:errcheck // test assertion follows

	// Should still be in detail view.
	if m.activeDashboard().detailAddr != "10.0.0.1" {
		t.Errorf("should still be in detail view, got detailAddr=%q", m.activeDashboard().detailAddr)
	}
	// Data should be updated.
	if m.activeDashboard().snapshot.Peers[0].UpdatesReceived != 200 {
		t.Errorf("updates-received: got %d, want 200", m.activeDashboard().snapshot.Peers[0].UpdatesReceived)
	}
}

// VALIDATES: Detail view -- peer disappears while viewing.
// PREVENTS: stuck detail view for disconnected peer.
func TestDashboardDetailPeerDisappears(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.activeView = &dashboardView{st: &dashboardState{
		sortAsc:    true,
		rates:      map[string]*peerRateEntry{},
		detailAddr: "10.0.0.1",
		snapshot: &dashboardSnapshot{
			Peers: []dashboardPeer{
				{Address: "10.0.0.1", State: "established"},
			},
		},
	}}

	// Poll returns data without the peer we're viewing.
	newData := `{"router-id":"1.2.3.4","local-as":65000,"uptime":"1h","peers-configured":1,"peers-established":1,"peers":[{"address":"10.0.0.2","remote-as":65002,"state":"established","uptime":"1h","updates-received":0,"updates-sent":0,"keepalives-received":0,"keepalives-sent":0,"eor-received":0,"eor-sent":0}]}`
	result, _ := m.handleDashboardData(dashboardDataMsg{data: newData})
	m, _ = result.(Model) //nolint:errcheck // test assertion follows

	// Should return to table view.
	if m.activeDashboard().detailAddr != "" {
		t.Errorf("should return to table, got detailAddr=%q", m.activeDashboard().detailAddr)
	}
	if m.statusMessage != "peer disconnected" {
		t.Errorf("status: got %q, want %q", m.statusMessage, "peer disconnected")
	}
}

// TestDashboardParsesFlatPayload verifies the CLI dashboard reads the payload
// handleBgpSummary answers, where the aggregates and the peer rows are
// siblings at the top level.
//
// VALIDATES: AC-4 -- every header field and every peer row still arrives.
// PREVENTS: the dashboard rendering an empty header and no peers. A key the
// parser looks for in the wrong place unmarshals to a zero value, so the
// failure is a blank screen rather than an error.
func TestDashboardParsesFlatPayload(t *testing.T) {
	input := `{"router-id":"1.2.3.4","local-as":65000,"uptime":"1h30m0s",` +
		`"peers-configured":2,"peers-established":1,"peers":[` +
		`{"address":"10.0.0.1","remote-as":65001,"state":"established","uptime":"1h0m0s",` +
		`"updates-received":100,"updates-sent":50,"keepalives-received":200,` +
		`"keepalives-sent":200,"eor-received":1,"eor-sent":1}]}`

	snap, err := parseDashboardSnapshot(input)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if snap.RouterID != "1.2.3.4" {
		t.Errorf("router-id: got %q, want %q", snap.RouterID, "1.2.3.4")
	}
	if snap.LocalAS.Value() != 65000 {
		t.Errorf("local-as: got %d, want 65000", snap.LocalAS.Value())
	}
	if snap.Uptime != "1h30m0s" {
		t.Errorf("uptime: got %q, want %q", snap.Uptime, "1h30m0s")
	}
	if snap.PeersConfigured != 2 {
		t.Errorf("peers-configured: got %d, want 2", snap.PeersConfigured)
	}
	if snap.PeersEstablished != 1 {
		t.Errorf("peers-established: got %d, want 1", snap.PeersEstablished)
	}
	if len(snap.Peers) != 1 {
		t.Fatalf("peers: got %d rows, want 1", len(snap.Peers))
	}
	if snap.Peers[0].Address != "10.0.0.1" {
		t.Errorf("peer address: got %q, want %q", snap.Peers[0].Address, "10.0.0.1")
	}
	if snap.Peers[0].UpdatesReceived != 100 {
		t.Errorf("updates-received: got %d, want 100", snap.Peers[0].UpdatesReceived)
	}

	// The envelope is gone, so a payload still carrying it reads as empty.
	// This is what a missed consumer would have looked like in production.
	stale, err := parseDashboardSnapshot(`{"summary":` + input + `}`)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if stale.RouterID != "" || len(stale.Peers) != 0 {
		t.Errorf("an enveloped payload parsed as %+v, want an empty snapshot", stale)
	}
}

// TestDashboardViewAnswersItsFaultRatherThanRenderingIt verifies a poll failure
// reaches the Model through the view interface instead of the BGP header.
//
// VALIDATES: dashboardView.problem answers the last poll fault, and the header
// stays free of it. The Model renders every view's fault in one error zone
// (docs/architecture/cli/error-surface.md).
//
// PREVENTS: a view growing its own error line. The header used to hold one,
// and in its healthy state it read `connected` directly under `peers 3/3`,
// where it looked like a claim about the BGP sessions. An operator who learns
// where one command puts its faults MUST find every other command's faults in
// the same place.
func TestDashboardViewAnswersItsFaultRatherThanRenderingIt(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	view := &dashboardView{st: &dashboardState{pollError: "connection lost"}}
	m.activeView = view

	if got := view.problem(&m); got != "connection lost" {
		t.Errorf("problem: got %q, want %q", got, "connection lost")
	}

	snap := &dashboardSnapshot{RouterID: "1.2.3.4", LocalAS: asn.Of(65000), Uptime: "1m0s"}
	if header := renderDashboardHeader(snap, 120); strings.Contains(header, "connection lost") {
		t.Errorf("the header carries the fault, which belongs to the error zone: %q", header)
	}
}

// TestDashboardPollIntervalCountsLikeAClock verifies the dashboard refreshes
// once a second.
//
// VALIDATES: dashboardPollInterval is one second, so uptime counts up the way
// a clock does. Nothing between polls is interpolated, so the poll rate IS the
// rate the numbers move at.
//
// PREVENTS: uptime advancing in visible jumps. At two seconds an operator
// watching a session saw it step 30s, 32s, 34s, which reads as a stalled
// display rather than as a slow refresh.
func TestDashboardPollIntervalCountsLikeAClock(t *testing.T) {
	if dashboardPollInterval != time.Second {
		t.Errorf("poll interval: got %v, want %v", dashboardPollInterval, time.Second)
	}
}

// TestDashboardRatesUseMeasuredElapsedTime verifies the rate column is derived
// from the gap between two snapshots, not from dashboardPollInterval.
//
// VALIDATES: updateRates divides by the timestamps it is given. A poll that
// arrives late, early, or at a changed interval reports the true rate.
//
// PREVENTS: the rate column becoming wrong when the poll interval changes.
// A rate computed as diff/dashboardPollInterval would have doubled every
// reported rate the moment the interval moved from two seconds to one.
func TestDashboardRatesUseMeasuredElapsedTime(t *testing.T) {
	ds := &dashboardState{}
	now := time.Now()

	ds.updateRates(&dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 100}},
	}, now)

	// Ten updates over four seconds is 2.5/s, whatever the poll interval is.
	ds.updateRates(&dashboardSnapshot{
		Peers: []dashboardPeer{{Address: "10.0.0.1", UpdatesReceived: 110}},
	}, now.Add(4*time.Second))

	if got := ds.peerRate("10.0.0.1"); got != "2.5/s" {
		t.Errorf("rate over a measured 4s gap: got %q, want %q", got, "2.5/s")
	}
}

// TestDashboardParsePeerDetailAndRenderExtended verifies parsePeerDetail reads
// the list of peer rows `show bgp peer | limit ip <addr>` answers, and
// renderDashboardDetail displays its `timers` and `name` fields.
//
// VALIDATES: Stage 3 AC-1/AC-2/AC-K1 TUI dashboard detail decoding and rendering.
// PREVENTS: peer name or timer fields silently disappearing after the peer
// rows became the answer itself and the configured name moved to `name`.
func TestDashboardParsePeerDetailAndRenderExtended(t *testing.T) {
	raw := `[
			{"address": "10.0.0.9", "name": "other-peer"},
			{
				"address": "10.0.0.10",
				"name": "edge-10",
				"group": "transit",
				"router-id": "192.0.2.10",
				"local-as": 65000,
				"timers": {
					"receive-hold-time": 90,
					"send-hold-time": 120,
					"connect-retry": 30
				},
				"connect": true,
				"accept": false,
				"local-ip": "192.0.2.1"
			}
		]`

	got, err := parsePeerDetail(raw, "10.0.0.10")
	if err != nil {
		t.Fatalf("parsePeerDetail refused the matching peer row: %v", err)
	}
	if got == nil {
		t.Fatal("parsePeerDetail returned nil for matching peer row")
	}
	if got["name"] != "edge-10" {
		t.Fatalf("name = %v, want edge-10", got["name"])
	}
	overview, err := parsePeerDetail(`{"peers":[{"address":"10.0.0.10","name":"edge-10"}]}`, "10.0.0.10")
	if err == nil {
		t.Fatal("parsePeerDetail accepted the retired overview record as the peer rows")
	}
	if overview != nil {
		t.Fatal("parsePeerDetail read the retired overview record as the peer rows")
	}
	missing, err := parsePeerDetail(raw, "10.0.0.99")
	if err == nil {
		t.Fatal("parsePeerDetail accepted an answer with no row for the address")
	}
	if missing != nil {
		t.Fatal("parsePeerDetail returned non-nil for non-matching address")
	}
	malformed, err := parsePeerDetail("{not-json", "10.0.0.10")
	if err == nil {
		t.Fatal("parsePeerDetail accepted malformed JSON")
	}
	if malformed != nil {
		t.Fatal("parsePeerDetail returned non-nil for malformed JSON")
	}

	ds := &dashboardState{
		detailAddr: "10.0.0.10",
		detailData: got,
		snapshot: &dashboardSnapshot{
			Peers: []dashboardPeer{{Address: "10.0.0.10", RemoteAS: asn.Of(65010), State: "established"}},
		},
	}
	rendered := renderDashboardDetail(ds)
	for _, want := range []string{
		"Recv Hold Time", "90s",
		"Send Hold Time", "120s",
		"Connect Retry", "30s",
		"Name", "edge-10",
		"Group", "transit",
		"Local IP", "192.0.2.1",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("renderDashboardDetail missing %q in:\n%s", want, rendered)
		}
	}
}

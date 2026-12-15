// Design: docs/architecture/web-interface.md -- Looking Glass, the peers table
// Related: peers.templ -- peersContent, peersTableBody, peersStreamError
// Related: view.go -- peerRow, peersColumns

package lg

import (
	"strconv"
	"strings"
	"testing"
)

// TestPeersTableReceivedColumn pins the peers table's Received column: the
// routes each peer holds at Ze before import policy, beside the accepted count
// after it.
//
// VALIDATES: AC-7 of spec-cli-command-rationalization-show-bgp-peer — the
// header holds Received right before Accepted; a row carrying routes-received
// 10 shows 10 in that cell; a row with no routes-received (a peer with no
// session) shows the cell empty, never 0; the stream-error row spans every
// column, the Received one included.
// PREVENTS: the column dropped again, a row's cells shifted under the wrong
// heading, and a count the engine did not send shown as a zero.
// Red before AC-7: peersColumns held no Received entry and peersTableBody no
// received cell.
func TestPeersTableReceivedColumn(t *testing.T) {
	header := hoverTestRender(t, peersContent(peersView{}))
	hoverTestHolds(t, header, "<th>Drops</th><th>Received</th><th>Accepted</th><th>Sent</th>")

	body := hoverTestRender(t, peersTableBody([]peerRow{
		{Address: "192.0.2.1", State: "established", RoutesReceived: "10", RoutesAccepted: "8", RoutesSent: "3"},
		{Address: "192.0.2.2", State: "idle", RoutesAccepted: "8", RoutesSent: "3"},
	}))
	rows := strings.Split(body, "</tr>")
	if len(rows) < 2 {
		t.Fatalf("want two rendered rows:\n%s", body)
	}
	const drops = `<td class="connections-dropped"></td>`
	hoverTestHolds(t, rows[0], drops+"<td>10</td><td>8</td><td>3</td>")
	hoverTestHolds(t, rows[1], drops+"<td></td><td>8</td><td>3</td>")
	if strings.Contains(rows[1], drops+"<td>0</td>") {
		t.Errorf("a row with no routes-received shows 0 in the Received cell:\n%s", rows[1])
	}

	cells := strings.Count(rows[0], "<td")
	if cells != len(peersColumns) {
		t.Errorf("a row holds %d cells under %d headings", cells, len(peersColumns))
	}
	streamError := hoverTestRender(t, peersStreamError("BGP engine unavailable"))
	hoverTestHolds(t, streamError, `colspan="`+strconv.Itoa(len(peersColumns))+`"`)
}

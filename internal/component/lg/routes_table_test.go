// Design: docs/architecture/api/birdwatcher-compat.md -- routes/table and routes/count
// Related: ribfake_test.go -- the bgp-rib answers these tests are fed

package lg

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
)

// refusingDispatch answers every command with the error envelope a plugin
// returns for a command it refuses.
func refusingDispatch() CommandDispatcher {
	return func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"error":"unknown keyword: x"}`)), nil
	}
}

// TestAPIRoutesTableAnswersTheBestPaths drives routes/table through a dispatcher
// that answers as bgp-rib does.
//
// VALIDATES: the table holds the best path, learnt from its best peer, primary,
// with age_available false because best-path rows carry age: null.
// PREVENTS: an empty best table over a full Loc-RIB.
func TestAPIRoutesTableAnswersTheBestPaths(t *testing.T) {
	base, client := startPagServer(t, mockDispatch())
	env := getRoutes(t, client, base+"/api/looking-glass/routes/table/ipv4%2Funicast")

	routes, _ := env["routes"].([]any)
	if len(routes) != 1 {
		t.Fatalf("routes = %v, want the one best path", env["routes"])
	}
	route, _ := routes[0].(map[string]any)
	if got := getStr(route, "network"); got != "10.0.0.0/24" {
		t.Errorf("network = %q, want 10.0.0.0/24", got)
	}
	if got := getStr(route, "gateway"); got != "10.0.0.1" {
		t.Errorf("gateway = %q, want 10.0.0.1", got)
	}
	if got := getStr(route, "learnt_from"); got != "10.0.0.1" {
		t.Errorf("learnt_from = %q, want the best peer 10.0.0.1", got)
	}
	if route["primary"] != true {
		t.Errorf("primary = %v; a row of the best table is the best path", route["primary"])
	}
	if route["age_available"] != false {
		t.Errorf("age_available = %v; best-path rows carry age: null", route["age_available"])
	}
}

// TestAPIRoutesTableRefusesAnEngineError proves an engine refusal is not
// rendered as an empty table.
//
// VALIDATES: an error envelope answers 502 naming the command.
// PREVENTS: a refused command reading as "this family holds no route".
func TestAPIRoutesTableRefusesAnEngineError(t *testing.T) {
	base, client := startPagServer(t, refusingDispatch())
	resp := doGet(t, client, base+"/api/looking-glass/routes/table/ipv4%2Funicast")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
}

// TestAPIRoutesCountAnswersTheStoredCount drives routes/count through a
// dispatcher that refuses what bgp-rib refuses.
//
// The fake answers 100 for `| received | count` and 50 for
// `| advertised | count`, refusing any `| limit` after a view or terminal.
//
// VALIDATES: the received count the plugin answers reaches the client.
// PREVENTS: a count of 0 over a peer whose routes are stored, and a count that
// adds the routes Ze sent the peer.
func TestAPIRoutesCountAnswersTheStoredCount(t *testing.T) {
	base, client := startPagServer(t, mockDispatch())
	env := getRoutes(t, client, base+"/api/looking-glass/routes/count/protocol/peer1")

	if got := getNum(env, "routes"); got != 100 {
		t.Fatalf("routes = %v, want the plugin's count 100", env["routes"])
	}
}

// TestAPIRoutesCountRefusesAnEngineError proves an engine refusal is not
// rendered as a count of 0.
//
// VALIDATES: an error envelope answers 502 naming the command.
// PREVENTS: a refused command reading as "this peer holds no route".
func TestAPIRoutesCountRefusesAnEngineError(t *testing.T) {
	base, client := startPagServer(t, refusingDispatch())
	resp := doGet(t, client, base+"/api/looking-glass/routes/count/protocol/peer1")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
}

// TestUIPeerPageReadsTheHistogram proves the peer page asks for the histogram in
// a spelling bgp-rib accepts.
//
// A peer selector typed after a view or terminal is refused (fakeRIBAfterView,
// fakeRIBAfterTerminal). The page never shows the plugin's refusal text: a
// refused command reaches it as engineRefusal's text inside the error banner,
// the only markup that writes class="error-banner" (errorBanner). So the test
// refuses the banner and requires the histogram row fakeHistogramAnswer
// carries, in the markup of peerRoutesContent's prefix-length table.
//
// VALIDATES: the histogram the plugin answers reaches the page.
// PREVENTS: an empty histogram and an error banner over a populated peer.
func TestUIPeerPageReadsTheHistogram(t *testing.T) {
	base, client := startPagServer(t, mockDispatch())
	resp := doGet(t, client, base+"/lg/peer/10.0.0.1")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	body := string(raw)
	if strings.Contains(body, `class="error-banner"`) {
		t.Fatalf("the peer page shows an engine refusal:\n%s", body)
	}
	if !strings.Contains(body, "<tr><td>ipv4/unicast</td><td>/24</td><td>100</td></tr>") {
		t.Fatalf("the peer page shows no histogram row for ipv4/unicast /24:\n%s", body)
	}
	if !strings.Contains(body, "10.0.0.0/24") {
		t.Fatalf("the peer page lists no route:\n%s", body)
	}
}

// TestPeerPageReadsHistogramRows proves the peer page and flattenHistogram read
// the unified ribrows.Histogram rows (`family`, `prefix-length` int or null,
// `prefixes`) cleanly, including families whose NLRI has no prefix length.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-19 / C-12 — numeric prefix lengths
// render as `/<n>` sorted ascending within each family, and `prefix-length: null`
// renders an empty length cell with no leading `/` and no error banner.
// PREVENTS: reading retired `prefix-count` / `count` / `"unknown"` histogram
// keys or rendering `<td>/</td>` for non-prefix families such as EVPN.
func TestPeerPageReadsHistogramRows(t *testing.T) {
	const multiHist = `{"histogram":[` +
		`{"family":"ipv6/unicast","prefix-length":48,"prefixes":12},` +
		`{"family":"ipv4/unicast","prefix-length":24,"prefixes":100},` +
		`{"family":"l2vpn/evpn","prefix-length":null,"prefixes":3},` +
		`{"family":"ipv4/unicast","prefix-length":0,"prefixes":1}` +
		`]}`

	// Verify flattenHistogram sorting and formatting directly.
	got := flattenHistogram(parseJSON(multiHist))
	want := []histogramRow{
		{Family: "ipv4/unicast", Length: "0", Count: "1"},
		{Family: "ipv4/unicast", Length: "24", Count: "100"},
		{Family: "ipv6/unicast", Length: "48", Count: "12"},
		{Family: "l2vpn/evpn", Length: "", Count: "3"},
	}
	if len(got) != len(want) {
		t.Fatalf("flattenHistogram returned %d rows (%+v), want %d (%+v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Verify the peer page renders every row cleanly, with empty cell for null prefix-length.
	inner := mockDispatch()
	dispatch := func(ctx context.Context, caller plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
		if cmd == "show rib | limit protocol bgp | limit peer 10.0.0.1 | received | histogram" {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(multiHist)), nil
		}
		return inner(ctx, caller, cmd)
	}

	base, client := startPagServer(t, dispatch)
	resp := doGet(t, client, base+"/lg/peer/10.0.0.1")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	body := string(raw)
	if strings.Contains(body, `class="error-banner"`) {
		t.Fatalf("the peer page shows an engine refusal:\n%s", body)
	}
	for _, snippet := range []string{
		"<tr><td>ipv4/unicast</td><td>/0</td><td>1</td></tr>",
		"<tr><td>ipv4/unicast</td><td>/24</td><td>100</td></tr>",
		"<tr><td>ipv6/unicast</td><td>/48</td><td>12</td></tr>",
		"<tr><td>l2vpn/evpn</td><td></td><td>3</td></tr>",
	} {
		if !strings.Contains(body, snippet) {
			t.Errorf("peer page missing histogram row %q:\n%s", snippet, body)
		}
	}
	if strings.Contains(body, "<td>/</td>") {
		t.Errorf("peer page rendered a bare slash for prefix-length: null:\n%s", body)
	}
}

package web

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// buildTestBGPTree creates a config tree with BGP peers and groups for testing.
func buildTestBGPTree() *config.Tree {
	tree := config.NewTree()
	bgp := config.NewTree()
	tree.SetContainer("bgp", bgp)

	// Router ID
	bgp.Set("router-id", "10.0.0.1")

	// Session defaults
	sess := config.NewTree()
	bgp.SetContainer("session", sess)
	asn := config.NewTree()
	sess.SetContainer("asn", asn)
	asn.Set("local", "65000")

	// Standalone peer: peer-a
	peerA := config.NewTree()
	connA := config.NewTree()
	remoteA := config.NewTree()
	remoteA.Set("ip", "192.168.1.1")
	connA.SetContainer("remote", remoteA)
	peerA.SetContainer("connection", connA)
	sessA := config.NewTree()
	asnA := config.NewTree()
	asnA.Set("local", "65000")
	asnA.Set("remote", "65001")
	sessA.SetContainer("asn", asnA)
	// Add a family
	famTree := config.NewTree()
	famTree.Set("mode", "enable")
	sessA.AddListEntry("family", "ipv4/unicast", famTree)
	peerA.SetContainer("session", sessA)
	bgp.AddListEntry("peer", "peer-a", peerA)

	// Standalone peer: peer-b
	peerB := config.NewTree()
	connB := config.NewTree()
	remoteB := config.NewTree()
	remoteB.Set("ip", "192.168.1.2")
	connB.SetContainer("remote", remoteB)
	peerB.SetContainer("connection", connB)
	sessB := config.NewTree()
	asnB := config.NewTree()
	asnB.Set("local", "65000")
	asnB.Set("remote", "65002")
	sessB.SetContainer("asn", asnB)
	peerB.SetContainer("session", sessB)
	bgp.AddListEntry("peer", "peer-b", peerB)

	// Group: transit with one peer
	group := config.NewTree()
	groupSess := config.NewTree()
	groupASN := config.NewTree()
	groupASN.Set("remote", "65100")
	groupSess.SetContainer("asn", groupASN)
	famG := config.NewTree()
	famG.Set("mode", "enable")
	groupSess.AddListEntry("family", "ipv6/unicast", famG)
	group.SetContainer("session", groupSess)

	groupPeer := config.NewTree()
	connGP := config.NewTree()
	remoteGP := config.NewTree()
	remoteGP.Set("ip", "10.0.0.1")
	connGP.SetContainer("remote", remoteGP)
	groupPeer.SetContainer("connection", connGP)
	gpSess := config.NewTree()
	gpASN := config.NewTree()
	gpASN.Set("local", "65000")
	gpASN.Set("remote", "65100")
	gpSess.SetContainer("asn", gpASN)
	groupPeer.SetContainer("session", gpSess)
	group.AddListEntry("peer", "transit-peer", groupPeer)

	bgp.AddListEntry("group", "transit", group)

	return tree
}

// --- Peers page tests ---

func TestBGPPeersPageRendersTable(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)

	require.Len(t, peers, 3, "should find 2 standalone + 1 grouped peer")

	data := buildBGPPeersTableData(peers, "", nil)
	assert.Equal(t, "BGP Peers", data.Title)
	assert.Len(t, data.Rows, 3)
	assert.Equal(t, "Add Peer", data.AddLabel)

	// Verify columns
	assert.Len(t, data.Columns, 7)
	assert.Equal(t, "Name", data.Columns[0].Label)
	assert.Equal(t, "Remote IP", data.Columns[1].Label)
	assert.Equal(t, "Remote AS", data.Columns[2].Label)
	assert.Equal(t, "Local AS", data.Columns[3].Label)
	assert.Equal(t, "Group", data.Columns[4].Label)
	assert.Equal(t, "State", data.Columns[5].Label)
	assert.Equal(t, "Families", data.Columns[6].Label)
}

func TestBGPPeersEmptyState(t *testing.T) {
	tree := config.NewTree()
	peers := collectPeers(tree)
	data := buildBGPPeersTableData(peers, "", nil)

	assert.Empty(t, data.Rows)
	assert.Equal(t, "No BGP peers configured.", data.EmptyMessage)
	assert.NotEmpty(t, data.AddURL)
	assert.Equal(t, "/show/bgp/peer/", data.AddURL)
}

func TestBGPPeersEmptyStateNilTree(t *testing.T) {
	peers := collectPeers(nil)
	data := buildBGPPeersTableData(peers, "", nil)
	assert.Empty(t, data.Rows)
	assert.Equal(t, "No BGP peers configured.", data.EmptyMessage)
}

func TestBGPPeersStateColorCoding(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)
	data := buildBGPPeersTableData(peers, "", nil)

	// All configured peers should have green flag (v1: no operational state).
	for _, row := range data.Rows {
		assert.Equal(t, flagClassGreen, row.FlagClass,
			"configured peer %q should have green flag", row.Key)
		assert.Equal(t, "C", row.Flags)
	}
}

func TestBGPPeersDisabledFlag(t *testing.T) {
	pe := peerEntry{Name: "test", Disabled: true}
	flags, class := peerFlagFromState(pe, "established")
	assert.Equal(t, "D", flags)
	assert.Equal(t, flagClassGrey, class)
}

// VALIDATES: each native FSM state gives the same flag on the peers and summary pages.
// PREVENTS: lower-case states falling through to the unknown flag.
func TestBGPPeersNativeFSMFlags(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)
	for _, tc := range []struct {
		state string
		flag  string
		tone  string
	}{
		{"established", "E", flagClassGreen},
		{"idle", "I", flagClassRed},
		{"connect", "A", flagClassRed},
		{"active", "A", flagClassRed},
		{"opensent", "A", flagClassRed},
		{"openconfirm", "A", flagClassRed},
	} {
		t.Run(tc.state, func(t *testing.T) {
			live := map[string]bgpSummaryPeer{"peer-a": {State: tc.state}}
			tables := []WorkbenchTableData{
				buildBGPPeersTableData(peers, "", live),
				buildBGPSummaryTableData(tree, live),
			}
			for _, table := range tables {
				found := false
				for _, row := range table.Rows {
					if row.Key == "peer-a" {
						found = true
						assert.Equal(t, tc.flag, row.Flags, table.Title)
						assert.Equal(t, tc.tone, row.FlagClass, table.Title)
					}
				}
				assert.True(t, found, "%s did not render peer-a", table.Title)
			}
		})
	}
}

func TestBGPPeersFilterByGroup(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)

	data := buildBGPPeersTableData(peers, "transit", nil)
	require.Len(t, data.Rows, 1)
	assert.Equal(t, "transit-peer", data.Rows[0].Key)
	assert.Contains(t, data.EmptyMessage, "") // not empty since we have rows
	assert.Equal(t, "/show/bgp/group/transit/peer/", data.AddURL)
}

func TestBGPPeersFilterByGroupEmpty(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)

	data := buildBGPPeersTableData(peers, "nonexistent", nil)
	assert.Empty(t, data.Rows)
	assert.Contains(t, data.EmptyMessage, "nonexistent")
	assert.Equal(t, "/show/bgp/group/nonexistent/peer/", data.AddURL)
}

func TestBGPPeersRowActions(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)
	data := buildBGPPeersTableData(peers, "", nil)

	require.NotEmpty(t, data.Rows)
	// First peer (peer-a) has IP, so should have Edit + Detail + Teardown actions.
	row := data.Rows[0]
	require.Len(t, row.Actions, 3)
	assert.Equal(t, "Edit", row.Actions[0].Label)
	assert.Equal(t, "Detail", row.Actions[1].Label)
	require.NotNil(t, row.Actions[1].Tool, "Detail runs a related tool")
	assert.Equal(t, "peer-detail", row.Actions[1].Tool.ToolID)
	assert.Equal(t, "bgp/peer/peer-a", row.Actions[1].Tool.ContextPath)
	assert.Equal(t, "Teardown", row.Actions[2].Label)
	assert.Equal(t, "danger", row.Actions[2].Class)
	require.NotNil(t, row.Actions[2].Tool, "Teardown runs a related tool")
	assert.Equal(t, "peer-teardown", row.Actions[2].Tool.ToolID)
	assert.Equal(t, "bgp/peer/peer-a", row.Actions[2].Tool.ContextPath)

	// Teardown is confirmed by the server, from the confirm its YANG
	// annotation declares, before the tool runs (HandleRelatedToolRun).
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	teardown, err := lookupRelatedTool(schema, []string{"bgp", "peer", "peer-a"}, "peer-teardown")
	require.NoError(t, err)
	assert.NotEmpty(t, teardown.Confirm, "teardown must ask before it drops a session")
}

func TestBGPPeersExtractFields(t *testing.T) {
	tree := buildTestBGPTree()
	peers := collectPeers(tree)

	// Find peer-a (standalone)
	var peerA peerEntry
	for _, p := range peers {
		if p.Name == "peer-a" {
			peerA = p
			break
		}
	}
	assert.Equal(t, "192.168.1.1", peerA.RemoteIP)
	assert.Equal(t, "65001", peerA.RemoteAS)
	assert.Equal(t, "65000", peerA.LocalAS)
	assert.Equal(t, "", peerA.Group)
	assert.Contains(t, peerA.Families, "ipv4/unicast")
	assert.Equal(t, "/show/bgp/peer/peer-a/", peerA.EditURL)

	// Find transit-peer (grouped)
	var tPeer peerEntry
	for _, p := range peers {
		if p.Name == "transit-peer" {
			tPeer = p
			break
		}
	}
	assert.Equal(t, "transit", tPeer.Group)
	assert.Equal(t, "/show/bgp/group/transit/peer/transit-peer/", tPeer.EditURL)
}

// --- Groups page tests ---

func TestBGPGroupsPageRendersTable(t *testing.T) {
	tree := buildTestBGPTree()
	groups := collectGroups(tree)

	require.Len(t, groups, 1)
	data := buildBGPGroupsTableData(groups)
	assert.Equal(t, "BGP Groups", data.Title)
	require.Len(t, data.Rows, 1)

	row := data.Rows[0]
	assert.Equal(t, "transit", row.Key)
	// Cells: Name, Peer Count, Remote AS, Families
	require.Len(t, row.Cells, 4)
	assert.Equal(t, "transit", row.Cells[0])
	assert.Equal(t, "1", row.Cells[1])     // 1 peer in group
	assert.Equal(t, "65100", row.Cells[2]) // group remote AS
}

func TestBGPGroupsEmptyState(t *testing.T) {
	tree := config.NewTree()
	groups := collectGroups(tree)
	data := buildBGPGroupsTableData(groups)
	assert.Empty(t, data.Rows)
	assert.Equal(t, "No peer groups configured.", data.EmptyMessage)
}

func TestBGPGroupsViewPeersLink(t *testing.T) {
	tree := buildTestBGPTree()
	groups := collectGroups(tree)
	data := buildBGPGroupsTableData(groups)

	require.NotEmpty(t, data.Rows)
	row := data.Rows[0]
	require.Len(t, row.Actions, 2)
	assert.Equal(t, "View Peers", row.Actions[0].Label)
	assert.Equal(t, "/show/bgp/group/transit/peer/", row.Actions[0].URL)
}

// --- Summary page tests ---

func TestBGPSummaryPageRenders(t *testing.T) {
	tree := buildTestBGPTree()
	data := buildBGPSummaryTableData(tree, nil)

	assert.Equal(t, "BGP Summary", data.Title)
	assert.Len(t, data.Rows, 3)

	colLabels := make([]string, len(data.Columns))
	for i, c := range data.Columns {
		colLabels[i] = c.Label
	}
	assert.Contains(t, colLabels, "State")
	assert.Contains(t, colLabels, "Uptime")
	assert.Contains(t, colLabels, "Msg In")
	assert.Contains(t, colLabels, "Msg Out")
}

func TestBGPSummaryWithLiveData(t *testing.T) {
	tree := buildTestBGPTree()
	live := map[string]bgpSummaryPeer{
		"peer-a": {State: "established", Uptime: "1h30m", MsgIn: "42", MsgOut: "10"},
	}
	data := buildBGPSummaryTableData(tree, live)

	require.Len(t, data.Rows, 3)
	var peerARow WorkbenchTableRow
	for _, r := range data.Rows {
		if r.Key == "peer-a" {
			peerARow = r
			break
		}
	}
	assert.Equal(t, "established", peerARow.Cells[3])
	assert.Equal(t, "1h30m", peerARow.Cells[4])
	assert.Equal(t, "42", peerARow.Cells[5])
	assert.Equal(t, "E", peerARow.Flags)
	assert.Equal(t, flagClassGreen, peerARow.FlagClass)
}

// PREVENTS: fetchBGPSummaryPeers silently returning empty map when the path it
// reads does not match the actual "show bgp peer" output shape.
func TestFetchBGPSummaryPeersJSON(t *testing.T) {
	// Matches the actual JSON shape from handleBgpPeers: resp.Data is the
	// list buildPeerRows returns, one row per peer with its configured name
	// under "name". The dispatcher marshals resp.Data, so the output is this
	// list, never the `show bgp` overview record that wraps it.
	jsonOutput := `[` +
		`{"name":"peer-a","address":"10.0.0.2","state":"established","peer-state":"established","uptime":"1h30m",` +
		`"updates-received":40,"updates-sent":8,"keepalives-received":2,"keepalives-sent":2},` +
		`{"name":"peer-b","address":"10.0.0.3","state":"idle","peer-state":"connecting","uptime":"0s",` +
		`"updates-received":0,"updates-sent":0,"keepalives-received":0,"keepalives-sent":0}` +
		`]`
	dispatch := func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(jsonOutput)), nil
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	live := fetchBGPSummaryPeers(r, dispatch)

	require.NotNil(t, live)
	require.Len(t, live, 2)

	a := live["peer-a"]
	assert.Equal(t, "established", a.State)
	assert.Equal(t, "1h30m", a.Uptime)
	assert.Equal(t, "42", a.MsgIn)
	assert.Equal(t, "10", a.MsgOut)

	b := live["peer-b"]
	assert.Equal(t, "idle", b.State)
	assert.Equal(t, "0", b.MsgIn)
}

// VALIDATES: a figure the `show bgp peer` row does not carry shows as unknown
// ("--"), never as 0: a configured peer with no session answers no uptime and
// no message counts (buildConfiguredOnlyPeerRow), and a row missing one count
// of a direction shows that direction's total as unknown.
// PREVENTS: the summary page showing Msg In 0 and Msg Out 0 for a peer whose
// counts no producer sent, a zero read as a measurement.
// Red before the fix: the counts decoded into uint64 and an absent one read 0.
func TestFetchBGPSummaryPeersUnknownFigures(t *testing.T) {
	jsonOutput := `[` +
		`{"name":"peer-c","address":"10.0.0.4","state":"idle","peer-state":"stopped"},` +
		`{"name":"peer-d","address":"10.0.0.5","state":"established","uptime":"5m0s",` +
		`"updates-received":3,"updates-sent":4,"keepalives-received":5}` +
		`]`
	dispatch := func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(jsonOutput)), nil
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	live := fetchBGPSummaryPeers(r, dispatch)
	require.Len(t, live, 2)

	c := live["peer-c"]
	assert.Equal(t, "idle", c.State)
	assert.Equal(t, summaryUnknown, c.Uptime, "no uptime was sent")
	assert.Equal(t, summaryUnknown, c.MsgIn, "no message count was sent")
	assert.Equal(t, summaryUnknown, c.MsgOut, "no message count was sent")

	d := live["peer-d"]
	assert.Equal(t, "5m0s", d.Uptime)
	assert.Equal(t, "8", d.MsgIn)
	assert.Equal(t, summaryUnknown, d.MsgOut, "keepalives-sent is missing, so the total is not known")
}

func TestBGPSummaryEmptyState(t *testing.T) {
	tree := config.NewTree()
	data := buildBGPSummaryTableData(tree, nil)
	assert.Empty(t, data.Rows)
	assert.Equal(t, "No BGP peers configured.", data.EmptyMessage)
}

// --- Families page tests ---

func TestBGPFamiliesPageRenders(t *testing.T) {
	tree := buildTestBGPTree()
	entries := collectFamilies(tree)

	require.NotEmpty(t, entries)
	data := buildBGPFamiliesTableData(entries)
	assert.Equal(t, "BGP Address Families", data.Title)
	assert.NotEmpty(t, data.Rows)

	// peer-a has ipv4/unicast, transit group has ipv6/unicast
	familyNames := make([]string, 0, len(data.Rows))
	for _, row := range data.Rows {
		familyNames = append(familyNames, row.Cells[0])
	}
	assert.Contains(t, familyNames, "ipv4/unicast")
	assert.Contains(t, familyNames, "ipv6/unicast")
}

func TestBGPFamiliesEmptyState(t *testing.T) {
	tree := config.NewTree()
	entries := collectFamilies(tree)
	data := buildBGPFamiliesTableData(entries)
	assert.Empty(t, data.Rows)
	assert.Equal(t, "No address families configured.", data.EmptyMessage)
}

// --- Policy page tests ---

func TestBGPPolicyEmptyState(t *testing.T) {
	tree := config.NewTree()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	entries := collectPolicies(tree, schema)
	data := buildBGPPolicyTableData(entries, policyFilterAddActions(schema)...)
	assert.Empty(t, data.Rows)
	assert.Equal(t, "No filters configured.", data.EmptyMessage)
	// statement is the ze:filter list of the policy root itself; prefix-list
	// is pure data a statement's when names, and no longer a filter type.
	assertPolicyAddAction(t, data.AddActions, "/show/policy/statement/")
}

func TestBGPPolicyWithData(t *testing.T) {
	tree := config.NewTree()
	policy := config.NewTree()
	tree.SetContainer("policy", policy)

	// Add a filter instance: a statement with one rule.
	filterEntry := config.NewTree()
	rule := config.NewTree()
	rule.Set("action", "deny")
	filterEntry.AddListEntry("rule", "r1", rule)
	policy.AddListEntry("statement", "reject-all", filterEntry)

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	entries := collectPolicies(tree, schema)
	require.Len(t, entries, 1)
	assert.Equal(t, "reject-all", entries[0].Name)
	assert.Equal(t, "statement", entries[0].Type)
	assert.Equal(t, 1, entries[0].RuleCount)

	data := buildBGPPolicyTableData(entries, policyFilterAddActions(schema)...)
	require.Len(t, data.Rows, 1)
	assert.Equal(t, "reject-all", data.Rows[0].Key)
	assert.Equal(t, "/show/policy/statement/reject-all/", data.Rows[0].URL,
		"a row links to the filter instance's editor: policy root, filter type, name")
	assert.Empty(t, data.AddURL, "generic BGP policy page must not hardcode a single add target")
	assertPolicyAddAction(t, data.AddActions, "/show/policy/statement/")
}

// TestPolicyFiltersSkipNonFilterLists verifies that the filters page lists
// only the ze:filter lists of the policy root. The root also holds lists
// that are not filter types (the pure-data prefix-list, as-path-list and
// community-match a statement names, policy routing's route), so a list
// without the marker must not be offered as a filter type.
//
// PREVENTS: an entry of a non-filter list under the policy root appearing as
// a filter, or an "Add" action offered for it.
func TestPolicyFiltersSkipNonFilterLists(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	policyNode, err := walkSchema(schema, []string{segPolicy})
	require.NoError(t, err)
	lister, ok := policyNode.(childLister)
	require.True(t, ok, "the policy root must be a container")

	var nonFilter string
	for _, name := range lister.Children() {
		list, isList := lister.Get(name).(*config.ListNode)
		if isList && !list.Filter {
			nonFilter = name
			break
		}
	}
	if nonFilter == "" {
		t.Skip("no list without ze:filter under the policy root in this build (the pure-data lists need ze_bgp, policy routing needs ze_policyroute)")
	}

	tree := config.NewTree()
	policy := config.NewTree()
	tree.SetContainer("policy", policy)
	policy.AddListEntry(nonFilter, "not-a-filter", config.NewTree())

	assert.Empty(t, collectPolicies(tree, schema), "a %s entry is not a filter instance", nonFilter)
	for _, action := range policyFilterAddActions(schema) {
		assert.NotEqual(t, "/show/policy/"+nonFilter+"/", action.URL, "%s is not a filter type", nonFilter)
	}
	assert.Contains(t, policyFilterListNames(schema), "statement", "the ze:filter lists stay listed")
}

func assertPolicyAddAction(t *testing.T, actions []WorkbenchTableAddAction, addURL string) {
	t.Helper()
	for _, action := range actions {
		if action.URL == addURL {
			assert.NotEmpty(t, action.Label)
			return
		}
	}
	assert.Failf(t, "missing policy add action", "url %s in %#v", addURL, actions)
}

// --- Peer detail through the row tool ---

// peerDetailButton matches the peer table's Detail row button and captures
// its hx-vals payload.
var peerDetailButton = regexp.MustCompile(`<button class="wb-action wb-action--inspect" data-tool-id="peer-detail" hx-post="/tools/related/run" hx-target="#tool-overlays" hx-swap="beforeend" hx-vals="([^"]*)"`)

// TestWorkbench_BGPPeerDetailButtonRunsPeerDetail follows an operator's click
// on a grouped peer's Detail button: the peer table served by the workbench
// handler, then the related-tool runner the button posts to.
//
// VALIDATES: the Detail row button names the peer-detail tool and the peer's
// escaped config path, opens its answer in the tool overlays, and the runner
// resolves it to the peer's show command.
// PREVENTS: a Detail button that posts no tool_id or context_path, which the
// runner refuses with "missing tool_id", so no operator ever saw a peer's detail.
func TestWorkbench_BGPPeerDetailButtonRunsPeerDetail(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree := buildTestBGPTree()

	page := httptest.NewRecorder()
	workbench := HandleWorkbench(renderer, schema, tree, nil, true)
	workbench.ServeHTTP(page, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/group/transit/peer/", http.NoBody))
	require.Equal(t, http.StatusOK, page.Code)

	match := peerDetailButton.FindStringSubmatch(page.Body.String())
	require.Len(t, match, 2, "the peer table must carry a Detail button that runs peer-detail:\n%s", page.Body.String())
	var vals map[string]string
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &vals))
	assert.Equal(t, map[string]string{"tool_id": "peer-detail", "context_path": "bgp/group/transit/peer/transit-peer"}, vals)

	disp := &fakeDispatcher{response: "peer transit-peer detail"}
	run := HandleRelatedToolRun(renderer, schema, tree, nil, disp.dispatch())
	form := url.Values{"tool_id": {vals["tool_id"]}, "context_path": {vals["context_path"]}}
	answer := httptest.NewRecorder()
	run.ServeHTTP(answer, toolsRequest(t, "/tools/related/run", form, "alice"))

	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())
	assert.Equal(t, "show bgp peer | limit name transit-peer", disp.command)
	assert.Contains(t, answer.Body.String(), "Peer Detail", "the overlay is titled with the tool's label")
}

// --- Workbench integration tests ---

func TestWorkbench_BGPPeersPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := buildTestBGPTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/peer/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "must render workbench table")
	assert.Contains(t, body, "Add Peer", "must contain add peer button")
	assert.Contains(t, body, `id="workbench-shell"`, "must be inside workbench shell")
}

func TestWorkbench_BGPPeersHTMXPartial(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := buildTestBGPTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/peer/", http.NoBody)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "HTMX partial must contain table")
	assert.NotContains(t, body, `id="workbench-shell"`, "HTMX partial must not contain shell")
}

func TestWorkbench_BGPGroupsPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := buildTestBGPTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/group/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "must render workbench table")
	assert.Contains(t, body, "Add Group", "must contain add group button")
}

func TestWorkbench_BGPSummaryPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := buildTestBGPTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/summary/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "must render workbench table")
	// Summary has no AddURL, so check for peer data in cells.
	assert.Contains(t, body, "wb-table-row", "must contain table rows")
}

func TestWorkbench_BGPFamiliesPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := buildTestBGPTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/family/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "must render workbench table")
	// Families table has rows since the test tree has configured families.
	assert.Contains(t, body, "wb-table-row", "must contain table rows")
}

func TestWorkbench_BGPPolicyPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := config.NewTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/policy/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "wb-table", "must render workbench table")
	assert.Contains(t, body, "No filters configured", "must show empty state")
}

func TestWorkbench_BGPRootStillYANG(t *testing.T) {
	// /show/bgp/ must still fall through to generic YANG detail view.
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := config.NewTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `id="workbench-shell"`, "must be in workbench shell")
	assert.Contains(t, body, "ze-field", "must render YANG detail fields")
}

func TestWorkbench_BGPPeersEmptyPageDispatch(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)

	tree := config.NewTree()
	handler := HandleWorkbench(renderer, schema, tree, nil, true)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/bgp/peer/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "No BGP peers configured", "must show empty state")
	assert.Contains(t, body, "Add Peer", "must show add button")
}

// --- Sub-navigation tests ---

func TestBGPSubNavigation(t *testing.T) {
	// Verify that navigating to bgp/peer/ selects the Routing section
	// and the Peers sub-page.
	sections := workbenchSections([]string{"bgp", "peer"})

	var routingSection *WorkbenchSection
	for i := range sections {
		if sections[i].Key == segRouting {
			routingSection = &sections[i]
			break
		}
	}
	require.NotNil(t, routingSection, "Routing section must exist")
	assert.True(t, routingSection.Selected, "Routing section must be selected for bgp/peer path")
	assert.True(t, routingSection.Expanded, "Routing section must be expanded")

	// Find "peers" sub-page.
	var peersChild *WorkbenchSubPage
	for i := range routingSection.Children {
		if routingSection.Children[i].Key == "peers" {
			peersChild = &routingSection.Children[i]
			break
		}
	}
	require.NotNil(t, peersChild, "Peers sub-page must exist")
	assert.True(t, peersChild.Selected, "Peers sub-page must be selected")
}

func TestBGPGroupsSubNavigation(t *testing.T) {
	sections := workbenchSections([]string{"bgp", "group"})

	var routingSection *WorkbenchSection
	for i := range sections {
		if sections[i].Key == segRouting {
			routingSection = &sections[i]
			break
		}
	}
	require.NotNil(t, routingSection)
	assert.True(t, routingSection.Selected)

	var groupsChild *WorkbenchSubPage
	for i := range routingSection.Children {
		if routingSection.Children[i].Key == "groups" {
			groupsChild = &routingSection.Children[i]
			break
		}
	}
	require.NotNil(t, groupsChild, "Groups sub-page must exist")
	assert.True(t, groupsChild.Selected, "Groups sub-page must be selected")
}

// --- Helper function tests ---

func TestValueOrDash(t *testing.T) {
	assert.Equal(t, "hello", valueOrDash("hello"))
	assert.Equal(t, "-", valueOrDash(""))
}

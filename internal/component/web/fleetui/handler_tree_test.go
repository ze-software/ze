// Design: docs/architecture/fleet-interface.md -- handler tests of declared tree views, counts, missing labels, and view switches

package fleetui

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// treeLabeledSource overrides Devices on declaringSource so tests can supply
// custom device labels beside declared tree views.
type treeLabeledSource struct {
	*declaringSource
	devices []Device
}

func (source *treeLabeledSource) Devices(context.Context) ([]Device, error) {
	return source.devices, nil
}

// treeDeclaredHandler builds a fleetHandler with declared views and custom devices.
func treeDeclaredHandler(declared []TreeView, devices []Device) *fleetHandler {
	base := &declaringSource{testSource: newTestSource(), declared: declared}
	if devices == nil {
		return &fleetHandler{source: partsOf(base), pages: &pageRegistry{}}
	}

	labeled := &treeLabeledSource{declaringSource: base, devices: devices}
	labeled.facts = labeled.Devices

	return &fleetHandler{source: partsOf(labeled), pages: &pageRegistry{}}
}

// TestTreeGroupsByLevels serves pages over a declared multi-level tree view
// and verifies the rendered tree groups devices by those levels and expands
// deeper branches on demand.
//
// VALIDATES: AC-1 -- a declared view groups devices by its declared label keys,
// names groups cleanly, and draws the tree view as active.
// PREVENTS: a declared tree view whose levels are ignored in the HTML tree or
// whose lazy branch fragment refuses a declared level path.
func TestTreeGroupsByLevels(t *testing.T) {
	devices := []Device{
		testConnected("cust-a-lon-01", "1.4.2", 10, 20, "customer=acme", "site=lon", "role=edge"),
		testConnected("cust-a-lon-02", "1.4.2", 10, 20, "customer=acme", "site=lon", "role=core"),
		testConnected("cust-b-ams-01", "1.4.2", 10, 20, "customer=beta", "site=ams", "role=edge"),
	}
	declared := []TreeView{
		{Name: "customer", Title: "Customer, then site", Levels: []string{"customer", "site"}},
	}
	handler := treeDeclaredHandler(declared, devices)

	answer := getFleet(t, handler, "/fleet/?view=customer")
	require.Equal(t, http.StatusOK, answer.Code)
	body := answer.Body.String()

	assert.Contains(t, body, `data-fleet-view="customer"`)
	assert.Contains(t, body, `value="/fleet/?view=customer" selected`)
	assert.Contains(t, body, `data-fleet-key="group/customer=acme/dashboard/"`)
	assert.Contains(t, body, `data-fleet-key="group/customer=acme/site=lon/dashboard/"`)
	assert.Contains(t, body, `data-fleet-key="group/customer=beta/site=ams/dashboard/"`)
	assert.Contains(t, body, `data-fleet-lazy="/fleet/fragment/tree-branch/estate/dashboard/?item=group%2Fcustomer%3Dacme%2Fsite%3Dlon%2Fdashboard%2F&amp;view=customer"`)

	fragments := http.HandlerFunc(handler.serveFragment)
	branch := getFleet(t, fragments, "/fleet/fragment/tree-branch/estate/dashboard/?view=customer&item="+
		"group%2Fcustomer%3Dacme%2Fsite%3Dlon%2Fdashboard%2F",
		headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial)
	require.Equal(t, http.StatusOK, branch.Code)
	branchBody := branch.Body.String()
	idx1 := strings.Index(branchBody, `data-fleet-key="device/cust-a-lon-01"`)
	idx2 := strings.Index(branchBody, `data-fleet-key="device/cust-a-lon-02"`)
	require.NotEqual(t, -1, idx1)
	require.NotEqual(t, -1, idx2)
	assert.Less(t, idx1, idx2, "devices inside a declared node stay in name order")
}

// TestTreeCountsAndMissingLabel checks connected/total counts, attention
// coloring, and "(no <key>)" placement in the rendered HTML tree.
//
// VALIDATES: AC-1 -- each group node renders connected/total counts, flags
// attention only when a descendant is not healthy, and places "(no <key>)"
// last with a valid group link.
// PREVENTS: missing-label devices disappearing from the tree or group counts
// disagreeing with the devices below them.
func TestTreeCountsAndMissingLabel(t *testing.T) {
	declared := []TreeView{
		{Name: "site-only", Title: "Site", Levels: []string{"site"}},
	}
	handler := treeDeclaredHandler(declared, nil)

	answer := getFleet(t, handler, "/fleet/?view=site-only")
	require.Equal(t, http.StatusOK, answer.Code)
	body := answer.Body.String()

	amsIdx := strings.Index(body, `data-fleet-key="group/site=ams/dashboard/"`)
	lonIdx := strings.Index(body, `data-fleet-key="group/site=lon/dashboard/"`)
	missingIdx := strings.Index(body, `data-fleet-key="group/site/dashboard/"`)
	require.NotEqual(t, -1, amsIdx)
	require.NotEqual(t, -1, lonIdx)
	require.NotEqual(t, -1, missingIdx)
	assert.Less(t, amsIdx, missingIdx)
	assert.Less(t, lonIdx, missingIdx, "(no site) must be listed last")

	assert.Contains(t, body, `href="/fleet/group/site/dashboard/?view=site-only"`)
	assert.Contains(t, body, `(no site)`)

	// Over testDevices under site-role: lon/edge has 2/2 healthy (no attention),
	// while lon/core (1/1 down), ams (1/2), and (no site) (2/2 degraded+unknown) have attention.
	defaultResp := getFleet(t, handler, "/fleet/?view=site-role")
	require.Equal(t, http.StatusOK, defaultResp.Code)
	defaultBody := defaultResp.Body.String()

	edgeSection := regexp.MustCompile(`(?s)data-fleet-key="group/site=lon/role=edge/dashboard/"[^>]*>(.*?)</li>`)
	edgeMatch := edgeSection.FindStringSubmatch(defaultBody)
	require.Len(t, edgeMatch, 2)
	assert.Contains(t, edgeMatch[1], `class="fleet-tree-count"`)
	assert.NotContains(t, edgeMatch[1], `fleet-tree-count--attention`, "healthy group has no attention mark")
	assert.Contains(t, edgeMatch[1], `>2/2<`)

	amsRow := regexp.MustCompile(`data-fleet-key="group/site=ams/dashboard/".*?title="Connected devices over all devices">([^<]+)<`)
	amsMatch := amsRow.FindStringSubmatch(defaultBody)
	require.Len(t, amsMatch, 2)
	assert.Equal(t, "1/2", amsMatch[1])
}

// TestTreeViewChangeKeepsSelection starts on a device page, switches to a
// declared tree view (including over HTMX partial navigation and full reload),
// and verifies the same device remains selected under its new group branch.
//
// VALIDATES: AC-2 -- switching the tree view regroups the tree, updates the URL
// parameter view, and keeps the current device selected and expanded.
// PREVENTS: keepsSidebar suppressing the tree update when only view= changes,
// or losing the selected device after switching views.
func TestTreeViewChangeKeepsSelection(t *testing.T) {
	devices := []Device{
		testConnected("edge-01", "1.4.2", 20, 30, "site=lon", "role=edge", "customer=acme"),
		testConnected("edge-02", "1.4.2", 15, 25, "site=lon", "role=edge"),
	}
	declared := []TreeView{
		{Name: "customer", Title: "Customer, then site", Levels: []string{"customer", "site"}},
	}
	handler := treeDeclaredHandler(declared, devices)

	// Start on edge-02 under default site-role view (edge-02 lacks customer label).
	startPath := "/fleet/device/edge-02/dashboard/"
	initial := getFleet(t, handler, startPath)
	require.Equal(t, http.StatusOK, initial.Code)
	initialBody := initial.Body.String()
	assert.Contains(t, initialBody, `data-fleet-view="site-role"`)
	assert.Contains(t, initialBody, `data-fleet-key="device/edge-02" aria-selected="true"`)

	option := regexp.MustCompile(`<option value="([^"]*view=customer[^"]*)"[^>]*>Customer, then site</option>`)
	match := option.FindStringSubmatch(initialBody)
	require.Len(t, match, 2, "tree view selector offers declared customer view")
	target := html.UnescapeString(match[1])
	assert.Equal(t, "/fleet/device/edge-02/dashboard/?view=customer", target)

	// HTMX view change from startPath: sidebar MUST be included because tree view changed.
	partial := getFleet(t, handler, target,
		headerHTMXRequest, htmxTrue,
		headerHTMXType, htmxPartial,
		headerHTMXCurrent, startPath,
	)
	require.Equal(t, http.StatusOK, partial.Code)
	partialBody := partial.Body.String()

	assert.Contains(t, partialBody, `id="fleet-tree" hx-swap-oob="innerHTML"`, "changing tree view updates sidebar tree")
	assert.Contains(t, partialBody, `data-fleet-view="customer"`)
	assert.Contains(t, partialBody, `data-fleet-key="device/edge-02" aria-selected="true"`)
	assert.Contains(t, partialBody, `fleet-tree-row--selected`)
	assert.Contains(t, partialBody, `data-fleet-key="group/customer/dashboard/" aria-expanded="true"`)
	assert.Contains(t, partialBody, `data-fleet-key="group/customer/site=lon/dashboard/" aria-expanded="true"`)
	assert.Contains(t, partialBody, `(no customer)`)

	// Full reload on target URL keeps the exact same selection and breadcrumb.
	reloaded := getFleet(t, handler, target)
	require.Equal(t, http.StatusOK, reloaded.Code)
	reloadedBody := reloaded.Body.String()
	assert.Contains(t, reloadedBody, `data-fleet-view="customer"`)
	assert.Contains(t, reloadedBody, `data-fleet-key="device/edge-02" aria-selected="true"`)
	assert.Contains(t, reloadedBody, `href="/fleet/group/customer/site=lon/dashboard/?view=customer"`)
}

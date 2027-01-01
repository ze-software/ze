// Design: docs/architecture/fleet-interface.md -- handler tests of filters, last valid filter and sort fallback, and side panel reload

package fleetui

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestFilterAnswersExactlyMatchingRows exercises the filter grammar through
// the Devices tab handler across the estate and group scopes, verifying exact
// row matches, counts, URL reproduction, and valid HTMX query form pushes.
//
// VALIDATES: AC-3 -- filters narrow the table to the exact matching devices,
// show the count of matches, and reproduce via the URL.
// PREVENTS: filters returning wrong rows or keeping transient prev_q in the
// pushed browser URL after a valid search.
func TestFilterAnswersExactlyMatchingRows(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		query string
		want  []string
		count string
	}{
		{
			name:  "bare word",
			path:  devicesTestPath,
			query: "ams",
			want:  []string{coreAms01, rsAms01},
			count: "2 of 120 devices",
		},
		{
			name:  "field list",
			path:  devicesTestPath,
			query: "state:degraded,down",
			want:  []string{coreLon01, cpe0113},
			count: "2 of 120 devices",
		},
		{
			name:  "negated field",
			path:  devicesTestPath,
			query: "site:lon state:!healthy",
			want:  []string{coreLon01},
			count: "1 of 120 devices",
		},
		{
			name:  "long label form",
			path:  devicesTestPath,
			query: "label:site=lon",
			want:  []string{coreLon01, edgeLon01, edgeLon02},
			count: "3 of 120 devices",
		},
		{
			name:  "numeric comparison",
			path:  devicesTestPath,
			query: "cpu:>80",
			want:  []string{coreLon01},
			count: "1 of 120 devices",
		},
		{
			name:  "has alarm",
			path:  devicesTestPath,
			query: "has:alarm",
			want:  []string{coreAms01, coreLon01},
			count: "2 of 120 devices",
		},
		{
			name:  "has task",
			path:  devicesTestPath,
			query: "has:task",
			want:  []string{edgeLon01, edgeLon02},
			count: "2 of 120 devices",
		},
		{
			name:  "group table filter",
			path:  "/fleet/group/site=lon/devices/",
			query: "role:edge",
			want:  []string{edgeLon01, edgeLon02},
			count: "2 of 3 devices",
		},
	}

	handler := devicesTestHandler(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.path + "?q=" + url.QueryEscape(tc.query)
			answer := getFleet(t, handler, target)
			require.Equal(t, http.StatusOK, answer.Code)
			body := answer.Body.String()

			assert.Equal(t, tc.want, devicesRows(body))
			assert.Contains(t, body, tc.count)
			assert.Contains(t, body, `<input type="hidden" name="prev_q" value="`+html.EscapeString(tc.query)+`">`)

			// Submitting a new valid filter via the query bar strips prev_q from the
			// pushed browser URL while keeping the canonical filtered URL.
			htmxResp := getFleet(t, handler, tc.path+"?prev_q=state%3Aoffline&q="+url.QueryEscape(tc.query),
				headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial)
			require.Equal(t, http.StatusOK, htmxResp.Code)
			assert.Equal(t, target, htmxResp.Header().Get(headerHTMXPushURL))
			assert.Empty(t, htmxResp.Header().Get(headerHTMXReplaceURL))
		})
	}
}

// TestRefusedFilterKeepsLastValidRows checks that submitting a malformed
// filter after a valid filter keeps the previous valid rows, refuses with the
// bad term and valid fields, and leaves the browser URL on the valid query.
//
// VALIDATES: AC-4 -- malformed filter after a valid filter keeps previous rows
// and leaves the URL on the last valid filter.
// PREVENTS: reverting to unfiltered rows on a typo in the filter box.
func TestRefusedFilterKeepsLastValidRows(t *testing.T) {
	handler := devicesTestHandler(t)
	validURL := devicesTestPath + "?q=" + url.QueryEscape("site:lon")

	// Submitting bad filter from the form (prev_q carried as hidden input).
	formTarget := devicesTestPath + "?prev_q=" + url.QueryEscape("site:lon") + "&q=" + url.QueryEscape("color:red")
	answer := getFleet(t, handler, formTarget, headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial, headerHTMXCurrent, validURL)
	require.Equal(t, http.StatusOK, answer.Code)
	body := answer.Body.String()

	assert.Equal(t, []string{coreLon01, edgeLon01, edgeLon02}, devicesRows(body))
	assert.Contains(t, body, "3 of 120 devices")
	assert.NotContains(t, body, "unfiltered")
	assert.Equal(t, validURL, answer.Header().Get(headerHTMXReplaceURL))
	assert.Contains(t, body, `data-fleet-address="`+html.EscapeString(validURL)+`"`)
	assert.Contains(t, body, `<input type="hidden" name="prev_q" value="site:lon">`, "a second typo still keeps site:lon")
	assert.Contains(t, body, `value="color:red"`, "operator input stays in the box to edit")
	assert.Contains(t, body, `aria-invalid="true"`)

	found := devicesRefusal.FindStringSubmatch(body)
	require.Len(t, found, 2)
	refusal := html.UnescapeString(found[1])
	assert.Contains(t, refusal, "color")
	for _, field := range DeviceFilters().Fields() {
		assert.Contains(t, refusal, field)
	}
	assert.Contains(t, refusal, devicesKeptFilter)

	// An HTMX navigation with HX-Current-URL and no prev_q param also preserves site:lon.
	htmxBad := getFleet(t, handler, devicesTestPath+"?q="+url.QueryEscape("color:red"),
		headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial, headerHTMXCurrent, validURL)
	require.Equal(t, http.StatusOK, htmxBad.Code)
	assert.Equal(t, []string{coreLon01, edgeLon01, edgeLon02}, devicesRows(htmxBad.Body.String()))
	assert.Equal(t, validURL, htmxBad.Header().Get(headerHTMXReplaceURL))

	// A tampered or itself-invalid prev_q cannot produce rows and falls back to unfiltered.
	tampered := getFleet(t, handler, devicesTestPath+"?prev_q=bogus:1&q=color:red")
	require.Equal(t, http.StatusOK, tampered.Code)
	assert.Contains(t, tampered.Body.String(), "120 devices, unfiltered")

	// Rerunning the last valid filter reads current authorized rows (e.g. if a device leaves or becomes hidden).
	scoped := &treeLabeledSource{
		declaringSource: &declaringSource{testSource: newTestSource()},
		devices: []Device{
			testConnected(edgeLon01, "1.4.2", 71, 40, "site=lon", "role=edge"),
			testConnected(edgeLon02, "1.4.2", 12, 91, "site=lon", "role=edge"),
		},
	}
	scoped.facts = scoped.Devices
	scopedHandler := &fleetHandler{source: partsOf(scoped), pages: &registeredPages}
	scopedResp := getFleet(t, scopedHandler, formTarget, headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial, headerHTMXCurrent, validURL)
	require.Equal(t, http.StatusOK, scopedResp.Code)
	assert.Equal(t, []string{edgeLon01, edgeLon02}, devicesRows(scopedResp.Body.String()))
	assert.Contains(t, scopedResp.Body.String(), "2 of 2 devices")
}

// TestRefusedFilterOnFreshURL checks that opening a URL directly with a bad
// filter and no prior valid filter shows the unfiltered table.
//
// VALIDATES: AC-4 -- fresh URL with a bad filter has no earlier rows to keep.
func TestRefusedFilterOnFreshURL(t *testing.T) {
	body := devicesGet(t, devicesTestPath+"?q="+url.QueryEscape("badfield:val"))

	assert.Len(t, devicesRows(body), PageSizeDefault)
	assert.Contains(t, body, "120 devices, unfiltered")
	found := devicesRefusal.FindStringSubmatch(body)
	require.Len(t, found, 2)
	refusal := html.UnescapeString(found[1])
	assert.Contains(t, refusal, "badfield")
	assert.Contains(t, refusal, devicesUnfiltered)
}

// TestAbsentPartFilterKeepsLastValidRows verifies that a filter term naming a
// part that gives no answer also keeps the last valid filter and rows.
//
// VALIDATES: AC-4 and AC-12 together -- an absent-part term refused after a
// valid filter keeps the valid rows and replaces the browser URL cleanly.
func TestAbsentPartFilterKeepsLastValidRows(t *testing.T) {
	parts := partsOf(newDevicesTestSource())
	parts.LatestSamplePart = nil
	handler := &fleetHandler{source: parts, pages: &registeredPages}

	validURL := devicesTestPath + "?q=" + url.QueryEscape("site:lon")
	target := devicesTestPath + "?prev_q=" + url.QueryEscape("site:lon") + "&q=" + url.QueryEscape("cpu:>80")
	answer := getFleet(t, handler, target, headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial, headerHTMXCurrent, validURL)
	require.Equal(t, http.StatusOK, answer.Code)
	body := answer.Body.String()

	assert.Equal(t, []string{coreLon01, edgeLon01, edgeLon02}, devicesRows(body))
	assert.Contains(t, body, "3 of 120 devices")
	assert.Equal(t, validURL, answer.Header().Get(headerHTMXReplaceURL))

	found := devicesRefusal.FindStringSubmatch(body)
	require.Len(t, found, 2)
	refusal := html.UnescapeString(found[1])
	assert.Contains(t, refusal, "cpu:>80")
	assert.Contains(t, refusal, wantSamples)
	assert.Contains(t, refusal, devicesKeptFilter)
}

// TestRefusedSortKeepsLastValidSort checks that a refused sort (unknown or
// absent-part column) keeps the last valid sort when navigated from one, and
// falls back to default order on a fresh URL.
//
// VALIDATES: AC-4 -- refused sort keeps the previous valid order and URL.
func TestRefusedSortKeepsLastValidSort(t *testing.T) {
	parts := partsOf(newTestSource())
	parts.LatestSamplePart = nil
	handler := &fleetHandler{source: parts, pages: &registeredPages}

	validURL := devicesTestPath + "?sort=-state"
	expectedOrder := devicesRows(bodyOver(t, parts, validURL))

	for _, badSort := range []string{"unknown-col", "cpu"} {
		t.Run(badSort, func(t *testing.T) {
			answer := getFleet(t, handler, devicesTestPath+"?sort="+badSort,
				headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial, headerHTMXCurrent, validURL)
			require.Equal(t, http.StatusOK, answer.Code)
			body := answer.Body.String()

			assert.Equal(t, expectedOrder, devicesRows(body), "last valid sort order is kept")
			assert.Equal(t, validURL, answer.Header().Get(headerHTMXReplaceURL))

			found := devicesRefusal.FindStringSubmatch(body)
			require.Len(t, found, 2)
			refusal := html.UnescapeString(found[1])
			assert.Contains(t, refusal, badSort)
			assert.Contains(t, refusal, devicesKeptSort)
		})
	}

	// Fresh URL with unknown sort and no HX-Current-URL falls back to default name order.
	fresh := getFleet(t, handler, devicesTestPath+"?sort=unknown-col")
	require.Equal(t, http.StatusOK, fresh.Code)
	assert.Equal(t, []string{coreAms01, coreLon01, cpe0113, cpe0200, edgeLon01, edgeLon02, rsAms01}, devicesRows(fresh.Body.String()))
	assert.Contains(t, fresh.Body.String(), devicesUnsorted)
}

// TestSidePanelSectionsAndReload checks opening a device row in the side panel
// via its eye link (with a filter active), verifying all panel sections and
// confirming a full-page reload restores both the open panel and the table.
//
// VALIDATES: AC-7 -- row eye opens every side panel section, updates the URL
// with id=, and reloads to the exact same state.
func TestSidePanelSectionsAndReload(t *testing.T) {
	handler := devicesTestHandler(t)
	fragments := http.HandlerFunc(handler.serveFragment)

	filtered := devicesTestPath + "?q=" + url.QueryEscape("site:lon")
	listBody := getFleet(t, handler, filtered).Body.String()

	href, fragmentURL, pushed := devicesEye(t, listBody, edgeLon01)
	wantOpened := devicesTestPath + "?id=" + edgeLon01 + "&q=" + url.QueryEscape("site:lon")
	assert.Equal(t, wantOpened, href)
	assert.Equal(t, wantOpened, pushed)

	panelResp := getFleet(t, fragments, fragmentURL, headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial)
	require.Equal(t, http.StatusOK, panelResp.Code)
	panelBody := panelResp.Body.String()

	assert.Contains(t, panelBody, `<h2 class="fleet-panel-title">`+edgeLon01+`</h2>`)
	for _, section := range []string{"Identity", "Labels", "Connection", "Health", "Now", "Open alarms"} {
		assert.Contains(t, panelBody, `<section class="fleet-panel-card" aria-label="`+section+`"`, "side panel shows %s", section)
	}
	assert.Contains(t, panelBody, "41d 0h", "Now shows reported uptime")
	assert.Contains(t, panelBody, "All alarms")
	assert.Equal(t, 3, strings.Count(panelBody, `data-fleet-copy`), "Identity (Name, Model, Software version)")

	// Full reload on wantOpened restores the whole shell, open side panel, and filtered table.
	reloadResp := getFleet(t, handler, wantOpened)
	require.Equal(t, http.StatusOK, reloadResp.Code)
	reloadBody := reloadResp.Body.String()

	assert.Contains(t, reloadBody, "<html")
	assert.Contains(t, reloadBody, `data-fleet-panel="open"`)
	assert.Contains(t, reloadBody, `data-fleet-row="`+edgeLon01+`"`)
	assert.Contains(t, reloadBody, `data-fleet-address="`+html.EscapeString(wantOpened)+`"`)
	assert.Contains(t, reloadBody, `data-fleet-eye="`+edgeLon01+`" aria-current="page"`)
	assert.Equal(t, []string{coreLon01, edgeLon01, edgeLon02}, devicesRows(reloadBody))
	for _, section := range []string{"Identity", "Labels", "Connection", "Health", "Now", "Open alarms"} {
		assert.Contains(t, reloadBody, `<section class="fleet-panel-card" aria-label="`+section+`"`)
	}
}

type writableViewsSource struct {
	*testSource
	filters []SavedFilter
	saveErr error
}

func newWritableViewsSource() *writableViewsSource {
	return &writableViewsSource{testSource: newTestSource()}
}

func (source *writableViewsSource) SavedFilters(context.Context) ([]SavedFilter, error) {
	return append([]SavedFilter{}, source.filters...), nil
}

func (source *writableViewsSource) SaveFilter(_ context.Context, name, filter string) error {
	if source.saveErr != nil {
		return source.saveErr
	}
	for index := range source.filters {
		if source.filters[index].Name != name {
			continue
		}
		if source.filters[index].Filter != filter {
			return opererr.New("You already have a saved filter named "+name+".", "It would be lost.", "choose another name")
		}

		return nil
	}
	source.filters = append(source.filters, SavedFilter{Name: name, Filter: filter})

	return nil
}

func (source *writableViewsSource) RenameFilter(_ context.Context, name, newName string) error {
	named := func(wanted string) int {
		return slices.IndexFunc(source.filters, func(saved SavedFilter) bool { return saved.Name == wanted })
	}
	if named(newName) >= 0 {
		return opererr.New("You already have a saved filter named "+newName+".", "It would be lost.", "choose another name")
	}
	held := named(name)
	if held < 0 {
		return opererr.Wrap(ErrObjectUnknown, "unknown filter "+name, "not found", "reload")
	}
	source.filters[held].Name = newName

	return nil
}

func (source *writableViewsSource) RemoveFilter(_ context.Context, name string) error {
	for index := range source.filters {
		if source.filters[index].Name == name {
			source.filters = append(source.filters[:index], source.filters[index+1:]...)
			return nil
		}
	}

	return opererr.Wrap(ErrObjectUnknown, "unknown filter "+name, "not found", "reload")
}

func (source *writableViewsSource) SetDefaultFilter(_ context.Context, name string) error {
	found := false
	for index := range source.filters {
		isDefault := source.filters[index].Name == name
		source.filters[index].Default = isDefault
		if isDefault {
			found = true
		}
	}
	if !found {
		return opererr.Wrap(ErrObjectUnknown, "unknown filter "+name, "not found", "reload")
	}

	return nil
}

// TestDevicesDefaultSavedFilterAppliesOnFreshEstateURL checks that an
// account's default saved filter applies automatically on a fresh estate
// Devices request without overriding ?q=, explicit queries, or group pages.
func TestDevicesDefaultSavedFilterAppliesOnFreshEstateURL(t *testing.T) {
	source := newWritableViewsSource()
	source.filters = []SavedFilter{{Name: "London", Filter: "site:lon", Default: true}}
	handler := &fleetHandler{source: partsOf(source), pages: &registeredPages}

	// Fresh estate Devices request applies the default filter.
	fresh := getFleet(t, handler, devicesTestPath)
	require.Equal(t, http.StatusOK, fresh.Code)
	freshBody := fresh.Body.String()
	assert.Equal(t, []string{coreLon01, edgeLon01, edgeLon02}, devicesRows(freshBody))
	assert.Contains(t, freshBody, `value="site:lon"`)
	assert.Contains(t, freshBody, "3 of 7 devices")
	assert.Contains(t, freshBody, `data-fleet-columns="devices"`)
	assert.Contains(t, freshBody, `data-fleet-col-item="version"`)

	// Explicit empty ?q= clears the default and keeps links from snapping back.
	cleared := getFleet(t, handler, devicesTestPath+"?q=")
	require.Equal(t, http.StatusOK, cleared.Code)
	clearedBody := cleared.Body.String()
	assert.Len(t, devicesRows(clearedBody), 7)
	assert.Contains(t, clearedBody, "7 of 7 devices")
	assert.Contains(t, clearedBody, `?sort=`+fieldState+`&amp;q=`)

	// Explicit non-empty query overrides the default filter.
	override := getFleet(t, handler, devicesTestPath+"?q=role:core")
	require.Equal(t, http.StatusOK, override.Code)
	assert.Equal(t, []string{coreAms01, coreLon01}, devicesRows(override.Body.String()))

	// Group Devices tab does not apply the estate default filter.
	group := getFleet(t, handler, "/fleet/group/site=ams/devices/")
	require.Equal(t, http.StatusOK, group.Code)
	assert.Equal(t, []string{coreAms01, rsAms01}, devicesRows(group.Body.String()))

	// A malformed default filter falls back to unfiltered with a clear refusal.
	source.filters = []SavedFilter{{Name: "Broken", Filter: "nosuchfield:1", Default: true}}
	broken := getFleet(t, handler, devicesTestPath)
	require.Equal(t, http.StatusOK, broken.Code)
	brokenBody := broken.Body.String()
	assert.Len(t, devicesRows(brokenBody), 7)
	assert.Contains(t, brokenBody, "7 devices, unfiltered")
	assert.Contains(t, brokenBody, "nosuchfield")
}

// TestDevicesSaveAndManageSavedFilter exercises saving a filter from the
// Devices table query bar and setting default / removing it via manage actions.
func TestDevicesSaveAndManageSavedFilter(t *testing.T) {
	source := newWritableViewsSource()
	actions := newActionHandler(partsOf(source))

	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, fleetPath+path, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		actions.ServeHTTP(recorder, request)
		return recorder
	}

	// Saving from the Devices table persists and returns a success toast.
	saved := post("action/devices/estate/devices/", url.Values{
		devicesFieldAction:     {devicesActionFilterSave},
		paramFilter:            {"state:degraded"},
		devicesFilterNameField: {"Degraded"},
	})
	require.Equal(t, http.StatusOK, saved.Code)
	assert.Contains(t, saved.Body.String(), "Filter saved.")
	assert.Equal(t, []SavedFilter{{Name: "Degraded", Filter: "state:degraded"}}, source.filters)

	// Marking default and removing through the Saved filters manage actions.
	def := post("action/manage/admin/filters/", url.Values{paramItem: {"default-filter:Degraded"}})
	require.Equal(t, http.StatusOK, def.Code)
	assert.Contains(t, def.Body.String(), "Default filter updated.")
	assert.True(t, source.filters[0].Default)

	rem := post("action/manage/admin/filters/", url.Values{paramItem: {"remove-filter:Degraded"}})
	require.Equal(t, http.StatusOK, rem.Code)
	assert.Contains(t, rem.Body.String(), "Saved filter removed.")
	assert.Empty(t, source.filters)
}

type commandSetAuthorizer map[string]bool

func (allowed commandSetAuthorizer) Authorize(_, _, command string, isReadOnly bool) bool {
	if isReadOnly {
		return true
	}

	return allowed[command]
}

type mockLabelEditPart struct {
	setCalls    int
	lastDevices []string
	lastLabel   Label
	removeCalls int
	lastKey     string
	pending     int
	dropped     []string
}

func (part *mockLabelEditPart) SetLabel(ctx context.Context, devices []string, label Label) (LabelEdit, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return LabelEdit{}, err
	}
	if !viewer.MayEdit(plugin.ConfigAuthSet) {
		return LabelEdit{}, opererr.Wrap(ErrUnauthorized, "denied", "no config set right", "ask admin")
	}
	part.setCalls++
	part.lastDevices = slices.Clone(devices)
	part.lastLabel = label
	part.pending++

	return LabelEdit{Staged: slices.Clone(devices)}, nil
}

func (part *mockLabelEditPart) RemoveLabel(ctx context.Context, devices []string, key string) (LabelEdit, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return LabelEdit{}, err
	}
	if !viewer.MayEdit(plugin.ConfigAuthDelete) {
		return LabelEdit{}, opererr.Wrap(ErrUnauthorized, "denied", "no config delete right", "ask admin")
	}
	part.removeCalls++
	part.lastDevices = slices.Clone(devices)
	part.lastKey = key
	part.pending++

	return LabelEdit{Staged: slices.Clone(devices)}, nil
}

func (part *mockLabelEditPart) PendingChanges(context.Context) (int, error) {
	return part.pending, nil
}

func (part *mockLabelEditPart) DropUndeclaredLabelEdits(context.Context) ([]string, error) {
	return slices.Clone(part.dropped), nil
}

// TestBulkActionsHiddenWithoutRight verifies Add label and Remove label are
// drawn only for viewers whose profile allows set/delete, while direct POSTs
// remain refused on the server without those rights.
func TestBulkActionsHiddenWithoutRight(t *testing.T) {
	source := newTestSource()
	labelPart := &mockLabelEditPart{}
	parts := partsOf(source)
	parts.LabelEditPart = labelPart

	renderTable := func(auth commandSetAuthorizer) string {
		deps := web.RouteDeps{Authorizer: auth}
		handler := web.AccountMiddleware("operator", withViewer(deps, newFleetHandler(parts)))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, devicesTestPath, http.NoBody)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		return rec.Body.String()
	}

	full := renderTable(commandSetAuthorizer{plugin.ConfigAuthSet: true, plugin.ConfigAuthDelete: true})
	assert.Contains(t, full, `value="label-add"`)
	assert.Contains(t, full, `value="label-remove"`)

	setOnly := renderTable(commandSetAuthorizer{plugin.ConfigAuthSet: true})
	assert.Contains(t, setOnly, `value="label-add"`)
	assert.NotContains(t, setOnly, `value="label-remove"`)

	readOnly := renderTable(commandSetAuthorizer{})
	assert.NotContains(t, readOnly, `value="label-add"`)
	assert.NotContains(t, readOnly, `value="label-remove"`)

	// Direct POST without the right still fails server-side.
	actionHandler := web.AccountMiddleware("operator", withViewer(web.RouteDeps{Authorizer: commandSetAuthorizer{}}, newActionHandler(parts)))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		fleetPath+"action/devices/estate/devices/",
		strings.NewReader(url.Values{
			devicesFieldAction:     {"label-add"},
			devicesFieldRow:        {edgeLon01},
			devicesFieldLabelKey:   {"site"},
			devicesFieldLabelValue: {"lon"},
		}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	actionHandler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "fleet-toast--error")
	assert.Zero(t, labelPart.setCalls)

	t.Run("Push config hidden when command exists and right missing", func(t *testing.T) {
		prev := hasRolloutPrepareCommand
		t.Cleanup(func() { hasRolloutPrepareCommand = prev })

		hasRolloutPrepareCommand = func() (bool, error) { return true, nil }
		allowed := renderTable(commandSetAuthorizer{rolloutPrepareCommand: true})
		assert.Contains(t, allowed, `value="config-push"`)

		denied := renderTable(commandSetAuthorizer{})
		assert.NotContains(t, denied, `value="config-push"`)

		postReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			fleetPath+"action/devices/estate/devices/",
			strings.NewReader(url.Values{
				devicesFieldAction: {"config-push"},
				devicesFieldRow:    {edgeLon01},
			}.Encode()))
		postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		postRec := httptest.NewRecorder()
		actionHandler.ServeHTTP(postRec, postReq)
		require.Equal(t, http.StatusOK, postRec.Code)
		assert.Contains(t, postRec.Body.String(), "fleet-toast--error")
		assert.Contains(t, postRec.Body.String(), rolloutPrepareCommand)
	})

	t.Run("Push config drawn when command absent from build", func(t *testing.T) {
		prev := hasRolloutPrepareCommand
		t.Cleanup(func() { hasRolloutPrepareCommand = prev })

		hasRolloutPrepareCommand = func() (bool, error) { return false, nil }
		readOnlyAbsent := renderTable(commandSetAuthorizer{})
		assert.Contains(t, readOnlyAbsent, `value="config-push"`)
	})
}

// TestDevicesLabelEditStagesAndUpdatesPendingBar verifies Add label and Remove
// label stage edits via LabelEditPart and emit both the success toast and the
// updated out-of-band pending change bar.
func TestDevicesLabelEditStagesAndUpdatesPendingBar(t *testing.T) {
	source := newTestSource()
	labelPart := &mockLabelEditPart{}
	parts := partsOf(source)
	parts.LabelEditPart = labelPart

	handler := web.AccountMiddleware("operator", withViewer(web.RouteDeps{Authorizer: commandSetAuthorizer{
		plugin.ConfigAuthSet:    true,
		plugin.ConfigAuthDelete: true,
	}}, newActionHandler(parts)))

	post := func(form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			fleetPath+"action/devices/estate/devices/",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	added := post(url.Values{
		devicesFieldAction:     {"label-add"},
		devicesFieldRow:        {edgeLon01},
		devicesFieldLabelKey:   {"role"},
		devicesFieldLabelValue: {"core"},
	})
	require.Equal(t, http.StatusOK, added.Code)
	assert.Equal(t, "true", added.Header().Get(actionSelectionDoneHeader))
	assert.Equal(t, 1, labelPart.setCalls)
	assert.Equal(t, []string{edgeLon01}, labelPart.lastDevices)
	assert.Equal(t, Label{Key: "role", Value: "core"}, labelPart.lastLabel)
	assert.Contains(t, added.Body.String(), "Staged label change on 1 device.")
	assert.Contains(t, added.Body.String(), `id="fleet-pending-bar"`)
	assert.Contains(t, added.Body.String(), "1 pending configuration change.")
	assert.Contains(t, added.Body.String(), `id="fleet-review-commit"`)

	removed := post(url.Values{
		devicesFieldAction:   {"label-remove"},
		devicesFieldRow:      {edgeLon01},
		devicesFieldLabelKey: {"role"},
	})
	require.Equal(t, http.StatusOK, removed.Code)
	assert.Equal(t, 1, labelPart.removeCalls)
	assert.Equal(t, "role", labelPart.lastKey)
	assert.Contains(t, removed.Body.String(), "2 pending configuration changes.")
}

// TestLabelReviewDropsUndeclaredAndAudits verifies the Review and commit action
// drops undeclared label edits, records an audit discard entry, and redirects
// to /config/commit/.
func TestLabelReviewDropsUndeclaredAndAudits(t *testing.T) {
	source := newTestSource()
	labelPart := &mockLabelEditPart{dropped: []string{"stale-01"}}
	parts := partsOf(source)
	parts.LabelEditPart = labelPart

	recorder, err := audit.NewMemory(audit.MinMaxEntries)
	require.NoError(t, err)

	handler := web.AccountMiddleware("alice", withViewer(web.RouteDeps{Recorder: recorder}, newActionHandler(parts)))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		fleetPath+"action/"+labelReviewActionName+"/estate/dashboard/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, reviewConfigPage, rec.Header().Get("Location"))
	entries := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, entries, 1)
	assert.Equal(t, "alice", entries[0].Actor)
	assert.Contains(t, entries[0].Detail, "stale-01")
}

// TestDevicesTableHasNoRemoveAction verifies neither estate nor group Devices
// tables nor the side panel render Remove from the estate, and posting
// estate-remove is refused as an unknown action.
func TestDevicesTableHasNoRemoveAction(t *testing.T) {
	parts := partsOf(newTestSource())
	handler := newFleetHandler(parts)

	for _, target := range []string{
		"/fleet/estate/devices/",
		"/fleet/group/site=lon/devices/",
		"/fleet/estate/devices/?id=" + edgeLon01,
		"/fleet/group/site=lon/devices/?id=" + coreLon01,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, target)
		assert.NotContains(t, rec.Body.String(), "Remove from the estate", target)
		assert.NotContains(t, rec.Body.String(), `value="estate-remove"`, target)
	}

	postReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		fleetPath+"action/devices/estate/devices/",
		strings.NewReader(url.Values{
			devicesFieldAction: {"estate-remove"},
			devicesFieldRow:    {edgeLon01},
		}.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	newActionHandler(parts).ServeHTTP(postRec, postReq)
	require.Equal(t, http.StatusOK, postRec.Code)
	assert.Contains(t, postRec.Body.String(), "fleet-toast--error")
	assert.Contains(t, postRec.Body.String(), "estate-remove")
}

type failingAssignmentSource struct {
	*testSource
	assignErr error
}

func (source *failingAssignmentSource) Assignments(context.Context) (map[string]Assignment, error) {
	return nil, source.assignErr
}

// TestPushConfigTargetsOneStagedGroup validates AC-21 across Push config
// redirects, refusals, case-sensitive groups, hidden device notes, and
// selected count bounds.
func TestPushConfigTargetsOneStagedGroup(t *testing.T) {
	caseDevices := []Device{
		func() Device {
			d := testConnected("edge-a", "1.4.2", 20, 30, "site=lon")
			d.Group = Given("edge")
			return d
		}(),
		func() Device {
			d := testConnected("edge-b", "1.4.2", 25, 35, "site=lon")
			d.Group = Given("edge")
			return d
		}(),
		func() Device {
			d := testConnected("Edge-upper", "1.4.2", 30, 40, "site=lon")
			d.Group = Given("Edge")
			return d
		}(),
		func() Device {
			d := testConnected("core-a", "1.4.2", 40, 50, "site=lon")
			d.Group = Given("core")
			return d
		}(),
		func() Device {
			d := testConnected("free-a", "1.4.2", 10, 20, "site=lon")
			d.Group = None[string]()
			return d
		}(),
	}
	newCaseSource := func() *testSource {
		src := newTestSource()
		src.stagedGroups = []string{"edge", "Edge"}
		src.facts = func(context.Context) ([]Device, error) { return slices.Clone(caseDevices), nil }
		return src
	}

	postPush := func(parts *Parts, htmx bool, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			fleetPath+"action/devices/estate/devices/",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if htmx {
			req.Header.Set(headerHTMXRequest, htmxTrue)
		}
		rec := httptest.NewRecorder()
		newActionHandler(parts).ServeHTTP(rec, req)
		return rec
	}

	renderRollouts := func(t *testing.T, parts *Parts, target string) string {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
		rec := httptest.NewRecorder()
		newFleetHandler(parts).ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}

	t.Run("one staged group opens rollout form with counts", func(t *testing.T) {
		src := newTestSource()
		src.stagedGroups = []string{"edge"}
		parts := partsOf(src)

		htmx := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01},
		})
		require.Equal(t, http.StatusOK, htmx.Code)
		wantAddr := "/fleet/estate/rollouts/?q=group%3Aedge&selected=1&sub=new"
		assert.Equal(t, wantAddr, htmx.Header().Get("HX-Redirect"))

		plain := postPush(parts, false, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01, edgeLon02},
		})
		require.Equal(t, http.StatusSeeOther, plain.Code)
		assert.Equal(t, "/fleet/estate/rollouts/?q=group%3Aedge&selected=2&sub=new", plain.Header().Get("Location"))

		body := renderRollouts(t, parts, wantAddr)
		assert.Contains(t, body, "The whole group edge, 2 devices. You selected 1 of them.")
		assert.Contains(t, body, "Batch 1")
		assert.Contains(t, body, edgeLon01)
		assert.Contains(t, body, edgeLon02)
	})

	t.Run("multiple groups including case-only difference refused", func(t *testing.T) {
		src := newCaseSource()
		// Keep default testDevices plus Edge case by testing with AssignmentPart override returning caseDevices
		parts := &Parts{
			EstatePart:          &caseEstate{testSource: src, devices: caseDevices},
			ViewsPart:           src,
			LabelEditPart:       src,
			InventoryHealthPart: src,
			LatestSamplePart:    src,
			RelayGrantPart:      src,
			AssignmentPart:      src,
			HistoryPart:         src,
			ActivityPart:        src,
			DeviceConfigPart:    src,
			ConfigHistoryPart:   src,
			DivergencePart:      src,
			RolloutPart:         src,
			TemplatePart:        src,
			AccessPart:          src,
			SettingsPart:        src,
			DeviceViewPart:      src,
			EventPart:           src,
		}

		res := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {"edge-a", "Edge-upper"},
		})
		require.Equal(t, http.StatusOK, res.Code)
		assert.Empty(t, res.Header().Get("HX-Redirect"))
		assert.Empty(t, res.Header().Get(actionSelectionDoneHeader))
		assert.Contains(t, res.Body.String(), "fleet-toast--error")
		assert.Contains(t, res.Body.String(), "2 groups: edge, Edge.")
		assert.Contains(t, res.Body.String(), "choose one group in the tree")

		ungrouped := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {"edge-a", "free-a"},
		})
		require.Equal(t, http.StatusOK, ungrouped.Code)
		assert.Empty(t, ungrouped.Header().Get("HX-Redirect"))
		assert.Contains(t, ungrouped.Body.String(), "1 device in no configuration group: free-a.")

		unstaged := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {"core-a"},
		})
		require.Equal(t, http.StatusOK, unstaged.Code)
		assert.Empty(t, unstaged.Header().Get("HX-Redirect"))
		assert.Contains(t, html.UnescapeString(unstaged.Body.String()), `The group "core" is not a staged group.`)
		assert.Contains(t, unstaged.Body.String(), "bus hub group core rollout")

		// Exact case match on rollout form & preview fragment.
		edgeUpperBody := renderRollouts(t, parts, "/fleet/estate/rollouts/?sub=new&q=group%3AEdge&selected=1")
		assert.Contains(t, edgeUpperBody, "The whole group Edge, 1 device. You selected 1 of them.")
		assert.Contains(t, edgeUpperBody, "Edge-upper")
		assert.NotContains(t, edgeUpperBody, "edge-a")

		previewReq, err := NewPageRequest(t.Context(), parts, testAddress(t, "/fleet/estate/rollouts/?sub=new&q=group%3AEdge"), testUser)
		require.NoError(t, err)
		previewComp, err := rolloutPreviewFragment(t.Context(), previewReq, "100")
		require.NoError(t, err)
		previewHTML := componentMarkup(t, previewComp)
		assert.Contains(t, previewHTML, "Edge-upper")
		assert.NotContains(t, previewHTML, "edge-a")
	})

	t.Run("unsupported build refuses without naming rollout block", func(t *testing.T) {
		src := newTestSource()
		src.stagedGroupsErr = opererr.Wrap(ErrStagedRolloutsUnsupported,
			"Staged rollouts are not in this build.",
			"A commit of the group's configuration already sends it to every device of the group.",
			"commit the group's configuration from the configuration editor")
		parts := partsOf(src)

		res := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01},
		})
		require.Equal(t, http.StatusOK, res.Code)
		assert.Contains(t, res.Body.String(), "Staged rollouts are not in this build.")
		assert.NotContains(t, res.Body.String(), "bus hub group")
	})

	t.Run("absent or failed assignment part refuses cleanly", func(t *testing.T) {
		src := newTestSource()
		absent := partsOf(src)
		absent.AssignmentPart = nil
		resAbsent := postPush(absent, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01},
		})
		require.Equal(t, http.StatusOK, resAbsent.Code)
		assert.Contains(t, resAbsent.Body.String(), "Device groups is not available on this hub yet.")
		assert.NotContains(t, resAbsent.Body.String(), "in no configuration group")

		failedSrc := &failingAssignmentSource{
			testSource: src,
			assignErr:  opererr.New("Assignments failed.", "The store is offline.", "ze show doctor"),
		}
		resFailed := postPush(partsOf(failedSrc), true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01},
		})
		require.Equal(t, http.StatusOK, resFailed.Code)
		assert.Contains(t, resFailed.Body.String(), "Assignments failed.")
		assert.NotContains(t, resFailed.Body.String(), "in no configuration group")
	})

	t.Run("gone row is skipped and hidden devices note appears when reported", func(t *testing.T) {
		src := newTestSource()
		src.stagedGroups = []string{"edge"}
		src.hiddenGroups = map[string]bool{"edge": true}
		parts := partsOf(src)

		res := postPush(parts, true, url.Values{
			devicesFieldAction: {"config-push"},
			devicesFieldRow:    {edgeLon01, "gone-01"},
		})
		require.Equal(t, http.StatusOK, res.Code)
		assert.Equal(t, "/fleet/estate/rollouts/?q=group%3Aedge&selected=1&sub=new", res.Header().Get("HX-Redirect"))
		assert.Contains(t, res.Body.String(), "Skipped, because no longer in this table: gone-01.")

		body := renderRollouts(t, parts, "/fleet/estate/rollouts/?sub=new&q=group%3Aedge&selected=1")
		assert.Contains(t, body, "This group also holds devices you may not see; the rollout reaches them too.")
	})

	t.Run("selected query parameter boundaries", func(t *testing.T) {
		for _, valid := range []int{1, DevicesMax} {
			parsed, err := ParseAddress(&url.URL{
				Path:     "/fleet/estate/rollouts/",
				RawQuery: "sub=new&q=group%3Aedge&selected=" + strconv.Itoa(valid),
			})
			require.NoError(t, err)
			assert.Equal(t, valid, parsed.View.Selected)
			assert.Contains(t, parsed.String(), "selected="+strconv.Itoa(valid))

			src := newTestSource()
			body := renderRollouts(t, partsOf(src), parsed.String())
			assert.Contains(t, body, "You selected "+strconv.Itoa(valid)+" of them.")
		}
		for _, raw := range []string{"0", "-1", strconv.Itoa(DevicesMax + 1), "bad"} {
			parsed, err := ParseAddress(&url.URL{
				Path:     "/fleet/estate/rollouts/",
				RawQuery: "sub=new&q=group%3Aedge&selected=" + raw,
			})
			require.NoError(t, err)
			assert.Zero(t, parsed.View.Selected, raw)
			assert.NotContains(t, parsed.String(), "selected=")

			src := newTestSource()
			body := renderRollouts(t, partsOf(src), "/fleet/estate/rollouts/?sub=new&q=group%3Aedge&selected="+raw)
			assert.NotContains(t, body, "You selected ", raw)
		}
	})
}

type caseEstate struct {
	*testSource
	devices []Device
}

func (estate *caseEstate) Devices(context.Context) ([]Device, error) {
	return slices.Clone(estate.devices), nil
}

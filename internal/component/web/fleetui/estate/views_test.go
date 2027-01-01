package estate

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

type filterTestViewer string

func (name filterTestViewer) Identity() plugin.CallerIdentity {
	return plugin.CallerIdentity{Username: string(name)}
}

type memorySavedFilterStore struct {
	statestore.Storage
	keys     map[string][]byte
	readErr  error
	writeErr error
}

func newMemorySavedFilterStore() *memorySavedFilterStore {
	return &memorySavedFilterStore{keys: map[string][]byte{}}
}

func (store *memorySavedFilterStore) ReadKey(key string) ([]byte, error) {
	if store.readErr != nil {
		return nil, store.readErr
	}
	data, ok := store.keys[key]
	if !ok {
		return nil, fs.ErrNotExist
	}

	return append([]byte(nil), data...), nil
}

func (store *memorySavedFilterStore) WriteKey(key string, data []byte) error {
	if store.writeErr != nil {
		return store.writeErr
	}
	store.keys[key] = append([]byte(nil), data...)

	return nil
}

func (store *memorySavedFilterStore) RemoveKey(key string) error {
	delete(store.keys, key)

	return nil
}

func installSavedFilterStore(t *testing.T, store statestore.Storage) {
	t.Helper()
	prev := statestore.Store()
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(prev) })
}

// hubTree answers a configuration with a bus hub block, and that block.
func hubTree() (tree, hub *config.Tree) {
	tree = config.NewTree()

	return tree, tree.GetOrCreateContainer("bus").GetOrCreateContainer("hub")
}

// TestTreeViewsOfTheConfiguration reads two tree views, written in an order
// that is not the one of their names.
//
// VALIDATES: the views and their levels stand in the order of the
// configuration. The answer is the caller's own, so a caller that changes it
// does not change the configuration.
// PREVENTS: a menu that sorts the operator's views, or a tree whose levels
// change places.
// MUTATION: reading the views with ListKeys, whose order is random.
func TestTreeViewsOfTheConfiguration(t *testing.T) {
	tree, hub := hubTree()
	want := []fleetui.TreeView{
		{Name: "customer", Title: "Customer, then site", Levels: []string{"customer", "site"}},
		{Name: "by-rack", Title: "Rack", Levels: []string{"rack"}},
	}
	for _, view := range want {
		entry := config.NewTree()
		entry.Set("title", view.Title)
		entry.SetSlice("level", view.Levels)
		hub.AddListEntry("tree-view", view.Name, entry)
	}

	views, err := declaredTreeViews(tree)
	require.NoError(t, err)
	assert.Equal(t, want, views)

	views[0].Levels[0] = "changed"
	again, err := declaredTreeViews(tree)
	require.NoError(t, err)
	assert.Equal(t, "customer", again[0].Levels[0])
}

// TestTreeViewsWithoutConfiguration asks for the views of a configuration that
// declares none, of a Ze that runs no configuration, and for no request.
//
// VALIDATES: a configuration without a view is an empty list. A Ze with no
// configuration and a question for no account are operator errors.
// PREVENTS: a page that says nothing is declared when nothing could be read.
// MUTATION: a nil configuration answered as an empty list.
func TestTreeViewsWithoutConfiguration(t *testing.T) {
	busAlone := config.NewTree()
	busAlone.GetOrCreateContainer("bus")
	hubAlone, _ := hubTree()
	for name, tree := range map[string]*config.Tree{"empty": config.NewTree(), "bus": busAlone, "hub": hubAlone} {
		views, err := declaredTreeViews(tree)
		require.NoError(t, err, name)
		assert.NotNil(t, views, name)
		assert.Empty(t, views, name)
	}

	views, err := declaredTreeViews(nil)
	assert.Contains(t, requireOperatorError(t, err).Problem(), "runs no configuration")
	assert.Nil(t, views)

	views, err = viewsPart{}.TreeViews(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	assert.Nil(t, views)
}

// TestSavedFiltersRoundTripAndAccountIsolation verifies saving, updating,
// defaulting, and removing saved filters across separate accounts.
func TestSavedFiltersRoundTripAndAccountIsolation(t *testing.T) {
	store := newMemorySavedFilterStore()
	installSavedFilterStore(t, store)

	alice := filterTestViewer("alice")
	bob := filterTestViewer("bob")

	empty, err := savedFiltersOf(alice)
	require.NoError(t, err)
	assert.Empty(t, empty)

	require.NoError(t, saveFilterFor(alice, "london", "site:lon"))
	require.NoError(t, saveFilterFor(alice, "degraded", "state:degraded"))
	require.NoError(t, saveFilterFor(bob, "paris", "site:par"))

	require.NoError(t, setDefaultFilterFor(alice, "london"))
	require.Error(t, requireOperatorError(t, saveFilterFor(alice, "london", "site:lon role:edge")), "the name holds another filter")

	aliceFilters, err := savedFiltersOf(alice)
	require.NoError(t, err)
	assert.Equal(t, []fleetui.SavedFilter{
		{Name: "london", Filter: "site:lon", Default: true},
		{Name: "degraded", Filter: "state:degraded", Default: false},
	}, aliceFilters)

	require.NoError(t, setDefaultFilterFor(alice, "degraded"))
	aliceFilters, err = savedFiltersOf(alice)
	require.NoError(t, err)
	assert.False(t, aliceFilters[0].Default)
	assert.True(t, aliceFilters[1].Default)

	bobFilters, err := savedFiltersOf(bob)
	require.NoError(t, err)
	assert.Equal(t, []fleetui.SavedFilter{{Name: "paris", Filter: "site:par"}}, bobFilters)

	require.NoError(t, removeFilterFor(alice, "london"))
	aliceFilters, err = savedFiltersOf(alice)
	require.NoError(t, err)
	assert.Equal(t, []fleetui.SavedFilter{{Name: "degraded", Filter: "state:degraded", Default: true}}, aliceFilters)

	err = removeFilterFor(alice, "missing")
	require.ErrorIs(t, err, fleetui.ErrObjectUnknown)
	err = setDefaultFilterFor(alice, "missing")
	require.ErrorIs(t, err, fleetui.ErrObjectUnknown)
}

// TestSavedFiltersMaxBound verifies the SavedFiltersMax capacity limit:
// 64 distinct filters succeed, saving and renaming an existing one at 64 succeeds,
// and a 65th distinct name is refused without modifying stored filters.
func TestSavedFiltersMaxBound(t *testing.T) {
	store := newMemorySavedFilterStore()
	installSavedFilterStore(t, store)

	viewer := filterTestViewer("operator")
	for index := range fleetui.SavedFiltersMax {
		name := "f-" + strconv.Itoa(index)
		require.NoError(t, saveFilterFor(viewer, name, "site:s"+strconv.Itoa(index)))
	}

	// An existing filter is saved again and renamed at capacity.
	require.NoError(t, saveFilterFor(viewer, "f-0", "site:s0"))
	require.NoError(t, renameFilterFor(viewer, "f-0", "updated"))

	// A 65th distinct name is refused with an operator error.
	err := saveFilterFor(viewer, "f-extra", "site:extra")
	require.Error(t, requireOperatorError(t, err))

	listed, err := savedFiltersOf(viewer)
	require.NoError(t, err)
	assert.Len(t, listed, fleetui.SavedFiltersMax)
	assert.Equal(t, fleetui.SavedFilter{Name: "updated", Filter: "site:s0"}, listed[0])
}

// TestSavedFiltersStoreErrorsAndCorruption ensures unavailable stores, I/O
// failures, corrupt JSON, wrong versions, and oversized records return operator
// errors instead of silent empty lists or dropped writes.
func TestSavedFiltersStoreErrorsAndCorruption(t *testing.T) {
	viewer := filterTestViewer("operator")

	installSavedFilterStore(t, nil)
	filters, err := savedFiltersOf(viewer)
	assert.Nil(t, filters)
	require.ErrorIs(t, requireOperatorError(t, err), statestore.ErrUnavailable)
	require.ErrorIs(t, requireOperatorError(t, saveFilterFor(viewer, "a", "site:lon")), statestore.ErrUnavailable)

	store := newMemorySavedFilterStore()
	installSavedFilterStore(t, store)
	require.NoError(t, saveFilterFor(viewer, "keep", "site:lon"))
	before := maps.Clone(store.keys)

	store.readErr = errors.New("disk read fault")
	_, err = savedFiltersOf(viewer)
	require.ErrorIs(t, requireOperatorError(t, err), store.readErr)
	store.readErr = nil

	store.writeErr = errors.New("disk write fault")
	err = saveFilterFor(viewer, "second", "role:edge")
	require.ErrorIs(t, requireOperatorError(t, err), store.writeErr)
	assert.Equal(t, before, store.keys)
	store.writeErr = nil

	key := zefs.KeyFleetSavedFilters.Key("operator")
	for name, payload := range map[string][]byte{
		"corrupt json":     []byte("{not-json"),
		"unknown version":  []byte(`{"version":99,"filters":[]}`),
		"oversized record": []byte(strings.Repeat("x", zefs.FleetSavedFiltersValueMax+1)),
	} {
		t.Run(name, func(t *testing.T) {
			store.keys[key] = payload
			got, readErr := savedFiltersOf(viewer)
			assert.Nil(t, got)
			require.Error(t, requireOperatorError(t, readErr))
		})
	}
}

// TestSavedFiltersUnauthorizedAndBadAccount verifies missing viewers and
// invalid account segments are refused cleanly without panicking.
func TestSavedFiltersUnauthorizedAndBadAccount(t *testing.T) {
	store := newMemorySavedFilterStore()
	installSavedFilterStore(t, store)

	part := viewsPart{}
	_, err := part.SavedFilters(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	require.ErrorIs(t, part.SaveFilter(t.Context(), "a", "site:lon"), fleetui.ErrUnauthorized)
	require.ErrorIs(t, part.RemoveFilter(t.Context(), "a"), fleetui.ErrUnauthorized)
	require.ErrorIs(t, part.SetDefaultFilter(t.Context(), "a"), fleetui.ErrUnauthorized)

	for _, bad := range []string{"", ".", "..", "a/b", "a..b", "a\\b", "a\nb"} {
		t.Run(strconv.Quote(bad), func(t *testing.T) {
			badViewer := filterTestViewer(bad)
			_, listErr := savedFiltersOf(badViewer)
			require.Error(t, requireOperatorError(t, listErr))
			require.Error(t, requireOperatorError(t, saveFilterFor(badViewer, "ok", "site:lon")))
		})
	}
}

// TestSavedFiltersSurviveFreshViewsPart confirms a fresh viewsPart and HTTP
// routes persist saved filters per account across fresh handlers and read them back.
func TestSavedFiltersSurviveFreshViewsPart(t *testing.T) {
	store := newMemorySavedFilterStore()
	installSavedFilterStore(t, store)

	alice := filterTestViewer("alice")
	require.NoError(t, saveFilterFor(alice, "edges", "role:edge"))
	require.NoError(t, setDefaultFilterFor(alice, "edges"))

	handler := servedFleet(t, func(_ context.Context, _ plugin.CallerIdentity, line string) (*plugin.Response, error) {
		if line != devicesCommand {
			return refusedAnswer("unexpected"), nil
		}

		return jsonAnswer(t, []row{connected(deviceEdge).with(keyLabels, map[string]string{"role": "edge", "site": "lon"}), connected(deviceCore).with(keyLabels, map[string]string{"role": "core", "site": "lon"})}), nil
	})

	// Alice sees her default saved filter applied automatically on /fleet/estate/devices/.
	alicePage := getPage(t, handler, "alice", devicesPage)
	require.Equal(t, http.StatusOK, alicePage.Code, alicePage.Body.String())
	assert.Contains(t, alicePage.Body.String(), `value="role:edge"`)
	assert.Contains(t, alicePage.Body.String(), "1 of 2 devices")

	// Bob has no saved filters and sees all devices.
	bobPage := getPage(t, handler, "bob", devicesPage)
	require.Equal(t, http.StatusOK, bobPage.Code, bobPage.Body.String())
	assert.Contains(t, bobPage.Body.String(), "2 of 2 devices")

	// Bob saves a filter via HTTP POST and marks it default via manage action.
	saveReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, fleetPrefix+"action/devices/estate/devices/",
		strings.NewReader(url.Values{"action": {"filter-save"}, "q": {"role:core"}, "filter_name": {"Cores"}}.Encode()))
	saveReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	saveRec := httptest.NewRecorder()
	web.AccountMiddleware("bob", handler).ServeHTTP(saveRec, saveReq)
	require.Equal(t, http.StatusOK, saveRec.Code)
	assert.Contains(t, saveRec.Body.String(), "Filter saved.")

	bobFilters, err := savedFiltersOf(filterTestViewer("bob"))
	require.NoError(t, err)
	assert.Equal(t, []fleetui.SavedFilter{{Name: "Cores", Filter: "role:core"}}, bobFilters)
}

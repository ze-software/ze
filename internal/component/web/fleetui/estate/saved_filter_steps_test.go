// Design: docs/architecture/fleet-interface.md -- a save and a rename of a saved filter are one step each
// Related: views.go -- viewsPart, under test

package estate

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/component/web/fleetui/sample"
)

// stepStore is a store that runs afterRead once, after a read that holds no lock of
// the saved filters, and whose write number failAt fails.
type stepStore struct {
	*memorySavedFilterStore
	afterRead func()
	writes    int
	failAt    int
}

func (store *stepStore) ReadKey(key string) ([]byte, error) {
	data, err := store.memorySavedFilterStore.ReadKey(key)
	hook := store.afterRead
	store.afterRead = nil
	if hook != nil && savedFiltersMu.TryLock() {
		savedFiltersMu.Unlock()
		hook()
	}

	return data, err
}

func (store *stepStore) WriteKey(key string, data []byte) error {
	store.writes++
	if store.writes == store.failAt {
		return errors.New("disk full")
	}

	return store.memorySavedFilterStore.WriteKey(key, data)
}

// filterRoutes answers the fleet routes of the account alice, over the sample estate
// with the saved filters of a hub.
func filterRoutes() http.Handler {
	parts := *sample.New(time.Now).Parts()
	// The wrap hides that the estate is a sample, for which no page writes.
	parts.EstatePart = struct{ fleetui.EstatePart }{parts.EstatePart}
	parts.ViewsPart = viewsPart{}

	return fleetui.NewRoutes(&parts, "alice")
}

// postFilter posts form to the action at target and answers the toast.
func postFilter(t *testing.T, routes http.Handler, target string, form url.Values) string {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)

	return recorder.Body.String()
}

// TestFailedRenameLeavesTheFilter renames the default filter while one write of the
// store fails, the first, the second or the third.
//
// VALIDATES: the rename is done whole or not at all: the filter has its new name or
// its old one, and its default mark in both cases.
// PREVENTS: a filter saved twice, or one that lost its default mark.
func TestFailedRenameLeavesTheFilter(t *testing.T) {
	alice := filterTestViewer("alice")
	for failAt := 1; failAt <= 3; failAt++ {
		store := &stepStore{memorySavedFilterStore: newMemorySavedFilterStore()}
		installSavedFilterStore(t, store)
		require.NoError(t, saveFilterFor(alice, "London", "site:lon"))
		require.NoError(t, setDefaultFilterFor(alice, "London"))
		store.failAt = store.writes + failAt

		toast := postFilter(t, filterRoutes(), "/fleet/action/manage/admin/filters/",
			url.Values{"item": {"rename-filter:London"}, "name": {"Our London"}})
		name := "London"
		if strings.Contains(toast, "Saved filter renamed.") {
			name = "Our London"
		}

		store.failAt = 0
		held, err := savedFiltersOf(alice)
		require.NoError(t, err)
		assert.Equal(t, []fleetui.SavedFilter{{Name: name, Filter: "site:lon", Default: true}}, held, "write %d fails", failAt)
	}
}

// TestTwoSavesOfOneNameKeepTheFirst saves two filters under one name, the second
// after the first read of the first save when nothing stops it there.
//
// VALIDATES: one save is done, the other is refused, and the filter of the done one
// is kept.
// PREVENTS: a check of the name that another tab's save passes too.
func TestTwoSavesOfOneNameKeepTheFirst(t *testing.T) {
	store := &stepStore{memorySavedFilterStore: newMemorySavedFilterStore()}
	installSavedFilterStore(t, store)
	routes := filterRoutes()

	toasts := map[string]string{}
	save := func(filter string) {
		toasts[filter] = postFilter(t, routes, "/fleet/action/devices/estate/devices/",
			url.Values{"action": {"filter-save"}, "q": {filter}, "filter_name": {"Mine"}})
	}
	store.afterRead = func() { save("site:par") }
	save("site:lon")
	if _, done := toasts["site:par"]; !done {
		save("site:par")
	}

	saved := []string{}
	for filter, toast := range toasts {
		if strings.Contains(toast, "Filter saved.") {
			saved = append(saved, filter)
		}
	}
	require.Len(t, saved, 1, "one of two saves of one name is done")
	held, err := savedFiltersOf(filterTestViewer("alice"))
	require.NoError(t, err)
	assert.Equal(t, []fleetui.SavedFilter{{Name: "Mine", Filter: saved[0]}}, held)
}

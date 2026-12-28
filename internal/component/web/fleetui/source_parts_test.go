package fleetui

import (
	"context"
	"net/http"
	"reflect"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// failingViewsWords is the problem failingViews answers.
const failingViewsWords = "The saved views cannot be read."

// failingViews is a views part that answers an error to every question.
type failingViews struct{ ViewsPart }

func (failingViews) TreeViews(context.Context) ([]TreeView, error) {
	return nil, opererr.New(failingViewsWords, "The store is closed.", "ze show doctor")
}

func (failingViews) SavedFilters(context.Context) ([]SavedFilter, error) {
	return nil, opererr.New(failingViewsWords, "The store is closed.", "ze show doctor")
}

// withoutViews holds the two ways a set has no answer of the views part, and
// what a page draws for each.
var withoutViews = []struct {
	name  string
	part  ViewsPart
	class string
	words string
}{
	{name: "left out", class: "fleet-not-available-views", words: wordNotAvailable},
	{name: "failing", part: failingViews{}, class: "fleet-failed-views", words: failingViewsWords},
}

// treeMissingLine matches the line above the tree that says why the view the
// address names is not drawn.
var treeMissingLine = regexp.MustCompile(`(?s)<p class="fleet-tree-missing".*?</p>`)

// refusedAccessWords is the problem refusingAccess answers.
const refusedAccessWords = "Your authorization profile does not allow reading the profiles."

// refusingAccess is an access part that refuses the account.
type refusingAccess struct{ AccessPart }

func (refusingAccess) AccessProfiles(context.Context) ([]AccessProfile, error) {
	return nil, opererr.Wrap(ErrUnauthorized, refusedAccessWords, "The hub denied the command.", "ask an administrator")
}

// steppedFixedSource is a fixedSource whose event part is a Stepper, so the
// prototype-only routes mount over it too.
type steppedFixedSource struct {
	fixedSource
}

func (steppedFixedSource) Step() (Event, error) { return Event{}, nil }

func (steppedFixedSource) Hold() {}

// partRegistrations is the registration of each part, under the name of the
// member of Parts it fills. A nil everyPart registers a nil part.
var partRegistrations = map[string]func(everyPart){
	"EstatePart":          func(part everyPart) { MustRegisterEstatePart(part) },
	"ViewsPart":           func(part everyPart) { MustRegisterViewsPart(part) },
	"LabelEditPart":       func(part everyPart) { MustRegisterLabelEditPart(part) },
	"InventoryHealthPart": func(part everyPart) { MustRegisterInventoryHealthPart(part) },
	"LatestSamplePart":    func(part everyPart) { MustRegisterLatestSamplePart(part) },
	"RelayGrantPart":      func(part everyPart) { MustRegisterRelayGrantPart(part) },
	"AssignmentPart":      func(part everyPart) { MustRegisterAssignmentPart(part) },
	"HistoryPart":         func(part everyPart) { MustRegisterHistoryPart(part) },
	"ActivityPart":        func(part everyPart) { MustRegisterActivityPart(part) },
	"DeviceConfigPart":    func(part everyPart) { MustRegisterDeviceConfigPart(part) },
	"ConfigHistoryPart":   func(part everyPart) { MustRegisterConfigHistoryPart(part) },
	"DivergencePart":      func(part everyPart) { MustRegisterDivergencePart(part) },
	"RolloutPart":         func(part everyPart) { MustRegisterRolloutPart(part) },
	"TemplatePart":        func(part everyPart) { MustRegisterTemplatePart(part) },
	"AccessPart":          func(part everyPart) { MustRegisterAccessPart(part) },
	"SettingsPart":        func(part everyPart) { MustRegisterSettingsPart(part) },
	"DeviceViewPart":      func(part everyPart) { MustRegisterDeviceViewPart(part) },
	"EventPart":           func(part everyPart) { MustRegisterEventPart(part) },
}

// partNames answers the name of every member of Parts.
func partNames() []string {
	set := reflect.TypeFor[Parts]()
	names := make([]string, 0, set.NumField())
	for field := range set.Fields() {
		names = append(names, field.Name)
	}

	return names
}

// requireNoPartRegistered fails the test unless every slot of the build is
// empty, which holds while no package of this test binary registers a part.
func requireNoPartRegistered(t *testing.T) {
	t.Helper()
	require.Equal(t, Parts{}, buildParts.set, "this test binary must link no data source")
}

// borrowBuildParts lends the build's slots, which are empty, to one test and
// empties them when it ends. The test MUST NOT run in parallel with another.
func borrowBuildParts(t *testing.T) {
	t.Helper()
	requireNoPartRegistered(t)
	t.Cleanup(func() { buildParts.set = Parts{} })
}

// TestSecondPartRegistrationPanics drives the registration of each part
// through an empty slot, a refused nil, a first registration and a refused
// second one.
//
// VALIDATES: AC-14 -- a nil part and a second registration of one part each
// panic with the name of the part. The nil leaves the slot empty, the second
// leaves the first part in it, and no registration touches another slot.
// PREVENTS: a second registration silently replacing the part the pages read,
// and a nil part mounting routes that panic on the first request.
func TestSecondPartRegistrationPanics(t *testing.T) {
	names := partNames()
	require.Len(t, partRegistrations, len(names), "every part has one registration")

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			borrowBuildParts(t)

			register, ok := partRegistrations[name]
			require.True(t, ok, "%s has no registration", name)
			bug := `BUG: fleetui: the part "` + name + `" of the data source `

			require.PanicsWithValue(t, bug+"is nil", func() { register(nil) })
			require.Equal(t, Parts{}, buildParts.set, "a refused nil leaves the slot empty")

			register(fixedSource{name: "first"})
			require.PanicsWithValue(t, bug+"is registered twice", func() { register(fixedSource{name: "second"}) })

			set := reflect.ValueOf(buildParts.set)
			for _, member := range names {
				held := set.FieldByName(member)
				if member == name {
					assert.Equal(t, fixedSource{name: "first"}, held.Interface(), "the first part is kept")
					continue
				}
				assert.True(t, held.IsNil(), "%s was filled by the registration of %s", member, name)
			}
		})
	}
}

// TestReadSnapshotBuiltinViewsWithoutViewsPart reads the snapshot and asks for
// pages while the views part is left out, and while it fails.
//
// VALIDATES: AC-8 -- the snapshot stands and holds the state of the declared
// views. A built-in view an address names is drawn, and an address that names
// another view answers 200 under the default one, with the state in a line above
// the tree, on a whole page and on a navigation. No line shows for a view that
// resolves.
// PREVENTS: every fleet page failing with the views part, and an operator whose
// address names a declared view locked out of the page while the part is gone.
func TestReadSnapshotBuiltinViewsWithoutViewsPart(t *testing.T) {
	for _, tc := range withoutViews {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newTestSource())
			parts.ViewsPart = tc.part

			snapshot, err := ReadSnapshot(t.Context(), parts)
			require.NoError(t, err)
			assert.Len(t, snapshot.Views, len(testDevices()))
			_, given := snapshot.TreeViews.Value()
			assert.False(t, given)
			require.NotNil(t, snapshot.TreeViews.missing())
			assert.Contains(t, snapshot.TreeViews.missing().Words(), tc.words)

			for view, drawn := range map[string]string{fieldVersion: fieldVersion, "customer": TreeViewDefault} {
				target := pathEstate + "?view=" + view
				request, err := NewPageRequest(t.Context(), parts, testAddress(t, target), testUser)
				require.NoError(t, err)
				assert.Equal(t, drawn, request.treeView.Name, "the tree of %s", target)

				handler := &fleetHandler{source: parts, pages: &pageRegistry{}}
				for _, header := range [][]string{nil, {headerHTMXRequest, htmxTrue, headerHTMXType, htmxPartial}} {
					answer := getFleet(t, handler, target, header...)
					assert.Equal(t, http.StatusOK, answer.Code, "%s", target)
					body := answer.Body.String()
					assert.Contains(t, body, tc.class)
					assert.Contains(t, body, tc.words)

					lines := treeMissingLine.FindAllString(body, -1)
					if drawn == view {
						assert.Empty(t, lines, "%s resolves, so nothing is said above the tree", target)
						continue
					}
					require.Len(t, lines, 1, "%s says above the tree why its view is not drawn", target)
					assert.Contains(t, lines[0], tc.class)
					assert.Contains(t, lines[0], tc.words)
				}
			}
		})
	}
}

// TestRefusedPartAnswersThePage asks for the Access page while the access part
// answers, and while it refuses the account.
//
// VALIDATES: a refusal of one of the parts partFact asks answers 200, with the
// words of the refusal in place of the rows.
// PREVENTS: a part that refuses one account taking the whole page with it, and
// a page that shows a profile to an account that may not read it.
func TestRefusedPartAnswersThePage(t *testing.T) {
	const (
		target = "/fleet/admin/" + tabAdminAccess + "/"
		row    = `class="fleet-table-row`
	)

	_, refusal := refusingAccess{}.AccessProfiles(t.Context())
	require.Equal(t, http.StatusForbidden, refusalStatus(refusal), "the error is a refusal of the account")

	whole := getFleet(t, manageHandler(), target)
	require.Equal(t, http.StatusOK, whole.Code)
	require.Contains(t, whole.Body.String(), row)
	require.NotContains(t, whole.Body.String(), refusedAccessWords)

	handler := manageHandler()
	handler.source.AccessPart = refusingAccess{}
	refused := getFleet(t, handler, target)
	assert.Equal(t, http.StatusOK, refused.Code)
	assert.Contains(t, refused.Body.String(), refusedAccessWords)
	assert.Contains(t, refused.Body.String(), "fleet-failed-access")
	assert.NotContains(t, refused.Body.String(), row)
}

// enabledPatterns answers the pattern of each fleet route the hub would mount.
func enabledPatterns() []string {
	var enabled []string
	for _, route := range fleetRoutes() {
		if route.Enabled() {
			enabled = append(enabled, route.Pattern)
		}
	}

	return enabled
}

// TestEstatePartRequiredToMount asks the registered fleet routes whether the
// hub would mount them, over the build's slots with every part but the estate
// one, with every part, and with the estate part alone. Then it asks NewRoutes
// for the routes over a set without an estate part.
//
// VALIDATES: no fleet route mounts, not even a prototype-only one, while the
// estate part is not registered, whatever other part is. With it the routes
// mount over the registered parts, and the prototype-only ones only when the
// event part is a Stepper. NewRoutes refuses a nil set and a set with no
// estate part.
// PREVENTS: a build that links one back end's part serving pages with no
// estate behind them.
func TestEstatePartRequiredToMount(t *testing.T) {
	source := steppedFixedSource{fixedSource{name: "estate"}}

	t.Run("every part but the estate", func(t *testing.T) {
		borrowBuildParts(t)
		for name, register := range partRegistrations {
			if name != "EstatePart" {
				register(source)
			}
		}

		_, mounts := buildParts.registered()
		assert.False(t, mounts)
		assert.Empty(t, enabledPatterns())
		assert.PanicsWithValue(t, "BUG: fleetui: a fleet route was built with no estate part registered",
			func() { mountedSource() })
	})

	t.Run("every part", func(t *testing.T) {
		borrowBuildParts(t)
		for _, register := range partRegistrations {
			register(source)
		}

		set, mounts := buildParts.registered()
		require.True(t, mounts)
		assert.Equal(t, partsOf(source), set)
		assert.Equal(t, partsOf(source), mountedSource(), "a route is built over the registered parts")
		assert.ElementsMatch(t, fleetPatterns, enabledPatterns())
	})

	t.Run("the estate part alone", func(t *testing.T) {
		borrowBuildParts(t)
		MustRegisterEstatePart(source)

		enabled := enabledPatterns()
		assert.Len(t, enabled, len(fleetPatterns)-2)
		assert.NotContains(t, enabled, stepPattern, "no event part, so nothing to step")
		assert.NotContains(t, enabled, holdPattern, "no event part, so nothing to hold")
	})

	t.Run("NewRoutes", func(t *testing.T) {
		incomplete := partsOf(source)
		incomplete.EstatePart = nil

		assert.PanicsWithValue(t, "BUG: fleetui: NewRoutes was given no data source",
			func() { NewRoutes(nil, testUser) })
		assert.PanicsWithValue(t, "BUG: fleetui: NewRoutes was given a data source with no estate part",
			func() { NewRoutes(incomplete, testUser) })
	})
}

// Design: docs/architecture/fleet-interface.md -- what the registry walk is shown of this package
// Related: absent_walk_test.go -- the registry walk, in the external test package
//
// The sample source imports this package, so the walk that serves it lives in
// the external test package. This file shows that package the registries, which
// are private, and builds the routes over a page registry of the test's own.

package fleetui

import (
	"maps"
	"net/http"
	"slices"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/web"
)

// The patterns the registry walk asks. Every other declared route draws no
// page.
const (
	WalkShellPattern    = shellPattern
	WalkFragmentPattern = fragmentPattern
)

// WalkGalleryTab is the administration page that shows the component gallery.
const WalkGalleryTab = activityTabStates

// WalkEntry is one entry of a registry that is held by kind of object: a page
// or a tab by its tab name, a dashboard card by its card name.
type WalkEntry struct {
	Kind ObjectKind
	Name string
}

// WalkRegistry is every registry entry the walk has to reach.
type WalkRegistry struct {
	Pages         []WalkEntry
	Tabs          []WalkEntry
	Cards         []WalkEntry
	Fragments     []string
	FragmentKinds map[string]FragmentKind
	// Levels holds the key of each registered tree level.
	Levels []string
}

// BuildWalkRegistry answers the entries of the registries of this build.
func BuildWalkRegistry() WalkRegistry {
	fragmentKinds := make(map[string]FragmentKind, len(registeredFragments.fragments))
	for name, entry := range registeredFragments.fragments {
		fragmentKinds[name] = entry.kind
	}
	registry := WalkRegistry{
		Fragments:     slices.Sorted(maps.Keys(registeredFragments.fragments)),
		FragmentKinds: fragmentKinds,
		Levels:        slices.Sorted(maps.Keys(treeLevels.levels)),
	}
	for key := range registeredPages.pages {
		registry.Pages = append(registry.Pages, WalkEntry{Kind: key.kind, Name: key.tab})
	}
	slices.SortFunc(registry.Pages, compareWalkEntries)

	for _, kind := range []ObjectKind{ObjectEstate, ObjectGroup, ObjectDevice, ObjectTasks, ObjectAdmin} {
		for _, tab := range Tabs(kind) {
			registry.Tabs = append(registry.Tabs, WalkEntry{Kind: kind, Name: tab.Name})
		}
		for _, card := range dashboardCards.of(kind) {
			registry.Cards = append(registry.Cards, WalkEntry{Kind: kind, Name: card.Name})
		}
	}

	return registry
}

// compareWalkEntries orders entries by kind, then by name.
func compareWalkEntries(a, b WalkEntry) int {
	if a.Kind != b.Kind {
		return int(a.Kind) - int(b.Kind)
	}
	if a.Name < b.Name {
		return -1
	}
	if a.Name > b.Name {
		return 1
	}

	return 0
}

// WalkPatterns answers the pattern of every declared route.
func WalkPatterns() []string {
	patterns := make([]string, 0, len(declaredRoutes))
	for index := range declaredRoutes {
		patterns = append(patterns, declaredRoutes[index].pattern)
	}

	return patterns
}

// WalkLevelValue answers the value view has for the tree level key, or false
// for a device that has none.
func WalkLevelValue(key string, view *DeviceView) (string, bool) {
	return levelOf(key).Value(view)
}

// WalkFragment is one fragment registered in a test walk's own registry.
type WalkFragment struct {
	Name  string
	Kind  FragmentKind
	Build FragmentBuilder
}

// WalkFragmentJSON wraps data as a JSON fragment response for test walks.
func WalkFragmentJSON(data any) templ.Component {
	return fragmentJSON(data)
}

// NewPageRoutes answers the page route and the fragment route over a registry
// that holds pages alone, wrapped as NewRoutes wraps them.
func NewPageRoutes(source *Parts, account string, pages ...Page) http.Handler {
	return NewFragmentRoutes(source, account, pages)
}

// NewFragmentRoutes answers the page route and the fragment route over
// registries that hold pages and fragments alone, for tests of the walk.
func NewFragmentRoutes(source *Parts, account string, pages []Page, fragments ...WalkFragment) http.Handler {
	pageReg := &pageRegistry{pages: make(map[pageKey]Page, len(pages))}
	for _, page := range pages {
		pageReg.pages[pageKey{kind: page.Kind, tab: page.Tab}] = page
	}
	fragReg := &fragmentRegistry{fragments: make(map[string]registeredFragment, len(fragments))}
	for _, fragment := range fragments {
		fragReg.fragments[fragment.Name] = registeredFragment{kind: fragment.Kind, build: fragment.Build}
	}

	handler := newFleetHandler(source)
	handler.pages = pageReg
	handler.fragments = fragReg

	mux := http.NewServeMux()
	mux.Handle(shellPattern, withViewer(web.RouteDeps{}, handler))
	mux.Handle(fragmentPattern, withViewer(web.RouteDeps{}, http.HandlerFunc(handler.serveFragment)))

	return web.AccountMiddleware(account, mux)
}

// WalkValue answers the value of a fact, or the zero of its type for a missing
// one, and whether it is given. The walk changes the facts of an answer field
// by field, and the fields of a fact are private.
func (fact Fact[T]) WalkValue() (any, bool) {
	value, given := fact.Value()

	return value, given
}

// WalkGiven answers a given fact of the same type that holds value, which MUST
// be of the type WalkValue answers.
func (fact Fact[T]) WalkGiven(value any) any {
	held, fits := value.(T)
	if !fits {
		panic("BUG: fleetui: the registry walk gave a fact a value of another type")
	}

	return Given(held)
}

// WalkNotAvailable answers the text of a part this hub does not have.
func WalkNotAvailable(part string) Shown {
	return notAvailableFact[string](part).Shown(func(text string) string { return text })
}

// WalkFailed answers the text of a part that answered err.
func WalkFailed(part string, err error) Shown {
	return failedFact[string](part, err).Shown(func(text string) string { return text })
}

// WalkNotAvailableWords is the sentence of a part this hub does not have.
const WalkNotAvailableWords = wordNotAvailable

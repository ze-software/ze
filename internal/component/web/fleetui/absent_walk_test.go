// Design: docs/architecture/fleet-interface.md -- the registry walk over every page with one part missing
// Related: absent_walk_parts_test.go -- the parts it serves: passed on, changed or failing
// Related: absent_walk_places_test.go -- the places it cuts an answer into
// Related: absent_walk_judge_test.go -- the judgment of an answer without one part
// Related: absent_walk_faults_test.go -- the pages that prove the judgment
// Related: absent_walk_named_test.go -- the places the walk must judge for each part
// Related: export_test.go -- the registries of the package, and routes over a page registry of the test
// Related: gallery_links_test.go -- the other test that serves the sample through NewRoutes
//
// The walk holds no list of pages. It reads the registries, asks for every
// page, tab, card and fragment they hold, and follows the links of each answer.
// Then it asks for the same addresses again with one part of the data source
// changed, left out or failing. A place that changes came from that part, so
// without the part it must hold the not-available state, or the error.
//
// Every part is judged at every place, but for the rows of walkExemptions. Two
// things the walk does not open. The node of a tree level whose part gave no
// answer: no page of a whole run links to it, and TestAbsentLevelTitleCrumbAndCard
// opens it. A filter or a sort over a missing part: no page carries one, and
// TestAbsentPartFilterAndSortRefused proves that each is refused. The walk judges
// the controls that would lead to one: the menu of versions, the headers that
// sort, the legend of the Software card and the choices of the Busiest devices
// card.

package fleetui_test

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/component/web/fleetui/sample"
	"github.com/ze-software/ze/internal/core/opererr"
)

// walkExemption excuses the places of one part that show no state by rule. A
// row with a part and a reason alone excuses the whole part, which then needs
// no place at all.
type walkExemption struct {
	part string
	// kind is the kind of the places. Empty is every kind.
	kind walkKind
	// within is part of the name of the places. Empty is every name.
	within string
	// under starts the name of the place directly around the places, without
	// the places around that one. Empty is any place.
	under string
	// reads lists the words the place may say without the part. It says one
	// of them and nothing else. Empty is anything.
	reads []string
	// says lists the words the place says without the part: all of them, and
	// no other. It is for a fact of another part that shows there in place of
	// the state, so a place that lost the fact is refused. Empty is anything.
	says []string
	// silent says that the place says no word at all without the part: one
	// that says any is not excused.
	silent bool
	// gone says that the places are marks, whose absence is their state: one
	// that is drawn without the part is refused, whatever it says.
	gone bool
	// undrawn says that the places are not drawn at all without the part. One that
	// is still drawn is not excused, whatever it says.
	undrawn bool
	reason  string
}

// walkStateWords answers the word of every display state of a device.
func walkStateWords() []string {
	words := []string{}
	for _, state := range fleetui.DisplayStates() {
		words = append(words, fleetui.DisplayStatus(state).Word)
	}

	return words
}

// walkOfflineHardware is what the Hardware section of core-par-02, the offline
// device of the walk, says without the device view part: the hardware of its
// inventory, and when it was reported.
var walkOfflineHardware = []string{
	"Hardware",
	"The device is offline. These values were reported before it was last seen, 22 minutes ago (2026-11-18 14:38:00 UTC).",
	"processor", "32 cores, 2.9 GHz (sample)",
	"memory", "128 GiB ECC, no error reported",
	"network interface", "2 x 25 Gbit/s bonded, 2 x 25 Gbit/s",
	"storage", "2 x 480 GB solid state, mirrored, healthy, 5% worn",
	"temperature", "Inlet, 29 C",
}

// walkExemptions is the exemption table of the interface. A row nothing uses
// fails the test.
//
// The walk opens the address of a value of each tree level. It does not open the
// node of a level whose part gave no answer, because no page of a whole run links
// to it: TestAbsentLevelTitleCrumbAndCard does. No page the walk opens carries a
// filter or a sort over a missing part, so TestAbsentPartFilterAndSortRefused
// alone proves that each is refused. The walk judges the controls that lead to
// one: the menu of versions, the headers that sort and the choices of the Busiest
// devices card.
var walkExemptions = []walkExemption{
	{part: "activity", kind: walkBadge, gone: true, reason: "a missing alarm badge claims nothing"},
	{part: "activity", kind: walkSpinner, gone: true, reason: "a missing spinner claims nothing"},
	{part: "activity", kind: walkState, within: " > level ", reads: walkStateWords(), reason: "with no spinner in it, the icon of a row says the state alone"},
	{part: "activity", kind: walkState, under: `level "estate"`, silent: true, reason: "the estate has no state word, and the one text of its icon is the spinner's"},
	{part: "activity", kind: walkState, under: `level "group/`, silent: true, reason: "a group has no state word, and the one text of its icon is the spinner's"},
	{part: "inventory-health", kind: walkLine, within: `"device more than one version behind"`, reads: []string{"device more than one version behind"}, reason: "a scope with no old software gets the line only without the part, and TestAttentionCardNamesPartsNotAsked reads it"},
	{part: "rollout", kind: walkLine, within: `"rollout paused"`, reads: []string{"rollout paused"}, reason: "the changed run has no paused rollout, and TestAttentionCardNamesPartsNotAsked reads the line"},
	{part: "inventory-health", kind: walkState, reads: []string{"Unknown", "A task is running. Unknown"}, reason: "a device with no health report is Unknown"},
	{part: "inventory-health", kind: walkLegend, within: `card "Devices"`, reason: "the donut counts the display states"},
	{part: "inventory-health", kind: walkDonut, within: `card "Devices"`, reason: "the donut counts the display states"},
	{part: "inventory-health", kind: walkTreeColor, reason: "a tree count over an Unknown device keeps the warning color"},
	{part: "inventory-health", kind: walkCard, within: ` > card "Management"`, says: []string{"Management"}, reason: "with no management address the card has no link to the device's own interface, and the row of the address holds the state"},
	{part: "views", kind: walkCard, within: `page > card "Devices"`, reason: "without views, no default saved filter narrows the estate devices table, so the card's selection count and bulk filter reflect all devices"},
	{part: "views", kind: walkCount, within: `page > card "Devices" > count`, reason: "without views, no default saved filter narrows the estate devices table, so the pager shows all devices"},
	{part: "views", kind: walkCount, within: `page > card "Devices" > filter > count "Filter"`, reason: "without views, no default saved filter narrows the estate devices table, so the match count shows all devices"},
	{part: "views", kind: walkMenu, within: `page > card "Devices" > filter > menu "State"`, reason: "without views, no default saved filter is active, so Any state omits the empty q preservation parameter"},
	{part: "views", kind: walkMenu, within: `page > card "Devices" > filter > menu "Label"`, reason: "without views, no default saved filter narrows the estate devices table, so the assisted Label menu covers all devices without the default filter"},
	{part: "views", kind: walkMenu, within: `page > card "Devices" > filter > menu "Version"`, reason: "without views, no default saved filter is active, so the Version menu carries unfiltered terms without the empty q preservation parameter"},
	{part: "views", kind: walkFilter, within: `page > card "Devices" > filter`, reason: "without views, no default saved filter fills the estate devices query box"},
	{part: "views", kind: walkTable, within: `page > card "Devices" > table "Devices"`, reason: "without views, no default saved filter narrows the estate devices table rows"},
	{part: "views", kind: walkSort, within: `page > card "Devices" > table "Devices" > sort`, reason: "without views, no default saved filter is carried in the estate devices sort links"},
	{part: "views", kind: walkConfirm, within: `page > card "Devices" > filter > confirm "Save the filter"`, undrawn: true, reason: "without views, no default saved filter fills the estate devices query box, so Save has no filter to ask a name for"},
	{part: "device-view", within: ` > card "Hardware" > card "Hardware"`, says: walkOfflineHardware, reason: "the hardware is the inventory part's, and only the answer of the device view part puts the offline state in its place"},
	{part: "label-edit", kind: walkPendingBar, silent: true, reason: "without label-edit, the pending change bar is not drawn"},
	{part: "events", reason: "the pages work without live updates, and only a sample script can be stepped"},
}

// walkRoutesWithoutPage names each declared route the walk does not ask, with
// the reason.
var walkRoutesWithoutPage = map[string]string{
	"GET /fleet/assets/":         "the styles and scripts show no part",
	"GET /fleet/events":          "the event stream names regions and shows no part",
	"POST /fleet/action/":        "an action answers a toast, and each has a test of its own",
	"POST /fleet/console/":       "a console command draws no page",
	"GET /fleet/export/audit":    "the audit export draws no page",
	"POST /fleet/prototype/step": "the script of the sample draws no page",
	"POST /fleet/prototype/hold": "the script of the sample draws no page",
}

// walkCountOfNothing is the label of the count beside the target filter of the
// new rollout form. It is always empty: the preview states what the target
// matches.
const walkCountOfNothing = `page > card > count "Filter"`

// walkCardFragment is the fragment whose item names a dashboard card.
const walkCardFragment = "dashboard-card"

// walkDataFragmentProofs names the test that proves every answer of each
// fragment registered with FragmentData. Every registered data fragment must
// appear here, and every entry here must name a registered data fragment.
var walkDataFragmentProofs = map[string]string{
	"dashboard-chart": "TestChartAnswerNamesTheMissingPart",
}

// The runs a finding is made in.
const (
	walkRunWhole   = "whole"
	walkRunSecond  = "second whole run"
	walkRunLeftOut = "left out"
	walkRunFailing = "failing"
)

// walkFinding is one thing the walk refuses.
type walkFinding struct {
	part    string
	run     string
	address string
	place   string
	problem string
}

// String answers the finding as a failure of the test prints it.
func (finding walkFinding) String() string {
	return fmt.Sprintf("part %q, %s: %s\n  address: %s\n  place: %s",
		finding.part, finding.run, finding.problem, finding.address, finding.place)
}

// walkAnswer is the answer of one address.
type walkAnswer struct {
	address string
	// status is the status of the answer, 0 for a handler that panicked.
	status int
	// problem says why the answer shows no page. It is empty for one that
	// does.
	problem string
	// refused reports that a fragment answered a refusal in place of itself.
	refused bool
	// data reports that the answer is JSON from a FragmentData registration.
	data bool
	// body is what the places and the links were read from.
	body   string
	places walkPlaces
	links  []string
	asked  map[string]bool
}

// absentWalk is one walk. collect MUST run before the other methods, and
// changeAll before checkParts. It serves requests from many goroutines. Each
// method is called from one, but for checkPart, which checkParts runs in many.
type absentWalk struct {
	registry fleetui.WalkRegistry
	routes   func(*fleetui.Parts) http.Handler
	// source is the set of the sample, and parts the same set with every
	// part recorded.
	source *fleetui.Parts
	parts  *fleetui.Parts
	// objects are the pages' objects, the first of each kind being the one
	// the fragments are asked for. quiet is the device among them that has
	// nothing wrong, and diverged the one whose configuration diverged.
	objects    []fleetui.Address
	quiet      string
	diverged   string
	exempt     []walkExemption
	named      []walkNamed
	dataProofs map[string]string
	// follow says to ask for the addresses the answers hold too.
	follow bool

	// addresses are those of the whole run, in the order they were found,
	// and whole holds their answers.
	addresses []string
	whole     map[string]*walkAnswer
	reached   map[string]bool
	// labels says of each column, label and count whether an answer of a
	// whole run showed more than a 0 or a dash there.
	labels map[string]bool
	// excusedMu guards excused, which holds the rows of exempt in use.
	excusedMu sync.Mutex
	excused   map[int]bool
	unchanged *walkUnchanged
	requests  atomic.Int64
}

// newAbsentWalk answers a walk over source, whose devices supply the objects.
func newAbsentWalk(t *testing.T, source *fleetui.Parts) *absentWalk {
	t.Helper()

	walk := &absentWalk{
		registry: fleetui.BuildWalkRegistry(),
		routes:   func(parts *fleetui.Parts) http.Handler { return fleetui.NewRoutes(parts, "insecure") },
		source:   source, exempt: walkExemptions, named: walkNamedPlaces, dataProofs: walkDataFragmentProofs, follow: true,
		whole: map[string]*walkAnswer{}, reached: map[string]bool{}, labels: map[string]bool{},
		excused: map[int]bool{}, unchanged: &walkUnchanged{fields: map[string]bool{}},
	}

	walk.parts = source
	for _, name := range walkPartNames() {
		if name == walkEstatePart || name == "events" {
			// The event part stays the one that can be stepped.
			continue
		}
		walk.parts = walkSetPart(walk.parts, name, walk.part(name, walkPasses))
	}
	walk.choose(t)

	return walk
}

// part answers a part that stands for the part name of the source.
func (walk *absentWalk) part(name string, mode walkMode) *walkPart {
	return &walkPart{whole: walk.source, name: name, mode: mode, quiet: walk.quiet, unchanged: walk.unchanged}
}

// choose picks the objects of the walk: the estate, a group node of each
// registered tree level, one of a label and one of a missing label, a
// connected, an offline and a diverged device, the tasks and the
// administration.
func (walk *absentWalk) choose(t *testing.T) {
	t.Helper()

	snapshot, err := fleetui.ReadSnapshot(t.Context(), walk.source)
	require.NoError(t, err)

	var quiet, offline, diverged *fleetui.DeviceView
	for index := range snapshot.Views {
		view := &snapshot.Views[index]
		switch {
		case !view.Device.Connection.Connected:
			if offline == nil {
				offline = view
			}
		case view.Device.Config.State == fleetui.ConfigStateDiverged:
			if diverged == nil {
				diverged = view
			}
		case view.AlarmsOpen == fleetui.Given(0) && view.TasksActive == fleetui.Given(0):
			if quiet == nil {
				quiet = view
			}
		}
	}
	require.NotNil(t, quiet, "the source has a connected device with no alarm and no task")
	require.NotNil(t, offline, "the source has an offline device")
	require.NotNil(t, diverged, "the source has a diverged device")
	walk.quiet, walk.diverged = quiet.Device.Name, diverged.Device.Name

	group := func(level fleetui.GroupLevel) {
		walk.objects = append(walk.objects, fleetui.Address{Kind: fleetui.ObjectGroup, Group: []fleetui.GroupLevel{level}})
	}

	walk.objects = []fleetui.Address{{Kind: fleetui.ObjectEstate}}
	require.NotEmpty(t, quiet.Device.Labels, "%s has a label", walk.quiet)
	label := quiet.Device.Labels[0]
	group(fleetui.GroupLevel{Key: label.Key, Value: label.Value})
	for _, key := range walk.registry.Levels {
		// The offline device first: the state of another one depends on its
		// health, which a run changes.
		value, given := fleetui.WalkLevelValue(key, offline)
		if !given {
			value, given = fleetui.WalkLevelValue(key, quiet)
		}
		require.True(t, given, "a walked device has a value for the tree level %q", key)
		group(fleetui.GroupLevel{Key: key, Value: value})
	}
	missing := ""
	for _, held := range quiet.Device.Labels {
		if slices.ContainsFunc(snapshot.Views, func(view fleetui.DeviceView) bool {
			return !slices.ContainsFunc(view.Device.Labels, func(other fleetui.Label) bool { return other.Key == held.Key })
		}) {
			missing = held.Key
		}
	}
	require.NotEmpty(t, missing, "a device lacks a label of %s", walk.quiet)
	group(fleetui.GroupLevel{Key: missing, Missing: true})

	for _, view := range []*fleetui.DeviceView{quiet, offline, diverged} {
		walk.objects = append(walk.objects, fleetui.Address{Kind: fleetui.ObjectDevice, Device: view.Device.Name})
	}
	walk.objects = append(walk.objects, fleetui.Address{Kind: fleetui.ObjectTasks}, fleetui.Address{Kind: fleetui.ObjectAdmin})
}

// ask requests one address. A handler
// that panics answers no page, and the walk goes on. Markup that is byte for
// byte that of the first whole run is not read a second time.
func (walk *absentWalk) ask(ctx context.Context, routes http.Handler, address string) *walkAnswer {
	walk.requests.Add(1)

	asked := &walkAsked{parts: map[string]bool{}}
	answer := &walkAnswer{address: address, asked: asked.parts}
	request := httptest.NewRequestWithContext(
		context.WithValue(ctx, walkAskedKey{}, asked), http.MethodGet, address, http.NoBody)
	recorder := httptest.NewRecorder()

	func() {
		defer func() {
			if cause := recover(); cause != nil {
				answer.problem = fmt.Sprint("the handler panicked: ", cause)
			}
		}()
		routes.ServeHTTP(recorder, request)
	}()
	if answer.problem != "" {
		return answer
	}
	answer.status = recorder.Code
	if answer.status != http.StatusOK {
		answer.problem = "the status is " + strconv.Itoa(answer.status) + ": " + walkBrief(recorder.Body.String())
		return answer
	}

	answer.body = recorder.Body.String()
	contentType := recorder.Header().Get("Content-Type")
	isJSON := contentType == "application/json"
	_, kind, isFragment := walk.fragmentKind(address)
	if isFragment && kind == fleetui.FragmentData {
		if !isJSON {
			answer.problem = "a data fragment did not answer application/json (got " + contentType + ")"
			return answer
		}
		answer.data = true
		return answer
	}
	if isJSON {
		answer.problem = "a markup fragment or page answered application/json instead of markup"
		return answer
	}

	if whole := walk.whole[address]; whole != nil && whole.body == answer.body {
		answer.places, answer.links, answer.refused = whole.places, whole.links, whole.refused
		return answer
	}

	document, err := html.Parse(strings.NewReader(answer.body))
	if err != nil {
		answer.problem = "the markup does not parse: " + err.Error()
		return answer
	}
	answer.places = walkMarkup(document)
	answer.links = walkLinks(document)
	answer.refused = walkRefused(document)

	return answer
}

// askAll requests every address, as many at a time as the machine has
// processors, and answers in the order of addresses.
func (walk *absentWalk) askAll(ctx context.Context, routes http.Handler, addresses []string) []*walkAnswer {
	answers := make([]*walkAnswer, len(addresses))
	walkEach(len(addresses), func(index int) {
		answers[index] = walk.ask(ctx, routes, addresses[index])
	})

	return answers
}

// askAsking is askAll for a run whose part is there and answers something else.
// An address that asked the part nothing in the first whole run cannot show
// what it answers, so that address keeps its first answer.
func (walk *absentWalk) askAsking(ctx context.Context, routes http.Handler, part string, addresses []string) []*walkAnswer {
	answers := make([]*walkAnswer, len(addresses))
	walkEach(len(addresses), func(index int) {
		whole := walk.whole[addresses[index]]
		if whole != nil && !whole.asked[part] {
			answers[index] = whole
			return
		}
		answers[index] = walk.ask(ctx, routes, addresses[index])
	})

	return answers
}

// walkEach calls do for each index below count, as many at a time as the
// machine has processors, and returns when the last call has.
func walkEach(count int, do func(index int)) {
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), count) {
		workers.Go(func() {
			for index := next.Add(1) - 1; index < int64(count); index = next.Add(1) - 1 {
				do(int(index))
			}
		})
	}
	workers.Wait()
}

// collect makes the first whole run. It asks for every registry entry, then for
// each link and fragment address of the answers that has a new shape, until no
// answer holds one.
func (walk *absentWalk) collect(ctx context.Context) []walkFinding {
	findings := []walkFinding{}
	routes := walk.routes(walk.parts)
	seen := map[string]bool{}

	// bare holds the fragments asked without an item. One that refuses such
	// an address is reached by an item an answer names, or not at all.
	pending, bare := walk.seeds()
	for _, address := range pending {
		if shape, walked := walk.shape(address); walked {
			seen[shape] = true
		}
	}

	for len(pending) > 0 {
		answers := walk.askAll(ctx, routes, pending)
		pending = nil
		for _, answer := range answers {
			if answer.refused && bare[answer.address] {
				again := walk.onDiverged(answer.address)
				if shape, walked := walk.shape(again); walked && !seen[shape] {
					seen[shape], bare[again] = true, true
					pending = append(pending, again)
				}
				continue
			}
			if answer.refused {
				answer.problem = "an address the page itself draws is refused"
			}
			if answer.problem != "" {
				findings = append(findings, walkFinding{run: walkRunWhole, address: answer.address, problem: answer.problem})
				continue
			}

			walk.addresses = append(walk.addresses, answer.address)
			walk.whole[answer.address] = answer
			walk.reach(answer.address)
			walk.note(answer)

			if !walk.follow || walkGallery(answer.address) {
				continue
			}
			for _, link := range answer.links {
				if walkUnread(link) && !seen[link] {
					seen[link] = true
					findings = append(findings, walkFinding{
						run: walkRunWhole, address: answer.address, place: link, problem: "no page, fragment or named route has this address of the page",
					})
				}
				if shape, walked := walk.shape(link); walked && !seen[shape] {
					seen[shape] = true
					pending = append(pending, link)
				}
			}
		}
	}

	return append(findings, walk.unreached()...)
}

// seeds answers the addresses of every registry entry for each object, and
// which of them are fragments asked without an item.
func (walk *absentWalk) seeds() (addresses []string, bare map[string]bool) {
	bare = map[string]bool{}
	add := func(address string) {
		if !slices.Contains(addresses, address) {
			addresses = append(addresses, address)
		}
	}

	first := map[fleetui.ObjectKind]bool{}
	for index := range walk.objects {
		object := walk.objects[index]
		tabs := []string{}
		for _, entry := range slices.Concat(walk.registry.Tabs, walk.registry.Pages) {
			if entry.Kind == object.Kind {
				tabs = append(tabs, entry.Name)
			}
		}
		for _, tab := range tabs {
			object.Tab = tab
			add(object.String())
		}
		if len(tabs) == 0 {
			continue
		}

		if object.Device != "" && object.Device == walk.diverged {
			add(walk.openedDivergence().String())
		}
		if first[object.Kind] {
			continue
		}
		first[object.Kind] = true
		object.Tab = tabs[0]
		for _, name := range walk.registry.Fragments {
			address := fleetui.FragmentLink(name, object, "")
			bare[address] = true
			add(address)
		}
		for _, card := range walk.registry.Cards {
			if card.Kind == object.Kind {
				add(fleetui.FragmentLink(walkCardFragment, object, card.Name))
			}
		}
	}

	return addresses, bare
}

// openedDivergence answers the Config tab of the diverged device with its
// difference opened.
func (walk *absentWalk) openedDivergence() fleetui.Address {
	return fleetui.Address{
		Kind: fleetui.ObjectDevice, Device: walk.diverged, Tab: "config", View: fleetui.ViewParams{Sub: "divergence"},
	}
}

// onDiverged answers the address of a device's fragment for the diverged device
// with its difference opened, or the empty text for the fragment of another
// object. A fragment about a difference refuses a device that has none.
func (walk *absentWalk) onDiverged(address string) string {
	target, err := url.Parse(address)
	if err != nil {
		return ""
	}
	fragment, err := fleetui.ParseFragment(target)
	if err != nil {
		return ""
	}
	if fragment.Page.Kind != fleetui.ObjectDevice {
		return ""
	}

	return fleetui.FragmentLink(fragment.Name, walk.openedDivergence(), "")
}

// shape answers what tells an address apart from another that shows the same
// places: its object, tab, sub-view and whether a row is open, and for a
// fragment its name and the kind of its item. It answers false for an address
// that is no page and no fragment of an object of the walk.
func (walk *absentWalk) shape(address string) (string, bool) {
	target, err := url.Parse(address)
	if err != nil {
		return "", false
	}

	name, item := "", ""
	page, err := fleetui.ParseAddress(target)
	if err != nil {
		fragment, fragmentErr := fleetui.ParseFragment(target)
		if fragmentErr != nil {
			return "", false
		}
		// An item that names an object is told apart by the kind of object:
		// "ping/eth0" is a ping, and "group/site=lon/" a group.
		item = fragment.Item
		if end := strings.IndexAny(item, "/="); end >= 0 {
			item = item[:end]
		}
		page, name = fragment.Page, fragment.Name
	}

	object := walkObject(page)
	if !slices.ContainsFunc(walk.objects, func(held fleetui.Address) bool { return walkObject(held) == object }) {
		return "", false
	}
	if name != "" {
		// A fragment draws a region the pages of each object draw too, so one
		// object of each kind is enough.
		object = page.Kind.String()
	}

	return strings.Join([]string{name, item, object, page.Tab, page.View.Sub, strconv.FormatBool(page.View.Row != "")}, "|"), true
}

// walkObject answers the name of the object an address belongs to.
func walkObject(address fleetui.Address) string {
	return fleetui.Address{Kind: address.Kind, Group: address.Group, Device: address.Device, Tab: "-"}.String()
}

// reach records the registry entries an answered address shows.
func (walk *absentWalk) reach(address string) {
	target, err := url.Parse(address)
	if err != nil {
		return
	}
	if page, pageErr := fleetui.ParseAddress(target); pageErr == nil {
		walk.reached["page "+page.Kind.String()+"/"+page.Tab] = true
		return
	}
	if fragment, fragmentErr := fleetui.ParseFragment(target); fragmentErr == nil {
		walk.reached["fragment "+fragment.Name] = true
		if fragment.Name == walkCardFragment {
			walk.reached["card "+fragment.Page.Kind.String()+"/"+fragment.Item] = true
		}
	}
}

// unreached answers a finding for each registry entry no request reached.
func (walk *absentWalk) unreached() []walkFinding {
	entries := []string{}
	for _, entry := range slices.Concat(walk.registry.Tabs, walk.registry.Pages) {
		entries = append(entries, "page "+entry.Kind.String()+"/"+entry.Name)
	}
	for _, entry := range walk.registry.Cards {
		entries = append(entries, "card "+entry.Kind.String()+"/"+entry.Name)
	}
	for _, name := range walk.registry.Fragments {
		entries = append(entries, "fragment "+name)
	}
	slices.Sort(entries)

	findings := []walkFinding{}
	for _, entry := range slices.Compact(entries) {
		if !walk.reached[entry] {
			findings = append(findings, walkFinding{run: walkRunWhole, place: entry, problem: "no request reached this registry entry"})
		}
	}

	return findings
}

// walkPageOf answers the page of an address, which is the page itself or the
// one a fragment belongs to, or false for an address of neither.
func walkPageOf(target *url.URL) (fleetui.Address, bool) {
	if page, err := fleetui.ParseAddress(target); err == nil {
		return page, true
	}
	fragment, err := fleetui.ParseFragment(target)

	return fragment.Page, err == nil
}

// walkGallery reports whether an address belongs to the component gallery. Its
// data is fixed: its links name things the source may not have.
func walkGallery(address string) bool {
	target, err := url.Parse(address)
	if err != nil {
		return false
	}
	page, held := walkPageOf(target)

	return held && page.Kind == fleetui.ObjectAdmin && page.Tab == fleetui.WalkGalleryTab
}

// walkUnread reports whether a link cannot be read: it is no address at all, or
// a fleet address that is no page, no fragment and under no route of
// walkRoutesWithoutPage. A link that leaves the fleet interface can be read.
func walkUnread(link string) bool {
	target, err := url.Parse(link)
	if err != nil {
		return true
	}
	if target.Host != "" {
		return false
	}
	if !strings.HasPrefix(target.Path, walkRoutePath(fleetui.WalkShellPattern)) {
		return false
	}
	if _, held := walkPageOf(target); held {
		return false
	}
	for pattern := range walkRoutesWithoutPage {
		if strings.HasPrefix(target.Path, walkRoutePath(pattern)) {
			return false
		}
	}

	return true
}

// walkRoutePath answers the path of a route pattern, without its method.
func walkRoutePath(pattern string) string {
	_, path, _ := strings.Cut(pattern, " ")

	return path
}

// note records which labels an answer of a whole run gives a value. The
// gallery shows each state of a value on purpose, so it is not read.
func (walk *absentWalk) note(answer *walkAnswer) {
	if walkGallery(answer.address) {
		return
	}
	for _, place := range answer.places {
		if place.label != "" {
			walk.labels[place.label] = walk.labels[place.label] || !place.blank()
		}
	}
}

// changeAll makes one whole run with every part answering other values at once.
// It shows that a second whole run can be served at every address, and it gives
// a value to a label the first run left at 0.
func (walk *absentWalk) changeAll(ctx context.Context) []walkFinding {
	parts := walk.parts
	for _, name := range walkPartNames() {
		if name != walkEstatePart && name != "events" {
			parts = walkSetPart(parts, name, walk.part(name, walkChanges))
		}
	}

	findings := []walkFinding{}
	for _, answer := range walk.askAll(ctx, walk.routes(parts), walk.addresses) {
		if answer.problem != "" {
			findings = append(findings, walkFinding{run: walkRunSecond, address: answer.address, problem: answer.problem})
			continue
		}
		walk.note(answer)
	}

	for label, shows := range walk.labels {
		if !shows && label != walkCountOfNothing {
			findings = append(findings, walkFinding{
				run: walkRunSecond, place: label, problem: "every answer shows a 0 or a dash here, so its loss could not be seen",
			})
		}
	}
	for field := range walk.unchanged.fields {
		findings = append(findings, walkFinding{
			run: walkRunSecond, place: field, problem: "the changed part answers this value unchanged",
		})
	}

	return findings
}

// judgePart runs the walk with part changed, left out and failing, and judges
// each place that came from it. judged holds those places.
func (walk *absentWalk) judgePart(ctx context.Context, part string) (findings []walkFinding, judged map[walkJudged]bool) {
	judged = map[walkJudged]bool{}
	second := walk.routes(walkSetPart(walk.parts, part, walk.part(part, walkChanges)))
	leftOut := walk.routes(walkSetPart(walk.parts, part, nil))
	failing := walk.routes(walkSetPart(walk.parts, part, walk.part(part, walkFails)))

	changed := walk.askAsking(ctx, second, part, walk.addresses)
	without := walk.askAll(ctx, leftOut, walk.addresses)
	failed := walk.askAsking(ctx, failing, part, walk.addresses)
	for index, address := range walk.addresses {
		for _, run := range []struct {
			name string
			got  *walkAnswer
		}{{walkRunLeftOut, without[index]}, {walkRunFailing, failed[index]}} {
			found, places := walk.judge(part, run.name, changed[index], run.got)
			findings = append(findings, found...)
			for _, place := range places {
				judged[walkJudged{address: address, place: place}] = true
			}
		}
	}

	return findings, judged
}

// checkParts judges each part, several at a time, and answers what it found in
// the order of parts.
func (walk *absentWalk) checkParts(ctx context.Context, parts []string) [][]walkFinding {
	findings := make([][]walkFinding, len(parts))
	walkEach(len(parts), func(index int) {
		findings[index] = walk.checkPart(ctx, parts[index])
	})

	return findings
}

// checkPart judges one part: each place that came from it, that at least one did
// unless an exemption excuses the whole part, and that each named place is among
// them. Safe for concurrent use.
func (walk *absentWalk) checkPart(ctx context.Context, part string) []walkFinding {
	findings, judged := walk.judgePart(ctx, part)
	if len(judged) == 0 && !walk.excusesWhole(part) {
		findings = append(findings, walkFinding{part: part, run: walkRunLeftOut, problem: "no place came from this part"})
	}

	return append(findings, walk.unjudged(part, judged)...)
}

// unusedExemptions answers a finding for each exemption nothing used. It MUST run
// after checkPart ran for every part.
func (walk *absentWalk) unusedExemptions() []walkFinding {
	findings := []walkFinding{}
	for index, row := range walk.exempt {
		if walk.excused[index] {
			continue
		}
		findings = append(findings, walkFinding{part: row.part, place: string(row.kind), problem: "nothing uses this exemption: " + row.reason})
	}

	return findings
}

// walkUnnamedRoutes answers each pattern that is neither walked nor named, and
// each named one that no route has.
func walkUnnamedRoutes(patterns []string, named map[string]string) []string {
	walked := []string{fleetui.WalkShellPattern, fleetui.WalkFragmentPattern}
	wrong := []string{}
	for _, pattern := range patterns {
		if _, held := named[pattern]; !held && !slices.Contains(walked, pattern) {
			wrong = append(wrong, pattern)
		}
	}
	for pattern := range named {
		if !slices.Contains(patterns, pattern) {
			wrong = append(wrong, pattern)
		}
	}
	slices.Sort(wrong)

	return wrong
}

// walkBrief answers the start of a text on one line.
func walkBrief(text string) string {
	line := strings.Join(strings.Fields(text), " ")
	if len(line) > 200 {
		return line[:200] + "..."
	}

	return line
}

// walkLinkAttributes are the attributes that hold an address the browser or a
// fleet script asks for with GET.
var walkLinkAttributes = []string{
	"href", walkGet, "data-chart-url", "data-fleet-card", "data-fleet-section", "data-fleet-lazy",
}

// The attribute that asks for an address, and the element whose address its
// buttons ask for.
const (
	walkGet  = "hx-get"
	walkForm = "form"
)

// walkLinks answers the addresses a document holds, in order. The address of a
// form counts once per button that submits it, with the item the button sends:
// a form no button of the document submits is never asked for.
func walkLinks(document *html.Node) []string {
	const item = "item"

	links := []string{}
	forms := map[string]string{}
	for node := range document.Descendants() {
		if node.Data == walkForm {
			forms[walkAttribute(node, "id")] = walkAttribute(node, walkGet)
		}
		for _, key := range walkLinkAttributes {
			if node.Data == walkForm && key == walkGet {
				continue
			}
			if link := walkAttribute(node, key); link != "" {
				links = append(links, link)
			}
		}
	}
	for node := range document.Descendants() {
		if node.Data == "button" && !slices.Contains([]string{"button", "reset"}, walkAttribute(node, "type")) {
			address := walkSubmits(node, forms)
			if walkAttribute(node, "name") == item {
				address = walkWithItem(address, walkAttribute(node, "value"))
			}
			if address != "" {
				links = append(links, address)
			}
		}
		if node.Data == "select" && walkAttribute(node, "name") == item {
			for option := range node.Descendants() {
				if option.Data == "option" {
					links = append(links, walkWithItem(walkAttribute(node, walkGet), walkAttribute(option, "value")))
				}
			}
		}
	}

	return links
}

// walkSubmits answers the address of the form a button submits: the one it
// names, or the one around it. forms holds the address of each form by id. It
// answers the empty text for a button of no form, or of a form that posts.
func walkSubmits(button *html.Node, forms map[string]string) string {
	if form := walkAttribute(button, walkForm); form != "" {
		return forms[form]
	}
	for node := button.Parent; node != nil; node = node.Parent {
		if node.Data == walkForm {
			return walkAttribute(node, walkGet)
		}
	}

	return ""
}

// walkWithItem answers a fragment address with an item. It answers the empty
// text for no address, and an address it cannot parse as it is, which
// walkUnread then reports.
func walkWithItem(address, item string) string {
	target, err := url.Parse(address)
	if address == "" || err != nil {
		return address
	}
	query := target.Query()
	query.Set("item", item)
	target.RawQuery = query.Encode()

	return target.String()
}

// walkRefused reports whether a fragment is a refusal from its first element
// on: the state of an address that names nothing, a failure, or a toast.
func walkRefused(document *html.Node) bool {
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || slices.Contains([]string{"html", "head", "body"}, node.Data) {
			continue
		}
		for class := range strings.FieldsSeq(walkAttribute(node, "class")) {
			if slices.Contains([]string{"fleet-hero--failed", "fleet-hero--no-data", "fleet-toast--warning"}, class) {
				return true
			}
		}

		return false
	}

	return false
}

// requireNothingFound fails the test with every finding, sorted.
func requireNothingFound(t *testing.T, findings []walkFinding) {
	t.Helper()

	texts := make([]string, 0, len(findings))
	for _, finding := range findings {
		texts = append(texts, finding.String())
	}
	slices.Sort(texts)
	for _, text := range texts {
		t.Error(text)
	}
}

// TestEveryAbsentPartRendersNotAvailable walks the interface over the sample
// source once whole, then for each part with that part answering other values,
// left out, and failing.
//
// VALIDATES: every registered page, tab, card and fragment is asked for, every
// declared route is walked or named, and each place that came from a part
// holds the part's not-available state while the part is left out, and its
// error while it fails, with status 200 on every answer. Each place of
// walkNamedPlaces is drawn, and is among those judged for its part.
// PREVENTS: a page that shows a fact nobody answered as a normal value, a page
// no test visits, and an entry of the exemption table that outlives its reason.
func TestEveryAbsentPartRendersNotAvailable(t *testing.T) {
	source := sample.New(func() time.Time { return galleryClock })
	t.Cleanup(source.Close)
	walk := newAbsentWalk(t, source.Parts())

	assert.Empty(t, walkUnnamedRoutes(fleetui.WalkPatterns(), walkRoutesWithoutPage),
		"a declared route is walked, or named with the reason it draws no page")

	requireNothingFound(t, walk.collect(t.Context()))
	requireNothingFound(t, walk.changeAll(t.Context()))
	requireNothingFound(t, walk.undrawn())
	requireNothingFound(t, walk.checkDataFragments())

	parts := slices.DeleteFunc(walkPartNames(), func(name string) bool { return name == walkEstatePart })
	for index, findings := range walk.checkParts(t.Context(), parts) {
		part := parts[index]
		for _, run := range []string{walkRunLeftOut, walkRunFailing} {
			t.Run(part+"/"+run, func(t *testing.T) {
				requireNothingFound(t, slices.DeleteFunc(slices.Clone(findings), func(finding walkFinding) bool {
					return finding.run != run
				}))
			})
		}
	}
	requireNothingFound(t, walk.unusedExemptions())

	t.Logf("%d addresses, %d requests", len(walk.addresses), walk.requests.Load())
}

// walkTemplates is a template part with one template no device uses.
type walkTemplates struct{}

func (walkTemplates) Templates(context.Context) ([]fleetui.Template, error) {
	return []fleetui.Template{{Name: "core", Groups: []string{"core"}, Changed: galleryClock, Actor: "alice"}}, nil
}

// walkTestPart is the part the pages of the walk's own test read.
const walkTestPart = "template"

// walkTestContent answers a page of one card that reads the template part. Its
// "Right" value shows the state of a missing part. With faulty set, each other
// value is one fault the walk must refuse.
func walkTestContent(faulty bool) fleetui.PageBuilder {
	return func(ctx context.Context, request *fleetui.PageRequest) (templ.Component, error) {
		var templates []fleetui.Template
		missing := fleetui.WalkNotAvailable(walkTestPart)
		if part := request.Source.TemplatePart; part != nil {
			answer, err := part.Templates(ctx)
			if err != nil {
				missing = fleetui.WalkFailed(walkTestPart, err)
			}
			templates = answer
		}

		given := len(templates) > 0
		actor, news, right, zero := "", "No template is in use", missing, missing
		if given {
			actor = templates[0].Actor
			right, zero = fleetui.Own(actor), fleetui.Own("0")
			if templates[0].Devices > 0 {
				news = "A template is in use"
			}
		}
		// plain answers the actor, or a text that says nothing of the part.
		plain := func(text string) fleetui.Shown {
			if given {
				text = actor
			}

			return fleetui.Own(text)
		}

		items := []fleetui.ValueView{{Label: "Right", Text: right}}
		if faulty {
			items = append(items,
				fleetui.ValueView{Label: "Dash", Text: plain("")},
				fleetui.ValueView{Label: "Zero", Text: plain("0")},
				fleetui.ValueView{Label: "None", Text: plain("(none)")},
				fleetui.ValueView{Label: "Good news", Text: fleetui.Own(news)},
				fleetui.ValueView{Label: "Always zero", Text: zero},
			)
			if given {
				items = append(items, fleetui.ValueView{Label: "Vanished", Text: fleetui.Own(actor)})
			}
		}

		return fleetui.QuickInfo(fleetui.QuickInfoView{Card: fleetui.CardView{Title: "Walked", Span: 1}, Items: items}), nil
	}
}

// walkTestPanic is a page that asks its part without asking whether it is
// there.
func walkTestPanic(ctx context.Context, request *fleetui.PageRequest) (templ.Component, error) {
	if _, err := request.Source.Templates(ctx); err != nil {
		return nil, err
	}

	return fleetui.QuickInfo(fleetui.QuickInfoView{Card: fleetui.CardView{Title: "Asked", Span: 1}}), nil
}

// walkOneGroup is an assignment part that puts every device in one group, so
// no other value of the estate can take its place in the second whole run.
type walkOneGroup struct{ fleetui.AssignmentPart }

func (part walkOneGroup) Assignments(ctx context.Context) (map[string]fleetui.Assignment, error) {
	facts, err := part.AssignmentPart.Assignments(ctx)
	if err != nil {
		return nil, err
	}

	same := make(map[string]fleetui.Assignment, len(facts))
	for name, fact := range facts {
		same[name] = fleetui.Assignment{Group: fleetui.Given("core"), Template: fact.Template}
	}

	return same, nil
}

// walkTestMarkup answers a page of the estate whose content is what write
// answers. actor is the actor of the template part, or the empty text with
// state the mark of the missing part. devices is the count of its devices,
// which only the second whole run answers above 0.
func walkTestMarkup(write func(actor, state string, devices int) string) fleetui.Page {
	return fleetui.Page{Kind: fleetui.ObjectEstate, Tab: walkTestTab, Content: func(
		ctx context.Context, request *fleetui.PageRequest,
	) (templ.Component, error) {
		markup := write("", `<span class="fleet-not-available-template">`+fleetui.WalkNotAvailableWords+`</span>`, 0)
		if part := request.Source.TemplatePart; part != nil {
			templates, err := part.Templates(ctx)
			if err == nil {
				markup = write(templates[0].Actor, "", templates[0].Devices)
			} else {
				markup = write("", `<span class="fleet-failed-template">`+walkFailedWords+`</span>`, 0)
			}
		}

		return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
			_, err := io.WriteString(w, markup)

			return err
		}), nil
	}}
}

// walkTestTab is the tab of the pages of walkTestMarkup.
const walkTestTab = "devices"

// walkTestRefuses is a page that answers 404 without its part.
func walkTestRefuses(_ context.Context, request *fleetui.PageRequest) (templ.Component, error) {
	if request.Source.TemplatePart == nil {
		return nil, opererr.Wrap(fleetui.ErrObjectUnknown, "No such group.", "The test page has no part.", "open /fleet/")
	}

	return fleetui.QuickInfo(fleetui.QuickInfoView{Card: fleetui.CardView{Title: "Found", Span: 1}}), nil
}

// newTestWalk answers a walk over a page registry that holds pages alone, with
// no exemption and no named place, and with what its first two runs found.
func newTestWalk(t *testing.T, pages ...fleetui.Page) (walk *absentWalk, whole, second []walkFinding) {
	t.Helper()

	return newTestWalkOf(t, walkTestSetup{}, pages...)
}

// fragmentKind answers the registered name and FragmentKind of address if it
// is a registered fragment address.
func (walk *absentWalk) fragmentKind(address string) (string, fleetui.FragmentKind, bool) {
	target, err := url.Parse(address)
	if err != nil {
		return "", fleetui.FragmentKindUnspecified, false
	}
	fragment, err := fleetui.ParseFragment(target)
	if err != nil {
		return "", fleetui.FragmentKindUnspecified, false
	}
	kind, held := walk.registry.FragmentKinds[fragment.Name]

	return fragment.Name, kind, held
}

// checkDataFragments checks that every registered data fragment has an entry
// in dataProofs and every entry in dataProofs names a registered data fragment.
func (walk *absentWalk) checkDataFragments() []walkFinding {
	findings := []walkFinding{}
	for _, name := range slices.Sorted(maps.Keys(walk.registry.FragmentKinds)) {
		if walk.registry.FragmentKinds[name] != fleetui.FragmentData {
			continue
		}
		if walk.dataProofs[name] == "" {
			findings = append(findings, walkFinding{
				run: walkRunWhole, place: "fragment " + name,
				problem: "data fragment has no entry in walkDataFragmentProofs",
			})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(walk.dataProofs)) {
		if walk.registry.FragmentKinds[name] != fleetui.FragmentData {
			findings = append(findings, walkFinding{
				run: walkRunWhole, place: "fragment " + name,
				problem: "walkDataFragmentProofs names " + walk.dataProofs[name] + ", which is not a registered data fragment",
			})
		}
	}

	return findings
}

// walkTestSetup is what one walk of a test does that the others do not.
type walkTestSetup struct {
	// oneGroup puts walkOneGroup in place of the assignment part.
	oneGroup bool
	// follow asks for the links of the answers too. Most name a page the
	// registry of the test does not hold, so the first run then finds much.
	follow bool
	// fragments holds test fragments registered alongside pages.
	fragments []fleetui.WalkFragment
	// dataProofs overrides walkDataFragmentProofs for fragment kind tests.
	dataProofs map[string]string
}

// newTestWalkOf is newTestWalk with a setup.
func newTestWalkOf(
	t *testing.T, setup walkTestSetup, pages ...fleetui.Page,
) (walk *absentWalk, whole, second []walkFinding) {
	t.Helper()

	source := sample.New(func() time.Time { return galleryClock })
	t.Cleanup(source.Close)
	parts := source.Parts()
	parts.TemplatePart = walkTemplates{}
	if setup.oneGroup {
		parts.AssignmentPart = walkOneGroup{AssignmentPart: parts.AssignmentPart}
	}

	walk = newAbsentWalk(t, parts)
	walk.exempt, walk.named, walk.dataProofs = nil, nil, setup.dataProofs
	// The pages of the test are those of the estate and of its groups.
	walk.follow = setup.follow
	walk.objects = slices.DeleteFunc(walk.objects, func(object fleetui.Address) bool {
		return object.Kind != fleetui.ObjectEstate && object.Kind != fleetui.ObjectGroup
	})
	walk.routes = func(parts *fleetui.Parts) http.Handler {
		return fleetui.NewFragmentRoutes(parts, "insecure", pages, setup.fragments...)
	}
	fragmentKinds := make(map[string]fleetui.FragmentKind, len(setup.fragments))
	fragmentNames := make([]string, 0, len(setup.fragments))
	for _, frag := range setup.fragments {
		fragmentNames = append(fragmentNames, frag.Name)
		fragmentKinds[frag.Name] = frag.Kind
	}
	slices.Sort(fragmentNames)
	walk.registry = fleetui.WalkRegistry{
		Levels:        walk.registry.Levels,
		Fragments:     fragmentNames,
		FragmentKinds: fragmentKinds,
	}
	for _, page := range pages {
		walk.registry.Pages = append(walk.registry.Pages, fleetui.WalkEntry{Kind: page.Kind, Name: page.Tab})
	}

	whole = walk.collect(t.Context())
	second = walk.changeAll(t.Context())

	return walk, whole, second
}

// walkFoundValues answers the label of each value of the test page the findings
// of one run name, sorted.
func walkFoundValues(findings []walkFinding, run string) []string {
	labels := []string{}
	for _, finding := range findings {
		if finding.run != run {
			continue
		}
		if _, label, found := strings.Cut(finding.place, `card "Walked" > value "`); found {
			labels = append(labels, strings.TrimSuffix(label, `"`))
		}
	}
	slices.Sort(labels)

	return slices.Compact(labels)
}

// TestAbsentPartWalkFindsAPlainValue walks pages with known faults, over a page
// registry of its own.
//
// VALIDATES: the walk refuses a dash, a 0, "(none)", a place that vanished and
// good news that only the second whole run shows to come from the part, both
// while the part is left out and while it fails. It refuses a page that
// panics, a value that is 0 in both whole runs, a registry entry no request
// reached, a link of a page that is no address, a page that answers 404, a
// value that is empty in both whole runs, a route nobody named, a changed part
// that leaves a value as it was,
// a named place that no answer draws or that did not come from its part, and
// an exemption nothing needs any more. Of two places it refuses the faulty one
// alone, and an exemption that names a place hides no finding of another. The
// walk asks for the address of a form only as a button of the page sends it.
// PREVENTS: a walk that passes because it looks at nothing.
func TestAbsentPartWalkFindsAPlainValue(t *testing.T) {
	const devices, alarms = walkTestTab, "alarms"

	page := func(faulty bool) fleetui.Page {
		return fleetui.Page{Kind: fleetui.ObjectEstate, Tab: devices, Content: walkTestContent(faulty)}
	}

	t.Run("a plain value", func(t *testing.T) {
		walk, whole, second := newTestWalk(t, page(true))
		assert.Empty(t, whole)

		want := []string{"Dash", "Good news", "None", "Vanished", "Zero"}
		findings := walk.checkPart(t.Context(), walkTestPart)
		assert.Equal(t, want, walkFoundValues(findings, walkRunLeftOut))
		assert.Equal(t, want, walkFoundValues(findings, walkRunFailing))
		assert.Equal(t, []string{"Always zero"}, walkFoundValues(second, walkRunSecond))
	})

	t.Run("a page that shows the state", func(t *testing.T) {
		walk, whole, second := newTestWalk(t, page(false))
		assert.Empty(t, whole)
		assert.Empty(t, walkFoundValues(second, walkRunSecond))
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))

		walk.exempt = []walkExemption{{part: walkTestPart, kind: walkValue, reason: "nothing uses it"}}
		assert.Len(t, walk.unusedExemptions(), 1, "an exemption nothing used")
	})

	t.Run("an exemption that is needed", func(t *testing.T) {
		walk, _, _ := newTestWalk(t, page(true))
		walk.exempt = []walkExemption{{part: walkTestPart, kind: walkValue, reason: "the test page"}}
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))
		assert.Empty(t, walk.unusedExemptions())
	})

	t.Run("one place of two", func(t *testing.T) {
		both := []string{walkRunLeftOut, walkRunFailing}
		const first, second = "First", "Second"
		// cards answers a page of two cards that show the actor. Without the part
		// each holds its state, but for the faulty ones, which hold nothing.
		cards := func(faulty ...string) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				markup := ""
				for _, name := range []string{first, second} {
					held := actor + state
					if slices.Contains(faulty, name) {
						held = actor
					}
					markup += `<section class="fleet-card" aria-label="` + name + `">` + held + `</section>`
				}

				return markup
			})
		}

		walk, _, _ := newTestWalk(t, cards(first, second))
		findings := walk.checkPart(t.Context(), walkTestPart)
		assert.Len(t, findings, 4, "each card, once in each run: %v", findings)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, `card "`+first+`"`), "%s: %v", run, findings)
			assert.True(t, walkFound(findings, run, `card "`+second+`"`), "%s: %v", run, findings)
		}

		walk.exempt = []walkExemption{{part: walkTestPart, kind: walkCard, within: `card "` + first + `"`, reason: "the test page"}}
		findings = walk.checkPart(t.Context(), walkTestPart)
		assert.Len(t, findings, 2, "an exemption that names a card hides no other card: %v", findings)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, `card "`+second+`"`), "%s: %v", run, findings)
		}

		walk, _, _ = newTestWalk(t, cards(second))
		findings = walk.checkPart(t.Context(), walkTestPart)
		assert.Len(t, findings, 2, "the faulty card, once in each run: %v", findings)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, `card "`+second+`"`), "%s: %v", run, findings)
			assert.False(t, walkFound(findings, run, `card "`+first+`"`), "%s: %v", run, findings)
		}
	})

	t.Run("a page that panics", func(t *testing.T) {
		walk, whole, _ := newTestWalk(t, fleetui.Page{Kind: fleetui.ObjectEstate, Tab: alarms, Content: walkTestPanic})
		assert.Empty(t, whole)

		findings := walk.checkPart(t.Context(), walkTestPart)
		assert.True(t, slices.ContainsFunc(findings, func(finding walkFinding) bool {
			return finding.run == walkRunLeftOut && strings.Contains(finding.problem, "panicked")
		}), "%v", findings)
	})

	t.Run("an entry no request reached", func(t *testing.T) {
		_, whole, _ := newTestWalk(t, page(false),
			fleetui.Page{Kind: fleetui.ObjectDevice, Tab: "nowhere", Content: walkTestContent(false)})
		assert.True(t, slices.ContainsFunc(whole, func(finding walkFinding) bool {
			return finding.place == "page device/nowhere"
		}), "%v", whole)
	})

	t.Run("a named place", func(t *testing.T) {
		walk, _, _ := newTestWalk(t, page(false))
		walk.named = []walkNamed{{part: walkTestPart, within: `card "Walked" > value "Right"`}}
		assert.Empty(t, walk.undrawn())
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))

		walk.named = []walkNamed{{part: walkTestPart, within: `card "Gone"`}}
		assert.Len(t, walk.undrawn(), 1, "a place no answer draws")
		assert.Len(t, walk.checkPart(t.Context(), walkTestPart), 1, "a place that did not come from the part")
	})

	t.Run("the address of a form", func(t *testing.T) {
		document, err := html.Parse(strings.NewReader(`<form id="tools" hx-get="/tools"></form>
			<button form="tools" name="item" value="ping/eth0">Ping</button>
			<form hx-get="/search"><button type="button">Clear</button><button type="submit">Search</button></form>
			<form id="unused" hx-get="/unused"></form>`))
		require.NoError(t, err)
		assert.Equal(t, []string{"/tools?item=ping%2Feth0", "/search"}, walkLinks(document))
	})

	t.Run("a route nobody named", func(t *testing.T) {
		assert.Equal(t, []string{"GET /fleet/gone", "GET /fleet/new"},
			walkUnnamedRoutes([]string{fleetui.WalkShellPattern, "GET /fleet/new"}, map[string]string{"GET /fleet/gone": "it was removed"}))
	})

	t.Run("a page that answers 404", func(t *testing.T) {
		walk, whole, _ := newTestWalk(t, fleetui.Page{Kind: fleetui.ObjectGroup, Tab: devices, Content: walkTestRefuses})
		assert.Empty(t, whole)

		level := func(finding walkFinding) bool { return strings.Contains(finding.address, "/version=") }
		findings := walk.checkPart(t.Context(), walkTestPart)
		assert.True(t, slices.ContainsFunc(findings, level), "%v", findings)
		assert.True(t, slices.ContainsFunc(findings, func(finding walkFinding) bool {
			return !level(finding) && strings.Contains(finding.problem, "the status is 404")
		}), "the group of a label too: %v", findings)
	})

	t.Run("a part no page asks", func(t *testing.T) {
		const part = "label-edit"
		walk, _, _ := newTestWalk(t, page(false))
		assert.Len(t, walk.checkPart(t.Context(), part), 1, "no place came from it")

		walk.exempt = []walkExemption{{part: part, reason: "the test page"}}
		assert.Empty(t, walk.checkPart(t.Context(), part), "a part excused whole needs no place")
		assert.Empty(t, walk.unusedExemptions())
	})

	t.Run("a link that is no address", func(t *testing.T) {
		_, whole, _ := newTestWalkOf(t, walkTestSetup{follow: true}, walkTestMarkup(func(string, string, int) string {
			return `<a href="/fleet/nowhere/at/all/">A</a><a href="/%zz">B</a><a href="/fleet/assets/fleet.js">C</a><a href="https://192.0.2.1/">D</a>`
		}))
		unread := []string{}
		for _, finding := range whole {
			if finding.place != "" {
				unread = append(unread, finding.place)
			}
		}
		assert.ElementsMatch(t, []string{"/fleet/nowhere/at/all/", "/%zz"}, unread)
	})

	t.Run("a value that is always empty", func(t *testing.T) {
		_, _, second := newTestWalk(t, walkTestMarkup(func(string, string, int) string {
			return `<section class="fleet-card" aria-label="Walked"><div class="fleet-kv-row"><dt>Empty</dt><dd></dd></div></section>`
		}))
		assert.Equal(t, []string{"Empty"}, walkFoundValues(second, walkRunSecond))
	})

	t.Run("a value the second whole run leaves unchanged", func(t *testing.T) {
		_, _, second := newTestWalkOf(t, walkTestSetup{oneGroup: true}, page(false))
		assert.True(t, walkFound(second, walkRunSecond, "Assignments[].Group"), "%v", second)
	})

	t.Run("a changed part that changes nothing", func(t *testing.T) {
		first := []fleetui.Template{{Name: "core", Groups: []string{"core"}, Devices: 1, Changed: galleryClock, Actor: "alice"}}
		second := []fleetui.Template{{Name: "core", Devices: 2, Changed: galleryClock.Add(time.Hour), Actor: "alice"}}
		assert.Equal(t, []string{"Templates[].Actor"}, walkSame("Templates", reflect.ValueOf(first), reflect.ValueOf(second)))
	})
}

// TestDataFragmentsDeclareTheirKind verifies that every registered fragment
// declares whether it returns markup or data, and that the registry walk
// refuses mismatches between declared kind, response Content-Type, and proof
// table entries.
//
// VALIDATES: MustRegisterFragment panics when no kind is specified; the walk
// refuses a FragmentData answering HTML, a FragmentMarkup answering JSON, a
// FragmentData without a proof entry, and a proof entry without a FragmentData
// registration.
// PREVENTS: a data fragment silently escaping the walk's checks without an
// owning unit test or kind mismatch.
func TestDataFragmentsDeclareTheirKind(t *testing.T) {
	const devices = walkTestTab
	page := fleetui.Page{Kind: fleetui.ObjectEstate, Tab: devices, Content: walkTestContent(false)}
	markupBuilder := func(_ context.Context, _ *fleetui.PageRequest, _ string) (templ.Component, error) {
		return fleetui.QuickInfo(fleetui.QuickInfoView{Card: fleetui.CardView{Title: "Walked", Span: 1}}), nil
	}
	jsonBuilder := func(_ context.Context, _ *fleetui.PageRequest, _ string) (templ.Component, error) {
		return fleetui.WalkFragmentJSON(map[string]string{"ok": "yes"}), nil
	}

	t.Run("missing kind panics", func(t *testing.T) {
		assert.Panics(t, func() {
			fleetui.MustRegisterFragment("walk-unspecified-kind", fleetui.FragmentKindUnspecified, markupBuilder)
		})
		assert.Panics(t, func() {
			fleetui.MustRegisterFragment("walk-unknown-kind", fleetui.FragmentKind(99), markupBuilder)
		})
	})

	t.Run("data fragment answering markup", func(t *testing.T) {
		walk, whole, _ := newTestWalkOf(t, walkTestSetup{
			fragments:  []fleetui.WalkFragment{{Name: "test-data", Kind: fleetui.FragmentData, Build: markupBuilder}},
			dataProofs: map[string]string{"test-data": "TestDataProof"},
		}, page)
		assert.True(t, slices.ContainsFunc(whole, func(finding walkFinding) bool {
			return strings.Contains(finding.problem, "data fragment did not answer application/json")
		}), "%v", whole)
		assert.Empty(t, walk.checkDataFragments())
	})

	t.Run("markup fragment answering json", func(t *testing.T) {
		walk, whole, _ := newTestWalkOf(t, walkTestSetup{
			fragments: []fleetui.WalkFragment{{Name: "test-markup", Kind: fleetui.FragmentMarkup, Build: jsonBuilder}},
		}, page)
		assert.True(t, slices.ContainsFunc(whole, func(finding walkFinding) bool {
			return strings.Contains(finding.problem, "markup fragment or page answered application/json")
		}), "%v", whole)
		assert.Empty(t, walk.checkDataFragments())
	})

	t.Run("data fragment without proof", func(t *testing.T) {
		walk, whole, _ := newTestWalkOf(t, walkTestSetup{
			fragments: []fleetui.WalkFragment{{Name: "test-unproven", Kind: fleetui.FragmentData, Build: jsonBuilder}},
		}, page)
		assert.Empty(t, whole)
		findings := walk.checkDataFragments()
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].problem, "no entry in walkDataFragmentProofs")
	})

	t.Run("unused proof", func(t *testing.T) {
		walk, whole, _ := newTestWalkOf(t, walkTestSetup{
			dataProofs: map[string]string{"stale-fragment": "TestStale"},
		}, page)
		assert.Empty(t, whole)
		findings := walk.checkDataFragments()
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].problem, "not a registered data fragment")
	})
}

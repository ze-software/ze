// Design: docs/architecture/pool-architecture.md -- the decision that a released value waits before it is freed.
//
// This file checks the rules of the delayed free, not the code of the tables. It holds
// a small model of them and walks every order of its atomic steps. It uses nothing of the
// package, and its names begin with "model" so that they meet none of the package's.
//
// The model has three routes, one attribute list and two values, each of the three items
// in a section with a lock of its own:
//
//	route A -> list L -> value V or W      routes B and C -> value V or W
//
// One writer for each route withdraws and announces it in turn, readers follow the routes,
// and drains take the turns of the queued items. Each announcement is tried with both
// values, and a new list can take the position of a freed one. The same shape is an AS
// path tree: L is a node, its value is the parent, and B is a path that ends on the parent.
//
// What the model leaves out: the list of chunks, the wakes of the worker, the limits on
// the length of a queue and on turns, an epoch number that wraps, and debug builds. It
// takes the last decrement of a release and its read of the epoch as one step, and a
// reader follows one route in each mark.
package attrtable

import (
	"hash/maphash"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
)

// Sizes of the arrays in a state, and the epoch in which every walk starts.
const (
	modelReadersMax = 2
	modelDrainsMax  = 2
	modelEpochFirst = 2
)

// The three items. Each one has a section of its own, so these are section numbers too.
const (
	modelListL = iota
	modelValueV
	modelValueW
	modelItemCount
)

// The three routes, each with a writer of the same number.
const (
	modelRouteA = iota
	modelRouteB
	modelRouteC
	modelRouteCount
)

var (
	modelItemNames   = [modelItemCount]string{"list L", "value V", "value W"}
	modelRouteNames  = [modelRouteCount]string{"route A", "route B", "route C"}
	modelWriterNames = [modelRouteCount]string{"writer of route A", "writer of route B", "writer of route C"}
	modelReaderNames = [modelReadersMax]string{"reader 1", "reader 2"}
	modelDrainNames  = [modelDrainsMax]string{"drain 1", "drain 2"}
)

// modelFault is the kind of a bad order.
type modelFault uint8

const (
	modelFaultNone modelFault = iota
	modelFaultFreedUnderReader
	modelFaultReleaseWithoutReference
	modelFaultListNamesFreedValue
	modelFaultListGivesBackAnotherValue
	modelFaultCountWrongAtRest
	modelFaultItemInNoQueue
	modelFaultItemNeverFreed
	modelFaultCount
)

var modelFaultNames = [modelFaultCount]string{
	modelFaultNone:                      "no bad order",
	modelFaultFreedUnderReader:          "an item is freed while a reader looks at it",
	modelFaultReleaseWithoutReference:   "a release meets an item with no reference",
	modelFaultListNamesFreedValue:       "a waiting list that is found again names a value that was freed",
	modelFaultListGivesBackAnotherValue: "a freed list gives back a value that it did not hold",
	modelFaultCountWrongAtRest:          "a reference count is wrong when nobody runs",
	modelFaultItemInNoQueue:             "an item with no reference is in no queue",
	modelFaultItemNeverFreed:            "an item with no reference is never freed",
}

func (f modelFault) String() string { return modelFaultNames[f] }

// modelRules is the design when only epochWait is set, to 2. Each flag puts a simpler rule
// in the place of one rule of the design.
type modelRules struct {
	epochWait            uint8 // how many epochs an item waits after its release
	startNotRechecked    bool  // a reader that saw the epoch move counts itself again and goes on
	epochReadEarly       bool  // a release reads the epoch before the count reaches 0
	firstEpochKept       bool  // an item released again is freed at the epoch of its first release
	valueGivenBackAtZero bool  // a list gives back its value when it is queued
	parentFreedWithChild bool  // a value left with no reference by its list is freed with it
	epochMovedByAddition bool  // the epoch moves by an addition, in place of a compare-and-swap
	valueReadAfterUnlock bool  // the value of a freed list is read after the lock is let go
}

// modelSetup bounds one walk.
type modelSetup struct {
	name    string
	readers int
	drains  int
	rounds  uint8                  // marked reads for each reader
	actions [modelRouteCount]uint8 // for each writer: a withdrawal, an announcement, and so on
	// epochLast bounds the walk: a drain that needs a later epoch stops. The log says how
	// many did.
	epochLast uint8
	counters  uint8 // reader counters, used in turn by the epochs
}

// modelSetupsSmall run each time. In the first four the routes B and C are only withdrawn.
// In the last one, route B is announced again, with either value.
var modelSetupsSmall = []modelSetup{
	{name: "one reader, one drain", readers: 1, drains: 1, rounds: 1, actions: [modelRouteCount]uint8{2, 1, 1}, epochLast: 9, counters: 2},
	{name: "one reader, two drains", readers: 1, drains: 2, rounds: 1, actions: [modelRouteCount]uint8{3, 1, 1}, epochLast: 8, counters: 2},
	{name: "route A flaps, three counters", readers: 1, drains: 2, rounds: 1, actions: [modelRouteCount]uint8{5, 0, 0}, epochLast: 9, counters: 3},
	{name: "two readers, one drain", readers: 2, drains: 1, rounds: 1, actions: [modelRouteCount]uint8{3, 1, 1}, epochLast: 7, counters: 2},
	{name: "route B comes back", readers: 1, drains: 1, rounds: 1, actions: [modelRouteCount]uint8{2, 2, 1}, epochLast: 9, counters: 2},
}

// modelSetupsLarge visit tens of millions of states together, so they run only on request.
var modelSetupsLarge = []modelSetup{
	{name: "two readers, two drains", readers: 2, drains: 2, rounds: 1, actions: [modelRouteCount]uint8{3, 1, 1}, epochLast: 8, counters: 2},
	{name: "one reader reads twice, two drains", readers: 1, drains: 2, rounds: 2, actions: [modelRouteCount]uint8{4, 2, 1}, epochLast: 9, counters: 2},
	{name: "two readers read twice, three counters", readers: 2, drains: 1, rounds: 2, actions: [modelRouteCount]uint8{3, 2, 1}, epochLast: 9, counters: 3},
}

// TestDelayedFreeInEveryOrder walks every order of the atomic steps of the model.
//
// VALIDATES: the rules of the delayed free give no bad order in the small set-ups: no item
// is freed while a reader looks at it, a freed list gives back its own value, every count
// is right when nobody runs, and every item with no reference is freed in the end.
// Method: a depth-first walk over all states of the model. Each of eight simpler rules,
// put in place of a rule of the design, has to reach the kind of bad order that the rule
// of the design is there to prevent.
// PREVENTS: a simplified rule that gives a route the attributes of another route or leaks
// memory in an order that no other test happens to produce, and a model that could not
// see such an order.
func TestDelayedFreeInEveryOrder(t *testing.T) {
	t.Parallel()

	for _, setup := range modelSetupsSmall {
		t.Run("design/"+setup.name, func(t *testing.T) {
			t.Parallel()
			requireNoBadOrder(t, setup)
		})
	}

	simplerRules := []struct {
		name   string
		rules  modelRules
		wanted modelFault
	}{
		{"start of a read not checked again", modelRules{epochWait: 2, startNotRechecked: true}, modelFaultFreedUnderReader},
		{"epoch read before the count is 0", modelRules{epochWait: 2, epochReadEarly: true}, modelFaultFreedUnderReader},
		{"first epoch kept after a second release", modelRules{epochWait: 2, firstEpochKept: true}, modelFaultFreedUnderReader},
		{"list gives back its value at 0", modelRules{epochWait: 2, valueGivenBackAtZero: true}, modelFaultListNamesFreedValue},
		{"parent freed with its child", modelRules{epochWait: 2, parentFreedWithChild: true}, modelFaultFreedUnderReader},
		{"epoch moved by an addition", modelRules{epochWait: 2, epochMovedByAddition: true}, modelFaultFreedUnderReader},
		{"value of a freed list read after the unlock", modelRules{epochWait: 2, valueReadAfterUnlock: true}, modelFaultCountWrongAtRest},
		{"wait of one epoch", modelRules{epochWait: 1}, modelFaultFreedUnderReader},
	}
	for _, simpler := range simplerRules {
		t.Run("simpler rule/"+simpler.name, func(t *testing.T) {
			t.Parallel()
			requireBadOrder(t, simpler.rules, simpler.wanted)
		})
	}
}

// TestDelayedFreeInEveryOrderLarge walks the large set-ups, one after the other because
// the visited states of one alone can take gigabytes. Run it when a rule of the delayed
// free changes, with the build tag `stress`, without -race, and with a longer -timeout.
//
// VALIDATES: the rules of the delayed free give no bad order with two readers and two
// drains at once, or with readers that read twice.
// PREVENTS: a bad order that needs more steps than the small set-ups allow.
func TestDelayedFreeInEveryOrderLarge(t *testing.T) {
	if !modelBuiltWithStressTag(t) {
		t.Skip("walks tens of millions of states: runs only in a test binary built with the tag stress")
	}
	for _, setup := range modelSetupsLarge {
		t.Run(setup.name, func(t *testing.T) {
			requireNoBadOrder(t, setup)
		})
	}
}

// modelBuiltWithStressTag reads the tag from the build information of the test binary. A
// //go:build line covers a whole file, so it would take the small set-ups away too.
func modelBuiltWithStressTag(t *testing.T) bool {
	t.Helper()

	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("this test binary carries no build information, so its build tags are unknown")
	}
	for _, setting := range info.Settings {
		if setting.Key == "-tags" {
			return slices.Contains(strings.Split(setting.Value, ","), "stress")
		}
	}
	return false // built with no tag at all
}

func requireNoBadOrder(t *testing.T, setup modelSetup) {
	t.Helper()

	result := walkEveryOrder(t, modelRules{epochWait: 2}, setup, modelFaultNone)
	if result.found != modelFaultNone {
		t.Fatalf("the design has a bad order: %s, after these steps:\n%s",
			result.found, strings.Join(result.steps, "\n"))
	}
}

// requireBadOrder looks for a bad order of the wanted kind, one set-up after the other. A
// bad order of another kind ends where it is met and does not count.
func requireBadOrder(t *testing.T, rules modelRules, wanted modelFault) {
	t.Helper()

	other := modelFaultNone
	var otherSteps []string
	for _, setup := range modelSetupsSmall {
		result := walkEveryOrder(t, rules, setup, wanted)
		if result.found == wanted {
			t.Logf("bad order found after %d steps: %s", len(result.steps), result.found)
			return
		}
		if other == modelFaultNone {
			other, otherSteps = result.other, result.otherSteps
		}
	}
	if other == modelFaultNone {
		t.Fatalf("the simpler rule has no bad order, want: %s", wanted)
	}
	t.Fatalf("the simpler rule never gives the bad order wanted (%s). It gives another one: %s, after these steps:\n%s",
		wanted, other, strings.Join(otherSteps, "\n"))
}

// modelReference names an item and its generation, as 16*item+generation. A position gets
// a new generation with each new item, so a reference to a freed item equals no later one.
// Generations start at 1, so 0 is no reference, and no set-up stores 16 items in a position.
type modelReference uint8

func modelReferenceTo(index int, generation uint8) modelReference {
	return modelReference(index)*16 + modelReference(generation)
}

func (r modelReference) item() int { return int(r / 16) }

// modelItem is the state of one position.
type modelItem struct {
	references    uint8
	epoch         uint8 // of the release that queued it
	generation    uint8
	holds         modelReference // the value that list L holds. It stays readable after the free
	stored        bool
	queued        bool
	releasedAgain bool
}

type modelReaderStage uint8

const (
	modelReaderIdle modelReaderStage = iota
	modelReaderHasEpoch
	modelReaderCounted // counted, and the epoch is not checked yet
	modelReaderMarked
	modelReaderHasList
	modelReaderHasValue
	modelReaderBetweenCounts // only with startNotRechecked: out of the old counter, not in the new one
)

type modelReader struct {
	stage  modelReaderStage
	epoch  uint8
	list   modelReference
	value  modelReference
	rounds uint8 // reads still to start
}

// isCounted reports whether the reader is in the counter of its epoch.
func (r modelReader) isCounted() bool {
	switch r.stage {
	case modelReaderCounted, modelReaderMarked, modelReaderHasList, modelReaderHasValue:
		return true
	case modelReaderIdle, modelReaderHasEpoch, modelReaderBetweenCounts:
		return false
	}
	panic("BUG: unknown stage of a reader")
}

type modelWriterStage uint8

const (
	modelWriterIdle modelWriterStage = iota
	modelWriterStoresValue
	modelWriterStoresList
	modelWriterSetsRoute
	modelWriterReleases
	modelWriterReleasesAtOldEpoch // only with epochReadEarly
)

type modelWriter struct {
	stage     modelWriterStage
	actions   uint8          // withdrawals and announcements still to do
	announced uint8          // the value that this announcement takes
	value     modelReference // the reference taken on that value
	listFound bool           // the list was stored already, so the reference on the value goes back
	releases  uint8          // the item whose reference goes back
	epoch     uint8          // only with epochReadEarly
}

type modelDrainStage uint8

const (
	modelDrainIdle modelDrainStage = iota
	modelDrainHoldsLock
	modelDrainWantsEpoch
	modelDrainLooksAtReaders
	modelDrainGivesBackValue
)

type modelDrain struct {
	stage   modelDrainStage
	section uint8
	epoch   uint8 // as the drain read it
	looked  uint8 // readers it looked at
	value   modelReference
}

// modelState is everything that the steps read and write. It holds no pointer, so a copy
// is a new state, and two equal states have one hash.
type modelState struct {
	epoch   uint8
	items   [modelItemCount]modelItem
	routes  [modelRouteCount]modelReference
	locks   [modelItemCount]uint8 // 0, or the number of the drain that holds it, from 1
	readers [modelReadersMax]modelReader
	writers [modelRouteCount]modelWriter
	drains  [modelDrainsMax]modelDrain
}

// modelLabel says in words who does what, and to which item or route.
type modelLabel struct {
	actor  string
	action string
	object string // empty when the action names it
}

func (l modelLabel) String() string {
	if l.object == "" {
		return l.actor + " " + l.action
	}
	return l.actor + " " + l.action + " " + l.object
}

// modelStep is one atomic step: the state after it, and what is wrong with it.
type modelStep struct {
	label modelLabel
	next  modelState
	fault modelFault
}

// modelWalker holds one walk. NOT safe for concurrent use.
type modelWalker struct {
	rules   modelRules
	setup   modelSetup
	pending []modelStep // steps not walked yet, those of the deepest state last
	stopped int         // drains stopped at the last epoch, counted once in each state
}

type modelResult struct {
	found      modelFault
	steps      []string
	other      modelFault // the first bad order of a kind that was not wanted
	otherSteps []string
}

// walkEveryOrder walks all orders from the start state, and stops at the first bad order
// of the wanted kind. With modelFaultNone it stops at a bad order of any kind.
//
// Visited states are kept as 64-bit hashes, so a collision can hide a state that was never
// visited. For n states the chance of one collision is near n*n/2^65: about 1 in 2,000,000
// for 4 million states, and about 1 in 4,000 for 100 million. The seed changes with each
// run, so a second run is a second, independent chance to see a state that one missed.
func walkEveryOrder(t *testing.T, rules modelRules, setup modelSetup, wanted modelFault) modelResult {
	t.Helper()

	// A taken step leads to the current state. The steps that leave the state it reached
	// are those of pending from first on.
	type takenStep struct {
		label modelLabel
		first int
	}

	began := time.Now()
	w := &modelWalker{rules: rules, setup: setup}
	start := modelStart(setup)
	seed := maphash.MakeSeed()
	seen := map[uint64]struct{}{maphash.Comparable(seed, start): {}}
	path := []takenStep{{}} // the first entry is the start state, which no step reached
	w.addSteps(start)

	stepsTo := func(last modelLabel) []string {
		steps := make([]string, 0, len(path))
		for _, taken := range path[1:] {
			steps = append(steps, taken.label.String())
		}
		return append(steps, last.String())
	}

	var result modelResult
	for len(path) > 0 {
		last := len(w.pending) - 1
		if last < path[len(path)-1].first {
			path = path[:len(path)-1]
			continue
		}
		current := w.pending[last]
		w.pending = w.pending[:last]

		if current.fault == modelFaultNone {
			current.fault = w.faultAtRest(current.next)
		}
		if current.fault != modelFaultNone {
			if wanted == modelFaultNone || current.fault == wanted {
				result.found = current.fault
				result.steps = stepsTo(current.label)
				break
			}
			if result.other == modelFaultNone {
				result.other = current.fault
				result.otherSteps = stepsTo(current.label)
			}
			continue
		}

		hash := maphash.Comparable(seed, current.next)
		if _, visited := seen[hash]; visited {
			continue
		}
		seen[hash] = struct{}{}
		path = append(path, takenStep{label: current.label, first: len(w.pending)})
		w.addSteps(current.next)
	}

	t.Logf("%s: %d states in %s. %d drains stopped at the last epoch, %d: what needs a later one was not walked",
		setup.name, len(seen), time.Since(began).Round(time.Millisecond), w.stopped, setup.epochLast)
	return result
}

// modelStart has all three routes in place: A names the list, and the list, B and C hold V.
func modelStart(setup modelSetup) modelState {
	s := modelState{epoch: modelEpochFirst}
	value := modelReferenceTo(modelValueV, 1)
	s.items[modelValueV] = modelItem{references: 3, generation: 1, stored: true}
	s.items[modelListL] = modelItem{references: 1, generation: 1, holds: value, stored: true}
	s.routes = [modelRouteCount]modelReference{modelReferenceTo(modelListL, 1), value, value}
	for i := range setup.readers {
		s.readers[i].rounds = setup.rounds
	}
	for i := range s.writers {
		s.writers[i].actions = setup.actions[i]
	}
	return s
}

// addSteps adds every step that can come next in state s.
func (w *modelWalker) addSteps(s modelState) {
	for i := range w.setup.readers {
		w.addReaderSteps(s, i)
	}
	for i := range s.writers {
		w.addWriterSteps(s, i)
	}
	for i := range w.setup.drains {
		w.addDrainSteps(s, i)
	}
}

func (w *modelWalker) add(next *modelState, label modelLabel, bad modelFault) {
	w.pending = append(w.pending, modelStep{label: label, next: *next, fault: bad})
}

// addReaderSteps adds the next steps of a reader. The start of a read is three steps: the
// read of the epoch, the count, and the read that checks it.
func (w *modelWalker) addReaderSteps(s modelState, i int) {
	r := &s.readers[i]
	actor := modelReaderNames[i]
	switch r.stage {
	case modelReaderIdle:
		if r.rounds == 0 {
			return
		}
		r.rounds--
		r.epoch, r.stage = s.epoch, modelReaderHasEpoch
		w.add(&s, modelLabel{actor, "reads the epoch", ""}, modelFaultNone)
	case modelReaderHasEpoch:
		r.stage = modelReaderCounted
		w.add(&s, modelLabel{actor, "counts itself in the epoch it read", ""}, modelFaultNone)
	case modelReaderCounted:
		if s.epoch == r.epoch {
			r.stage = modelReaderMarked
			w.add(&s, modelLabel{actor, "finds the epoch unchanged, so its read is marked", ""}, modelFaultNone)
			return
		}
		r.epoch = s.epoch
		if w.rules.startNotRechecked {
			r.stage = modelReaderBetweenCounts
			w.add(&s, modelLabel{actor, "finds that the epoch moved, and leaves the old counter", ""}, modelFaultNone)
			return
		}
		r.stage = modelReaderHasEpoch
		w.add(&s, modelLabel{actor, "finds that the epoch moved, and starts again with the new one", ""}, modelFaultNone)
	case modelReaderBetweenCounts:
		r.stage = modelReaderMarked
		w.add(&s, modelLabel{actor, "counts itself in the new epoch and does not check it", ""}, modelFaultNone)
	case modelReaderMarked:
		if s.routes[modelRouteA] != 0 {
			n := s
			n.readers[i].list, n.readers[i].stage = s.routes[modelRouteA], modelReaderHasList
			w.add(&n, modelLabel{actor, "takes the list from", modelRouteNames[modelRouteA]}, modelFaultNone)
		}
		for route := modelRouteB; route < modelRouteCount; route++ {
			if s.routes[route] == 0 {
				continue
			}
			n := s
			n.readers[i].value, n.readers[i].stage = s.routes[route], modelReaderHasValue
			w.add(&n, modelLabel{actor, "takes the value from", modelRouteNames[route]}, modelFaultNone)
		}
		*r = modelReader{rounds: r.rounds}
		w.add(&s, modelLabel{actor, "ends its read with nothing", ""}, modelFaultNone)
	case modelReaderHasList:
		r.value, r.stage = s.items[modelListL].holds, modelReaderHasValue
		w.add(&s, modelLabel{actor, "takes the value from", modelItemNames[modelListL]}, modelFaultNone)
	case modelReaderHasValue:
		*r = modelReader{rounds: r.rounds}
		w.add(&s, modelLabel{actor, "ends its read", ""}, modelFaultNone)
	}
}

// addWriterSteps adds the next steps of a writer. A route leaves its store before its
// reference goes back, and is in its store only once what it names is stored.
func (w *modelWalker) addWriterSteps(s modelState, i int) {
	a := &s.writers[i]
	actor := modelWriterNames[i]
	switch a.stage {
	case modelWriterIdle:
		if a.actions == 0 {
			return
		}
		a.actions--
		if s.routes[i] != 0 {
			a.releases, a.stage = uint8(s.routes[i].item()), modelWriterReleases
			s.routes[i] = 0
			w.add(&s, modelLabel{actor, "takes the route out of its store", ""}, modelFaultNone)
			return
		}
		a.stage = modelWriterStoresValue
		for value := modelValueV; value <= modelValueW; value++ {
			n := s
			n.writers[i].announced = uint8(value)
			w.add(&n, modelLabel{actor, "starts to announce the route with", modelItemNames[value]}, modelFaultNone)
		}
	case modelWriterStoresValue:
		value := int(a.announced)
		if s.locks[value] != 0 {
			return
		}
		modelStore(&s.items[value], 0)
		a.value, a.announced = modelReferenceTo(value, s.items[value].generation), 0
		a.stage = modelWriterSetsRoute
		if i == modelRouteA {
			a.stage = modelWriterStoresList
		}
		w.add(&s, modelLabel{actor, "stores", modelItemNames[value]}, modelFaultNone)
	case modelWriterStoresList:
		w.addListStore(s, i)
	case modelWriterSetsRoute:
		s.routes[i] = a.value
		if i == modelRouteA {
			s.routes[i] = modelReferenceTo(modelListL, s.items[modelListL].generation)
		}
		done := modelWriter{actions: a.actions}
		if a.listFound {
			done.releases, done.stage = uint8(a.value.item()), modelWriterReleases
		}
		*a = done
		w.add(&s, modelLabel{actor, "puts the route in its store", ""}, modelFaultNone)
	case modelWriterReleases:
		if w.rules.epochReadEarly {
			a.epoch, a.stage = s.epoch, modelWriterReleasesAtOldEpoch
			w.add(&s, modelLabel{actor, "reads the epoch before its release of", modelItemNames[a.releases]}, modelFaultNone)
			return
		}
		w.addRelease(s, i, s.epoch)
	case modelWriterReleasesAtOldEpoch:
		w.addRelease(s, i, a.epoch)
	}
}

// addListStore adds the store of the list of route A. The model has one position for a
// list, so the writer waits while a list that holds another value is still there.
func (w *modelWalker) addListStore(s modelState, i int) {
	if s.locks[modelListL] != 0 {
		return
	}
	a := &s.writers[i]
	list := s.items[modelListL]
	if list.stored && list.holds != a.value {
		if list.holds.item() == a.value.item() {
			// The same value under another generation: the one that the list holds was freed.
			w.add(&s, modelLabel{modelWriterNames[i], "finds the waiting", modelItemNames[modelListL]}, modelFaultListNamesFreedValue)
		}
		return
	}
	a.listFound = modelStore(&s.items[modelListL], a.value)
	a.stage = modelWriterSetsRoute
	w.add(&s, modelLabel{modelWriterNames[i], "stores", modelItemNames[modelListL]}, modelFaultNone)
}

// addRelease adds the release that a writer owes, in one hold of the section's lock.
func (w *modelWalker) addRelease(s modelState, i int, epoch uint8) {
	a := &s.writers[i]
	index := int(a.releases)
	if s.locks[index] != 0 {
		return
	}
	bad := w.release(&s, index, epoch)
	*a = modelWriter{actions: a.actions}
	w.add(&s, modelLabel{modelWriterNames[i], "gives back its reference on", modelItemNames[index]}, bad)
}

// addDrainSteps adds the next steps of a drain. A move of the epoch is one read of it, one
// look at each reader, and the swap, with no lock held.
func (w *modelWalker) addDrainSteps(s modelState, i int) {
	d := &s.drains[i]
	actor := modelDrainNames[i]
	switch d.stage {
	case modelDrainIdle:
		for section := range modelItemCount {
			if s.locks[section] != 0 {
				continue
			}
			if !s.items[section].queued {
				continue
			}
			n := s
			n.locks[section] = uint8(i) + 1
			n.drains[i] = modelDrain{stage: modelDrainHoldsLock, section: uint8(section), epoch: s.epoch}
			w.add(&n, modelLabel{actor, "reads the epoch under the lock of", modelItemNames[section]}, modelFaultNone)
		}
	case modelDrainHoldsLock:
		w.addTurn(s, i)
	case modelDrainWantsEpoch:
		if s.epoch >= w.setup.epochLast {
			w.stopped++
			return
		}
		d.epoch, d.looked, d.stage = s.epoch, 0, modelDrainLooksAtReaders
		w.add(&s, modelLabel{actor, "reads the epoch in order to move it", ""}, modelFaultNone)
	case modelDrainLooksAtReaders:
		looked := int(d.looked)
		if looked == w.setup.readers {
			action := "does not move the epoch, because another drain did"
			if w.rules.epochMovedByAddition || s.epoch == d.epoch {
				action = "moves the epoch by one"
				s.epoch++
			}
			*d = modelDrain{}
			w.add(&s, modelLabel{actor, action, ""}, modelFaultNone)
			return
		}
		r := s.readers[looked]
		if r.isCounted() && r.epoch%w.setup.counters == (d.epoch-1)%w.setup.counters {
			*d = modelDrain{}
			w.add(&s, modelLabel{actor, "leaves the epoch as it is, because of", modelReaderNames[looked]}, modelFaultNone)
			return
		}
		d.looked++
		w.add(&s, modelLabel{actor, "finds that the epoch need not wait for", modelReaderNames[looked]}, modelFaultNone)
	case modelDrainGivesBackValue:
		w.addValueGivenBack(s, i)
	}
}

// addTurn adds the turn of the item whose section the drain has locked.
func (w *modelWalker) addTurn(s modelState, i int) {
	d := &s.drains[i]
	actor := modelDrainNames[i]
	index := int(d.section)
	it := &s.items[index]
	s.locks[index] = 0
	if d.epoch < it.epoch+w.rules.epochWait {
		if s.epoch >= w.setup.epochLast {
			w.stopped++
			return
		}
		*d = modelDrain{stage: modelDrainWantsEpoch, section: d.section}
		w.add(&s, modelLabel{actor, "needs a later epoch to free", modelItemNames[index]}, modelFaultNone)
		return
	}
	*d = modelDrain{}
	if it.references > 0 {
		it.queued, it.releasedAgain = false, false
		w.add(&s, modelLabel{actor, "drops the queue entry, because it is in use, of", modelItemNames[index]}, modelFaultNone)
		return
	}
	if it.releasedAgain {
		it.releasedAgain, it.epoch = false, s.epoch
		w.add(&s, modelLabel{actor, "sends to the end of its queue", modelItemNames[index]}, modelFaultNone)
		return
	}
	bad := modelFree(&s, index)
	if index == modelListL && !w.rules.valueGivenBackAtZero {
		d.stage = modelDrainGivesBackValue
		if !w.rules.valueReadAfterUnlock {
			d.value = it.holds
		}
	}
	w.add(&s, modelLabel{actor, "frees", modelItemNames[index]}, bad)
}

// addValueGivenBack adds the release of the value that a freed list held, in the section
// of that value and with the epoch of this moment.
func (w *modelWalker) addValueGivenBack(s modelState, i int) {
	d := &s.drains[i]
	value := d.value
	if w.rules.valueReadAfterUnlock {
		value = s.items[modelListL].holds
	}
	index := value.item()
	if s.locks[index] != 0 {
		return
	}
	*d = modelDrain{}
	bad := modelFaultListGivesBackAnotherValue
	if value == modelReferenceTo(index, s.items[index].generation) {
		bad = w.release(&s, index, s.epoch)
		if bad == modelFaultNone && w.rules.parentFreedWithChild && s.items[index].references == 0 {
			bad = modelFree(&s, index)
		}
	}
	w.add(&s, modelLabel{modelDrainNames[i], "gives back, for the freed list,", modelItemNames[index]}, bad)
}

// release gives back one reference, and queues the item when it was the last one. It calls
// itself at most once, for the value of a list, because a value holds nothing.
func (w *modelWalker) release(s *modelState, index int, epoch uint8) modelFault {
	it := &s.items[index]
	if it.references == 0 {
		return modelFaultReleaseWithoutReference
	}
	it.references--
	if it.references > 0 {
		return modelFaultNone
	}
	if it.queued {
		it.releasedAgain = !w.rules.firstEpochKept
		return modelFaultNone
	}
	it.queued, it.epoch = true, epoch
	if index == modelListL && w.rules.valueGivenBackAtZero {
		return w.release(s, it.holds.item(), epoch)
	}
	return modelFaultNone
}

// modelStore takes a reference on the item in a position if it holds the same value,
// waiting or not, and makes a new item if not. It reports whether it found the item.
func modelStore(it *modelItem, holds modelReference) bool {
	if it.stored && it.holds == holds {
		it.references++
		return true
	}
	*it = modelItem{references: 1, generation: it.generation + 1, holds: holds, stored: true}
	return false
}

// modelFree empties a position. What a list held stays readable, as it does in memory.
func modelFree(s *modelState, index int) modelFault {
	it := &s.items[index]
	freed := modelReferenceTo(index, it.generation)
	*it = modelItem{generation: it.generation, holds: it.holds}
	for _, r := range s.readers {
		if r.list == freed || r.value == freed {
			return modelFaultFreedUnderReader
		}
	}
	return modelFaultNone
}

// faultAtRest judges a state in which no reader or writer is in the middle of its work, and
// no drain holds a lock or owes a release: each count is the number of routes and lists
// that name the item, and turns alone free everything that has no reference. It answers
// modelFaultNone for any other state, which says nothing about it.
func (w *modelWalker) faultAtRest(s modelState) modelFault {
	for _, r := range s.readers {
		if r.stage != modelReaderIdle {
			return modelFaultNone
		}
	}
	for _, a := range s.writers {
		if a.stage != modelWriterIdle {
			return modelFaultNone
		}
	}
	for _, d := range s.drains {
		if d.stage == modelDrainHoldsLock || d.stage == modelDrainGivesBackValue {
			return modelFaultNone
		}
	}
	if w.rules.valueGivenBackAtZero {
		return modelFaultNone // a waiting list counts for nothing there, so the sum below does not hold
	}

	var named [modelItemCount]uint8
	if s.items[modelListL].stored {
		named[s.items[modelListL].holds.item()]++
	}
	for _, route := range s.routes {
		if route != 0 {
			named[route.item()]++
		}
	}
	for index, it := range s.items {
		if it.references != named[index] {
			return modelFaultCountWrongAtRest
		}
	}
	for _, it := range s.items {
		if it.stored && it.references == 0 && !it.queued {
			return modelFaultItemInNoQueue
		}
	}

	// Two rounds for the list and two more for its value are enough. Eight leave room.
	for range 8 {
		if bad := w.takeTurnsAtRest(&s); bad != modelFaultNone {
			return bad
		}
	}
	for _, it := range s.items {
		if it.queued || (it.stored && it.references == 0) {
			return modelFaultItemNeverFreed
		}
	}
	return modelFaultNone
}

// takeTurnsAtRest gives each queued item one turn, as if its epoch had passed.
func (w *modelWalker) takeTurnsAtRest(s *modelState) modelFault {
	for index := range s.items {
		it := &s.items[index]
		if !it.queued {
			continue
		}
		if it.references > 0 {
			it.queued, it.releasedAgain = false, false
			continue
		}
		if it.releasedAgain {
			it.releasedAgain = false
			continue
		}
		if bad := modelFree(s, index); bad != modelFaultNone {
			return bad
		}
		if index != modelListL {
			continue
		}
		if bad := w.release(s, it.holds.item(), s.epoch); bad != modelFaultNone {
			return bad
		}
	}
	return modelFaultNone
}

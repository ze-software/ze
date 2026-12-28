// Design: docs/architecture/fleet-interface.md -- how the registry walk judges an answer without one part
// Related: absent_walk_test.go -- the walk, its open list and its exemption table
// Related: absent_walk_places_test.go -- the places and the regions of an answer

package fleetui_test

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// judge compares one answer without part, got, with those of the two whole
// runs, region by region (walkPlaces.regions). A region that differs between
// any two of them came from the part, so got must hold the part's state there,
// and nothing else of the part beside it. A place got lacks is judged by the
// smallest place around it that got has. judged names the places of the regions
// that came from the part.
func (walk *absentWalk) judge(part, run string, second, got *walkAnswer) (findings []walkFinding, judged []string) {
	first := walk.whole[got.address]
	for _, answer := range []*walkAnswer{second, got} {
		if answer.problem != "" {
			// The answer has none of its places: one finding stands for all.
			return []walkFinding{{
				part: part, run: run, address: got.address, kind: walk.refusedKind(answer), problem: answer.problem,
			}}, slices.Collect(maps.Keys(first.places))
		}
	}

	findings, marks := walk.drawnMarks(part, run, second, got)
	alike := func(answer *walkAnswer) bool { return answer.body == first.body }
	if alike(second) && alike(got) {
		return findings, nil
	}

	whole := first.places.regions(first.places, second.places, marks)
	changed := second.places.regions(first.places, second.places, marks)
	without := got.places.regions(first.places, second.places, marks)
	for _, name := range slices.Sorted(maps.Keys(whole)) {
		if walkSameRegion(first.places, whole[name], second.places, changed[name]) &&
			walkSameRegion(first.places, whole[name], got.places, without[name]) {
			continue
		}
		judged = append(judged, whole[name]...)

		at := first.places.around(name, got.places)
		problem := walk.unstated(part, run == walkRunFailing, at, got.places, without[at], func(kind walkKind, word string) bool {
			if first.places.says(whole[at], word) && second.places.says(changed[at], word) {
				return true
			}

			return kind != "" && first.places.saysIn(kind, word) && second.places.saysIn(kind, word)
		})
		if problem == "" {
			continue
		}

		kind, words := first.places[name].kind, []string{}
		for _, held := range without[at] {
			words = append(words, got.places[held].words...)
		}
		if walk.excuses(part, kind, name, words) {
			continue
		}
		findings = append(findings, walkFinding{
			part: part, run: run, address: got.address, place: name, kind: kind,
			problem: problem + "\n  whole:   " + walkBrief(first.places[name].content) +
				"\n  without: " + walkBrief(got.places[at].content),
		})
	}

	return findings, judged
}

// unstated answers what is wrong with a region of an answer without part, or
// the empty text for one that holds the state of the part and says nothing else
// of it. names are the places of the region and at the one it is named by. own
// reports whether a word is the page's own: both whole runs say it in this
// region or, for a word of a place of kind that only this answer has, in
// another place of that kind.
func (walk *absentWalk) unstated(
	part string, failed bool, at string, places walkPlaces, names []string, own func(kind walkKind, word string) bool,
) string {
	if !slices.ContainsFunc(names, func(name string) bool { return places[name].holds(part, failed) }) {
		return "the place came from the part and does not hold its state"
	}

	for _, name := range names {
		place := places[name]
		kind := walkKind("")
		if name != at {
			kind = place.kind
			if walk.excuses(part, kind, name, place.words) {
				continue
			}
		}
		for _, word := range place.words {
			if word == place.caption || walkStates(word, failed) {
				continue
			}
			if slices.Contains(walk.registry.Levels, strings.TrimSuffix(word, "=")) {
				// The node of an absent tree level is named by its key.
				continue
			}
			if !own(kind, word) {
				return "the place holds the state of the part and still says " + strconv.Quote(walkBrief(word))
			}
		}
	}

	return ""
}

// drawnMarks answers a finding for each mark that got draws without part, and
// the kinds of those marks, which walkExemption.gone names. The gallery draws
// every mark from data of its own.
func (walk *absentWalk) drawnMarks(part, run string, second, got *walkAnswer) (findings []walkFinding, kinds []walkKind) {
	for index, row := range walk.exempt {
		if row.part != part || !row.gone {
			continue
		}
		kinds = append(kinds, row.kind)
		if walkGallery(got.address) {
			continue
		}

		for _, answer := range []*walkAnswer{walk.whole[got.address], second} {
			for _, place := range answer.places {
				if place.kind == row.kind {
					walk.use(index)
				}
			}
		}
		for name, place := range got.places {
			if place.kind == row.kind {
				findings = append(findings, walkFinding{
					part: part, run: run, address: got.address, place: name, kind: row.kind,
					problem: "the mark is drawn without the part: " + walkBrief(place.content),
				})
			}
		}
	}

	return findings, kinds
}

// refusedKind answers the kind an open entry sets a refused answer aside by. A
// node of a tree level that the hub does not find is the level, and any other
// refusal has no kind, so no entry covers it.
func (walk *absentWalk) refusedKind(answer *walkAnswer) walkKind {
	if answer.status != http.StatusNotFound {
		return ""
	}
	target, err := url.Parse(answer.address)
	if err != nil {
		return ""
	}
	page, held := walkPageOf(target)
	if held && slices.ContainsFunc(page.Group, func(level fleetui.GroupLevel) bool {
		return slices.Contains(walk.registry.Levels, level.Key)
	}) {
		return walkLevel
	}

	return ""
}

// excuses reports whether a row of the exemption table excuses a place that
// says words without the part, and marks the row as used.
func (walk *absentWalk) excuses(part string, kind walkKind, name string, words []string) bool {
	for index, row := range walk.exempt {
		if row.part != part || row.gone {
			continue
		}
		if row.kind != "" && row.kind != kind {
			continue
		}
		if !strings.Contains(name, row.within) {
			continue
		}
		if !strings.HasPrefix(walkDirectlyAround(name), row.under) {
			continue
		}
		if row.silent && len(words) > 0 {
			continue
		}
		if len(row.reads) > 0 && (len(words) == 0 ||
			slices.ContainsFunc(words, func(word string) bool { return !slices.Contains(row.reads, word) })) {
			continue
		}
		if len(row.says) > 0 && !walkSameWords(row.says, words) {
			continue
		}
		walk.use(index)

		return true
	}

	return false
}

// walkSameWords reports whether two lists hold the same words, in any order and
// each any number of times.
func walkSameWords(first, second []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(first))), slices.Compact(slices.Sorted(slices.Values(second))))
}

// walkDirectlyAround answers the name of the place directly around the place
// name, without the places around that one. The whole page is around itself.
func walkDirectlyAround(name string) string {
	steps := strings.Split(name, " > ")

	return steps[max(len(steps)-2, 0)]
}

// excusesWhole reports whether a row of the exemption table excuses the whole
// part, and marks the row as used.
func (walk *absentWalk) excusesWhole(part string) bool {
	return walk.excuses(part, "", "", nil)
}

// use marks a row of the exemption table as used.
func (walk *absentWalk) use(index int) {
	walk.excusedMu.Lock()
	defer walk.excusedMu.Unlock()

	walk.excused[index] = true
}

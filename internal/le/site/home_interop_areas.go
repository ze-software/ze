// Design: docs/contributing/gh-pages.md -- the homepage scenario card's areas.
// Related: facts/sitefacts.go -- InteropProtocolKeys, the partition each entry names
// Related: home_interop_history.go -- the history each area's graph draws
package site

import (
	"fmt"
	"slices"

	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

// interopAreasFile declares how the homepage scenario card names and groups
// each area of the committed scenario partition: its label, its family and
// what its cases cover. The counts come from the committed facts, and the
// partition itself from sitefacts, so the file only describes it.
const interopAreasFile = "interop-areas.json"

// interopFamily is one group of areas the card colors alike.
type interopFamily struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// interopArea describes one key of the partition. Family is empty only for
// other, the area of cases nobody has reviewed into a named one.
type interopArea struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Family string `json:"family,omitempty"`
	Covers string `json:"covers"`
}

// interopAreas is the whole areas file.
type interopAreas struct {
	Families []interopFamily `json:"families"`
	Areas    []interopArea   `json:"areas"`
}

// readInteropAreas reads data/interop-areas.json from the website source and
// refuses a file that does not describe the committed partition exactly.
func readInteropAreas(source string) (interopAreas, error) {
	var areas interopAreas
	if err := readSourceJSON(source, interopAreasFile, &areas); err != nil {
		return interopAreas{}, err
	}
	if err := areas.check(); err != nil {
		return interopAreas{}, err
	}
	return areas, nil
}

// check refuses a family with no id or label or declared twice, an area that
// names a key the partition does not have, an area declared twice or missing
// its label or sentence, an area of an undeclared family, and a key of the
// partition with no area.
func (a *interopAreas) check() error {
	families := make(map[string]bool, len(a.Families))
	for _, family := range a.Families {
		if family.ID == "" {
			return interopAreasError("declares a family with no id; give it one")
		}
		if family.Label == "" {
			return interopAreasError("gives the family %q no label; add one", family.ID)
		}
		if families[family.ID] {
			return interopAreasError("declares the family %q twice; keep one", family.ID)
		}
		families[family.ID] = true
	}
	keys := sitefacts.InteropProtocolKeys()
	described := make(map[string]bool, len(a.Areas))
	for index := range a.Areas {
		area := &a.Areas[index]
		if err := area.check(keys, families); err != nil {
			return err
		}
		if described[area.ID] {
			return interopAreasError("describes the area %q twice; keep one", area.ID)
		}
		described[area.ID] = true
	}
	for _, key := range keys {
		if !described[key] {
			return interopAreasError("has no entry for the area %q of the committed partition; add one with its label, family and what its cases cover", key)
		}
	}
	return nil
}

// check refuses one area that names a key outside keys, lacks its label or
// sentence, or names a family outside families. Only other may name none.
func (area *interopArea) check(keys []string, families map[string]bool) error {
	if !slices.Contains(keys, area.ID) {
		return interopAreasError("describes the area %q, which the committed partition does not have; remove the entry, or place cases in that area in internal/le/site/facts/sitefacts.go", area.ID)
	}
	if area.Label == "" {
		return interopAreasError("gives the area %q no label; add one", area.ID)
	}
	if area.Covers == "" {
		return interopAreasError("does not say what the cases of the area %q cover; add its covers sentence", area.ID)
	}
	if area.Family == "" {
		if area.ID == sitefacts.InteropProtocolOther {
			return nil
		}
		return interopAreasError("places the area %q in no family; name one of its families", area.ID)
	}
	if !families[area.Family] {
		return interopAreasError("places the area %q in the family %q, which it does not declare; declare the family or name a declared one", area.ID, area.Family)
	}
	return nil
}

// interopAreasError names the file before the problem, which carries its fix.
func interopAreasError(format string, arguments ...any) error {
	return fmt.Errorf("website/data/"+interopAreasFile+" "+format, arguments...)
}

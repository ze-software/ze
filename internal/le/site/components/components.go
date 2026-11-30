// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release, and where each spec's component is declared.
// Related: ../home_release.go -- the countdown, which renders the catalog
// Related: ../home_release_history.go -- the quarter's closures, whose components Closed resolves
// Related: ../../commit/specsubsystem.go -- the commit gate, which judges each carried spec with Declared

// Package components reads website/data/release-components.json, the
// catalog of the components the homepage countdown shows, and answers which
// component a spec declares. It is the one reader of that file in le, and the
// one statement of where a spec's component is declared.
//
// A release spec declares its component in its Subsystem header row. A spec
// outside the release declares it by that row when it has one, or else by its
// name in one component's specs list in the catalog. A spec closed before
// the rows existed is named, with its component, in the catalog's
// closed-before-rows record. Each spec is declared once.
//
// It is a leaf, as the topics package is: it parses bytes and imports nothing
// from the site renderer, so the commit tooling reads the catalog from a
// commit's prospective tree without linking the renderer or running its init.
package components

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// File is the catalog's path inside the website source tree, website/.
const File = "data/release-components.json"

// Path is the catalog's path from the checkout root.
const Path = "website/" + File

// Component is one component of the countdown.
type Component struct {
	ID    string `json:"id"`
	Short string `json:"short"`
	Title string `json:"title"`
	Note  string `json:"note,omitempty"`
	// Specs names the specs outside the release that declare this component
	// here rather than by a Subsystem row.
	Specs []string `json:"specs"`
}

// Catalog is the whole file. Only Parse builds a valid one.
type Catalog struct {
	// Quarter is the day the countdown's history begins, YYYY-MM-DD.
	Quarter string `json:"quarter"`
	// Release holds the components of the first release, After those that
	// come after it (the VPP data plane).
	Release []Component `json:"release"`
	After   []Component `json:"after"`
	// ClosedBeforeRows maps each release spec the quarter closed before specs
	// carried a Subsystem row to its component. It only shrinks: a spec closed
	// since carries its row, and the site build refuses a name the quarter's
	// history never closes.
	ClosedBeforeRows map[string]string `json:"closed-before-rows"`
}

// Kind is the part of the catalog a component id belongs to. The zero value
// is no component, so an id the catalog lacks never reads as one.
type Kind uint8

const (
	KindUnspecified Kind = iota
	KindRelease
	KindAfter
)

// Parse reads the catalog from content. name is the file the content came
// from, used in every refusal so the reader knows which file to fix.
//
// A catalog with an unknown key, no release component, an empty or repeated
// component id, a spec listed twice, or a closed-before-rows entry naming no
// release component is refused rather than answered: each would place a spec
// in a component the author did not choose.
func Parse(name string, content []byte) (Catalog, error) {
	var catalog Catalog
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&catalog); err != nil {
		return Catalog{}, opererr.Wrap(err, "read "+name, "the homepage countdown and the spec commit gate read each spec's component from it",
			"correct the JSON in "+name)
	}
	if len(catalog.Release) == 0 {
		return Catalog{}, opererr.New(name+" lists no release component",
			"the homepage countdown would be empty, and every Subsystem row would name an unknown component",
			`add a "release" array of components with an id, a short name and a title to `+name)
	}
	seen := map[string]bool{}
	listed := map[string]string{}
	for _, part := range [][]Component{catalog.Release, catalog.After} {
		for index := range part {
			if err := catalog.checkComponent(name, &part[index], seen, listed); err != nil {
				return Catalog{}, err
			}
		}
	}
	for spec, id := range catalog.ClosedBeforeRows {
		if catalog.KindOf(id) != KindRelease {
			return Catalog{}, opererr.New(name+": closed-before-rows places "+spec+" in "+id+", which is no release component",
				"a closed spec counts for the release component it belonged to when it closed",
				"set "+spec+" to one of the release ids in "+name+": "+strings.Join(catalog.ReleaseIDs(), ", "))
		}
		if other, twice := listed[spec]; twice {
			return Catalog{}, opererr.New(name+" declares "+spec+" twice, in closed-before-rows and in the specs of "+other,
				"a spec is declared once, so the countdown counts it once",
				"remove "+spec+" from the specs of "+other+" in "+name)
		}
	}
	return catalog, nil
}

// checkComponent refuses a component with no id, an id another component
// holds, or a spec another list names.
func (c *Catalog) checkComponent(name string, component *Component, seen map[string]bool, listed map[string]string) error {
	if component.ID == "" {
		return opererr.New(name+" holds a component with no id",
			"a Subsystem row names its component by id", `give the component titled "`+component.Title+`" an id in `+name)
	}
	if seen[component.ID] {
		return opererr.New(name+" holds two components with the id "+component.ID,
			"a Subsystem row naming that id would belong to both", "give one of them another id in "+name)
	}
	seen[component.ID] = true
	for _, spec := range component.Specs {
		if other, twice := listed[spec]; twice {
			return opererr.New(name+" lists "+spec+" under both "+other+" and "+component.ID,
				"a spec is declared once, so the countdown counts it once", "remove "+spec+" from one of the two lists in "+name)
		}
		listed[spec] = component.ID
	}
	return nil
}

// KindOf answers which part of the catalog holds id, and KindUnspecified
// for an id it does not hold.
func (c *Catalog) KindOf(id string) Kind {
	for index := range c.Release {
		if c.Release[index].ID == id {
			return KindRelease
		}
	}
	for index := range c.After {
		if c.After[index].ID == id {
			return KindAfter
		}
	}
	return KindUnspecified
}

// ReleaseIDs answers the release component ids, in the catalog's order.
func (c *Catalog) ReleaseIDs() []string {
	ids := make([]string, 0, len(c.Release))
	for index := range c.Release {
		ids = append(ids, c.Release[index].ID)
	}
	return ids
}

// Listed answers the component whose specs list names spec, and false when
// no list does.
func (c *Catalog) Listed(spec string) (string, bool) {
	for _, part := range [][]Component{c.Release, c.After} {
		for index := range part {
			if slices.Contains(part[index].Specs, spec) {
				return part[index].ID, true
			}
		}
	}
	return "", false
}

// Declared answers the component an open spec declares, and false for a spec
// outside the release that declares none. spec is its name, file its path from
// the checkout root, release whether it is a spec of the first release
// (filed under plan/release/), and rows the values of every Subsystem row its
// header table holds.
//
// This is the one statement of where a spec's component is declared, which
// the commit gate and the site build both ask. A release spec MUST carry one
// Subsystem row naming a release component. A spec outside the release may
// carry a row naming any component, or be named in one specs list, never
// both. Anything else is refused, naming the spec and the edit that fixes it.
func (c *Catalog) Declared(spec, file string, release bool, rows []string) (string, bool, error) {
	listed, isListed := c.Listed(spec)
	if len(rows) > 1 {
		return "", false, opererr.New(file+" has "+strconv.Itoa(len(rows))+" Subsystem rows",
			"a spec belongs to one component, and the countdown cannot tell which row is meant",
			"keep one Subsystem row in the header table of "+file)
	}
	if len(rows) == 0 {
		if release {
			return "", false, c.missingRow(file, "has no Subsystem row", listed, isListed)
		}
		return listed, isListed, nil
	}
	id := rows[0]
	if id == "" {
		if release {
			return "", false, c.missingRow(file, "has an empty Subsystem row", listed, isListed)
		}
		return "", false, opererr.New(file+" has an empty Subsystem row",
			"an empty row names no component, so the spec is counted nowhere",
			"write one of these ids in its Subsystem row, or delete the row: "+c.allIDs())
	}
	if isListed {
		return "", false, opererr.New(file+" declares its component twice: its Subsystem row names "+id+
			" and "+Path+" lists "+spec+" under "+listed,
			"a spec is declared once, and the row is the declaration a spec carries with it",
			"remove "+spec+" from the specs of "+listed+" in "+Path)
	}
	switch c.KindOf(id) {
	case KindRelease:
		return id, true, nil
	case KindAfter:
		if release {
			return "", false, opererr.New(file+" names "+id+" in its Subsystem row, a component that comes after the first release",
				"a release spec keeps its work in the first release and defers its "+id+" part, so it counts for a release component",
				"write one of these ids in its Subsystem row: "+strings.Join(c.ReleaseIDs(), ", "))
		}
		return id, true, nil
	case KindUnspecified:
	}
	return "", false, opererr.New(file+" names "+id+" in its Subsystem row, which "+Path+" does not hold",
		"the countdown counts a spec in the component its row names, and there is no such component",
		"write one of these ids in its Subsystem row: "+c.idsFor(release))
}

// missingRow is the refusal of a release spec with no usable Subsystem row.
// A spec a list still names gets the id the list gives it.
func (c *Catalog) missingRow(file, problem, listed string, isListed bool) error {
	why := "every spec of the first release declares its component in its Subsystem row, so the countdown can count it"
	if isListed {
		return opererr.New(file+" "+problem+", and "+Path+" still lists it under "+listed, why,
			"add | Subsystem | "+listed+" | to its header table, and remove it from the specs of "+listed+" in "+Path)
	}
	return opererr.New(file+" "+problem, why,
		"add | Subsystem | <id> | to its header table, with one of these ids: "+strings.Join(c.ReleaseIDs(), ", "))
}

// Closed answers the component of a release spec the quarter closed: the one
// the Subsystem row of its last committed text names, given as rows, or else
// the one closed-before-rows gives it. A spec declared by both, or by
// neither, and a row naming no release component, are refused.
func (c *Catalog) Closed(spec string, rows []string) (string, error) {
	frozen, isFrozen := c.ClosedBeforeRows[spec]
	if len(rows) == 0 {
		if isFrozen {
			return frozen, nil
		}
		return "", opererr.New("the release spec "+spec+" closed this quarter with no Subsystem row, and closed-before-rows in "+Path+" does not name it",
			"the countdown counts each closed spec for its component, and nothing says which one this is",
			`add "`+spec+`": "<id>" to closed-before-rows in `+Path+", with one of these ids: "+strings.Join(c.ReleaseIDs(), ", "))
	}
	if isFrozen {
		return "", opererr.New("the closed spec "+spec+" is declared twice: by the Subsystem row of its last text and in closed-before-rows in "+Path,
			"a spec is declared once, and the row it closed with is its declaration",
			"remove "+spec+" from closed-before-rows in "+Path)
	}
	id := rows[0]
	if len(rows) == 1 {
		if c.KindOf(id) == KindRelease {
			return id, nil
		}
	}
	return "", opererr.New("the release spec "+spec+" closed with the Subsystem rows "+strings.Join(rows, ", ")+", which name no one release component of "+Path,
		"the countdown counts each closed spec for the one release component its row names",
		"restore the component "+id+" in "+Path+" until the quarter in it moves past the day "+spec+" closed")
}

// idsFor lists the ids a spec may name: the release ids for a release spec,
// every id for another.
func (c *Catalog) idsFor(release bool) string {
	if release {
		return strings.Join(c.ReleaseIDs(), ", ")
	}
	return c.allIDs()
}

// allIDs lists every component id, release first.
func (c *Catalog) allIDs() string {
	ids := c.ReleaseIDs()
	for index := range c.After {
		ids = append(ids, c.After[index].ID)
	}
	return strings.Join(ids, ", ")
}

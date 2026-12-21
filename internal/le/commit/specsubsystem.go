// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Related: prepare.go -- Create, which calls this gate after specMechanismsRefusal
// Related: review.go -- workingTreeSides, the two sides this gate reads
// Related: changechecks.go -- changeOf, the change whose declarations the owner comparison reads
// Related: ../site/components/components.go -- Declared, the one statement of where a spec's component is declared
// Related: ../feature/owner.go -- OwnersOf, which declarations own a directory

package commit

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/site/components"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// specSubsystemRefusal refuses a commit that leaves a spec's component
// declared wrongly, as components.Declared states the rule: a spec under
// plan/release/ or plan/post-release/ with a missing, empty, repeated or
// unknown Subsystem row, and a release spec naming a component that comes
// after the first release; a spec both carrying a row and listed in the
// catalog; a row naming an id the catalog lacks.
//
// It judges every spec the commit carries, as the commit carries it, edited
// or not, so a spec moved between trees is judged at its new path. A
// commit that carries the catalog (website/data/release-components.json)
// has every spec the tree will hold judged against the catalog it carries,
// so removing an id or listing a spec cannot orphan or doubly declare one it
// does not touch. A commit that removes the catalog is refused.
//
// A carried spec whose row is well formed is also compared with the owners of
// the directories it changes (specOwnerRefusals).
func specSubsystemRefusal(root string, paths, removed []string, selection hunks.Selection, head string) error {
	if slices.Contains(removed, components.Path) {
		return opererr.New(components.Path+" is removed by this commit",
			"every spec's component is declared against it, and the homepage countdown reads it",
			"drop `remove "+components.Path+"` from the ./le commit create command, then prepare the commit again")
	}
	carriesCatalog := slices.Contains(paths, components.Path)
	var judged []string
	for _, path := range paths {
		if specpath.IsSpec(path) {
			judged = append(judged, path)
		}
	}
	if len(judged) == 0 {
		if !carriesCatalog {
			return nil
		}
	}
	sides := workingTreeSides(root, head, selection)
	side := sides.Before
	if carriesCatalog {
		side = sides.After
	}
	content, present, problem := side(components.Path)
	if problem != "" {
		return couldNotRun(errors.New("read " + components.Path + " to judge the Subsystem rows of the carried specs: " + problem))
	}
	// refuse-by-default: guards Create -- a tree with no catalog declares no component and has no countdown to count a spec in; removing the catalog from a tree holding it is refused above
	if !present {
		return nil
	}
	catalog, err := components.Parse(components.Path, []byte(content))
	if err != nil {
		return err
	}
	texts := map[string]string{}
	if carriesCatalog {
		held, err := committedUnder(root, head, "plan")
		if err != nil {
			return couldNotRun(errors.New("read the specs at " + head + " to judge them against the carried " + components.Path + ": " + err.Error()))
		}
		for path, text := range held {
			if !specpath.IsSpec(path) {
				continue
			}
			if slices.Contains(removed, path) {
				continue
			}
			texts[path] = text
			if !slices.Contains(judged, path) {
				judged = append(judged, path)
			}
		}
	}
	for _, path := range paths {
		if !specpath.IsSpec(path) {
			continue
		}
		// A spec the commit removes leaves the tree, as a move leaves its old
		// path, and the working-tree copy the commit script deletes once the
		// commit lands is not judged.
		if slices.Contains(removed, path) {
			continue
		}
		text, present, problem := sides.After(path)
		if problem != "" {
			return couldNotRun(errors.New("judge the Subsystem row of " + path + ": " + problem))
		}
		if present {
			texts[path] = text
		}
	}
	slices.Sort(judged)
	var problems []string
	declared := map[string]string{} // carried spec -> its text, where the row is well formed
	for _, path := range judged {
		text, present := texts[path]
		if !present {
			continue
		}
		if _, _, err := catalog.Declared(specpath.Stem(path), path, specstatus.SubsystemRows(text)); err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if slices.Contains(paths, path) {
			declared[path] = text
		}
	}
	misplaced, err := specOwnerRefusals(changeOf(root, paths, removed, selection, head), sides, &catalog, declared)
	if err != nil {
		return couldNotRun(fmt.Errorf("compare the Subsystem rows of the carried specs with the owners of their directories: %w", err))
	}
	problems = append(problems, misplaced...)
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "\n\n"))
}

// evidenceComponent is the component of tooling and proof work, which spans
// the directories of every other one, so its specs are never compared.
const evidenceComponent = "evidence"

// misplacement is a spec whose Subsystem row names one component while every
// directory it changes belongs to another.
type misplacement struct {
	written string // the id its row names
	owner   string // the component that owns every directory
	owned   string // each directory with the declarations that place it
}

// specOwnerRefusals answers one refusal per spec of carried, path to text,
// whose Subsystem row contradicts the owners of the directories it changes,
// over the declarations the commit leaves. A contradiction its parent text
// already held, at the path it had there, is existing debt and is not refused.
func specOwnerRefusals(change changecheck.Change, sides specpath.Sides, catalog *components.Catalog, carried map[string]string) ([]string, error) {
	var comparable []string
	for _, path := range slices.Sorted(maps.Keys(carried)) {
		if _, directories := specPlacement(carried[path]); len(directories) != 0 {
			comparable = append(comparable, path)
		}
	}
	if len(comparable) == 0 {
		return nil, nil
	}
	declarations, err := feature.DeclarationsLeft(change)
	if err != nil {
		return nil, err
	}
	prior, err := specpath.PriorPaths(change.Paths, change.Removed, sides)
	if err != nil {
		return nil, err
	}
	var refusals []string
	for _, path := range comparable {
		found, contradicts := misplacedSpec(carried[path], declarations)
		if !contradicts {
			continue
		}
		// A declaration naming an id the catalog lacks places a directory in
		// no component; `./le feature check` refuses that declaration.
		if catalog.KindOf(found.owner) == components.KindUnspecified {
			continue
		}
		old, continues := prior[path]
		if !continues {
			old = path
		}
		before, held, err := change.Before(old)
		if err != nil {
			return nil, fmt.Errorf("read %s at the commit's parent: %w", old, err)
		}
		if held {
			if sameMisplacement(before, &found, declarations) {
				continue
			}
		}
		refusals = append(refusals, misplacedRefusal(path, &found, catalog))
	}
	return refusals, nil
}

// specPlacement answers the one component id a spec's row names and the
// directories it changes, and no directory for a spec that is not compared:
// one with no single row, one of evidenceComponent, or one that declares none.
func specPlacement(text string) (written string, directories []string) {
	rows := specstatus.SubsystemRows(text)
	if len(rows) != 1 {
		return "", nil
	}
	if rows[0] == evidenceComponent {
		return "", nil
	}
	return rows[0], speccitation.SpecSubsystemDirs(text)
}

// misplacedSpec reports whether every directory text changes has an owner, all
// the owners share one component, and that component is not the one its row
// names. Any other mix gives no single answer, so it is no contradiction.
func misplacedSpec(text string, declarations []feature.Declaration) (misplacement, bool) {
	written, directories := specPlacement(text)
	owner := ""
	owned := make([]string, 0, len(directories))
	for _, directory := range directories {
		owners := feature.OwnersOf(declarations, directory)
		if len(owners) == 0 {
			return misplacement{}, false
		}
		sources := make([]string, 0, len(owners))
		for _, declaration := range owners {
			if owner == "" {
				owner = declaration.Subsystem
			}
			if declaration.Subsystem != owner {
				return misplacement{}, false
			}
			sources = append(sources, declaration.Source)
		}
		owned = append(owned, directory+" by "+strings.Join(sources, " and "))
	}
	if owner == "" {
		return misplacement{}, false
	}
	if owner == written {
		return misplacement{}, false
	}
	return misplacement{written: written, owner: owner, owned: strings.Join(owned, ", ")}, true
}

// sameMisplacement reports whether before, the spec's parent text, names the
// same component against the same owner as found.
func sameMisplacement(before string, found *misplacement, declarations []feature.Declaration) bool {
	was, contradicted := misplacedSpec(before, declarations)
	if !contradicted {
		return false
	}
	return was.written == found.written && was.owner == found.owner
}

// misplacedRefusal names the edit that makes the row agree with the owners. A
// release spec cannot name a component that comes after the release
// (components.Declared), so there the spec moves instead.
func misplacedRefusal(path string, found *misplacement, catalog *components.Catalog) string {
	fix := "write | Subsystem | " + found.owner + " | in the header table of " + path
	if components.PlacementOf(path) == components.PlacementRelease {
		if catalog.KindOf(found.owner) == components.KindAfter {
			fix = "move " + path + " under plan/post-release/, because " + found.owner +
				" comes after the first release, and write | Subsystem | " + found.owner + " | in its header table"
		}
	}
	return opererr.New(path+" names "+found.written+" in its Subsystem row, and every directory it changes belongs to "+
		found.owner+": "+found.owned,
		"the homepage counts a spec in the component its row names, so this one would count in the wrong tile", fix).Error()
}

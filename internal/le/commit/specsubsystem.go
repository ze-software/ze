// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Related: prepare.go -- Create, which calls this gate after specMechanismsRefusal
// Related: review.go -- workingTreeSides, the two sides this gate reads
// Related: ../site/components/components.go -- Declared, the one statement of where a spec's component is declared

package commit

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	"github.com/ze-software/ze/internal/le/site/components"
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
	for _, path := range judged {
		text, present := texts[path]
		if !present {
			continue
		}
		if _, _, err := catalog.Declared(specpath.Stem(path), path, specstatus.SubsystemRows(text)); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "\n\n"))
}

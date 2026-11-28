// Design: docs/contributing/spec-workflow.md -- moving a spec between queues
// Related: move.go -- Move, which holds every rewritten text to specstatus.Relocated
// Related: ../path/specpath.go -- ReferenceExpression and Cited, what a citation of a spec is

package specmove

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// specReference matches a spec's path as prose cites it, from the checkout
// root or relative to the citing file. specpath declares the expression, and
// the relocation rule compiles the same one, so a path this rewrite sees is a
// path Relocated judges.
var specReference = regexp.MustCompile(specpath.ReferenceExpression())

// citation is one move of the spec at from to the path to, as a citing text
// sees it: the text sat at citer before the move and sits at placed after it.
// For every file but the moved spec, citer and placed are the same path.
type citation struct {
	from, to       string
	citer, placed  string
	filed          func(path string) bool
	keptReferences []string
}

// recite answers text with every citation of the moved spec re-pointed at its
// new path, in the form the citation was written in. When the text itself
// moves, a relative citation of another spec is re-pointed too, so it still
// names the spec it named; one whose target is not filed at a current queue
// path is left as written and recorded in keptReferences, because no path a
// relocation accepts names it. Every other byte stays as it was.
func (c *citation) recite(text string) string {
	return specReference.ReplaceAllStringFunc(text, c.repoint)
}

// repoint answers the reference that names, from placed, the spec reference
// named from citer.
func (c *citation) repoint(reference string) string {
	target, cited := specpath.Cited(c.citer, reference)
	if !cited {
		return reference
	}
	destination := target
	if target == c.from {
		destination = c.to
	}
	if !strings.HasPrefix(reference, ".") {
		return destination
	}
	if path.Join(path.Dir(c.placed), reference) == destination {
		return reference
	}
	if destination != c.to {
		if !c.filed(destination) {
			c.keptReferences = append(c.keptReferences, reference)
			return reference
		}
	}
	return relativeReference(path.Dir(c.placed), destination)
}

// relativeReference answers target, a root-relative path, as a Markdown link
// from dir writes it: always opening with ./ or ../, the only spelling of a
// relative citation the reference expression matches.
func relativeReference(dir, target string) string {
	relative, err := filepath.Rel(filepath.FromSlash(dir), filepath.FromSlash(target))
	if err != nil {
		// Both paths are root-relative and clean, so Rel always answers; a
		// failure here is a Ze defect in the caller.
		panic("BUG: specmove.relativeReference: " + err.Error())
	}
	relative = filepath.ToSlash(relative)
	if strings.HasPrefix(relative, "../") {
		return relative
	}
	return "./" + relative
}

// Design: docs/contributing/gh-pages.md -- the wiki's configuration examples, judged as the website's are
// Related: examplebatch.go -- the batch and the labels both surfaces share.
// Related: wiki/examples.go -- reads the pages and calls checkWikiExamples through its seam.

package site

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/textbuf"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

// checkWikiExamples judges the examples of the wiki pages with the labels, the
// contexts and the Linux Ze the website's own examples are judged with. An
// unmarked configuration is recognized by the roots of this checkout's schema,
// because a wiki check has no built website to read them from.
func checkWikiExamples(ctx context.Context, repository string, pages []sitewiki.ExamplePage) (sitewiki.ExampleReport, error) {
	roots, err := liveConfigRoots(ctx, repository)
	if err != nil {
		return sitewiki.ExampleReport{}, fmt.Errorf("read the configuration roots of this checkout: %w", err)
	}
	return judgeWikiExamples(ctx, repository, pages, roots, validateSiteExamples)
}

// liveConfigRoots answers the configuration tree of the daemon this checkout
// builds.
func liveConfigRoots(ctx context.Context, repository string) (roots map[string]configNode, err error) {
	dir, err := os.MkdirTemp("", "ze-wiki-examples-*")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if _, err := configTreeFrom(ctx, repository, dir, ""); err != nil {
		return nil, err
	}
	_, roots, err = readConfigTree(dir)
	return roots, err
}

// judgeWikiExamples refuses each unmarked configuration and each marked one Ze
// does not accept, by page and line. An unmarked one does not stop the marked
// ones from being judged, so one run names everything the author must correct.
func judgeWikiExamples(ctx context.Context, repository string, pages []sitewiki.ExamplePage, roots map[string]configNode, validate exampleValidator) (sitewiki.ExampleReport, error) {
	batch := exampleBatch{refuse: wikiExampleRefusal}
	var refusals []artifactRefusal
	for _, page := range pages {
		examples, unmarked, err := markdownExamples(page.Source, roots)
		if err != nil {
			return sitewiki.ExampleReport{}, fmt.Errorf("read examples in %s: %w", page.Name, err)
		}
		for _, line := range unmarked {
			refusals = append(refusals, wikiUnmarkedRefusal(wikiExamplePlace(page.Name, line)))
		}
		for _, example := range examples {
			var where textbuf.Buffer
			where.Str(wikiExamplePlace(page.Name, example.line)).Str(" (").Str(example.label).Byte(')')
			batch.add(where.String(), example.label, example.body)
		}
	}
	checked, refused, err := batch.validate(ctx, repository, validate)
	if err != nil {
		return sitewiki.ExampleReport{}, err
	}
	refusals = append(refusals, refused...)
	report := sitewiki.ExampleReport{Checked: checked}
	for _, refusal := range refusals {
		report.Refused = append(report.Refused, sitewiki.ExampleRefusal(refusal))
	}
	return report, nil
}

func wikiExamplePlace(page string, line int) string {
	var place textbuf.Buffer
	return place.Str(page).Byte(':').Int(int64(line)).String()
}

// wikiExampleRefusal refuses one marked example, as exampleRefusal does for the
// website: a machine whose kernel cannot judge an example leaves it refused.
func wikiExampleRefusal(where, why string) artifactRefusal {
	return artifactRefusal{
		Problem: "Ze refused the configuration in the wiki's " + where,
		Why:     why,
		Fix: "If Ze names a kernel feature or module this machine lacks, leave the example as it is and run the check on the lab kernel: " +
			`./le --name <name> test qemu docker-lab lab "site wiki check" timeout 15m` +
			". Otherwise correct the example in the wiki page, and in the docs/ page it follows if that page shows it too, then run ./le site wiki check working-tree.",
	}
}

func wikiUnmarkedRefusal(where string) artifactRefusal {
	return artifactRefusal{
		Problem: "The wiki's " + where + " has an unmarked Ze configuration.",
		Why:     "Nothing validates a configuration without a label, so a reader can copy settings that Ze refuses.",
		Fix: "Put it in a fence labeled ze, or with the ze- context label its docs/ counterpart carries. " +
			"Label what is not a configuration for what it is, such as yang or template. Then run ./le site wiki check working-tree.",
	}
}

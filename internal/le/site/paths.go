// Design: website/AI.md -- website sources and the Pages artifact are separate trees
package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	testhealth "github.com/ze-software/ze/internal/le/test/health"
)

// Paths is the filesystem contract shared by every site action.
type Paths struct {
	Repository string
	Source     string
	Output     string

	// producerReview is set for a named-producer run, which skips RenderAssets.
	producerReview bool

	// reviewNightly is the nightly base a producer render of the homepage
	// names with the nightly word (keywordNightly, namedReviewNightly). Every
	// other render leaves it empty and names nightlyBaseURL (nightlyBase).
	reviewNightly string

	// testHealth answers the test-health render of Repository. Build sets it
	// to one run-once read shared by every page that states a test count: a
	// render walks every test file in the tree, and the build asked for it
	// twice, once for the testing-health page and once for the site facts.
	// One read also keeps the two pages on one answer. A Paths built without
	// it (a test that calls one producer) reads liveTestHealth directly.
	testHealth func() (testhealth.Rendered, error)

	// rfcCorpus answers the RFC corpus of Repository, derived once for one
	// build for the same two reasons: several surfaces of one build state RFC
	// numbers, and each derivation re-verifies every stored proof. A Paths
	// built without it reads liveRFCCorpus directly.
	rfcCorpus func() (*rfcCorpus, error)

	// featureCatalog shares one read-only catalog per build. Resolving the
	// cards includes checking heading IDs in the larger reference guides.
	featureCatalog func() (featureData, error)
}

// readRFCCorpus answers the RFC corpus this build reads.
func (p Paths) readRFCCorpus() (*rfcCorpus, error) {
	if p.rfcCorpus == nil {
		return liveRFCCorpus(p.Repository)
	}
	return p.rfcCorpus()
}

// readTestHealth answers the test-health render this build reads.
func (p Paths) readTestHealth() (testhealth.Rendered, error) {
	if p.testHealth == nil {
		return liveTestHealth(p)
	}
	return p.testHealth()
}

// nightlyBase answers the nightly base the homepage names: the review base a
// producer render was given, and the declared nightlyBaseURL on every other
// render.
func (p Paths) nightlyBase() string {
	if p.reviewNightly == "" {
		// refuse-by-default: guards renderHome -- no review base was named, so the declared base stands
		return nightlyBaseURL
	}
	return p.reviewNightly
}

// ResolvePaths derives the site source and output roots from one checkout.
// Every site action resolves its output here, the sub-areas outside this
// package (site fleet-demo) included, so each refuses an output inside the
// website sources the same way.
func ResolvePaths(repository, output string) (Paths, error) {
	root, err := filepath.Abs(repository)
	if err != nil {
		return Paths{}, err
	}
	root = filepath.Clean(root)
	if output == "" {
		output = filepath.Join(filepath.Dir(root), "gh-pages")
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return Paths{}, err
	}
	source := sourceRoot(root)
	if output == source || pathWithin(source, output) {
		return Paths{}, fmt.Errorf("site output must be outside the website source tree: %s", output)
	}
	if info, statErr := os.Stat(source); statErr != nil || !info.IsDir() {
		if statErr == nil {
			statErr = fmt.Errorf("not a directory")
		}
		return Paths{}, fmt.Errorf("website source %s: %w", source, statErr)
	}
	return Paths{Repository: root, Source: source, Output: filepath.Clean(output)}, nil
}

// sourceRoot answers the website sources of one checkout. Every site action
// derives them from the repository root rather than taking them as a second
// path, so a caller that holds the checkout holds the sources too.
func sourceRoot(repository string) string {
	return filepath.Join(repository, "website")
}

func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// drawnSource holds the authored parts of each drawn page (drawn.go), under
// website/.
const drawnSource = "pages"

// sourceOnlyDirectories are directories under website/ that must not be
// published. The list is DEFENSIVE: an entry naming nothing costs nothing and
// catches the directory the day it appears, which is why `.claude` and
// `.github` are here while website/ holds neither today. Do not prune an entry
// merely because it currently matches nothing.
//
// Three entries match nothing in website/ today: `.claude`, `.github` and
// `presentations/tools`. The first two are ordinary defense. The third names a
// directory that was RETIRED -- website/presentations went with eae282592
// ("make le a ze personality and retire make and scripts") -- and it is kept
// anyway, because TestSourceOnlyBoundary pins presentations/tools/bundle.go
// and dropping the entry would mean deleting that case to make the list tidy.
//
// `changes/fragments` holds the news fragments an agent writes when it closes a
// change (website/changes/fragments/README.md). A fragment is an unverified
// claim, read by the weekly writer and the release notes, so the build stages
// it with every other source file and this entry trims it before deployment.
//
// `compare` holds only Markdown sources. Its pages publish under the release
// directory (versionRoute). `pages` holds the parts the drawn pages are
// made from.
var sourceOnlyDirectories = []string{
	".claude", ".github", "assets/css", "assets/js", "blog/posts",
	"changes/discord", "changes/fragments", "changes/posts", "compare", drawnSource, "presentations/tools", "tools",
}

var sourceOnlyFiles = map[string]bool{
	".gitignore": true, "AI.md": true, "assets/vendor/README.md": true,
	"assets/vendor/fonts/README.md": true, "CACHEDIR.TAG": true,
	"contribute/contribute.md": true, "contribute/guide.md": true,
	"data/plain-figure-ratchet.json": true,
	"docs/docs.md":                   true, "faq/faq.md": true, "install.sh": true, "legal/legal.md": true, "license/license.md": true,
	"quality/browser-editor.md": true, "quality/functional-ci.md": true,
	"quality/qemu-interop-release.md": true, "quality/quality.md": true,
	"quality/unit-fuzz-mutation.md": true, "quality/verify-debugging.md": true,
	"serve-website.sh": true,
}

// isSourceOnly reports whether a source-relative path must not be deployed.
func isSourceOnly(name string) bool {
	name = strings.Trim(strings.ReplaceAll(filepath.ToSlash(name), "//", "/"), "/")
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".webm":
		return true
	}
	if sourceOnlyFiles[name] {
		return true
	}
	for _, directory := range sourceOnlyDirectories {
		if name == directory || strings.HasPrefix(name, directory+"/") {
			return true
		}
	}
	return false
}

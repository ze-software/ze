// Design: website/AI.md -- the docs producer publishes the repository's Markdown
package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/le/derived"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestDocsDestinationPrefersAnExactMappingOverAPrefix pins the ORDER the two
// destination tables are consulted in.
//
// Both tables match architecture/config/deprecated-options.md: the exact table
// sends it to reference/deprecations, and the architecture/ prefix would send
// it to architecture/config/deprecated-options. The published site carries the
// first, so a prefix consulted first would move a live route.
func TestDocsDestinationPrefersAnExactMappingOverAPrefix(t *testing.T) {
	cases := []struct {
		source string
		want   string
	}{
		{"architecture/config/deprecated-options.md", "reference/deprecations"},
		{"architecture/route-selection.md", "architecture/route-selection"},
		{"contributing/testing.md", "contribute/testing"},
		{"contributing/documentation-testing.md", "contribute/documentation-testing"},
		{"guide/netlab.md", "guides/netlab"},
		{"guide/anomaly.md", "guides/anomaly"},
		{"plugin-development.md", "developers/plugins"},
		{"plugin-development/commands.md", "developers/plugins/commands"},
		{"architecture.md", "architecture"},
	}
	for _, want := range cases {
		t.Run(want.source, func(t *testing.T) {
			got, err := docsDestination(want.source)
			if err != nil {
				t.Fatalf("destination: %v", err)
			}
			if got != want.want {
				t.Errorf("%s publishes to %q, want %q", want.source, got, want.want)
			}
		})
	}
}

// TestDocsDestinationRefusesAnUnmappedSource pins the absence of a default.
//
// The retired registry raised rather than falling back to docs/<stem>, so a new
// source family had to state its public URL before it could publish. A fallback
// would publish a route nobody chose, under a URL nobody reviewed.
func TestDocsDestinationRefusesAnUnmappedSource(t *testing.T) {
	for _, source := range []string{"nowhere.md", "labs/l2tp-interop.md", "standards/rfc/short/rfc4271.md"} {
		if got, err := docsDestination(source); err == nil {
			t.Errorf("%s has no public destination and must be refused, not sent to %q", source, got)
		}
	}
}

// TestDocsManifestNamesEachSourceOnce covers the recovered manifest itself.
//
// The retired registry named architecture/config/deprecated-options.md twice
// and Python deduped it silently. Every row must also name a source that
// exists, or the producer publishes a page from nothing.
func TestDocsManifestNamesEachSourceOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, row := range docsManifest {
		if seen[row.Source] {
			t.Errorf("the manifest names %s twice", row.Source)
		}
		seen[row.Source] = true
	}
	// 115 recovered rows, plus ai-development.md, the Docker deployment guide,
	// the AI agent guide, the features-by-data-plane guide, the SSH-forwarded
	// AI assistant guide, the network instances guide, the fleet interface guide,
	// the six source comparisons (BIRD, freeRtr, FRR, osvbng, Teraplane and VyOS) and the 11 guides
	// TestEveryGuideIsPublished found left off the site.
	if len(docsManifest) != 139 {
		t.Errorf("the manifest holds %d rows, want the 115 recovered rows plus ai-development.md, Docker, guide/ai-agent.md, guide/dataplane-features.md, guide/ssh-ai-assistant.md, guide/network-instances.md, guide/fleet-interface.md, six source comparisons and 11 more guides", len(docsManifest))
	}
}

// VALIDATES: the website publishes the policy routing guide, which has the one table of routing
// rule priorities, and the network instances guide, which links to that table and has none of its own.
// PREVENTS: an operator who reads two tables that disagree, or finds none.
func TestNetworkInstanceGuidePublished(t *testing.T) {
	const priorities, instances = "guide/policy-routing.md", "guide/network-instances.md"
	const table = "| Priority | Owner |"
	text := map[string]string{}
	for _, guide := range []string{priorities, instances} {
		if !slices.ContainsFunc(docsManifest, func(row docsManifestRow) bool { return row.Source == guide }) {
			t.Errorf("the site does not publish %s", guide)
		}
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", filepath.FromSlash(guide)))
		if err != nil {
			t.Fatal(err)
		}
		text[guide] = string(raw)
	}
	if strings.Count(text[priorities], table) != 1 {
		t.Errorf("%s has not exactly one table of priorities", priorities)
	}
	if strings.Contains(text[instances], table) {
		t.Errorf("%s has a table of priorities of its own", instances)
	}
	if !strings.Contains(text[instances], "(policy-routing.md#routing-rule-priorities)") {
		t.Errorf("%s does not link to the table of priorities", instances)
	}
}

// unpublishedGuides names each page under docs/guide/ the site leaves out, and
// why. A guide that is neither here nor in docsManifest is one nobody decided
// about, which is what TestEveryGuideIsPublished refuses.
var unpublishedGuides = map[string]string{
	"guide/README.md":            "the repository's own index; website/guides/index.md is the site's",
	"guide/mcp/README.md":        "the repository's own index; website/guides/index.md is the site's",
	"guide/REVIEW-LOG.md":        "a record of documentation reviews, not a guide",
	"guide/command-catalogue.md": "generated from the binary; the site renders its own command pages",
	"guide/status.md":            "the site publishes the generated feature status at reference/feature-status/",
}

// VALIDATES: every guide reaches the site, and a reader can find it there.
//
// The site publishes only the sources docsManifest names, so a guide written
// without a row was left off with nothing to say so: 11 were by 2026-12-21.
func TestEveryGuideIsPublished(t *testing.T) {
	root := repositoryRoot(t)
	manifest, err := docsLinkManifest()
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	hub := string(readSource(t, "website/guides/index.md"))
	docs := filepath.Join(root, "docs")
	guides := 0
	err = filepath.WalkDir(filepath.Join(docs, "guide"), func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(name) != ".md" {
			return err
		}
		relative, err := filepath.Rel(docs, name)
		if err != nil {
			return err
		}
		guides++
		source := filepath.ToSlash(relative)
		destination, published := manifest[source]
		_, leftOut := unpublishedGuides[source]
		switch {
		case published && leftOut:
			t.Errorf("docs/%s is published, and unpublishedGuides still says it is not: remove it there", source)
		case !published && !leftOut:
			t.Errorf("docs/%s is not on the website: add its row to docsManifest (docsmanifest.go) and its link to website/guides/index.md, or say in unpublishedGuides why the site leaves it out", source)
		}
		page, isGuide := strings.CutPrefix(destination, "guides/")
		if isGuide && !strings.Contains(hub, "("+page+"/)") {
			t.Errorf("website/guides/index.md does not link %s/, so a reader of the guides page cannot find docs/%s", page, source)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk docs/guide: %v", err)
	}
	if guides == 0 {
		t.Fatal("docs/guide holds no page, so this test checked nothing")
	}
	for source := range unpublishedGuides {
		if _, err := os.Stat(filepath.Join(docs, filepath.FromSlash(source))); err != nil {
			t.Errorf("unpublishedGuides names docs/%s: %v", source, err)
		}
	}
}

// TestEveryDocsProducerSourceExists checks the whole page set against the tree.
// A row naming a moved or deleted file is a published route with no producer,
// which is the failure this spec exists to remove.
//
// A source liveDocSources names is DERIVED, so the tree is not where it comes
// from and its absence is not a defect. Such a row owes a producer instead, and
// TestTheRFCStatusPageRendersWithoutItsCommittedCopy is what checks that half.
func TestEveryDocsProducerSourceExists(t *testing.T) {
	root := repositoryRoot(t)
	pages, err := docsProducerPages()
	if err != nil {
		t.Fatalf("pages: %v", err)
	}
	// 148 recovered pages, less project/roadmap/, project/, use-cases/ and
	// reference/feature-status/ (owned by their dedicated producers), plus
	// legal/, project/ai-development/, Docker, guides/ai-agent/, the 5 non-BGP
	// use cases, guides/dataplane-features/, guides/ssh-ai-assistant/,
	// guides/network-instances/, guides/fleet-interface/ and 11
	// more guides, plus compare/igp/, the 25 section pages of the
	// comparisons and the 6 source comparisons under compare/source/.
	if len(pages) != 200 {
		t.Errorf("the docs producer publishes %d pages, want 200 (144 recovered pages plus legal/, project/ai-development/, Docker, guides/ai-agent/, the 5 non-BGP use cases, guides/dataplane-features/, guides/ssh-ai-assistant/, guides/network-instances/, guides/fleet-interface/, compare/igp/, 25 comparison sections, 6 source comparisons and 11 more guides)", len(pages))
	}
	destinations := map[string]string{}
	for _, page := range pages {
		_, derived := liveDocSources[page.Source]
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(page.Source))); err != nil && !derived {
			t.Errorf("%s publishes %s, which is not in the tree: %v", page.Dest, page.Source, err)
		}
		if !strings.HasSuffix(page.Dest, "/"+pageIndexFile) {
			t.Errorf("%s must publish a directory index, not %q", page.Source, page.Dest)
		}
		if other, taken := destinations[page.Dest]; taken {
			t.Errorf("%s and %s both publish %s", other, page.Source, page.Dest)
		}
		destinations[page.Dest] = page.Source
	}
}

// TestDocsProducerClaimsOnlyPublishedRoutes is the arithmetic AC-1 counts.
//
// Every route this producer answers must be a route the site already
// publishes: a new one would be a page nobody asked for, and a missing one
// leaves a published route unclaimed. The published set is read from the
// sibling gh-pages worktree, which is the artifact ./le site check reads.
func TestDocsProducerClaimsOnlyPublishedRoutes(t *testing.T) {
	published := publishedArtifactRoutes(t)
	pages, err := docsProducerPages()
	if err != nil {
		t.Fatalf("pages: %v", err)
	}
	claimed := 0
	for _, page := range pages {
		route := "/" + strings.TrimSuffix(page.Dest, pageIndexFile)
		if !slices.Contains(published, route) {
			t.Errorf("%s claims %s, which the site does not publish", page.Source, route)
			continue
		}
		claimed++
	}
	t.Logf("the docs producer claims %d of the %d published routes, leaving %d unclaimed",
		claimed, len(published), len(published)-claimed)
}

// checkoutArtifacts prepares the real checkout once for this process's read-only
// corpus tests. Mutation tests own temporary trees and never use this state.
var checkoutArtifacts struct {
	once sync.Once
	root string
	err  error
}

// repositoryRoot answers the checkout with every derived artifact whole.
// Materialization is shared across immutable corpus readers, not repeated for
// every command-page fixture. It still requires real committed history: a
// missing HEAD or any failed generator stops every consumer of this setup.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	checkoutArtifacts.once.Do(func() {
		checkoutArtifacts.root = root
		checkoutArtifacts.err = derived.EnsureAll(root)
	})
	if checkoutArtifacts.root != root {
		t.Fatalf("derived artifacts belong to %s, not %s", checkoutArtifacts.root, root)
	}
	if checkoutArtifacts.err != nil {
		t.Fatalf("render the derived artifacts of %s: %v", root, checkoutArtifacts.err)
	}
	return root
}

// publishedArtifactRoutes answers every route the site published at the last
// commit the retired Python renderers made, gh-pages 2fa8fa2ad.
//
// The list is committed rather than read from the sibling worktree for two
// reasons: a worktree is not part of this repository, so a machine without one
// would run a different test, and the parity target is that COMMIT rather than
// whatever the worktree holds now. Its 712 entries are the count `./le site
// check` reported when phase 1 armed the coverage arithmetic, plus /legal/,
// /project/ai-development/, /guides/docker/, /guides/netlab/ and
// /guides/ai-agent/, the pages added to the site since, which bring it to 717.
// /guides/netlab/ is the netlab
// how-to that published at /labs/netlab/, which the authored lab page now
// holds. A page added later is appended here by name
// and counted, never by refreshing the list.
//
// It MUST stay at that commit. It is the OUTPUT half of a pair whose INPUT half
// is pinned there too. published-plugin-registry.json and
// published-command-paths.txt each describe the same site, and the two route
// tests over them say so.
//
// Measured 2026-09-13. Refreshed to gh-pages HEAD 7a71f67208 it gains 291 routes
// and LOSES 25. Those 25 redden both tests, because the pinned inputs still
// claim pages the newer branch dropped.
//
// So a producer read from LIVE sources cannot be checked against this list once
// the sources move past the commit. Narrow its source instead, the way
// homeFixture and changesRouteSource do.
func publishedArtifactRoutes(t *testing.T) []string {
	t.Helper()
	content := readTestdata(t, "published-routes.txt")
	routes := strings.Split(strings.TrimSpace(content), "\n")
	if len(routes) != 735 {
		t.Fatalf("the published route fixture holds %d routes, want the 712 at 2fa8fa2ad plus /legal/, /project/ai-development/, /guides/docker/, /guides/netlab/, /guides/ai-agent/, the 5 non-BGP use-case routes, /guides/dataplane-features/, /project/first-release/ and 11 more guides", len(routes))
	}
	routes = append(routes, "/guides/ssh-ai-assistant/", "/guides/network-instances/", "/guides/fleet-interface/", "/compare/igp/")
	for _, page := range comparisonSectionPages {
		routes = append(routes, "/"+page)
	}
	for _, page := range sourceComparisonPages {
		routes = append(routes, "/"+page)
	}
	return routes
}

// rfcStatusManifestPage answers the published page for the RFC status source,
// taken from the producer's own page set rather than stated here, so a row that
// left the manifest fails this lookup rather than passing a stale copy of it.
func rfcStatusManifestPage(t *testing.T) sitePage {
	t.Helper()
	pages, err := docsProducerPages()
	if err != nil {
		t.Fatalf("pages: %v", err)
	}
	for _, page := range pages {
		if page.Source == rfcStatusSource {
			return page
		}
	}
	t.Fatalf("no published page renders %s", rfcStatusSource)
	return sitePage{}
}

// TestTheRFCStatusPageRendersWithoutItsCommittedCopy proves the published RFC
// status page is rendered from the summaries, not read from the checkout.
//
// The page's Markdown is generated from each summary's Meta table and the file
// is not tracked, so a build that read it off disk would publish whatever the
// last regeneration left behind, or fail in a checkout that holds none. The
// live producer is replaced by one answering a heading the generated file does
// not carry: a renderer still opening the file publishes the file's own title
// instead, and this test sees it.
func TestTheRFCStatusPageRendersWithoutItsCommittedCopy(t *testing.T) {
	const heading = "The status page came from the model"
	restore, live := liveDocSources[rfcStatusSource]
	if !live {
		t.Fatalf("%s has no live producer, so the site publishes its committed bytes", rfcStatusSource)
	}
	t.Cleanup(func() { liveDocSources[rfcStatusSource] = restore })
	liveDocSources[rfcStatusSource] = func(string) (string, error) {
		return "# " + heading + "\n\nOne row, derived.\n", nil
	}

	published, mirror := renderOnePage(t, rfcStatusManifestPage(t))
	for name, content := range map[string]string{"page": published, "mirror": mirror} {
		if !strings.Contains(content, heading) {
			t.Errorf("the published %s does not carry the producer's heading %q, so the render read the file", name, heading)
		}
		if strings.Contains(content, "RFC Implementation Status") {
			t.Errorf("the published %s carries the generated file's own title, so the render read the file", name)
		}
	}
}

// TestADerivedDocsSourceThatAnswersNothingIsRefused covers the guard on a
// producer that answers no Markdown.
//
// An empty answer would publish an empty page under a live route, and an empty
// page reads as a page with nothing to say rather than as a build that failed.
func TestADerivedDocsSourceThatAnswersNothingIsRefused(t *testing.T) {
	restore, live := liveDocSources[rfcStatusSource]
	if !live {
		t.Fatalf("%s has no live producer, so the site publishes its committed bytes", rfcStatusSource)
	}
	t.Cleanup(func() { liveDocSources[rfcStatusSource] = restore })
	liveDocSources[rfcStatusSource] = func(string) (string, error) { return "  \n", nil }

	if _, err := docsSourceText(repositoryRoot(t), rfcStatusSource); err == nil {
		t.Errorf("a producer answering no Markdown must be refused, not published as an empty page")
	}
}

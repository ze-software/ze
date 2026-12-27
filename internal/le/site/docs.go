// Design: website/AI.md -- every Markdown page of the site is published by one producer
// Detail: docsmanifest.go carries the recovered page registry; doctransform.go the body passes.
// Related: markdown.go renders the body, shell.go wraps it, mirror.go writes the sibling.
package site

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/rfc"
)

// The docs producer is registered from here, so a build discovers it through
// the registry rather than through a call the build states by name.
func init() {
	registerProducer(Producer{Name: "docs", Render: renderDocsPages, OnVersionChange: true})
}

// sitePage is one Markdown source and the page it publishes.
type sitePage struct {
	// Source is the path of the Markdown source, relative to the checkout.
	Source string
	// Dest is the logical page path before versioning, ending index.html.
	Dest string
	// Desc is the meta description, which overrides the source's own.
	Desc string
	// Category is one of the site's seven topic hues, or empty for the
	// neutral heading color. It overrides the source's own.
	Category string
	// Journey is the eyebrow above the page title. An empty field derives the
	// label from DocRel, or from the destination when there is none.
	Journey string
	// DocRel is the source's path relative to docs/, set only for a page the
	// manifest names. It turns on cross-document link rewriting, which
	// resolves a link to another manifest page as a site link and every other
	// link to the code host, and it selects the eyebrow label.
	DocRel string
	// Comparison names a JSON data file under data/comparisons.
	Comparison string
	// Tab is the page's label in the rows that link the comparison pages.
	Tab string
}

// destinationDirectory answers the page's own directory, relative to the
// artifact root: "guides/anomaly" for "guides/anomaly/index.html".
func (page sitePage) destinationDirectory() string {
	return path.Dir(page.Dest)
}

// root answers the relative path from this page back to the site root.
//
// The depth counts the directory segments above the file rather than the file
// name, so a page at the artifact root answers the empty string and any other
// page answers one "../" for each directory it sits under.
func (page sitePage) root() string {
	return strings.Repeat("../", strings.Count(page.Dest, "/"))
}

// docsSourceRoot is the directory a manifest row's Markdown lives in.
const docsSourceRoot = "docs/"

// rfcStatusSource and featureStatusSource are published sources whose Markdown
// the site derives directly from model files rather than reading untracked files.
const (
	rfcStatusSource     = docsSourceRoot + docsSourceRFCStatus
	featureStatusSource = docsSourceRoot + featureStatusSourceDoc
)

// liveDocSources names each published source whose Markdown is DERIVED, with
// the producer that answers it.
//
// docs/features/rfc-status.md is rendered from the `## Meta` table of each
// standards/rfc/short/ summary and is not tracked. docs/features.md is rendered
// from features/*.md and is likewise untracked (and read by llms.txt and docs
// table-rendering tests even when the checkout holds no generated copy on disk).
// Every other published source is authored, and is read from the tree.
var liveDocSources = map[string]func(repository string) (string, error){
	rfcStatusSource:     rfc.StatusPage,
	featureStatusSource: featureStatusMarkdown,
}

func featureStatusMarkdown(repository string) (string, error) {
	declarations, err := feature.Declared(repository)
	if err != nil {
		return "", err
	}
	return feature.RenderPage(declarations), nil
}

// docsSourceText answers the Markdown one published source is rendered from.
//
// A producer that answers nothing is refused rather than published: an empty
// page under a live route reads as a page with nothing to say, which is not
// what a failed derivation means.
func docsSourceText(repository, source string) ([]byte, error) {
	produce, derived := liveDocSources[source]
	if !derived {
		return os.ReadFile(filepath.Join(repository, filepath.FromSlash(source))) //nolint:gosec // a site build reads the checkout it was pointed at
	}
	text, err := produce(repository)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("%s answered no Markdown, so its page would publish empty", source)
	}
	return []byte(text), nil
}

// docsProducerPages answers every page this producer publishes, in a fixed
// order: the manifest first, in its own declared order, then each family.
func docsProducerPages() ([]sitePage, error) {
	pages := make([]sitePage, 0, len(docsManifest)+32)
	for _, row := range docsManifest {
		// features.md stays in docsManifest so cross-doc links and llms.txt keep
		// resolving to reference/feature-status/, while the dedicated
		// feature-status producer renders the structured page itself.
		if row.Source == featureStatusSourceDoc {
			continue
		}
		directory, err := docsDestination(row.Source)
		if err != nil {
			return nil, err
		}
		pages = append(pages, sitePage{
			Source:   docsSourceRoot + row.Source,
			Dest:     directory + "/" + pageIndexFile,
			Desc:     "Ze documentation: " + row.Source,
			Category: row.Category,
			DocRel:   row.Source,
		})
	}
	for _, family := range [][]sitePage{hubPages, useCasePages, labDetailPages, comparePages, qualityPages, oneShotPages} {
		pages = append(pages, family...)
	}
	return pages, nil
}

// renderDocsPages publishes every page of the docs pipeline and answers the
// route of each one.
func renderDocsPages(paths Paths) ([]string, error) {
	pages, err := docsProducerPages()
	if err != nil {
		return nil, err
	}
	renderer, err := newDocsRenderer(paths)
	if err != nil {
		return nil, err
	}
	routes := make([]string, len(pages))
	if err := inParallel(len(pages), func(index int) error {
		page := pages[index]
		if err := renderer.render(page); err != nil {
			return fmt.Errorf("%s: %w", page.Source, err)
		}
		routes[index] = "/" + strings.TrimSuffix(page.Dest, pageIndexFile)
		return nil
	}); err != nil {
		return nil, err
	}
	return routes, nil
}

// docsRenderer holds what every page of one build shares: where it reads and
// writes, the sidebar data, the cross-document link manifest, the number
// tokens, and the terminal demo catalog.
//
// The state sits here rather than in a parameter list because one build reads
// each of these once and every page uses them unchanged.
//
// render and renderSource are safe for concurrent use over different pages.
type docsRenderer struct {
	paths    Paths
	links    pageLinks
	guides   func() (guideNavigation, error)
	manifest map[string]string
	tokens   siteFactSnapshot

	// demosLock guards demos, which reads its manifest at the first page that
	// shows a demonstration and keeps the missing recordings it warned about.
	demosLock sync.Mutex
	demos     *demoCatalog

	// comparisonsLock guards the map. Each entry reads its comparison once,
	// for the first of its pages that is rendered.
	comparisonsLock sync.Mutex
	comparisons     map[string]func() (comparisonOutput, error)
	// comparisonAssets publishes the style and scripts of a review render once.
	comparisonAssets func() error
}

// newDocsRenderer reads the inputs every page of one build shares.
func newDocsRenderer(paths Paths) (*docsRenderer, error) {
	links, err := loadPageLinks(paths.Source)
	if err != nil {
		return nil, err
	}
	manifest, err := docsLinkManifest()
	if err != nil {
		return nil, err
	}
	// A guide may link a hand-written website page by its repository path, so
	// the link manifest also holds every page the authored producer publishes.
	// The keys cannot collide: a docs source ends in .md, an authored page in
	// index.html, and each lies under its own top-level directory.
	authored, err := authoredDocLinks(paths)
	if err != nil {
		return nil, err
	}
	maps.Copy(manifest, authored)
	tokens, err := loadSiteFactSnapshot(paths.Output)
	if err != nil {
		return nil, err
	}
	return &docsRenderer{
		paths: paths, links: links, manifest: manifest,
		tokens: tokens, demos: newDemoCatalog(paths),
		comparisons:      map[string]func() (comparisonOutput, error){},
		comparisonAssets: sync.OnceValue(func() error { return publishComparisonAssets(paths) }),
		// Project and roadmap renders also use this renderer. Only a
		// guide needs to read the feature declarations and its links.
		guides: sync.OnceValues(func() (guideNavigation, error) {
			return loadGuideNavigation(paths, links)
		}),
	}, nil
}

// render reads a page's source before publishing through the shared renderer.
func (renderer *docsRenderer) render(page sitePage) error {
	if page.Comparison != "" {
		view, err := renderer.comparisonView(&page)
		if err != nil {
			return err
		}
		return renderer.renderPage(page, []byte(view.markdown), view)
	}
	source, err := docsSourceText(renderer.paths.Repository, page.Source)
	if err != nil {
		return err
	}
	return renderer.renderSource(page, source)
}

// expandDemos replaces the demonstration markers of one page. One page at a
// time reads the demo catalog (demosLock).
func (renderer *docsRenderer) expandDemos(body, mirror string, page sitePage) (string, string, string, error) {
	renderer.demosLock.Lock()
	defer renderer.demosLock.Unlock()
	return renderer.demos.expand(body, mirror, page.root(), page.DocRel)
}

// renderSource publishes authored or generated Markdown with the same shell,
// link passes, table controls, and mirror. A generated caller supplies the bytes
// from its own snapshot rather than materializing a second source on disk.
func (renderer *docsRenderer) renderSource(page sitePage, source []byte) error {
	return renderer.renderPage(page, source, nil)
}

// renderPage publishes one page. view is nil for every page that is not part
// of a comparison.
func (renderer *docsRenderer) renderPage(page sitePage, source []byte, view *comparisonView) error {
	links := renderer.links
	var guideLinks string
	if strings.HasPrefix(page.Dest, guideDirectory) {
		guides, err := renderer.guides()
		if err != nil {
			return err
		}
		if page.Dest == guideDirectory+pageIndexFile {
			source, err = guides.expandIndex(source)
			if err != nil {
				return err
			}
		}
		if spec, found := guides.pages[normalizePageKey(page.Dest)]; found {
			links.Pages = guides.pages
			guideLinks = guideMirrorLinks(spec)
		}
	}
	sourcePath := filepath.Join(renderer.paths.Repository, filepath.FromSlash(page.Source))
	metadata, body, err := parseFrontMatter(source)
	if err != nil {
		return err
	}

	// The number tokens resolve twice: plain for the Markdown mirror, and as
	// data-ze-stat spans for the HTML, which is what lets a build check a
	// published number against the facts snapshot. Internal source-anchor
	// comments are stripped from the rendered HTML so repository-maintenance
	// annotations do not leak into published pages.
	plain, err := renderer.tokens.substitute(string(body), false)
	if err != nil {
		return err
	}
	marked, err := renderer.tokens.substitute(stripSourceComments(string(body)), true)
	if err != nil {
		return err
	}

	title := pageTitle(metadata, plain)
	// The mirror of a page that carries block HTML is made from the HTML. So is
	// a comparison's, whose links and notice are HTML.
	fromHTML := containsBlockHTML(marked)
	var earlier map[string]bool
	if view != nil {
		title, earlier, fromHTML = view.title, view.earlier, true
	}
	description := pageDescription(page, metadata)
	category, err := pageCategory(page, metadata)
	if err != nil {
		return err
	}
	tableColumns, err := tableColumnsEnabled(metadata)
	if err != nil {
		return err
	}

	bodyHTML, headings, err := renderMarkdownAfter([]byte(marked), earlier)
	if err != nil {
		return err
	}
	contents := renderDocTOC(headings)
	mirror := plain
	if page.DocRel != "" {
		bodyHTML = rewriteDocLinks(bodyHTML, page.DocRel, renderer.manifest, page.destinationDirectory())
		mirror = rewriteDocLinksMarkdown(mirror, page.DocRel, renderer.manifest, page.destinationDirectory())
	}
	if fromHTML {
		mirror, err = htmlToMarkdown(bodyHTML, pageCanonicalURL(page.Dest))
		if err != nil {
			return err
		}
	}
	bodyHTML, mirror, demoHead, err := renderer.expandDemos(bodyHTML, mirror, page)
	if err != nil {
		return err
	}
	bodyHTML = relayoutEvidenceCells(bodyHTML)
	bodyHTML = colorCodeCells(bodyHTML)
	bodyHTML = patchExternalLinkTargets(bodyHTML)
	bodyHTML = wrapJourneyHero(bodyHTML, journeyLabel(page, metadata))
	if view == nil {
		bodyHTML = insertDocTOC(bodyHTML, contents)
	} else {
		bodyHTML, err = view.layout(bodyHTML, contents)
		if err != nil {
			return err
		}
	}

	shell := pageShell{
		Title:       title + " - Ze",
		Description: description,
		Root:        page.root(),
		Path:        page.Dest,
		ExtraHead:   demoHead,
		Sidebar:     pageSidebar(page.root(), page.Dest, links),
	}
	content := shell.render(sectionOpen(category, tableColumns) + bodyHTML + "\n            </section>\n")
	if err := writePublishedPage(renderer.paths.Output, page.Dest, content, mirror+guideLinks); err != nil {
		return err
	}
	return copyReferencedImages(sourcePath, renderer.paths.Output, versionPath(page.Dest), string(body))
}

// sectionOpen answers the element the page body opens with. The category
// colors the title, and a source that turned table columns off says so on the
// element rather than in a class.
func sectionOpen(category string, tableColumns bool) string {
	classes := "md-content reveal"
	if category != "" {
		classes += " cat-" + category
	}
	attribute := ""
	if !tableColumns {
		attribute = ` data-table-columns="off"`
	}
	return `            <section class="` + classes + `"` + attribute + ">\n"
}

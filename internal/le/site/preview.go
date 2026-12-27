// Design: website/AI.md -- a new page is reviewed at its own address before it replaces one
// Related: producer.go holds the registry; artifactignore.go keeps the preview area off the published branch.
package site

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	previewProducerName = "preview"
	// previewDirectory is where the pages are read. The artifact's ignore file
	// names tmp/, and the page registry, the sitemap and the search index pass
	// it over, so a preview cannot reach the published site.
	previewDirectory = "tmp/preview"
	// previewRootSlot is the way back to the site root. Every page may use it.
	previewRootSlot = "{root}"
	previewNoIndex  = "        <meta name=\"robots\" content=\"noindex\" />\n"
)

// previewPage is one page under review.
//
// Its text and markup are website/preview/<name>.html, beside <name>.css and
// <name>.js. The figures and drawings a build computes fill the slots of the
// markup, so no figure is copied into a source file by hand.
type previewPage struct {
	Name        string
	Title       string
	Description string
	// Replaces is the published route this page would take over, such as "/".
	// It is empty for a page that would be new.
	Replaces string
	// Slots answers slot names and their markup in turn, as homeHeroSlots does.
	// A page that computes nothing leaves it nil.
	Slots func(paths Paths, root string) ([]string, error)
	// Head answers markup for the head, already indented. It may be nil.
	Head func(root string) string
}

// previewPages is every page under review, in the order the list shows them.
var previewPages = []previewPage{
	{Name: "front", Title: "Home page", Replaces: homeRoute, Slots: frontPreviewSlots, Head: frontPreviewHead,
		Description: "The Ze home page as one screen that answers one question at a time."},
	{Name: "year", Title: "One year of Ze, month by month", Slots: yearPreviewSlots,
		Description: "What Ze could do in each month of its first year, and what had passed a test with another program."},
	{Name: readyPreviewName, Title: "What is ready?", Slots: readyPreviewSlots,
		Description: "What Ze has today for each kind of router, what is missing, and the work that is left."},
	{Name: "use-cases", Title: "Where would you put Ze?", Replaces: "/use-cases/", Slots: useCasesPreviewSlots,
		Description: "Eight places in a network, and the problem Ze solves in each."},
	{Name: "activity", Title: "Project activity", Replaces: activityRoute, Slots: activityPreviewSlots,
		Description: "What the Ze repository holds, and the days its lines were written."},
	{Name: "break", Title: "Break this network",
		Description: "Cut a link or switch off a router, and watch Ze find another way."},
}

// renderPreviews writes every page under review and the list that links them.
// It answers no route, because none of these pages is published.
func renderPreviews(paths Paths) ([]string, error) {
	// A reader may have a page open, so each stays until its new one replaces it.
	for index := range previewPages {
		page := &previewPages[index]
		if err := page.write(paths); err != nil {
			return nil, fmt.Errorf("preview %s: %w", page.Name, err)
		}
	}
	if err := removeOldPreviews(paths); err != nil {
		return nil, err
	}
	return nil, writePreviewFile(paths, previewDirectory+"/"+pageIndexFile, previewIndex())
}

// removeOldPreviews takes away the directory of each page that is no longer
// under review.
func removeOldPreviews(paths Paths) error {
	directory := filepath.Join(paths.Output, filepath.FromSlash(previewDirectory))
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if slices.ContainsFunc(previewPages, func(page previewPage) bool { return page.Name == entry.Name() }) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func writePreviewFile(paths Paths, name, content string) error {
	path := filepath.Join(paths.Output, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a web server, often another account, serves these bytes
		return err
	}
	return writeAtomicFile(path, []byte(content), 0o644)
}

func (page *previewPage) dest() string {
	return previewDirectory + "/" + page.Name + "/" + pageIndexFile
}

// source answers the path of one authored part of the page.
func (page *previewPage) source(paths Paths, extension string) string {
	return filepath.Join(paths.Source, previewSource, page.Name+extension)
}

// write renders the page and puts its own stylesheet and script beside it.
func (page *previewPage) write(paths Paths) error {
	content, err := page.render(paths)
	if err != nil {
		return err
	}
	if err := writePreviewFile(paths, page.dest(), content); err != nil {
		return err
	}
	directory := filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), page.Name)
	if err := renderScript(page.source(paths, ".js"), filepath.Join(directory, "page.js")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	style, err := os.ReadFile(page.source(paths, ".css"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	minified, err := minifyCSS(style)
	if err != nil {
		return fmt.Errorf("%s.css: %w", page.Name, err)
	}
	return writeAtomicFile(filepath.Join(directory, "page.css"), minified, 0o644)
}

// render answers the whole page, with its links pointed at the versioned pages.
func (page *previewPage) render(paths Paths) (string, error) {
	template, err := os.ReadFile(page.source(paths, ".html"))
	if err != nil {
		return "", err
	}
	root := pageRoot(page.dest())
	var slots []string
	if page.Slots != nil {
		if slots, err = page.Slots(paths, root); err != nil {
			return "", err
		}
	}
	body, err := fillPreview(string(template), root, slots)
	if err != nil {
		return "", fmt.Errorf("%s.html: %w", page.Name, err)
	}
	head := previewNoIndex
	if page.Head != nil {
		head += page.Head(root)
	}
	// A page links its stylesheet and its script only when it has them.
	if _, err := os.Stat(page.source(paths, ".css")); err == nil {
		head += "        <link rel=\"stylesheet\" href=\"page.css\" />\n"
	}
	if _, err := os.Stat(page.source(paths, ".js")); err == nil {
		head += "        <script src=\"page.js\" defer></script>\n"
	}
	shell := pageShell{Title: page.Title + " - Ze", Description: page.Description, Root: root, Path: page.dest(), ExtraHead: head, Wide: true}
	content, _, err := versionPageLinks(shell.render(body), "", "/"+strings.TrimSuffix(page.dest(), pageIndexFile))
	return content, err
}

var previewSlot = regexp.MustCompile(`\{[a-z][a-z0-9_]*\}`)

// fillPreview puts the computed markup into the slots of a template. A slot
// nothing fills would show as a hole, and a value no slot takes would be lost.
func fillPreview(template, root string, slots []string) (string, error) {
	if len(slots)%2 != 0 {
		return "", errors.New("a slot has no value: Slots answers names and values in turn")
	}
	values := append([]string{previewRootSlot, html.EscapeString(root)}, slots...)
	known := map[string]bool{}
	for index := 0; index < len(values); index += 2 {
		known[values[index]] = true
	}
	placed := map[string]bool{previewRootSlot: true}
	for _, slot := range previewSlot.FindAllString(template, -1) {
		if !known[slot] {
			return "", fmt.Errorf("nothing fills the slot %s", slot)
		}
		placed[slot] = true
	}
	for index := 0; index < len(values); index += 2 {
		if !placed[values[index]] {
			return "", fmt.Errorf("the page has no slot %s", values[index])
		}
	}
	return strings.NewReplacer(values...).Replace(template), nil
}

// previewIndex lists the pages under review and what each would replace.
func previewIndex() string {
	dest := previewDirectory + "/" + pageIndexFile
	root := pageRoot(dest)
	var body textbuf.Buffer
	body.Str("<div class=\"wrap\">\n<h1>Pages under review</h1>\n<p>The published site does not hold these pages.</p>\n<ul>\n")
	for index := range previewPages {
		page := &previewPages[index]
		body.Str(`<li><a href="`).Str(page.Name).Str(`/">`).Str(html.EscapeString(page.Title)).Str("</a>: ")
		if page.Replaces == "" {
			body.Str("a new page")
		} else {
			today := root + strings.TrimPrefix(versionRoute(page.Replaces), "/")
			body.Str(`would replace <a href="`).Str(html.EscapeString(today)).Str(`">today's page</a>`)
		}
		body.Str("</li>\n")
	}
	body.Str("</ul>\n</div>\n")
	shell := pageShell{Title: "Pages under review - Ze", Description: "The pages of the Ze website that wait for review.",
		Root: root, Path: dest, ExtraHead: previewNoIndex}
	return shell.render(body.String())
}

// previewPublished answers the routes a page under review may link, such as "guides/ospf/".
func previewPublished(paths Paths) (map[string]bool, error) {
	pages, err := docsProducerPages()
	if err != nil {
		return nil, err
	}
	authored, err := authoredSources(paths.Source)
	if err != nil {
		return nil, err
	}
	published := map[string]bool{strings.TrimPrefix(rfcProfilesRoute, "/"): true}
	for _, page := range pages {
		published[strings.TrimSuffix(page.Dest, pageIndexFile)] = true
	}
	for _, name := range authored {
		published[strings.TrimSuffix(name, pageIndexFile)] = true
	}
	return published, nil
}

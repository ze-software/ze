// Design: website/AI.md -- a drawn page is its own markup, style and script around computed parts
// Related: preview.go writes the pages that wait for review; catalog.go writes a published page.
package site

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// drawnRootSlot is the way back to the site root. Every page may use it.
const drawnRootSlot = "{root}"

// drawnPage is one page with a layout of its own.
//
// Its text and markup are website/pages/<name>.html, beside <name>.css and
// <name>.js. The figures and drawings a build computes fill the slots of the
// markup, so no figure is copied into a source file by hand.
type drawnPage struct {
	Name string
	// Title is the whole title of the page.
	Title       string
	Description string
	// Social replaces Description in the card of a shared link, when set.
	Social string
	// Route is the address the page has, or takes once it is approved.
	Route string
	// Review keeps the page out of the published site until Thomas approves it.
	Review bool
	// Slots answers slot names and their markup in turn, as homeHeroSlots does.
	// A page that computes nothing leaves it nil.
	Slots func(paths Paths, root string) ([]string, error)
	// Head answers markup for the head, already indented. It may be nil.
	Head func(root string) string
	// Beside answers more files that stand beside the page, by name. It may be nil.
	Beside func(paths Paths) (map[string][]byte, error)
}

// drawnPages is every drawn page, published or under review.
var drawnPages []drawnPage

func allDrawnPages() []drawnPage {
	return []drawnPage{
		{Name: frontName, Title: "Ze - Configuration and Protocol Engine for Internet Infrastructure", Route: homeRoute,
			Slots: frontSlots, Head: frontHead,
			Description: "Ze is an open-source configuration and protocol engine. The network " +
				"operating system built on it speaks BGP, manages Linux interfaces, " +
				"programs the FIB, and serves config over SSH, web, API, and MCP.",
			Social: "Open-source configuration and protocol engine with a " +
				"protocol-agnostic core, YANG-modeled subsystems, operator " +
				"interfaces, runnable labs, and an ExaBGP migration path."},
		{Name: "year", Title: "One year of Ze, month by month - Ze", Route: "/project/year/", Slots: yearSlots, Beside: yearPictures,
			Description: "What Ze could do in each month of its first year, and what had passed a test with another program."},
		{Name: readyName, Title: "What is ready? - Ze", Route: "/ready/", Slots: readySlots,
			Description: "What Ze has today for each kind of router, what is missing, and the work that is left."},
		{Name: "use-cases", Title: "Where would you put Ze? - Ze", Route: "/" + useCasesRoute, Slots: useCasesSlots,
			Description: "Eight places in a network, and the problem Ze solves in each."},
		{Name: activityName, Title: "Project activity - Ze", Route: activityRoute, Slots: activitySlots,
			Description: "What the Ze repository holds, and the days its lines were written."},
		{Name: "break", Title: "Break this network - Ze", Route: "/labs/break-this-network/",
			Description: "Cut a link or switch off a router, and watch Ze find another way."},
	}
}

// drawnPageNamed answers the page of one name. A name nobody gave is a defect of Ze.
func drawnPageNamed(name string) *drawnPage {
	for index := range drawnPages {
		if drawnPages[index].Name == name {
			return &drawnPages[index]
		}
	}
	panic("BUG: site.drawnPageNamed: no drawn page is named " + name)
}

// dest answers the page's file in the artifact, before the version directory.
func (page *drawnPage) dest() string {
	if page.Review {
		return previewDirectory + "/" + page.Name + "/" + pageIndexFile
	}
	return strings.TrimPrefix(page.Route, "/") + pageIndexFile
}

// source answers the path of one authored part of the page.
func (page *drawnPage) source(paths Paths, extension string) string {
	return filepath.Join(paths.Source, drawnSource, page.Name+extension)
}

// publish writes the page, its Markdown mirror and the files beside it.
func (page *drawnPage) publish(paths Paths) ([]string, error) {
	content, err := page.render(paths)
	if err != nil {
		return nil, err
	}
	body, err := extractMain(content)
	if err != nil {
		return nil, err
	}
	mirror, err := htmlToMarkdown(body, pageCanonicalURL(page.dest()))
	if err != nil {
		return nil, err
	}
	if err := page.writeBeside(paths); err != nil {
		return nil, err
	}
	if err := writePublishedPage(paths.Output, page.dest(), content, mirror); err != nil {
		return nil, err
	}
	return []string{page.Route}, nil
}

// writeBeside puts the page's own stylesheet, script and files beside it.
func (page *drawnPage) writeBeside(paths Paths) error {
	directory := path.Dir(versionPath(page.dest()))
	if err := os.MkdirAll(filepath.Join(paths.Output, filepath.FromSlash(directory)), 0o755); err != nil { //nolint:gosec // published web content
		return err
	}
	script := filepath.Join(paths.Output, filepath.FromSlash(directory), "page.js")
	if err := renderScript(page.source(paths, ".js"), script); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if page.Beside != nil {
		files, err := page.Beside(paths)
		if err != nil {
			return err
		}
		for name, content := range files {
			if err := writeNamedArtifact(paths.Output, path.Join(directory, name), string(content)); err != nil {
				return err
			}
		}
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
	return writeNamedArtifact(paths.Output, path.Join(directory, "page.css"), string(minified))
}

// render answers the whole page, with its links written for its own address.
func (page *drawnPage) render(paths Paths) (string, error) {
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
	body, err := fillDrawn(string(template), root, slots)
	if err != nil {
		return "", fmt.Errorf("%s.html: %w", page.Name, err)
	}
	var head string
	if page.Review {
		head = previewNoIndex
	}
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
	shell := pageShell{Title: page.Title, Description: page.Description, SocialDescription: page.Social,
		Root: root, Path: page.dest(), ExtraHead: head, Wide: true}
	return shell.render(body), nil
}

var drawnSlot = regexp.MustCompile(`\{[a-z][a-z0-9_]*\}`)

// fillDrawn puts the computed markup into the slots of a template. A slot
// nothing fills would show as a hole, and a value no slot takes would be lost.
func fillDrawn(template, root string, slots []string) (string, error) {
	if len(slots)%2 != 0 {
		return "", errors.New("a slot has no value: Slots answers names and values in turn")
	}
	values := append([]string{drawnRootSlot, html.EscapeString(root)}, slots...)
	known := map[string]bool{}
	for index := 0; index < len(values); index += 2 {
		known[values[index]] = true
	}
	placed := map[string]bool{drawnRootSlot: true}
	for _, slot := range drawnSlot.FindAllString(template, -1) {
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

// drawnLinks answers the routes a drawn page may link, such as "guides/ospf/".
func drawnLinks(paths Paths) (map[string]bool, error) {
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
	for index := range drawnPages {
		if !drawnPages[index].Review {
			published[strings.TrimPrefix(drawnPages[index].Route, "/")] = true
		}
	}
	return published, nil
}

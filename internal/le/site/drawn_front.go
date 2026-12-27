// Design: website/AI.md -- a drawn page is its own markup, style and script around computed parts
// Related: drawn.go renders the page this file computes.
// Related: home.go publishes the page and answers the body it turns into slides.
package site

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The parts of the markup the front page reads by name.
const (
	frontClass = "class"
	frontHref  = "href"
)

const (
	frontName = "front"
	// frontMapPage is the page whose map this page shows.
	frontMapPage = "use-cases"
)

// frontPlan is website/pages/front.json: which blocks of the page stand on
// which slide. The page's script follows the same plan the build checks.
type frontPlan struct {
	Source   string         `json:"source"`
	Chapters []frontChapter `json:"chapters"`
}

// frontChapter is one question and its slides. ID is its address on the page.
type frontChapter struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Slides []frontSlide `json:"slides"`
}

// frontSlide names the elements one slide shows, as frontFind reads names.
type frontSlide struct {
	Name  string   `json:"name"`
	Shows []string `json:"shows"`
}

// frontHead answers the player, the drawings and the feeds of the home page.
func frontHead(root string) string {
	return demoPlayerHead(root) +
		"        <script src=\"" + root + "assets/" + homeVisualsScript + "\" defer></script>\n" +
		"        <link rel=\"alternate\" type=\"application/rss+xml\" title=\"Ze Updates\" href=\"" + root + "project/changes/feed.xml\" />\n" +
		"        <link rel=\"alternate\" type=\"application/rss+xml\" title=\"Ze Blog\" href=\"" + root + "blog/feed.xml\" />\n"
}

// frontSlots answers the computed parts of website/pages/front.html: the
// blocks of the home page, the map of the use cases page and the slide plan.
func frontSlots(paths Paths, root string) ([]string, error) {
	home, err := homePageBody(paths)
	if err != nil {
		return nil, err
	}
	mapClass, mapBox, err := frontMapBox(paths, root)
	if err != nil {
		return nil, err
	}
	return frontFill(paths, root, home, mapClass, mapBox)
}

// frontFill answers the slots for one home page body and one map, and refuses
// a body with a part that no slide shows.
func frontFill(paths Paths, root, home, mapClass, mapBox string) ([]string, error) {
	mapStyle, err := frontMapStyle(paths)
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(paths.Source, drawnSource)
	content, err := os.ReadFile(filepath.Join(directory, frontName+".json")) //nolint:gosec // the generator names its own source
	if err != nil {
		return nil, err
	}
	plan, err := frontReadPlan(content)
	if err != nil {
		return nil, fmt.Errorf("%s.json: %w", frontName, err)
	}
	chapters, err := json.Marshal(plan.Chapters)
	if err != nil {
		return nil, err
	}
	slots := []string{
		"{home_body}", home, "{map_class}", html.EscapeString(mapClass), "{map_box}", mapBox,
		"{map_style}", mapStyle, "{plan}", string(chapters),
	}
	template, err := os.ReadFile(filepath.Join(directory, frontName+".html")) //nolint:gosec // the generator names its own source
	if err != nil {
		return nil, err
	}
	page, err := fillDrawn(string(template), root, slots)
	if err != nil {
		return nil, err
	}
	if err := plan.check(page); err != nil {
		return nil, fmt.Errorf("%s.json: %w", frontName, err)
	}
	return slots, nil
}

// frontMapBox answers the map of the use cases page, with its links pointed at
// that page, and the classes around it, which that page's stylesheet may name.
// The use cases page checks its own links when it is rendered.
func frontMapBox(paths Paths, root string) (class, box string, err error) {
	page, err := os.ReadFile(filepath.Join(paths.Source, drawnSource, frontMapPage+".html"))
	if err != nil {
		return "", "", err
	}
	return frontCutMap(strings.ReplaceAll(string(page), drawnRootSlot, root), root)
}

func frontCutMap(page, root string) (class, box string, err error) {
	document, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return "", "", err
	}
	found, err := frontFind(document, ".map-box")
	if err != nil {
		return "", "", err
	}
	if len(found) != 1 {
		return "", "", fmt.Errorf("%s.html holds %d elements of class map-box, and the front page shows one", frontMapPage, len(found))
	}
	var classes []string
	for parent := range found[0].Ancestors() {
		classes = append(classes, strings.Fields(frontAttribute(parent, frontClass))...)
	}
	for node := range found[0].Descendants() {
		if node.Data != "a" {
			continue // a text node "a" has no attribute, so it needs no check of its own
		}
		for index := range node.Attr {
			link := &node.Attr[index]
			if link.Key == frontHref && strings.HasPrefix(link.Val, "#") {
				link.Val = root + useCasesRoute + link.Val
			}
		}
	}
	var out strings.Builder
	if err := xhtml.Render(&out, found[0]); err != nil {
		return "", "", err
	}
	return strings.Join(classes, " "), out.String(), nil
}

// frontMapStyle answers the stylesheet of the use cases page, held to the map.
func frontMapStyle(paths Paths) (string, error) {
	style, err := os.ReadFile(filepath.Join(paths.Source, drawnSource, frontMapPage+".css"))
	if err != nil {
		return "", err
	}
	minified, err := minifyCSS(style)
	if err != nil {
		return "", fmt.Errorf("%s.css: %w", frontMapPage, err)
	}
	return "@scope (#front-map) {" + string(minified) + "}", nil
}

func frontReadPlan(content []byte) (*frontPlan, error) {
	plan := &frontPlan{}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(plan); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(content[decoder.InputOffset():])) != 0 {
		return nil, errors.New("there is text after the plan")
	}
	if len(plan.Chapters) == 0 {
		return nil, errors.New("the plan has no chapter")
	}
	return plan, nil
}

// check refuses a plan that names a block the page does not have, and a page
// with something to read, choose or look at that no slide shows. Without it a
// new block of the home page would disappear in silence.
func (plan *frontPlan) check(page string) error {
	document, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return err
	}
	shown := map[*xhtml.Node]bool{}
	named := map[string]bool{}
	for index := range plan.Chapters {
		chapter := &plan.Chapters[index]
		if err := chapter.check(document, named); err != nil {
			return err
		}
		named[chapter.ID] = true
		for place := range chapter.Slides {
			slide := &chapter.Slides[place]
			if err := slide.mark(document, shown); err != nil {
				return fmt.Errorf("chapter %q, slide %q: %w", chapter.Title, slide.Name, err)
			}
		}
	}
	if lost := frontUnshown(document, shown); len(lost) != 0 {
		return fmt.Errorf("no slide shows these parts of the page, so add each to the \"shows\" of a slide: %s", strings.Join(lost, "; "))
	}
	return nil
}

func (chapter *frontChapter) check(document *xhtml.Node, named map[string]bool) error {
	if chapter.Title == "" {
		return fmt.Errorf("chapter %q has no title", chapter.ID)
	}
	if len(chapter.Slides) == 0 {
		return fmt.Errorf("chapter %q has no slide", chapter.Title)
	}
	if named[chapter.ID] {
		return fmt.Errorf("two chapters have the id %q", chapter.ID)
	}
	same, err := frontFind(document, "#"+chapter.ID)
	if err != nil {
		return fmt.Errorf("chapter %q: %w", chapter.Title, err)
	}
	if len(same) != 0 {
		return fmt.Errorf("chapter %q has the id %q, which an element of the page has too, so one address would name both", chapter.Title, chapter.ID)
	}
	return nil
}

// mark records the elements the slide shows.
func (slide *frontSlide) mark(document *xhtml.Node, shown map[*xhtml.Node]bool) error {
	if slide.Name == "" {
		return errors.New("the slide has no name")
	}
	if len(slide.Shows) == 0 {
		return errors.New("the slide shows nothing")
	}
	for _, name := range slide.Shows {
		found, err := frontFind(document, name)
		if err != nil {
			return err
		}
		if len(found) != 1 {
			return fmt.Errorf("%s names %d elements of the page, and it must name one", name, len(found))
		}
		shown[found[0]] = true
	}
	return nil
}

// frontStep is one step of an element's name: #id, .class or
// [attribute$="end"]. The browser reads the same names as CSS selectors.
var frontStep = regexp.MustCompile(`^(?:#([\w-]+)|\.([\w-]+)|\[([\w-]+)\$="([^"]+)"\])$`)

// frontFind answers the elements a name finds. A name is one step, or several
// with a space between them, each inside the one before.
func frontFind(document *xhtml.Node, name string) ([]*xhtml.Node, error) {
	steps := strings.Fields(name)
	if len(steps) == 0 {
		return nil, errors.New("the name of an element is empty")
	}
	found := []*xhtml.Node{document}
	for _, step := range steps {
		parts := frontStep.FindStringSubmatch(step)
		if parts == nil {
			return nil, fmt.Errorf("%q is not #id, .class or [attribute$=\"end\"]", step)
		}
		var inside []*xhtml.Node
		for _, from := range found {
			for node := range from.Descendants() {
				if frontMatches(node, parts) && !slices.Contains(inside, node) {
					inside = append(inside, node)
				}
			}
		}
		found = inside
	}
	return found, nil
}

// frontMatches reads the groups of frontStep.
func frontMatches(node *xhtml.Node, step []string) bool {
	id, class, attribute, end := step[1], step[2], step[3], step[4]
	switch {
	case id != "":
		return frontAttribute(node, "id") == id
	case class != "":
		return slices.Contains(strings.Fields(frontAttribute(node, frontClass)), class)
	default:
		return strings.HasSuffix(frontAttribute(node, attribute), end)
	}
}

// frontAttribute answers the value of an attribute, empty when the node has none.
func frontAttribute(node *xhtml.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}

// frontUnshown names each part of the page that a reader can read, choose or
// look at and that stands in no shown element. Hidden parts count, because a
// script may show them. The depth of the page's own markup bounds the calls.
func frontUnshown(node *xhtml.Node, shown map[*xhtml.Node]bool) []string {
	if shown[node] {
		return nil
	}
	if node.Type == xhtml.TextNode {
		text := strings.Join(strings.Fields(node.Data), " ")
		if text == "" {
			return nil
		}
		return []string{frontNodeName(node.Parent) + " with the text " + strconv.Quote(text)}
	}
	if node.Type == xhtml.ElementNode {
		switch node.Data {
		case htmlTagScript, htmlTagStyle, htmlTagTemplate:
			return nil
		case "a", "button", keywordInput, "select", htmlTagTextarea, htmlTagImg, "svg", "canvas", "video", "object", "iframe":
			return []string{frontNodeName(node)}
		}
	}
	var lost []string
	for child := range node.ChildNodes() {
		lost = append(lost, frontUnshown(child, shown)...)
	}
	return lost
}

// frontNodeName writes an element as its opening tag, for a message.
func frontNodeName(node *xhtml.Node) string {
	var name textbuf.Buffer
	name.Str("<").Str(node.Data)
	for _, attribute := range []string{"id", frontClass, frontHref, "src"} {
		if value := frontAttribute(node, attribute); value != "" {
			name.Str(" ").Str(attribute).Str("=").Str(strconv.Quote(value))
		}
	}
	return name.Str(">").String()
}

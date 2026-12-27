// Design: website/AI.md -- a new page is reviewed at its own address before it replaces one
// Related: preview.go renders the page this file computes.
package site

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const useCasesRoute = "use-cases/"

// useCasesPlace is one numbered place in the network, as the map, the list
// under it and the sections each state it.
type useCasesPlace struct {
	Section string
	Number  string
}

// useCasesParts is what the checks read in the authored markup.
type useCasesParts struct {
	Spots    []useCasesPlace
	List     []useCasesPlace
	Sections []useCasesPlace
	// Links are the pages the markup links, and Configurations are those it
	// links as the configuration of a section. Neither has a fragment.
	Links          []string
	Configurations []string
}

// useCasesPreviewSlots answers the computed parts of website/preview/use-cases.html,
// after it checked the numbers and the links written there by hand.
func useCasesPreviewSlots(paths Paths, root string) ([]string, error) {
	markup, err := os.ReadFile(filepath.Join(paths.Source, previewSource, "use-cases.html"))
	if err != nil {
		return nil, err
	}
	parts, err := useCasesRead(string(markup))
	if err != nil {
		return nil, err
	}
	if err := parts.checkNumbers(); err != nil {
		return nil, err
	}
	published, err := previewPublished(paths)
	if err != nil {
		return nil, err
	}
	if err := parts.checkLinks(published, requiredSiteExamples); err != nil {
		return nil, err
	}
	others, err := useCasesOthers(paths, root, parts.Links)
	if err != nil {
		return nil, err
	}
	return []string{"{other_cases}", others}, nil
}

func useCasesRead(markup string) (useCasesParts, error) {
	var parts useCasesParts
	document, err := xhtml.Parse(strings.NewReader(markup))
	if err != nil {
		return parts, err
	}
	for node := range document.Descendants() {
		if node.Type != xhtml.ElementNode {
			continue
		}
		class := useCasesAttribute(node, "class")
		switch node.Data {
		case "section":
			parts.Sections = append(parts.Sections, useCasesPlace{useCasesAttribute(node, "id"), useCasesNumber(node)})
		case "a":
			href := useCasesAttribute(node, "href")
			if section, here := strings.CutPrefix(href, "#"); here {
				place := useCasesPlace{section, useCasesNumber(node)}
				if class == "spot" {
					parts.Spots = append(parts.Spots, place)
				} else {
					parts.List = append(parts.List, place)
				}
				continue
			}
			route, rooted := strings.CutPrefix(href, previewRootSlot)
			if !rooted {
				return parts, fmt.Errorf("the link %q must start with %s or #", href, previewRootSlot)
			}
			route, _, _ = strings.Cut(route, "#")
			parts.Links = append(parts.Links, route)
			if class == "more" {
				parts.Configurations = append(parts.Configurations, route)
			}
		}
	}
	return parts, nil
}

func useCasesAttribute(node *xhtml.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}

// useCasesNumber answers the first number written alone under node: a badge of
// the map, or the <b> of the list and of a section. It is empty when there is
// none, and checkNumbers refuses that.
func useCasesNumber(node *xhtml.Node) string {
	for child := range node.Descendants() {
		if child.Type != xhtml.TextNode {
			continue
		}
		if _, err := strconv.Atoi(child.Data); err == nil {
			return child.Data
		}
	}
	return ""
}

// checkNumbers refuses a map or a list that disagrees with the sections, which
// carry the numbers 1, 2, 3 in the order a reader meets them.
func (parts *useCasesParts) checkNumbers() error {
	if len(parts.Sections) == 0 {
		return errors.New("the page has no section")
	}
	for index, section := range parts.Sections {
		if section.Number != strconv.Itoa(index+1) {
			return fmt.Errorf("section %q has the number %q, and it is section %d of the page", section.Section, section.Number, index+1)
		}
	}
	for _, surface := range []struct {
		name   string
		places []useCasesPlace
	}{{"map", parts.Spots}, {"list under the map", parts.List}} {
		for _, place := range surface.places {
			if !slices.Contains(parts.Sections, place) {
				return fmt.Errorf("the %s links number %q to #%s, and no section has that number and that id", surface.name, place.Number, place.Section)
			}
		}
		for _, section := range parts.Sections {
			if !slices.Contains(surface.places, section) {
				return fmt.Errorf("the %s has no number %s for section %q", surface.name, section.Number, section.Section)
			}
		}
	}
	return nil
}

// checkLinks refuses a link to a page the site does not publish, and a
// configuration link to a page with no example. The site check gives Ze every
// example of the pages in examples, so a reader who follows such a link finds a
// configuration that Ze accepts.
func (parts *useCasesParts) checkLinks(published map[string]bool, examples map[string]int) error {
	for _, route := range parts.Links {
		if !published[route] {
			return fmt.Errorf("the page links %s, and the site has no such page", route)
		}
	}
	for _, route := range parts.Configurations {
		if examples[route+pageIndexFile] == 0 {
			return fmt.Errorf("the page links %s for its configuration, and requiredSiteExamples counts no example there", route)
		}
	}
	return nil
}

// useCasesOthers lists each published use case that no section links, so a use
// case added to the site cannot be missing from this page.
func useCasesOthers(paths Paths, root string, linked []string) (string, error) {
	var list textbuf.Buffer
	for _, page := range useCasePages {
		route := strings.TrimSuffix(page.Dest, pageIndexFile)
		if route == useCasesRoute {
			continue
		}
		if slices.Contains(linked, route) {
			continue
		}
		content, err := docsSourceText(paths.Repository, page.Source)
		if err != nil {
			return "", err
		}
		title, _, err := markdownTitleAndSummary(page.Source, content)
		if err != nil {
			return "", err
		}
		list.Str(`<li><a href="`).Str(html.EscapeString(root + route)).Str(`">`).Str(html.EscapeString(title)).
			Str("</a><p>").Str(html.EscapeString(page.Desc)).Str("</p></li>\n")
	}
	return list.String(), nil
}

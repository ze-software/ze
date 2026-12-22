// Design: website/AI.md -- a feature's guide, related tasks and evidence share one source.
// Related: datapages.go reads the cards, docs.go publishes the guides and nav.go renders the sidebar.
package site

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	guideDirectory = "guides/"
	guideMarker    = "<!-- feature-guide -->"
)

func (card *featureCard) anchor() string {
	return "feature-" + card.ID
}

// The status page keys each item by declaration ID. Several cards can
// describe different uses of the same declared feature.
func featureEvidenceHref(id string) string {
	return featureStatusDirectory + "/#feature-" + id
}

// validateGuideTargets uses the docs producer's manifest and rendered IDs.
// A selective build cannot depend on another producer having run first, or
// on a copy of the target left over from the previous build.
func validateGuideTargets(paths Paths, cards []featureCard) error {
	pages, err := docsProducerPages()
	if err != nil {
		return err
	}
	sources := make(map[string]string, len(pages))
	for _, page := range pages {
		sources[normalizePageKey(page.Dest)] = page.Source
	}
	type target struct {
		card     string
		fragment string
	}
	owners := make(map[string]string)
	references := make(map[string][]target)
	for index := range cards {
		card := &cards[index]
		if card.Kind == featureKindProject {
			continue
		}
		if card.Kind == "" {
			directory, _, _ := strings.Cut(card.Href, "#")
			if directory == guideDirectory {
				return fmt.Errorf("card %q links to the directory, choose a primary guide under %s", card.ID, guideDirectory)
			}
			if owner, taken := owners[card.Href]; taken {
				return fmt.Errorf("cards %q and %q both use %s, choose a distinct guide or section for each", owner, card.ID, card.Href)
			}
			owners[card.Href] = card.ID
		}
		targets := append([]pageLink{{Href: card.Href}}, card.Related...)
		for _, link := range targets {
			directory, fragment, anchored := strings.Cut(link.Href, "#")
			source, published := sources[directory]
			if !published {
				return fmt.Errorf("card %q links to an unpublished page %q, use a page from the docs manifest", card.ID, link.Href)
			}
			emptyAnchor := anchored && fragment == ""
			if emptyAnchor {
				return fmt.Errorf("card %q links to an empty anchor in %s, remove the trailing # or name a section", card.ID, source)
			}
			references[source] = append(references[source], target{card.ID, fragment})
		}
	}
	// Read each linked document once and render it only if a card refers
	// to a section. The command reference can have dozens of such links.
	for _, page := range pages {
		links := references[page.Source]
		if len(links) == 0 {
			continue
		}
		content, err := docsSourceText(paths.Repository, page.Source)
		if err != nil {
			return fmt.Errorf("card %q links to %s: %w", links[0].card, page.Source, err)
		}
		var ids map[string]bool
		for _, link := range links {
			if link.fragment == "" {
				continue
			}
			if ids == nil {
				ids, err = guideAnchors(content)
				if err != nil {
					return fmt.Errorf("card %q links to %s: %w", link.card, page.Source, err)
				}
			}
			if !ids[link.fragment] {
				return fmt.Errorf("card %q links to missing heading or anchor %q in %s, use an ID from that page", link.card, link.fragment, page.Source)
			}
		}
	}
	return nil
}

// Read explicit anchors and generated heading IDs from the same HTML. A
// literal tag in a code example must never satisfy a link to a missing ID.
func guideAnchors(content []byte) (map[string]bool, error) {
	_, body, err := parseFrontMatter(content)
	if err != nil {
		return nil, err
	}
	rendered, _, err := renderMarkdown([]byte(stripSourceComments(string(body))))
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool)
	tokenizer := xhtml.NewTokenizer(strings.NewReader(rendered))
	for {
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			if errors.Is(tokenizer.Err(), io.EOF) {
				return ids, nil
			}
			return nil, tokenizer.Err()
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tag, more := tokenizer.TagName()
			for more {
				var key, value []byte
				key, value, more = tokenizer.TagAttr()
				named := string(tag) == "a" && string(key) == "name"
				if string(key) == "id" || named {
					ids[string(value)] = true
				}
			}
		case xhtml.CommentToken, xhtml.DoctypeToken, xhtml.TextToken, xhtml.EndTagToken:
		}
	}
}

// The first guide rendered builds the directory and sidebars for all guides.
type guideNavigation struct {
	index map[string]pageLink
	pages map[string]pageLinkSpec
}

func loadGuideNavigation(paths Paths, links pageLinks) (guideNavigation, error) {
	var guides guideNavigation
	// A partial source tree can render a guide without a feature catalog.
	if _, err := os.Stat(filepath.Join(paths.Source, featuresFile)); err != nil {
		if os.IsNotExist(err) {
			return guides, nil
		}
		return guides, err
	}
	data, err := loadFeatureData(paths)
	if err != nil {
		return guides, err
	}
	pages, err := docsProducerPages()
	if err != nil {
		return guides, err
	}
	if err := data.checkGuideCoverage(pages); err != nil {
		return guides, fmt.Errorf("%s: %w", featuresFile, err)
	}
	return newGuideNavigation(&data, links), nil
}

// checkGuideCoverage refuses a published guide that no feature leads to. Its
// reader would have no way back to a feature, so the catalog names the guide on
// a card or states why it has none.
func (data *featureData) checkGuideCoverage(pages []sitePage) error {
	reached := make(map[string]bool)
	for index := range data.Cards {
		card := &data.Cards[index]
		if card.Kind != "" {
			continue
		}
		directory, _, _ := strings.Cut(card.Href, "#")
		reached[directory] = true
		for _, link := range card.Related {
			directory, _, _ := strings.Cut(link.Href, "#")
			reached[directory] = true
		}
	}
	published := make(map[string]bool)
	var problems []string
	for _, page := range pages {
		directory := normalizePageKey(page.Dest)
		if !isGuidePage(directory) {
			continue
		}
		published[directory] = true
		_, explained := data.UncatalogedGuides[directory]
		if !explained && !reached[directory] {
			var problem textbuf.Buffer
			problems = append(problems, problem.Str("add ").Quoted(directory).
				Str(" to a card, as its guide or a related task, or explain its omission in uncataloged-guides").String())
		}
	}
	for directory, reason := range data.UncatalogedGuides {
		var problem textbuf.Buffer
		switch {
		case !published[directory]:
			problems = append(problems, problem.Str("unknown uncataloged guide ").Quoted(directory).String())
		case reached[directory]:
			problems = append(problems, problem.Quoted(directory).Str(" appears both on a card and in uncataloged-guides").String())
		case strings.TrimSpace(reason) == "":
			problems = append(problems, problem.Str("uncataloged guide ").Quoted(directory).Str(" needs an explanation").String())
		}
	}
	if len(problems) != 0 {
		slices.Sort(problems)
		return fmt.Errorf("guide coverage: %s", strings.Join(problems, "; "))
	}
	return nil
}

// isGuidePage tells one guide from the directory page listing them all.
func isGuidePage(directory string) bool {
	return strings.HasPrefix(directory, guideDirectory) && directory != guideDirectory
}

// newGuideNavigation gives a sidebar to every guide a card leads to. A guide
// that is some card's main guide carries that card's tasks and evidence. One
// reached only as a related task names the features that lead to it.
func newGuideNavigation(data *featureData, links pageLinks) guideNavigation {
	guides := guideNavigation{index: make(map[string]pageLink), pages: make(map[string]pageLinkSpec)}
	byPage := make(map[string][]*featureCard)
	byTask := make(map[string][]*featureCard)
	for i := range data.Cards {
		card := &data.Cards[i]
		if card.Kind != "" {
			continue
		}
		guides.index[card.Href] = pageLink{
			Href:  featuresDirectory + "/#" + card.anchor(),
			Label: card.Title,
			Desc:  card.Summary,
		}
		directory, _, _ := strings.Cut(card.Href, "#")
		byPage[directory] = append(byPage[directory], card)
		for _, link := range card.Related {
			task, _, _ := strings.Cut(link.Href, "#")
			if isGuidePage(task) && !slices.Contains(byTask[task], card) {
				byTask[task] = append(byTask[task], card)
			}
		}
	}
	for directory, cards := range byPage {
		guides.pages[directory] = guides.guideSidebar(directory, cards, links)
	}
	for directory, cards := range byTask {
		if _, primary := byPage[directory]; primary {
			continue
		}
		guides.pages[directory] = mergeSidebar(directory, guides.taskGroups(cards), links)
	}
	return guides
}

// taskGroups leads from a guide reached as a related task back to each feature
// that names it, and to that feature's main guide.
func (guides guideNavigation) taskGroups(cards []*featureCard) []pageLinkGroup {
	overviews := pageLinkGroup{Title: "Feature overview"}
	mains := pageLinkGroup{Title: "Main guide"}
	shared := len(cards) > 1
	if shared {
		overviews.Title = "Feature overviews"
		mains.Title = "Main guides"
	}
	for _, card := range cards {
		overview := guides.index[card.Href]
		if shared {
			overview.Desc = ""
		}
		overviews.Links = append(overviews.Links, overview)
		mains.Links = append(mains.Links, pageLink{Href: card.Href, Label: card.Title + " guide"})
	}
	return []pageLinkGroup{overviews, mains}
}

// Each feature belongs beside the guide's existing entry. Resolve the link
// immediately before its marker, keeping the section and any following links.
func (guides guideNavigation) expandIndex(source []byte) ([]byte, error) {
	const file = "website/guides/index.md"
	placed := make(map[string]bool)
	var out textbuf.Buffer
	for line := range strings.SplitAfterSeq(string(source), "\n") {
		before, after, marked := strings.Cut(line, guideMarker)
		if !marked {
			out.Str(line)
			continue
		}
		entry := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(before), "- "))
		link := markdownLink.FindStringSubmatch(entry)
		direct := len(link) >= 3 && link[0] == entry
		if !direct {
			return nil, fmt.Errorf("%s: place %s directly after a guide link", file, guideMarker)
		}
		href := guideDirectory + link[2]
		overview, found := guides.index[href]
		if !found {
			return nil, fmt.Errorf("%s: %s has no feature card, move %s to a guide named in %s", file, href, guideMarker, featuresFile)
		}
		duplicate := placed[href] || strings.Contains(after, guideMarker)
		if duplicate {
			return nil, fmt.Errorf("%s: keep only one %s for %s", file, guideMarker, href)
		}
		placed[href] = true
		out.Str(strings.TrimRight(before, " \t")).Str(" — ").Str(mirrorLiteralText.Replace(overview.Desc)).
			Str(" [").Str(mirrorLiteralText.Replace(overview.Label)).Str(" overview](../").Str(overview.Href).Str(").").Str(after)
	}
	for href := range guides.index {
		if !placed[href] {
			return nil, fmt.Errorf("%s: add %s after the link to %s", file, guideMarker, href)
		}
	}
	return out.Bytes(), nil
}

// One or two features fit together. For a larger reference, each topic
// opens its own short list with a jump to the task and a route to the
// card, where the reader can inspect all its evidence.
func (guides guideNavigation) guideGroups(cards []*featureCard) []pageLinkGroup {
	if len(cards) > 2 {
		return guides.guideTopics(cards)
	}
	shared := len(cards) > 1
	tasks := pageLinkGroup{Title: "Related tasks"}
	overviews := pageLinkGroup{Title: "Feature overview"}
	if shared {
		overviews.Title = "Feature overviews"
	}
	evidence := pageLinkGroup{Title: "Implementation evidence"}
	for _, card := range cards {
		tasks.Links = append(tasks.Links, card.Related...)
		overviews.Links = append(overviews.Links, guides.index[card.Href])
		for index, id := range card.Features {
			// A sidebar label is plain text, so a command name loses its Markdown marks.
			link := pageLink{Href: featureEvidenceHref(id), Label: strings.ReplaceAll(card.declarationNames[index], "`", "")}
			if card.sharedMaturity[id] {
				link.Desc = "This status and test coverage apply to the whole feature."
			} else if !shared {
				link.Desc = "Check support, known limits and tests."
			}
			evidence.Links = append(evidence.Links, link)
		}
	}
	if shared {
		for index := range tasks.Links {
			tasks.Links[index].Desc = ""
		}
		for index := range overviews.Links {
			overviews.Links[index].Desc = ""
		}
	}
	return []pageLinkGroup{tasks, overviews, evidence}
}

func (guides guideNavigation) guideTopics(cards []*featureCard) []pageLinkGroup {
	primary := make(map[string]bool, len(cards))
	for _, card := range cards {
		primary[card.Href] = true
	}
	groups := make([]pageLinkGroup, 0, len(cards))
	for _, card := range cards {
		group := pageLinkGroup{Title: card.Title, disclosure: true}
		group.Links = []pageLink{
			{Href: card.Href, Label: "Jump to " + card.Title},
			{Href: guides.index[card.Href].Href, Label: card.Title + " overview and evidence"},
		}
		for _, link := range card.Related {
			// Keep every section jump under its own topic, even if a
			// related link in an earlier topic names the same section.
			if primary[link.Href] {
				continue
			}
			link.Desc = ""
			group.Links = append(group.Links, link)
		}
		groups = append(groups, group)
	}
	return groups
}

func (guides guideNavigation) guideSidebar(directory string, cards []*featureCard, links pageLinks) pageLinkSpec {
	return mergeSidebar(directory, guides.guideGroups(cards), links)
}

// Merge links written specifically for this page with the feature links.
// Drop repeated destinations and links to the current page without a section.
func mergeSidebar(directory string, features []pageLinkGroup, links pageLinks) pageLinkSpec {
	authored := links.Pages[directory]
	spec := pageLinkSpec{Eyebrow: authored.Eyebrow}
	if spec.Eyebrow == "" {
		spec.Eyebrow = "Guide"
	}
	groups := slices.Concat(features, authored.Groups)
	groups = append(groups, pageLinkGroup{Title: "Browse", Links: []pageLink{{Href: guideDirectory, Label: "All guides"}}})
	seen := map[string]bool{directory: true}
	for _, group := range groups {
		unique := pageLinkGroup{Title: group.Title, disclosure: group.disclosure}
		for _, link := range group.Links {
			if link.External != "" {
				target := links.External[link.External]
				link.Href, link.External = target.URL, ""
				if link.Label == "" {
					link.Label = target.Label
				}
				if link.Desc == "" {
					link.Desc = target.Desc
				}
			}
			if seen[link.Href] {
				continue
			}
			seen[link.Href] = true
			unique.Links = append(unique.Links, link)
		}
		if len(unique.Links) > 0 {
			spec.Groups = append(spec.Groups, unique)
		}
	}
	return spec
}

// The HTML sidebar sits outside the guide text. The mirror has no shell,
// so give it the same links once, pointing to the HTML heading IDs.
func guideMirrorLinks(spec pageLinkSpec) string {
	var out textbuf.Buffer
	for index, group := range spec.Groups {
		level := "##"
		if group.disclosure {
			if index == 0 {
				out.Str("\n\n## Related features")
			}
			level = "###"
		}
		out.Str("\n\n").Str(level).Byte(' ').Str(mirrorLiteralText.Replace(group.Title)).Str("\n\n")
		for _, link := range group.Links {
			href := link.Href
			if !hasURLScheme(href) {
				href = siteBase + href
			}
			out.Str("- [").Str(mirrorLiteralText.Replace(link.Label)).Str("](").Str(href).Byte(')')
			if link.Desc != "" {
				out.Str(" — ").Str(mirrorLiteralText.Replace(link.Desc))
			}
			out.Byte('\n')
		}
	}
	return out.String()
}

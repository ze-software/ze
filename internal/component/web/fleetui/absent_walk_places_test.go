// Design: docs/architecture/fleet-interface.md -- the places of an answer the registry walk judges
// Related: absent_walk_test.go -- the walk, which compares the places of two answers
//
// An answer is cut into named places, one inside the other: the page, a card,
// a table, a row, a cell. A place holds the content no smaller place inside it
// holds, so a difference is found in the smallest place that shows it.

package fleetui_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// walkKind is the kind of a place. Its text starts the name of the place, and
// an open entry and an exemption name kinds.
type walkKind string

// The kinds of place. An entry of the open list that names kinds names the
// level, the figure, the menu, the sort or the filter.
const (
	walkPage      walkKind = "page"
	walkTitle     walkKind = "title"
	walkDocument  walkKind = "document"
	walkCrumb     walkKind = "crumb"
	walkTab       walkKind = "tab"
	walkLevel     walkKind = "level"
	walkTreeCount walkKind = "tree-count"
	walkTreeColor walkKind = "tree-color"
	walkBadge     walkKind = "alarm-badge"
	walkSpinner   walkKind = "spinner"
	walkCard      walkKind = "card"
	// walkDock is the task panel every page of the shell has. It is no card: the
	// content of a page can have a card "Tasks" too, and by one name the panel
	// would stand for that card in an answer that lost it.
	walkDock       walkKind = "task-panel"
	walkTable      walkKind = "table"
	walkRow        walkKind = "row"
	walkCell       walkKind = "cell"
	walkSort       walkKind = "sort"
	walkFilter     walkKind = "filter"
	walkMenu       walkKind = "menu"
	walkValue      walkKind = "value"
	walkFigure     walkKind = "figure"
	walkLegend     walkKind = "legend"
	walkInfo       walkKind = "explanation"
	walkDonut      walkKind = "donut"
	walkHero       walkKind = "hero"
	walkCallout    walkKind = "callout"
	walkConsole    walkKind = "console-head"
	walkTag        walkKind = "tag"
	walkState      walkKind = "state"
	walkCount      walkKind = "count"
	walkLine       walkKind = "attention-line"
	walkScript     walkKind = "script"
	walkHeaderTask walkKind = "header-tasks"
	// walkConfirm is a control that opens the confirm dialog. It holds what the
	// dialog shows in place of its detail, because only a script opens it.
	walkConfirm walkKind = "confirm"
)

// walkPlace is one place of an answer.
type walkPlace struct {
	kind walkKind
	// parent is the name of the place around it, empty for the whole page.
	parent string
	// label is what the place shows, without the row and the page it stands
	// on: the column of a cell, the label of a value. It is empty for a place
	// that is no column, label or count.
	label string
	// caption is the text of the label when the label stands in the place.
	caption string
	// content is everything the place shows outside the places inside it.
	content string
	// shown is the text an eye reads in the place and in the places inside it.
	// Only a place with a label has it.
	shown string
	// contentText and shownText gather the two while the markup is read.
	contentText, shownText strings.Builder
	// classes names the part of each missing value the place draws, as the
	// class of the not-available component does.
	classes []string
	// words holds each text, tooltip and accessible name the place says apart
	// from the marks of its missing values and the names of its controls.
	words []string
}

// walkErrorWords are what a page writes of errWalkPart: its problem, why and
// fix, together or apart.
var walkErrorWords = []string{walkFailedWords, walkFailedWhy, walkFailedFix}

// walkStates reports whether a text says the state of a missing part: the
// not-available sentence, also inside another sentence, or with failed set the
// words of errWalkPart.
func walkStates(text string, failed bool) bool {
	if failed {
		return slices.ContainsFunc(walkErrorWords, func(words string) bool { return strings.Contains(text, words) })
	}

	sentence := strings.TrimSuffix(fleetui.WalkNotAvailableWords, ".")

	return strings.Contains(strings.ToLower(text), strings.ToLower(sentence))
}

// walkWordsOnly are the kinds of place whose text no element can mark, so the
// sentence stands in it without the class: the title of the document, and the
// accessible names of the Tasks button and of the ring of a donut.
var walkWordsOnly = []walkKind{walkDocument, walkHeaderTask, walkDonut}

// holds reports whether the place itself draws the state of part: the
// not-available state, or with failed set the error of the part.
func (place *walkPlace) holds(part string, failed bool) bool {
	if failed {
		return slices.Contains(place.classes, "fleet-failed-"+part) || strings.Contains(place.content, walkFailedWords)
	}

	if slices.Contains(walkWordsOnly, place.kind) {
		return walkStates(place.content, false)
	}

	return slices.Contains(place.classes, "fleet-not-available-"+part)
}

// blank reports whether the place shows nothing beside its label whose loss
// could be seen: no text, a 0 or a dash.
func (place *walkPlace) blank() bool {
	value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(place.shown), place.caption))

	return slices.Contains([]string{"", "0", "0%", "-"}, value)
}

// walkPlaces is the places of one answer, by name.
type walkPlaces map[string]*walkPlace

// around answers the smallest place around name that every one of answers has,
// name itself included. from holds name.
func (from walkPlaces) around(name string, answers ...walkPlaces) string {
	for name != "" {
		everywhere := true
		for _, answer := range answers {
			if _, held := answer[name]; !held {
				everywhere = false
			}
		}
		if everywhere {
			return name
		}

		place, held := from[name]
		if !held {
			return ""
		}
		name = place.parent
	}

	return ""
}

// regions answers the places of from by the smallest place around each that both
// whole runs, first and second, have. A place both have starts its own region.
// One that a run lacks, such as the row of an alarm, belongs to the region of
// what holds it, so the state may stand in a row that took its place. The
// places of the kinds of left are in no region.
func (from walkPlaces) regions(first, second walkPlaces, left []walkKind) map[string][]string {
	regions := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(from)) {
		if slices.Contains(left, from[name].kind) {
			continue
		}
		home := from.around(name, first, second)
		regions[home] = append(regions[home], name)
	}

	return regions
}

// walkSameRegion reports whether two answers hold the same places with the same
// content in a region.
func walkSameRegion(first walkPlaces, names []string, second walkPlaces, others []string) bool {
	if !slices.Equal(names, others) {
		return false
	}

	return !slices.ContainsFunc(names, func(name string) bool { return first[name].content != second[name].content })
}

// says reports whether one of the places names says word.
func (from walkPlaces) says(names []string, word string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return slices.Contains(from[name].words, word) })
}

// saysIn reports whether a place of kind says word, wherever it stands.
func (from walkPlaces) saysIn(kind walkKind, word string) bool {
	for _, place := range from {
		if place.kind == kind && slices.Contains(place.words, word) {
			return true
		}
	}

	return false
}

// walkData answers the one place of an answer that is data and no markup: the
// JSON of a chart, whose only words are those the chart shows.
func walkData(part, body string) walkPlaces {
	place := &walkPlace{kind: walkPage, content: body, shown: body}
	if walkStates(body, false) {
		place.classes = []string{"fleet-not-available-" + part}
	}

	return walkPlaces{string(walkPage): place}
}

// walkMarkup answers the places of a page or a fragment.
func walkMarkup(document *html.Node) walkPlaces {
	places := walkPlaces{string(walkPage): {kind: walkPage}}
	places.read(document, walkInside{name: string(walkPage)})
	for _, place := range places {
		place.content, place.shown = place.contentText.String(), place.shownText.String()
	}

	return places
}

// walkInside is where a node stands while the markup is read.
type walkInside struct {
	// name is the name of the place around the node.
	name string
	// hidden says that an element inside the place hides the node from the
	// eye.
	hidden bool
	// apart says that the node belongs to the mark of a missing value or to a
	// control, so its words are none of the place's own.
	apart bool
}

// read puts what node shows into the place in names, or into a new place when
// node opens one. A place that is hidden whole, such as a closed panel, is read
// as if it was open, but for a control, which stays as hidden as the menu it is
// an item of. The markup is this package's own, so the depth is that of
// its templates and of a tree of at most TreeLevelsMax levels.
func (from walkPlaces) read(node *html.Node, in walkInside) {
	if node.Type == html.TextNode {
		from.addText(in, strings.TrimSpace(node.Data))
		return
	}

	if node.Type == html.ElementNode {
		in.hidden = in.hidden || walkHidden(node)
		in.apart = in.apart || walkApart(node)
		kind, name, label := walkOpens(node)
		if kind == walkState && from[in.name].kind == walkState {
			// The icon of a tree row holds the icon of its object: one state.
			kind = ""
		}
		if kind != "" {
			in.name = from.open(kind, name, label, in.name)
			if kind != walkConfirm {
				in.hidden = false
			}
			if kind == walkTreeCount {
				color := from.open(walkTreeColor, "", "", in.name)
				from[color].contentText.WriteString(walkAttribute(node, "class"))
			}
		}
		from.addAttributes(in, node)
	}

	for child := node.FirstChild; child != nil; child = child.NextSibling {
		from.read(child, in)
	}
}

// open adds a place inside parent and answers its name. A second place of one
// name gets a number.
func (from walkPlaces) open(kind walkKind, name, label, parent string) string {
	full := parent + " > " + string(kind)
	if name != "" {
		full += " " + strconv.Quote(name)
	}

	unique := full
	for number := 2; from[unique] != nil; number++ {
		unique = full + "#" + strconv.Itoa(number)
	}

	place := &walkPlace{kind: kind, parent: parent}
	if label != "" {
		place.label = from.section(parent) + " > " + string(kind) + " " + strconv.Quote(label)
	}
	if slices.Contains([]walkKind{walkValue, walkFigure, walkLegend}, kind) {
		place.caption = label
	}
	from[unique] = place

	return unique
}

// section answers the name of the nearest card, table or task panel around a
// place, which tells two labels of one word apart.
func (from walkPlaces) section(name string) string {
	for place := from[name]; place != nil; place = from[name] {
		if slices.Contains([]walkKind{walkTable, walkCard, walkDock}, place.kind) {
			return name
		}
		name = place.parent
	}

	return string(walkPage)
}

// addText adds text to a place and, unless it is hidden, to what each place
// with a label around it shows.
func (from walkPlaces) addText(in walkInside, text string) {
	if text == "" {
		return
	}

	from[in.name].contentText.WriteString(text + "\n")
	if !in.apart {
		from[in.name].words = append(from[in.name].words, text)
	}
	if in.hidden {
		return
	}
	for place := from[in.name]; place != nil; place = from[place.parent] {
		if place.label != "" {
			place.shownText.WriteString(text + "\n")
		}
	}
}

// walkHidden reports whether an element hides what it holds from the eye.
func walkHidden(node *html.Node) bool {
	if slices.Contains(strings.Fields(walkAttribute(node, "class")), "fleet-visually-hidden") {
		return true
	}

	return slices.ContainsFunc(node.Attr, func(attribute html.Attribute) bool { return attribute.Key == "hidden" })
}

// walkControls are the classes of the controls whose words name what they do and
// claim nothing of a part.
var walkControls = []string{"fleet-button", "fleet-icon-button", "fleet-tree-toggle", "fleet-dashboard-retry"}

// walkApart reports whether an element is a control, or the mark of a missing
// value.
func walkApart(node *html.Node) bool {
	for class := range strings.FieldsSeq(walkAttribute(node, "class")) {
		if walkMark(class) || slices.Contains(walkControls, class) {
			return true
		}
	}

	return false
}

// walkMark reports whether a class names the part of a missing value.
func walkMark(class string) bool {
	return strings.HasPrefix(class, "fleet-not-available-") || strings.HasPrefix(class, "fleet-failed-")
}

// walkAttributes are the attributes that say something an operator reads or
// follows.
var walkAttributes = []string{walkTooltip, walkLabel, "href", "value", "stroke-dasharray", "data-confirm-missing"}

// The attributes that hold words: a tooltip and an accessible name.
const (
	walkTooltip = "title"
	walkLabel   = "aria-label"
)

// The attributes of a control that opens the confirm dialog: the action it asks
// for, and the class of the state the dialog shows in place of its detail.
const (
	walkConfirmAction = "data-confirm-action"
	walkConfirmClass  = "data-confirm-missing-class"
)

// walkClasses are the prefixes of the classes that show a value: a tone, the
// length of a bar, the kind of a pane state.
var walkClasses = []string{"fleet-tone--", "fleet-w-", "fleet-hero--", "fleet-chart-color--"}

// addAttributes adds what the attributes of node show to a place.
func (from walkPlaces) addAttributes(in walkInside, node *html.Node) {
	place := from[in.name]
	for _, attribute := range node.Attr {
		if slices.Contains(walkAttributes, attribute.Key) {
			place.contentText.WriteString(attribute.Key + "=" + attribute.Val + "\n")
		}
		if !in.apart && slices.Contains([]string{walkTooltip, walkLabel}, attribute.Key) {
			place.words = append(place.words, attribute.Val)
		}
	}

	for class := range strings.FieldsSeq(walkAttribute(node, "class") + " " + walkAttribute(node, walkConfirmClass)) {
		if walkMark(class) {
			place.classes = append(place.classes, class)
		}
		for _, prefix := range walkClasses {
			if strings.HasPrefix(class, prefix) {
				place.contentText.WriteString(class + "\n")
			}
		}
	}
}

// walkOpeners maps a class of the markup to the kind of place its element is.
// The name of the place is read from the element by walkOpens.
var walkOpeners = map[string]walkKind{
	"fleet-object-name":       walkTitle,
	"fleet-breadcrumb-step":   walkCrumb,
	"fleet-tab":               walkTab,
	"fleet-tree-item":         walkLevel,
	"fleet-tree-count":        walkTreeCount,
	"fleet-tree-alarms":       walkBadge,
	"fleet-spinner":           walkSpinner,
	"fleet-card":              walkCard,
	"fleet-section":           walkCard,
	"fleet-device-section":    walkCard,
	"fleet-manage-section":    walkCard,
	"fleet-panel-card":        walkCard,
	"fleet-side-panel":        walkCard,
	"fleet-task-panel":        walkDock,
	"fleet-table":             walkTable,
	"fleet-table-row":         walkRow,
	"fleet-dashboard-row":     walkRow,
	"fleet-alarm-row":         walkRow,
	"fleet-task-row":          walkRow,
	"fleet-table-cell":        walkCell,
	"fleet-table-head":        walkSort,
	"fleet-dashboard-choice":  walkSort,
	"fleet-query":             walkFilter,
	"fleet-menu":              walkMenu,
	"fleet-tree-view":         walkMenu,
	"fleet-kv-row":            walkValue,
	"fleet-quick-info-item":   walkValue,
	"fleet-figure":            walkFigure,
	"fleet-donut-total":       walkFigure,
	"fleet-legend-line":       walkLegend,
	"fleet-usage-legend-item": walkLegend,
	"fleet-info-mark":         walkInfo,
	"fleet-donut-ring":        walkDonut,
	"fleet-hero":              walkHero,
	"fleet-callout":           walkCallout,
	"fleet-terminal-head":     walkConsole,
	"fleet-chip":              walkTag,
	"fleet-state":             walkState,
	"fleet-object-icon":       walkState,
	"fleet-tree-icon":         walkState,
	"fleet-pill":              walkCount,
	"fleet-count-badge":       walkCount,
	"fleet-query-count":       walkCount,
	"fleet-pager-range":       walkCount,
	"fleet-dashboard-line":    walkLine,
	"fleet-header-script":     walkScript,
	"fleet-activity-controls": walkScript,
	"fleet-header-tasks":      walkHeaderTask,
}

// walkOpens answers the kind, the name and the label of the place node opens,
// or no kind for an element inside a place. The label is empty for a place
// that is no column, label or count.
func walkOpens(node *html.Node) (kind walkKind, name, label string) {
	if node.Data == "title" {
		return walkDocument, "", ""
	}
	for class := range strings.FieldsSeq(walkAttribute(node, "class")) {
		if opened, opens := walkOpeners[class]; opens {
			kind = opened
			break
		}
	}
	if kind == "" {
		if action := walkAttribute(node, walkConfirmAction); action != "" {
			return walkConfirm, action, ""
		}
	}

	// The kinds not named are told apart by their number alone.
	//exhaustive:ignore
	switch kind {
	case walkLevel:
		return kind, walkAttribute(node, "data-fleet-key"), ""
	case walkCard, walkTable:
		return kind, walkSectionName(node), ""
	case walkLine:
		return kind, walkLineName(node), ""
	case walkRow:
		return kind, walkRowName(node), ""
	case walkCell:
		column := walkColumn(node)
		return kind, column, column
	case walkMenu:
		if name = walkAttribute(node, walkLabel); name == "" {
			name = walkFirstText(node)
		}
		return kind, name, ""
	case walkSort, walkTab:
		return kind, walkFirstText(node), ""
	case walkValue, walkFigure, walkLegend:
		name = walkFirstText(node)
		return kind, name, name
	case walkTag:
		key, _, _ := strings.Cut(walkFirstText(node), "=")
		return kind, key, ""
	case walkCount:
		// A count stands beside its label, or is the first text itself.
		if name = walkFirstText(node.Parent); name != walkFirstText(node) {
			return kind, name, name
		}
	}

	return kind, "", ""
}

// walkAttribute answers an attribute of node, or the empty text.
func walkAttribute(node *html.Node, key string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == key {
			return attribute.Val
		}
	}

	return ""
}

// walkSectionName answers the name of a card or a table: the name a screen
// reader says, or the name its fragment has.
func walkSectionName(node *html.Node) string {
	for _, key := range []string{walkLabel, "data-fleet-name", "id"} {
		if name := walkAttribute(node, key); name != "" {
			return name
		}
	}

	return ""
}

// walkLineName answers the name of a line of the Needs attention card: the text
// of its condition, which the line also has as a tooltip. By its number alone, a
// line would change its name when another one before it comes or goes.
func walkLineName(node *html.Node) string {
	for child := range node.Descendants() {
		if name := walkAttribute(child, "title"); name != "" {
			return name
		}
	}

	return ""
}

// walkRowName answers the name of a row: the value its checkbox posts, or the
// row its eye opens, or its first text.
func walkRowName(node *html.Node) string {
	for _, key := range []string{"data-fleet-eye", "value"} {
		for child := range node.Descendants() {
			if name := walkAttribute(child, key); name != "" {
				return name
			}
		}
	}

	return walkFirstText(node)
}

// walkFirstText answers the first text inside node.
func walkFirstText(node *html.Node) string {
	for child := range node.Descendants() {
		if child.Type != html.TextNode {
			continue
		}
		if text := strings.TrimSpace(child.Data); text != "" {
			return text
		}
	}

	return ""
}

// walkColumn answers the header of the column a cell of a table stands in.
func walkColumn(cell *html.Node) string {
	index := 0
	for before := cell.PrevSibling; before != nil; before = before.PrevSibling {
		if before.Type == html.ElementNode {
			index++
		}
	}

	table := cell.Parent
	for table != nil && table.Data != "table" {
		table = table.Parent
	}
	if table == nil {
		return strconv.Itoa(index)
	}

	for node := range table.Descendants() {
		if node.Data != "th" {
			continue
		}
		if index == 0 {
			return walkFirstText(node)
		}
		index--
	}

	return ""
}

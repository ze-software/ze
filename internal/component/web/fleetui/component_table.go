// Design: docs/architecture/fleet-interface.md -- view data of the fleet table section
// Related: component_table.templ -- draws the section, the query row, the table and the pager
// Related: component_unavailable.templ -- cellText, which draws a Shown as its shownPlace says
// Related: table.go -- PageWindow, Paginate and the sort the addresses here carry
// Related: url.go -- ViewParams.Query, which renders every address a table links to

package fleetui

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// columnWordState labels the column of a row's state: a device's, an
// interface's, a peer's, a rollout's or a task's.
const columnWordState = "State"

// The table section is the same stack wherever a table appears: section
// title, query row, table actions row, selection row, pager, table, selection
// row, pager. Every address in these views is one the page handler rendered
// with ViewParams.Query, so a sort, a page and an opened row each have an
// address that reproduces the view.

// HiddenFieldView is one view parameter a form carries along unchanged, so
// submitting a filter keeps the sort and the tree view.
type HiddenFieldView struct {
	Name  string
	Value string
}

// QueryRowView is the query row of a table. Action is the page's path, which
// the form asks with the filter as q. Menus are the assisted filter menus:
// each item is a link whose address already holds the filter with its term
// written in (SetFilterTerm). Saved lists the saved filters. Matches is the
// count of rows the filter keeps ("4 of 44 devices"). Refusal is the reason a
// filter was refused, shown under the field. Missing is the state of the part
// the rows come from, drawn in place of Matches, and nil when the part answered.
type QueryRowView struct {
	ID          string
	Action      string
	Text        string
	Placeholder string
	Matches     string
	Refusal     string
	Hidden      []HiddenFieldView
	Menus       []MenuView
	Saved       *MenuView
	Save        *ActionView
	Missing     *Shown
}

// matches answers what the count of the query row draws: the count, or the state
// of the missing rows.
func (v QueryRowView) matches() Shown {
	if v.Missing != nil {
		return *v.Missing
	}

	return Own(v.Matches)
}

// BulkView is the selection of a table and what can be done with it. Form is
// the id of the form the row checkboxes and the actions belong to, and Action
// the address it posts to. Filter is the table's filter, posted along so that
// "every match" names the same rows. Refused means the filter was refused, so the
// rows shown do not match it. Total counts the rows of every page. Untold holds
// the keys of the levels of the page's group nobody could tell when the table was
// drawn, posted along so that the action can refuse "every match" once the group
// means other rows.
type BulkView struct {
	Form             string
	Action           string
	Filter           string
	Noun             string
	Untold           []string
	Drawn            string
	Actions          []ActionView
	More             *MenuView
	LabelFields      bool
	DiagnosticFields bool
	Refused          bool
	Total            int
}

// everyMatch answers the words of the control that selects every match, with how
// many there are. A refused filter has no known match, so no count is given for
// it.
func (v BulkView) everyMatch() string {
	if v.Refused {
		return "Select every match (filter refused)"
	}

	return "Select every match (" + countText(v.Total) + ")"
}

// SortMark says how a column is sorted. The zero value is a column the table
// is not sorted by.
type SortMark uint8

// The sort marks.
const (
	// SortMarkUnspecified is a column the table is not sorted by.
	SortMarkUnspecified SortMark = iota
	// SortMarkAscending is the sort column, smallest first.
	SortMarkAscending
	// SortMarkDescending is the sort column, largest first.
	SortMarkDescending
)

// ariaSortNone is the aria-sort value of a column the table is not sorted by.
const ariaSortNone = "none"

var (
	sortMarkWords = []string{ariaSortNone, "ascending", "descending"}
	sortMarkIcons = []string{"", glyphSortAsc, glyphSortDesc}
)

// Aria answers the mark as the aria-sort value of its header cell.
func (mark SortMark) Aria() string {
	if int(mark) < len(sortMarkWords) {
		return sortMarkWords[mark]
	}

	return sortMarkWords[SortMarkUnspecified]
}

// Icon answers the icon of the mark, or the empty string for a column the
// table is not sorted by: the header then draws no mark.
func (mark SortMark) Icon() string {
	if int(mark) < len(sortMarkIcons) {
		return sortMarkIcons[mark]
	}

	return sortMarkIcons[SortMarkUnspecified]
}

// ColumnKind is the kind of value a column holds. Its text is the name of the
// icon its header draws, so Icon answers it and the icon switch of Icon in
// icons.templ names each one. The zero value is a column whose kind is not
// shown: its header draws no icon.
type ColumnKind string

// The kinds of value a column holds.
const (
	ColumnKindText    ColumnKind = "kind-text"
	ColumnKindState   ColumnKind = "kind-state"
	ColumnKindAddress ColumnKind = "kind-address"
	ColumnKindNumber  ColumnKind = "kind-number"
	ColumnKindTime    ColumnKind = "kind-time"
	ColumnKindTag     ColumnKind = "kind-tag"
)

// Icon answers the name of the icon a header of the kind draws, and "" for
// the zero value, which draws none.
func (kind ColumnKind) Icon() string {
	return string(kind)
}

// ColumnHeaderView is one header cell. Kind is the kind of value the column
// holds, which names its icon. SortHref is the address that sorts by the
// column, the other way when it is already the sort column; a column that
// cannot be sorted has none. Numeric right aligns the column. Missing is the
// state of the part the column sorts by, drawn beside the label of a header that
// is then no link, and nil when the part answered.
type ColumnHeaderView struct {
	Label    string
	Column   string
	Locked   bool
	Kind     ColumnKind
	SortHref string
	Missing  *Shown
	Sort     SortMark
	Numeric  bool
}

// CellKind says what a cell holds. The zero value is not a kind.
type CellKind uint8

// The kinds of cell.
const (
	// CellUnspecified is the invalid zero value. It draws a dash.
	CellUnspecified CellKind = iota
	// CellText is plain text.
	CellText
	// CellObject is an object's icon and its name, linking to the object.
	CellObject
	// CellStatus is a state: its round mark and its word.
	CellStatus
	// CellTags is a list of labels, with a count of those not shown.
	CellTags
	// CellMono is an identifier, an address or a version.
	CellMono
	// CellUsage is a percentage with a thin usage bar.
	CellUsage
	// CellNumber is a figure, right aligned.
	CellNumber
	// CellTime is a relative time, with the time itself as its tooltip.
	CellTime
	// CellLink is a link.
	CellLink
)

// CellView is one cell. Kind decides which fields the cell reads; the
// constructors below fill exactly those. Text is drawn in every state by
// cellText, in the short form of a missing one.
type CellView struct {
	Text   Shown
	Href   string
	Title  string
	Tags   []TagView
	Usage  UsageBarView
	Icon   ObjectIconView
	Status Status
	More   int
	Kind   CellKind
}

// TextCell answers a cell of plain text.
func TextCell(text Shown) CellView {
	return CellView{Kind: CellText, Text: text}
}

// MonoCell answers a cell holding an identifier, an address or a version.
func MonoCell(text Shown) CellView {
	return CellView{Kind: CellMono, Text: text}
}

// NumberCell answers a cell holding a figure.
func NumberCell(text Shown) CellView {
	return CellView{Kind: CellNumber, Text: text}
}

// LinkCell answers a cell holding a link.
func LinkCell(label Shown, href string) CellView {
	return CellView{Kind: CellLink, Text: label, Href: href}
}

// TimeCell answers a cell holding a relative time ("3 minutes ago") with the
// time itself as its tooltip.
func TimeCell(relative Shown, exact string) CellView {
	return CellView{Kind: CellTime, Text: relative, Title: exact}
}

// ObjectCell answers a cell holding an object's icon and its name as a link.
func ObjectCell(icon ObjectIconView, name Shown, href string) CellView {
	return CellView{Kind: CellObject, Icon: icon, Text: name, Href: href}
}

// StatusCell answers a cell holding a state.
func StatusCell(status Status) CellView {
	return CellView{Kind: CellStatus, Status: status}
}

// tagsShownMax is the most labels a cell shows before it counts the rest:
// two keep the column narrow enough for every other column to fit.
const tagsShownMax = 2

// TagsCell answers a cell holding at most two of the labels and the count of
// the others, whose key=value pairs its Title lists for the "+n" mark.
func TagsCell(tags []TagView) CellView {
	shown := min(len(tags), tagsShownMax)
	hidden := textbuf.New()
	for index, tag := range tags[shown:] {
		if index > 0 {
			hidden.Str(", ")
		}
		hidden.Str(tag.Key).Byte('=').Str(tag.Value.Words())
	}

	return CellView{Kind: CellTags, Tags: tags[:shown], More: len(tags) - shown, Title: hidden.String()}
}

// UsageCell answers a cell holding a percentage with a thin usage bar. A
// percentage that is not given is drawn as a dash and no fill.
func UsageCell(name string, percent ShownNumber) CellView {
	return CellView{Kind: CellUsage, Usage: UsageBarView{Name: name, Percent: percent}}
}

// shownPlace is how one place of a page draws a Shown. The zero value draws a
// text in a span of no class, and a missing one in the short form.
type shownPlace struct {
	// class is the class of the span around a given text.
	class string
	// missing is the class of the mark of a missing text. Empty is the class
	// every place without a mark of its own shares, fleet-absent.
	missing string
	// told says that the element beside the text names the state for a screen
	// reader, as the track of a usage bar does, so the short form of a missing
	// text is the dash alone.
	told bool
	// bare draws a given text with no span around it, and an empty text as
	// nothing: for a link, a title or a count whose element names the place.
	bare bool
	// long has room for the words of a missing text. A place without it draws
	// a dash whose tooltip holds the words.
	long bool
}

// shownForm is the markup a Shown is drawn as. The zero value is not a form,
// and shownPlace.form, the one source of a form, never answers it.
type shownForm uint8

const (
	// shownFormText is the text itself.
	shownFormText shownForm = iota + 1
	// shownFormDash is a dash with the words as its tooltip.
	shownFormDash
	// shownFormSentence is a dash to the eye, with the words in the same
	// element for a screen reader and as the tooltip.
	shownFormSentence
	// shownFormWords is the words of the state.
	shownFormWords
	// shownFormNamed is the name of what is missing, then shownFormSentence.
	shownFormNamed
)

// form answers how the place draws v. A value known to be absent is a dash in
// every place, because there is nothing more to say of it.
func (place shownPlace) form(v Shown) shownForm {
	switch v.state {
	case factGiven:
		if place.bare {
			return shownFormText
		}
		if v.text != "" {
			return shownFormText
		}

		return shownFormDash
	case factNone:
		return shownFormDash
	case factNotReported:
		if place.long {
			return shownFormWords
		}

		return shownFormDash
	case factNotAvailable, factFailed:
		if place.long {
			return shownFormWords
		}
		if v.name != "" {
			return shownFormNamed
		}
		if place.told {
			return shownFormDash
		}

		return shownFormSentence
	default:
		panic("BUG: fleetui: a place was given a Shown in a state neither Own nor a fact sets")
	}
}

// missingClass answers the class of the mark the place draws for a missing
// text.
func (place shownPlace) missingClass() string {
	if place.missing == "" {
		return "fleet-absent"
	}

	return place.missing
}

// RowView is one row. ID is the value its checkbox posts and Name the name
// its controls are labeled with. EyeHref is the address that opens the row
// in the side panel. Opened marks the row whose details the side panel shows.
type RowView struct {
	ID      string
	Name    string
	EyeHref string
	Cells   []CellView
	Menu    *MenuView
	Opened  bool
}

// TableView is one table. Form is the id of the bulk form its checkboxes
// belong to; a table with no selection has none. Controls adds the fixed last
// column of the eye and the three-dot menu. Empty is the state shown under
// the headers when the table has no row. Missing is the state of the part the
// rows come from, drawn under the rows there are and in place of Empty, and nil
// when the part answered.
type TableView struct {
	Name       string
	Form       string
	ColumnsKey string
	Headers    []ColumnHeaderView
	Rows       []RowView
	Empty      *StateHeroView
	Missing    *Shown
	Controls   bool
}

// tableColumnKey answers the browser-preference key of cell column index when
// the table carries chosen-column metadata, and "" otherwise.
func tableColumnKey(v TableView, index int) string {
	if v.ColumnsKey == "" {
		return ""
	}
	if index < 0 {
		return ""
	}
	if index >= len(v.Headers) {
		return ""
	}

	return v.Headers[index].Column
}

// tableColumnLocked reports whether cell column index cannot be hidden.
func tableColumnLocked(v TableView, index int) bool {
	if v.ColumnsKey == "" {
		return false
	}
	if index < 0 {
		return false
	}
	if index >= len(v.Headers) {
		return false
	}

	return v.Headers[index].Locked
}

// tableColumns answers how many columns the table draws, for the cell that
// spans them all.
func tableColumns(v TableView) string {
	columns := len(v.Headers)
	if v.Form != "" {
		columns++
	}

	if v.Controls {
		columns++
	}

	return strconv.Itoa(columns)
}

// PagerView is the pagination row. Page holds the figures (Paginate). The
// four addresses open the first, previous, next and last page; the page
// handler renders each. Action and Hidden are the page's path and its other
// view parameters, for the page size form, which asks the path with size.
// Missing is the state of the part the rows come from, drawn in place of the
// whole row, and nil when the part answered.
type PagerView struct {
	Noun      string
	FirstHref string
	PrevHref  string
	NextHref  string
	LastHref  string
	Action    string
	Hidden    []HiddenFieldView
	Page      PageWindow
	Missing   *Shown
}

// PagerRange answers the range of rows a page shows: "1 - 24 of 49 objects".
// A table with no row answers "0 objects".
func PagerRange(page PageWindow, noun string) string {
	text := textbuf.New()
	if page.Total > 0 {
		text.Int(int64(page.First)).Str(" - ").Int(int64(page.Last)).Str(" of ")
	}

	return text.Int(int64(page.Total)).Byte(' ').Str(noun).String()
}

// PagerHasPrevious says whether a page before this one exists, so the first
// and previous controls lead somewhere.
func PagerHasPrevious(page PageWindow) bool {
	return page.Number > 1
}

// PagerHasNext says whether a page after this one exists, so the next and
// last controls lead somewhere.
func PagerHasNext(page PageWindow) bool {
	return page.Number < page.Pages
}

// pagerStepView is one of the four page controls.
type pagerStepView struct {
	Href    string
	Icon    string
	Name    string
	Enabled bool
}

// pagerSteps answers the first, previous, next and last controls of a page.
func pagerSteps(v PagerView) []pagerStepView {
	previous, next := PagerHasPrevious(v.Page), PagerHasNext(v.Page)

	return []pagerStepView{
		{Href: v.FirstHref, Icon: glyphFirst, Name: "First page", Enabled: previous},
		{Href: v.PrevHref, Icon: glyphPrev, Name: "Previous page", Enabled: previous},
		{Href: v.NextHref, Icon: glyphNext, Name: "Next page", Enabled: next},
		{Href: v.LastHref, Icon: glyphLast, Name: "Last page", Enabled: next},
	}
}

// SelectionText answers the words after the count of selected rows:
// "selected of 44 objects".
func SelectionText(total int, noun string) string {
	return textbuf.New().Str("selected of ").Int(int64(total)).Byte(' ').Str(noun).String()
}

// TableSummaryView carries optional count summary links and incomplete-store
// warnings rendered above the table query row (used by the Alarms tab).
type TableSummaryView struct {
	ShownText      string
	ShownHref      string
	HiddenText     string
	HiddenHref     string
	Degraded       bool
	DegradedNote   string
	DegradedReason string
}

// TableSectionView is one section of a tab's content. Create is its creating
// action, or CreateMenu when there are several. Query, Bulk and Pager are
// each absent from a table that does not filter, select or page.
type TableSectionView struct {
	Title      string
	Create     *ActionView
	CreateMenu *MenuView
	Summary    *TableSummaryView
	Query      *QueryRowView
	Bulk       *BulkView
	Pager      *PagerView
	Table      TableView
}

// Design: docs/architecture/web-components.md -- Workbench table component
// Related: workbench_sections.go -- Navigation model
//
// Spec: plan/spec-web-3-foundation.md (Table component, Phase 3).
//
// WorkbenchTableData is the reusable table component data model. It drives
// the workbench_table.html template, rendering sortable columns, flag
// indicators, row actions (links and HTMX buttons), and an empty state.

package web

// Flag color class constants used in WorkbenchTableRow.FlagClass.
const (
	flagClassGreen  = "green"
	flagClassRed    = "red"
	flagClassGrey   = "grey"
	flagClassYellow = "yellow"
)

// WorkbenchTableData holds the data for a workbench table component.
type WorkbenchTableData struct {
	Title          string
	AddURL         string
	AddLabel       string
	AddActions     []WorkbenchTableAddAction
	Columns        []WorkbenchTableColumn
	Rows           []WorkbenchTableRow
	EmptyMessage   string
	EmptyHint      string
	EmptyLinkURL   string
	EmptyLinkLabel string
}

// WorkbenchTableAddAction describes one table-level add action.
type WorkbenchTableAddAction struct {
	Label string
	URL   string
}

// WorkbenchTableColumn describes one column header in the table.
type WorkbenchTableColumn struct {
	Key      string
	Label    string
	Sortable bool
}

// WorkbenchTableRow describes one data row in the table.
type WorkbenchTableRow struct {
	Key       string
	URL       string
	Flags     string
	FlagClass string // "red", "grey", "green", or ""
	Cells     []string
	Actions   []WorkbenchRowAction
	Pending   bool
	Implied   bool   // Derived automatically by Ze; rendered read-only with a badge
	ImpliedBy string // Human-readable source or rule that implied this row
}

// WorkbenchRowAction describes a single action button or link on a row.
// A non-nil Tool makes the action a related-tool button: it posts the tool id
// and context path to /tools/related/run and the answer opens in the tool
// overlays, the way a Finder list row's tools do. URL and HxPost are then unused.
type WorkbenchRowAction struct {
	Label   string
	URL     string
	HxPost  string
	Tool    *RelatedToolButton
	Class   string // "danger" for destructive actions
	Confirm string
}

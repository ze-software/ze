// Design: docs/architecture/web-components.md -- HTMX fragment handlers
// Related: handler_config.go -- Config view data types
// Related: handler_config_form.go -- Form save handlers and form field resolution
// Related: handler_config_walk.go -- Schema and tree walking
// Related: render.go -- Template rendering

package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// FieldMeta carries YANG metadata for a single field, rendered as data-* attributes
// so the browser JS can construct type-appropriate inputs without server round-trips.
type FieldMeta struct {
	Leaf           string // YANG leaf name
	Path           string // Parent YANG path for POST target
	Type           string // bool, string, enum, uint16, uint32, int, ip, prefix, duration
	Value          string // Current configured value
	Default        string // YANG default
	ShortHelp      string // One-line summary from the ze:help extension
	Description    string // Long explanation from the YANG description statement
	Options        string // Comma-separated enum values
	Min            string // Numeric min
	Max            string // Numeric max
	Pattern        string // Validation regex
	DecoratorName  string // ze:decorate extension argument (decorator name)
	Decoration     string // Resolved display-time annotation (e.g., AS org name)
	ConfigTemplate bool   // ze:config-template leaf; renders as multi-line textarea
}

// GetType returns the field type string for template dispatch.
func (f FieldMeta) GetType() string { return f.Type }

// SidebarEntry is one item in a sidebar section.
type SidebarEntry struct {
	Key      string
	URL      string
	HxPath   string // YANG path for hx-get
	Selected bool
}

// SidebarSection represents one level in the left sidebar hierarchy.
// For containers it shows just the name. For lists it shows entries + add.
type SidebarSection struct {
	Name      string         // Node name (e.g., "peer")
	ShortHelp string         // One-line summary from the ze:help extension, for tooltip
	URL       string         // Click navigates to this level
	HxPath    string         // YANG path for hx-get
	IsList    bool           // True for list nodes (show entries)
	Entries   []SidebarEntry // List entries at this level
	AddURL    string         // Base URL for add form (lists only)
	Selected  string         // Currently selected entry key
}

// ColumnItem is a single row in a Finder column.
type ColumnItem struct {
	Name        string // Display name
	URL         string // Navigation URL
	HxPath      string // YANG path for hx-get
	Selected    bool   // Currently selected (highlighted)
	HasChildren bool   // Shows > indicator (has sub-containers/lists)
	IsList      bool   // This item is a list node (shows entry count)
	Count       int    // Number of list entries (when IsList)
	AddURL      string // Base URL for add-entry overlay (lists only)
}

// ListTableColumn describes one column in a list table view.
type ListTableColumn struct {
	Name string // Display name (leaf name or path like "remote/ip")
	Key  bool   // True for the list key column (clickable, navigates)
}

// ListTableCell is one editable cell in a list table row.
type ListTableCell struct {
	Value       string // Current value
	Leaf        string // Leaf name for the set command (e.g., "ip")
	Path        string // Full YANG path for hx-post (e.g., "bgp/peer/london/remote")
	Placeholder string // ze:help summary or type hint for empty cells
}

// ListTableRow is one entry row in a list table.
type ListTableRow struct {
	KeyValue          string              // The list key value (e.g., peer name)
	Cells             []ListTableCell     // Editable cells (same order as non-key columns)
	URL               string              // Navigation URL for this entry
	HxPath            string              // YANG path for hx-get
	RowTools          []RelatedToolButton // ze:related row-placement tools (workbench only)
	HasPendingChanges bool                // Editor session has uncommitted changes touching this row
	Implied           bool                // Derived automatically by Ze; rendered read-only with a badge
	ImpliedBy         string              // Human-readable source or rule that implied this row
}

// ListTableView holds data for rendering a multi-key list as a table.
type ListTableView struct {
	Name       string              // List name (e.g., "peer")
	Columns    []ListTableColumn   // Column definitions
	Rows       []ListTableRow      // Entry rows
	AddURL     string              // Base URL for adding entries (/config/add/bgp/peer/)
	FormURL    string              // URL for the HTMX add-form overlay (/config/add-form/bgp/peer/)
	SetURL     string              // Base URL for config/set (inline edits)
	TableTools []RelatedToolButton // ze:related table-placement tools (workbench only)
}

// RelatedToolButton is the per-row or per-table render data for one
// ze:related descriptor. The browser POSTs ToolID + ContextPath to
// /tools/related/run; no command text crosses the wire.
type RelatedToolButton struct {
	ToolID      string
	Label       string
	ContextPath string // Slash-joined YANG path of the row or container
	Class       string // inspect / diagnose / refresh / danger -- styling only
	Confirm     string // Non-empty for tools that require explicit confirmation
}

// FinderColumn is one column in the Finder-style navigation.
type FinderColumn struct {
	NamedItems   []ColumnItem // Named containers (lists with keys) - shown first
	UnnamedItems []ColumnItem // Unnamed containers (no list key) - shown after separator
}

// ContextEntry is one named node in the context heading (e.g., ListName="peer", Key="thomas").
type ContextEntry struct {
	ListName string
	Key      string
}

// FragmentData holds all data needed to render any fragment.
type FragmentData struct {
	// Path segments for the current view.
	Path []string
	// CurrentPath is the joined path for URLs.
	CurrentPath string
	// Children are navigation tiles (containers, lists).
	Children []ChildEntry
	// Fields are leaf nodes with YANG metadata.
	Fields []FieldMeta
	// Values are the schema's collection and freeform editors.
	Values []GraphicalValues
	// Actions exposes shared editor operations for the current schema item.
	Actions *GraphicalActions
	// InlineList is the keyed navigation and creation form of an inline list.
	InlineList *GraphicalInlineList
	// Sidebar is the hierarchical navigation tree for the left panel (legacy).
	Sidebar []SidebarSection
	// Columns is the Finder-style column navigation (up to 3 visible).
	Columns []FinderColumn
	// ParentURL is the URL of the parent node (empty at root).
	ParentURL string
	// ParentHxPath is the YANG path for the parent (for hx-get).
	ParentHxPath string
	// Breadcrumbs for the breadcrumb fragment.
	Breadcrumbs []BreadcrumbSegment
	// HasSession is true when an authenticated session exists (for breadcrumb template).
	HasSession bool
	// Username is the authenticated user's name (for display in breadcrumb).
	Username string
	// Insecure is true when --insecure-web mode is active.
	Insecure bool
	// Services lists portal-embeddable services for the breadcrumb menu.
	Services []PortalService
	// Monitor is true when the view is auto-refreshing (/monitor/ URL).
	Monitor bool
	// ContextHeading shows the current named node context (e.g., "Peer thomas").
	// Only populated when inside a list entry. Each entry is "ListName KeyValue".
	ContextHeading []ContextEntry
	// ListTable holds data for rendering a list with unique constraints as a table.
	// Populated when the current path ends at a list node with unique fields.
	ListTable *ListTableView
	// CommandForm holds admin command form data when viewing a leaf command.
	CommandForm *CommandFormData
	// CommandResult holds admin command execution result.
	CommandResult *CommandResultData
	// CLIPrompt is the formatted CLI prompt for this path (e.g., "ze[bgp peer thomas]# ").
	CLIPrompt string
	// CLIContextPath is the slash-separated path for tracking CLI context in JS.
	CLIContextPath string
	// CLIPathSegments holds pre-computed path segments for the CLI path bar template.
	CLIPathSegments []PathBarSegment
	// ActiveUI controls which shell toggle links appear in shared chrome.
	ActiveUI string
	// ReadOnly is true when the authenticated user may NOT edit configuration.
	// The list-table and detail fragments hide edit controls (inline set,
	// rename, delete, add) when set. Default false preserves existing behavior.
	ReadOnly bool
}

// HandleFragment returns an HTTP handler that serves HTMX fragments.
// A full page request renders the layout with all fragments embedded.
// An HTMX request (HX-Request header) returns only the requested fragment
// with out-of-band swaps for sidebar and breadcrumb.
func HandleFragment(renderer *Renderer, schema *config.Schema, tree *config.Tree, mgr *EditorManager, insecure bool, authorizer aaa.Authorizer, suppliedTrees ...AdminCommandTree) http.HandlerFunc {
	var suppliedTree AdminCommandTree
	if len(suppliedTrees) > 0 {
		suppliedTree = suppliedTrees[0]
	}
	return func(w http.ResponseWriter, r *http.Request) {
		path, err := extractPath(r)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		// Open the authenticated user's current view, including on a first
		// request or after discard ended the previous cached editor.
		viewTree := tree
		username := GetUsernameFromRequest(r)
		if mgr != nil && username != "" {
			userTree, err := mgr.viewTree(username)
			if err != nil {
				if cli.IsCorruptChangeFile(err) {
					writeConfigRecoveryError(w, r, renderer, mgr)
					return
				}
				http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
				return
			}
			viewTree = userTree
		}
		// Redirect to root if path is invalid or refers to a non-existent entry.
		if len(path) > 0 {
			schemaNode, walkErr := walkSchema(schema, path)
			if walkErr != nil || schemaNode == nil {
				var tb textbuf.Buffer
				escaped := url.QueryEscape(tb.Str("invalid path: ").Join(path, "/").String())
				target := tb.Reset().Str("/show/?error=").Str(escaped).String()
				http.Redirect(w, r, mountedAddress(r, target), http.StatusFound)
				return
			}
			if isListEntryPath(schema, path) && walkTree(viewTree, schema, path) == nil {
				entryKey := path[len(path)-1]
				var tb2 textbuf.Buffer
				escaped2 := url.QueryEscape(tb2.Str("entry ").Str(strconv.Quote(entryKey)).Str(" does not exist").String())
				target := tb2.Reset().Str("/show/?error=").Str(escaped2).String()
				http.Redirect(w, r, mountedAddress(r, target), http.StatusFound)
				return
			}
		}

		data := buildFragmentData(schema, viewTree, path)
		data.ReadOnly = !canEdit(r, authorizer)
		if mgr != nil {
			data.Actions = mgr.graphicalActions(schema, viewTree, path, username)
			data.Actions.Supplied = buildGraphicalSuppliedPanel(suppliedTree)
		}
		renderer.ResolveDecorations(data.Fields)
		data.HasSession = RequestHasSession(r)
		data.Username = username
		data.Insecure = insecure
		data.Services = PortalServices()
		data.Monitor = strings.HasPrefix(r.URL.Path, "/monitor/")
		if workbenchAsked(r) {
			data.ActiveUI = uiModeTokenWorkbench
		}

		// HTMX partial request: render OOB response via template.
		if r.Header.Get("HX-Request") == htmxRequestTrue {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			html := renderer.renderComponent("oob_response", oobResponse(data))
			if _, writeErr := w.Write([]byte(html)); writeErr != nil {
				return // client disconnected
			}
			return
		}

		// Full page: render all fragments via templates.
		content := renderer.renderComponent("full_content", fullContent(data))
		pathBar := renderer.renderComponent("path_bar_inner", pathBarInner(data))

		var tb textbuf.Buffer
		layoutData := LayoutData{
			Title:          tb.Str("Ze: /").Str(data.CurrentPath).String(),
			Content:        content,
			HasSession:     data.HasSession,
			CLIPrompt:      data.CLIPrompt,
			CLIContextPath: data.CLIContextPath,
			CLIPathBar:     pathBar,
			Breadcrumbs:    data.Breadcrumbs,
			Username:       data.Username,
			Insecure:       insecure,
			ActiveUI:       uiModeTokenFinder,
			ReadOnly:       data.ReadOnly,
		}

		if err := renderer.RenderLayout(w, layoutData); err != nil {
			http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
		}
	}
}

// extractPath parses the YANG path from the URL, handling /show/X, /monitor/X,
// /config/edit/X, /fragment/detail/X and ?path=X.
func extractPath(r *http.Request) ([]string, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	if query.Has("path") {
		return decodeConfigPath(query.Get("path"))
	}
	raw, err := escapedRequestPath(r)
	if err != nil {
		return nil, err
	}
	for _, prefix := range []string{showPathPrefix, "/monitor/", "/fragment/detail/", configEditPath} {
		if suffix, ok := strings.CutPrefix(raw, prefix); ok {
			return decodeConfigPath(suffix)
		}
		if raw == strings.TrimSuffix(prefix, "/") {
			return nil, nil
		}
	}
	return decodeConfigPath(raw)
}

// buildFragmentData walks the schema/tree and assembles data for all fragments.
func buildFragmentData(schema *config.Schema, tree *config.Tree, path []string) *FragmentData {
	currentPath := encodeConfigPath(path)
	// CLI can't be "at" a list node (e.g., /bgp/peer/) -- only before it
	// or inside an entry. Adjust CLI fields to match.
	cliPath := adjustListContext(schema, path)
	cliContextPath := encodeConfigPath(cliPath)
	data := &FragmentData{
		Path:            path,
		CurrentPath:     currentPath,
		Breadcrumbs:     buildBreadcrumbs(path),
		CLIPrompt:       formatCLIPrompt(cliPath),
		CLIContextPath:  cliContextPath,
		CLIPathSegments: buildPathBarSegments(cliPath),
		ActiveUI:        uiModeTokenFinder,
	}

	// Build sidebar for all levels including root.
	data.Sidebar = buildSidebarHierarchy(schema, tree, path)
	// Build Finder-style column navigation.
	data.Columns = buildFinderColumns(schema, tree, path)
	// Build context heading from named nodes (list entries) in the path.
	data.ContextHeading = buildContextHeading(schema, path)

	// Parent URL for back navigation in sidebar.
	if len(path) > 0 {
		parentPath := path[:len(path)-1]
		data.ParentHxPath = encodeConfigPath(parentPath)
		if len(parentPath) == 0 {
			data.ParentURL = showPathPrefix
		} else {
			var tb textbuf.Buffer
			data.ParentURL = tb.Str(showPathPrefix).Str(encodeConfigPath(parentPath)).Byte('/').String()
		}
	}

	// Root: no detail fields, just sidebar navigation.
	if len(path) == 0 {
		return data
	}

	schemaNode, err := walkSchema(schema, path)
	if err != nil || schemaNode == nil {
		return data
	}

	var tbPrefix textbuf.Buffer
	prefix := tbPrefix.Str(showPathPrefix).Str(encodeConfigPath(path)).String()

	switch n := schemaNode.(type) {
	case *config.ContainerNode:
		subtree := walkTree(tree, schema, path)
		populateFragmentFieldsWithSchema(data, schema, n, subtree, prefix)

	case *config.ListNode:
		// Distinguish list view (bgp/peer) from entry view (bgp/peer/thomas).
		// If the last path segment is NOT a schema child of the list, it's an entry key.
		atEntry := isListEntryPath(schema, path)

		if atEntry {
			// Entry view: show the entry's fields (same as container).
			subtree := walkTree(tree, schema, path)
			if subtree != nil {
				populateFragmentFieldsWithSchema(data, schema, n, subtree, prefix)
			}
		} else {
			// List view: render table for lists with unique constraints.
			uniqueFields := collectUniqueFields(n)
			if len(uniqueFields) > 0 {
				keys := collectListKeys(tree, schema, path)
				var tb textbuf.Buffer
				baseURL := tb.Str(showPathPrefix).Str(encodeConfigPath(path)).Byte('/').String()
				data.ListTable = buildListTable(tree, schema, path, n, keys, uniqueFields, baseURL)
			}
		}

	case *config.FlexNode:
		subtree := walkTree(tree, schema, path)
		populateFragmentFieldsWithSchema(data, schema, n, subtree, prefix)

	case *config.LeafNode:
		parentPath := encodeConfigPath(path[:len(path)-1])
		parent := walkTree(tree, schema, path[:len(path)-1])
		var value string
		var configured bool
		if parent != nil {
			value, configured = parent.Get(path[len(path)-1])
		}
		data.Fields = []FieldMeta{buildFieldMetaWithSchema(schema, path[len(path)-1], n, value, configured, parentPath)}

	case *config.InlineListNode:
		populateInlineList(data, schema, tree, n)
	case *config.FreeformNode, *config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
		parent := walkTree(tree, schema, path[:len(path)-1])
		data.Values = []GraphicalValues{buildGraphicalValues(path[:len(path)-1], path[len(path)-1], n, parent)}
	}

	return data
}

// populateFragmentFields fills Children and Fields from a container-like node.
func populateFragmentFields(data *FragmentData, provider childLister, subtree *config.Tree, prefix string) {
	populateFragmentFieldsWithSchema(data, nil, provider, subtree, prefix)
}

// populateFragmentFieldsWithSchema fills Children and Fields from a container-like
// node while passing schema to template masking.
func populateFragmentFieldsWithSchema(data *FragmentData, schema *config.Schema, provider childLister, subtree *config.Tree, prefix string) {
	for _, name := range provider.Children() {
		child := provider.Get(name)

		if leaf, ok := child.(*config.LeafNode); ok {
			var value string
			var configured bool
			if subtree != nil {
				value, configured = subtree.Get(name)
			}
			data.Fields = append(data.Fields, buildFieldMetaWithSchema(schema, name, leaf, value, configured, data.CurrentPath))
			continue
		}
		switch child.(type) {
		case *config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			data.Values = append(data.Values, buildGraphicalValues(data.Path, name, child, subtree))
			continue
		}

		var tb textbuf.Buffer
		childURL := tb.Str(prefix).Byte('/').Str(name).Byte('/').String()
		data.Children = append(data.Children, ChildEntry{
			Name:   name,
			Kind:   nodeKindString(child.Kind()),
			URL:    childURL,
			HxPath: strings.TrimPrefix(strings.TrimSuffix(childURL, "/"), showPathPrefix),
		})
	}
}

// buildFieldMeta creates a FieldMeta from a LeafNode with full YANG metadata.
func buildFieldMeta(name string, leaf *config.LeafNode, value string, configured bool, parentPath string) FieldMeta {
	return buildFieldMetaWithSchema(nil, name, leaf, value, configured, parentPath)
}

// buildFieldMetaWithSchema creates a FieldMeta from a LeafNode, using schema
// to mask secrets inside ze:config-template leaves.
func buildFieldMetaWithSchema(schema *config.Schema, name string, leaf *config.LeafNode, value string, _ bool, parentPath string) FieldMeta {
	meta := FieldMeta{
		Leaf: name,
		Path: parentPath,
		// Never prefill the input with a stored secret (secret.go). A
		// resubmitted placeholder is filtered on the write path.
		Value:          maskLeafValue(schema, leaf, value),
		Default:        leaf.Default,
		ShortHelp:      leaf.ShortHelp,
		Description:    leaf.Description,
		DecoratorName:  leaf.Decorate,
		ConfigTemplate: leaf.ConfigTemplate,
	}

	meta.Type = valueTypeToFieldType(leaf.Type)

	// Booleans without an explicit YANG default are implicitly false.
	// Show the "default-no" color hint so the toggle isn't colorless.
	if leaf.Type == config.TypeBool && meta.Default == "" {
		meta.Default = "false"
	}

	// Only numeric bounds and selected patterns add browser validation metadata.
	//exhaustive:ignore
	switch leaf.Type {
	case config.TypeUint16:
		meta.Min = "0"
		meta.Max = "65535"
	case config.TypeUint32:
		meta.Min = "0"
		meta.Max = "4294967295"
	case config.TypeIPv4:
		meta.Pattern = `^(\d{1,3}\.){3}\d{1,3}$`
	case config.TypePrefix:
		meta.Pattern = `^[0-9a-fA-F.:]+/\d{1,3}$`
	case config.TypeString, config.TypeBool, config.TypeInt,
		config.TypeIPv6, config.TypeIP, config.TypeDuration, config.TypeEmpty,
		config.TypeASN, config.TypeDecimal64, config.TypeUint64:
		// No extra metadata needed. ASN carries no Min/Max for asdot, and
		// uint64 exceeds browser IEEE-754 number-input integer precision.
	}

	if len(leaf.Enums) > 0 {
		meta.Type = "enum"
		meta.Options = textbuf.Join(leaf.Enums, ",")
	}

	return meta
}

// fieldTypeString is the field type a string leaf renders as, and the answer
// valueTypeToFieldType gives for a value type it does not map. Two paths return
// it, so it carries a name.
const fieldTypeString = "string"

// valueTypeToFieldType maps config.ValueType to the field type string for data-type.
func valueTypeToFieldType(vt config.ValueType) string {
	switch vt {
	case config.TypeBool:
		return "bool"
	case config.TypeUint16:
		return "uint16"
	case config.TypeUint32:
		return "uint32"
	case config.TypeUint64:
		return "uint64"
	case config.TypeInt:
		return "int"
	case config.TypeIPv4, config.TypeIPv6, config.TypeIP:
		return "ip"
	case config.TypePrefix:
		return "prefix"
	case config.TypeDuration:
		return "duration"
	case config.TypeASN:
		return "asn"
	case config.TypeString, config.TypeEmpty, config.TypeDecimal64:
		return fieldTypeString
	default:
		// Schema registrations are open; unknown leaf types retain the text editor.
		return fieldTypeString
	}
}

// nodeDescription extracts the ze:help summary from a schema node, if available.
func nodeDescription(n config.Node) string {
	switch v := n.(type) {
	case *config.ContainerNode:
		return v.ShortHelp
	case *config.ListNode:
		return v.ShortHelp
	case *config.LeafNode:
		return v.ShortHelp
	}
	return ""
}

// buildSidebarHierarchy creates sidebar sections for the current node's children.
// Lists show their entries for selection. Containers show as clickable headings.
func buildSidebarHierarchy(schema *config.Schema, tree *config.Tree, path []string) []SidebarSection {
	var sections []SidebarSection

	// Determine what node we're looking at and its children.
	var provider childLister

	if len(path) == 0 {
		provider = schema
	} else {
		node, err := walkSchema(schema, path)
		if err != nil || node == nil {
			return nil
		}
		if cl, ok := node.(childLister); ok {
			provider = cl
		}
	}

	if provider == nil {
		return nil
	}

	// For each child, create a sidebar section.
	for _, name := range provider.Children() {
		child := provider.Get(name)
		childPath := append(append([]string{}, path...), name)
		var tb textbuf.Buffer
		hxPath := encodeConfigPath(childPath)
		url := tb.Reset().Str(showPathPrefix).Str(hxPath).Byte('/').String()
		section := SidebarSection{
			Name:      name,
			ShortHelp: nodeDescription(child),
			URL:       url,
			HxPath:    hxPath,
		}

		if listNode, ok := child.(*config.ListNode); ok {
			section.IsList = true
			section.AddURL = url

			keys := collectListKeys(tree, schema, childPath)
			for _, k := range keys {
				entryPath := encodeConfigPath(append(append([]string{}, childPath...), config.ListKeyTokens(listNode, k)...))
				section.Entries = append(section.Entries, SidebarEntry{
					Key:    k,
					URL:    showPathPrefix + entryPath + "/",
					HxPath: entryPath,
				})
			}
		}

		// Only include containers and lists in the sidebar (not leaves).
		if child.Kind() != config.NodeLeaf {
			sections = append(sections, section)
		}
	}

	return sections
}

// hasNonLeafChildren returns true if the node has at least one child that
// is a container, list, or other navigable node (not a leaf).
func hasNonLeafChildren(node config.Node) bool {
	cl, ok := node.(childLister)
	if !ok {
		return false
	}
	for _, name := range cl.Children() {
		child := cl.Get(name)
		if child != nil && child.Kind() != config.NodeLeaf {
			return true
		}
	}
	return false
}

// buildFinderColumns builds the Finder-style column navigation.
// For a path like ["bgp", "peer", "thomas"], it produces columns:
//
//	col 0: root children (env, system, plugin, bgp*, telemetry)
//	col 1: bgp children (community, filter, group, local, peer*)
//	col 2: peer entries (thomas*, alice, [+ new])
//
// Only the last 3 columns are kept visible.
func buildFinderColumns(schema *config.Schema, tree *config.Tree, path []string) []FinderColumn {
	var columns []FinderColumn

	// Build a column for each level from root to current.
	// A list entry's address can span several segments (a multi-leaf key:
	// `fe80::b/interface/zbl1`). The list's column selects the whole address,
	// and no column is built for a prefix ending inside it.
	for depth := 0; depth <= len(path); {
		prefix := path[:depth]
		var selected []string
		step := 1
		if depth < len(path) {
			selected = path[depth : depth+1]
			if listNode, ok := findListNode(schema, prefix); ok && !isListEntryPath(schema, prefix) {
				if span := config.ListAddressLen(listNode, path[depth:]); span > 0 {
					selected = path[depth : depth+span]
					step = span
				}
			}
		}

		col := buildColumnAt(schema, tree, prefix, selected)
		if col != nil {
			columns = append(columns, *col)
		}
		depth += step
	}

	// Keep at most 3 columns visible.
	if len(columns) > 3 {
		columns = columns[len(columns)-3:]
	}

	return columns
}

// buildColumnAt builds one Finder column showing children of the node at
// prefix. selected is the path segment the column selects: one child name, or
// a list entry's whole address.
func buildColumnAt(schema *config.Schema, tree *config.Tree, prefix, selected []string) *FinderColumn {
	selectedName := ""
	if len(selected) == 1 {
		selectedName = selected[0]
	}
	var provider childLister

	if len(prefix) == 0 {
		provider = schema
	} else {
		node, err := walkSchema(schema, prefix)
		if err != nil || node == nil {
			return nil
		}
		// If this is a list node at the list level (not an entry), handle specially.
		if listNode, ok := node.(*config.ListNode); ok {
			if !isListEntryPath(schema, prefix) {
				// List view: lists with unique constraints show table in detail panel.
				if len(collectUniqueFields(listNode)) > 0 {
					return nil
				}
				return buildListColumn(tree, schema, prefix, listNode, selected)
			}
			// Entry view: fall through to show schema children.
		}
		cl, ok := node.(childLister)
		if !ok {
			return nil
		}
		provider = cl
	}

	col := &FinderColumn{}
	for _, name := range provider.Children() {
		child := provider.Get(name)
		if child == nil || child.Kind() == config.NodeLeaf {
			continue
		}

		childPath := append(append([]string{}, prefix...), name)
		var tb textbuf.Buffer
		hxPath := encodeConfigPath(childPath)
		url := tb.Reset().Str(showPathPrefix).Str(hxPath).Byte('/').String()

		item := ColumnItem{
			Name:     name,
			URL:      url,
			HxPath:   hxPath,
			Selected: name == selectedName,
		}

		// Named lists (with KeyName) go in NamedItems, everything else in UnnamedItems.
		if listNode, ok := child.(*config.ListNode); ok {
			item.IsList = true
			item.HasChildren = true
			item.AddURL = url
			item.Count = len(collectListKeys(tree, schema, childPath))
			if listNode.KeyName == "" {
				col.UnnamedItems = append(col.UnnamedItems, item)
			} else {
				col.NamedItems = append(col.NamedItems, item)
			}
		} else {
			item.HasChildren = hasNonLeafChildren(child)
			col.UnnamedItems = append(col.UnnamedItems, item)
		}
	}

	return col
}

// buildListColumn builds a column showing list entries (e.g., peer names).
// Lists with unique constraints render their table in the detail panel (not here).
func buildListColumn(tree *config.Tree, schema *config.Schema, prefix []string, listNode *config.ListNode, selected []string) *FinderColumn {
	col := &FinderColumn{}
	keys := collectListKeys(tree, schema, prefix)
	var tb textbuf.Buffer
	url := tb.Str(showPathPrefix).Str(encodeConfigPath(prefix)).Byte('/').String()

	// Show entries in the column.
	keyless := listNode.KeyName == ""
	for _, k := range keys {
		// The entry is addressed by its address segments, one per token.
		address := config.ListKeyTokens(listNode, k)
		entryPath := encodeConfigPath(append(append([]string{}, prefix...), address...))
		displayName := k
		hasName := false
		if keyless {
			// For keyless lists, show a summary from the entry content
			// instead of the meaningless numeric key.
			entryTree := walkTree(tree, schema, append(append([]string{}, prefix...), address...))
			if summary := keylessEntrySummary(entryTree, listNode); summary == "" {
				displayName = tb.Reset().Byte('#').Str(k).String()
			} else {
				displayName = summary
				hasName = true
			}
		}
		item := ColumnItem{
			Name:        displayName,
			URL:         tb.Reset().Str(url).Str(encodeConfigPath(address)).Byte('/').String(),
			HxPath:      entryPath,
			Selected:    slices.Equal(address, selected),
			HasChildren: true,
		}
		// Named keyless entries before numbered ones.
		if keyless && !hasName {
			col.UnnamedItems = append(col.UnnamedItems, item)
		} else {
			col.NamedItems = append(col.NamedItems, item)
		}
	}

	// Add "+ new" entry at the top.
	col.NamedItems = append([]ColumnItem{{
		Name:   "+ new",
		IsList: true,
		AddURL: url,
	}}, col.NamedItems...)

	return col
}

// collectUniqueFields returns all distinct leaf paths from a list's unique constraints.
func collectUniqueFields(listNode *config.ListNode) []string {
	seen := make(map[string]bool)
	var fields []string
	for _, constraint := range listNode.Unique {
		for _, field := range constraint {
			if !seen[field] {
				seen[field] = true
				fields = append(fields, field)
			}
		}
	}
	return fields
}

// collectRequiredFields returns all distinct leaf paths from a list's ze:required extensions.
func collectRequiredFields(listNode *config.ListNode) []string {
	fields := make([]string, 0, len(listNode.Required))
	for _, path := range listNode.Required {
		fields = append(fields, textbuf.Join(path, "/"))
	}
	return fields
}

// collectSuggestFields returns all distinct leaf paths from a list's ze:suggest extensions.
func collectSuggestFields(listNode *config.ListNode) []string {
	fields := make([]string, 0, len(listNode.Suggest))
	for _, path := range listNode.Suggest {
		fields = append(fields, textbuf.Join(path, "/"))
	}
	return fields
}

// buildListTable builds a ListTableView for a list with unique constraints.
func buildListTable(tree *config.Tree, schema *config.Schema, prefix []string, listNode *config.ListNode, keys, uniqueFields []string, baseURL string) *ListTableView {
	listName := prefix[len(prefix)-1]
	var tb textbuf.Buffer
	joinedPrefix := encodeConfigPath(prefix)
	table := &ListTableView{
		Name:    listName,
		AddURL:  tb.Reset().Str("/config/add/").Str(joinedPrefix).Byte('/').String(),
		FormURL: tb.Reset().Str("/config/add-form/").Str(joinedPrefix).Byte('/').String(),
		SetURL:  tb.Reset().Str("/config/set/").Str(joinedPrefix).Byte('/').String(),
	}

	// Key column first, then unique field columns. The key column holds the
	// stored key and is headed by the first key leaf (a multi-leaf key's
	// KeyName names every leaf: "peer vrf interface").
	table.Columns = append(table.Columns, ListTableColumn{Name: listNode.FirstKeyLeafName(), Key: true})
	for _, f := range uniqueFields {
		table.Columns = append(table.Columns, ListTableColumn{Name: f})
	}

	// Build rows from configured entries.
	for _, key := range keys {
		// Each row links to its entry's own address segments.
		address := config.ListKeyTokens(listNode, key)
		row := ListTableRow{
			KeyValue: key,
			URL:      tb.Reset().Str(baseURL).Str(encodeConfigPath(address)).Byte('/').String(),
			HxPath:   encodeConfigPath(append(append([]string{}, prefix...), address...)),
		}

		// Resolve each unique field's value from the entry's subtree.
		entryPath := append(append([]string{}, prefix...), address...)
		entryTree := walkTree(tree, schema, entryPath)
		for _, field := range uniqueFields {
			// Split "remote/ip" into parent path "remote" and leaf "ip".
			leaf, parentSuffix := splitFieldPath(field)
			tb.Reset().Str(encodeConfigPath(entryPath))
			if parentSuffix != "" {
				tb.Byte('/').Str(parentSuffix)
			}
			cellPath := tb.String()
			row.Cells = append(row.Cells, ListTableCell{
				// A unique column can name a secret leaf. The cell is an
				// editable input, so it carries the value (secret.go).
				Value:       maskLeafValue(schema, resolveListLeaf(listNode, field), resolveNestedValue(entryTree, field)),
				Leaf:        leaf,
				Path:        cellPath,
				Placeholder: resolveLeafDescription(listNode, field),
			})
		}

		table.Rows = append(table.Rows, row)
	}

	return table
}

// splitFieldPath splits a slash-separated field path into the leaf name and the parent path suffix.
// "remote/ip" returns ("ip", "remote"). "ip" returns ("ip", "").
func splitFieldPath(field string) (leaf, parentSuffix string) {
	parent, name, found := strings.CutLast(field, "/")
	if !found {
		return field, ""
	}
	return name, parent
}

// resolveListField walks the YANG list schema to the node one field path names.
// field is a slash-separated path like "remote/ip". It answers nil when the
// path names nothing.
//
// A list's unique, required and suggest fields are all spelled this way.
// Three callers need a different property of the same node. They read its
// description, its value type, and whether it holds a secret.
func resolveListField(listNode *config.ListNode, field string) config.Node {
	parts := strings.Split(field, "/")

	var current schemaGetter = listNode

	for i, part := range parts {
		child := current.Get(part)
		if child == nil {
			return nil
		}
		if i == len(parts)-1 {
			return child
		}

		next, ok := child.(schemaGetter)
		if !ok {
			return nil
		}
		current = next
	}

	return nil
}

// resolveListLeaf answers the LeafNode one field path names, or nil when the
// path names a node that is not a leaf.
func resolveListLeaf(listNode *config.ListNode, field string) *config.LeafNode {
	leaf, _ := resolveListField(listNode, field).(*config.LeafNode)

	return leaf
}

// resolveLeafDescription answers the description of a unique field leaf.
func resolveLeafDescription(listNode *config.ListNode, field string) string {
	return nodeDescription(resolveListField(listNode, field))
}

// resolveLeafType answers the ValueType of a unique field leaf.
func resolveLeafType(listNode *config.ListNode, field string) config.ValueType {
	if leaf := resolveListLeaf(listNode, field); leaf != nil {
		return leaf.Type
	}

	return config.TypeString
}

// buildContextHeading extracts named nodes (list entries) from the path.
// For path ["bgp", "peer", "thomas", "family", "ipv4/unicast"],
// returns [{"peer", "thomas"}, {"family", "ipv4/unicast"}].
func buildContextHeading(schema *config.Schema, path []string) []ContextEntry {
	var entries []ContextEntry
	var current schemaGetter = schema
	for i := 0; i < len(path); {
		node := current.Get(path[i])
		if node == nil {
			break
		}
		if listNode, ok := node.(*config.ListNode); ok {
			// One entry per list address, however many segments it spans:
			// `fe80::b/interface/zbl1` is the key "fe80::b interface zbl1".
			if span := config.ListAddressLen(listNode, path[i+1:]); span > 0 {
				entries = append(entries, ContextEntry{ListName: path[i], Key: textbuf.Join(path[i+1:i+1+span], " ")})
				current = listNode
				i += 1 + span
				continue
			}
			current = listNode
			i++
			continue
		}
		if sg, ok := node.(schemaGetter); ok {
			current = sg
		}
		i++
	}
	return entries
}

// keylessEntrySummary builds a human-readable label for a keyless list entry
// by inspecting its content. Prefers the ze:display-key leaf, then looks for
// child list keys (e.g., nlri families in an update block), then falls back
// to the first non-empty leaf value.
func keylessEntrySummary(tree *config.Tree, schema *config.ListNode) string {
	if tree == nil {
		return ""
	}
	// Prefer ze:display-key leaf if set.
	if dk := schema.DisplayKey; dk != "" {
		if v, ok := tree.Get(dk); ok && v != "" {
			return v
		}
	}
	// Look for list children and collect their keys as the summary.
	for _, name := range schema.Children() {
		child := schema.Get(name)
		if _, ok := child.(*config.ListNode); ok {
			entries := tree.GetListOrdered(name)
			if len(entries) > 0 {
				var keys []string
				for _, e := range entries {
					keys = append(keys, e.Key)
				}
				return textbuf.Join(keys, ", ")
			}
		}
	}
	// Fallback: first non-empty leaf value (skip display-key, already checked).
	for _, name := range schema.Children() {
		if name == schema.DisplayKey {
			continue
		}
		if _, ok := schema.Get(name).(*config.LeafNode); ok {
			if v, ok := tree.Get(name); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

// resolveNestedValue resolves a slash-separated path (e.g., "remote/ip") to a leaf value in a tree.
func resolveNestedValue(tree *config.Tree, path string) string {
	if tree == nil {
		return ""
	}
	parts := strings.Split(path, "/")
	current := tree
	for i, part := range parts {
		if i == len(parts)-1 {
			val, _ := current.Get(part)
			return val
		}
		current = current.GetContainer(part)
		if current == nil {
			return ""
		}
	}
	return ""
}

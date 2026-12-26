// Design: docs/architecture/config/yang-config-design.md -- unified analysis tree
// Related: prefix.go -- prefix collision analysis on sibling groups
// Related: format.go -- output formatting for trees and collisions
// Related: doc.go -- command documentation from RPCs

package cli

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // trigger init() registration for all schemas
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	// Blank imports trigger init() registration for RPC handlers.
	// These packages call pluginserver.RegisterRPCs in init() but are not
	// included in plugin/all due to import cycles (see plugin_imports.go rpcDirs).
	// The BFD one lives in tree_bfd.go behind //go:build ze_bfd. The BGP
	// command packages need no import here: plugin/all already carries them
	// (all_ze_bgp.go, behind the same ze_bgp tag).
	_ "github.com/ze-software/ze/internal/component/cli"
	_ "github.com/ze-software/ze/internal/component/cmd/delete"
	_ "github.com/ze-software/ze/internal/component/cmd/metrics"
	_ "github.com/ze-software/ze/internal/component/cmd/show"
	_ "github.com/ze-software/ze/internal/component/cmd/subscribe"
)

// AnalysisNode is a node in the unified analysis tree.
//
// ShortHelp is the one-line summary the node's ze:help declares, and
// Description the long explanation its description statement declares. They
// are two declarations: neither is derived from the other, and a node that
// declares one holds the other empty.
type AnalysisNode struct {
	Name        string
	Source      string // SourceConfig, SourceCommand, or SourceBoth
	Type        string // YANG type name (config nodes) or empty
	ShortHelp   string
	Description string
	NodeKind    string      // "container", "list", "leaf", "leaf-list", SourceCommand, "branch"
	Mandatory   bool        // YANG mandatory constraint
	Default     string      // YANG default value (first element if multiple)
	Range       string      // YANG range constraint (e.g., "0..65535")
	Values      []EnumValue // the values of an enumeration leaf, in name order; nil otherwise
	Children    map[string]*AnalysisNode
}

// EnumValue is one value of an enumeration leaf with the summary it declares.
// A value that declares no ze:help carries an empty ShortHelp.
type EnumValue struct {
	Name      string
	ShortHelp string
}

// buildUnifiedTree loads YANG schemas and RPC registrations, then merges
// config entries and command entries into a single analysis tree.
func buildUnifiedTree() (*AnalysisNode, error) {
	root := &AnalysisNode{
		Name:     "(root)",
		Source:   SourceBoth,
		Children: make(map[string]*AnalysisNode),
	}

	if err := addConfigNodes(root); err != nil {
		return nil, fmt.Errorf("config nodes: %w", err)
	}

	if err := addCommandNodes(root); err != nil {
		return nil, fmt.Errorf("command nodes: %w", err)
	}

	return root, nil
}

// addConfigNodes loads YANG conf modules and walks them into the tree.
func addConfigNodes(root *AnalysisNode) error {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return fmt.Errorf("YANG schema: %w", err)
	}

	for _, modName := range schema.ConfModuleNames() {
		for child := range schema.ModuleRoot(modName).Children() {
			walkYANGEntry(root, child)
		}
	}
	return nil
}

// walkYANGEntry recursively converts a linked schema node into analysis nodes.
func walkYANGEntry(parent *AnalysisNode, cursor yang.Cursor) {
	entry := cursor.Node()
	if entry == nil {
		return
	}
	// Operations and notifications are not config tree nodes; every other
	// kind is walked.
	//exhaustive:ignore
	switch entry.Kind {
	case model.NodeRPC, model.NodeAction, model.NodeNotification:
		return
	}
	name := entry.Name
	existing, exists := parent.Children[name]
	if exists {
		// Node exists from command tree -- mark as SourceBoth.
		existing.Source = SourceBoth
		if existing.Type == "" {
			existing.Type = yangTypeName(entry)
		}
		if existing.ShortHelp == "" {
			existing.ShortHelp = yang.GetHelpExtension(entry.Extensions) // the ze:help summary
		}
		if existing.Description == "" {
			existing.Description = entry.Description // the long explanation
		}
		if existing.Values == nil {
			existing.Values = yangEnumValues(entry)
		}
		if existing.NodeKind == "" || existing.NodeKind == "branch" || existing.NodeKind == SourceCommand {
			existing.NodeKind = yangNodeKind(entry)
		}
	} else {
		existing = &AnalysisNode{
			Name:        name,
			Source:      SourceConfig,
			Type:        yangTypeName(entry),
			ShortHelp:   yang.GetHelpExtension(entry.Extensions), // the ze:help summary
			Description: entry.Description,                       // the long explanation
			NodeKind:    yangNodeKind(entry),
			Mandatory:   entry.Mandatory == model.True,
			Default:     yangDefault(cursor),
			Range:       yangRange(entry),
			Values:      yangEnumValues(entry),
			Children:    make(map[string]*AnalysisNode),
		}
		parent.Children[name] = existing
	}

	// Recurse into children, excluding a list's key leaf.
	for child := range cursor.Children() {
		if entry.Kind == model.NodeList && entry.List != nil && entry.List.Key == child.Node().Name {
			continue
		}
		walkYANGEntry(existing, child)
	}
}

// addCommandNodes builds the command tree from YANG -cmd modules and merges it.
// A loader failure is returned: a nil loader has no command tree to merge.
func addCommandNodes(root *AnalysisNode) error {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return fmt.Errorf("YANG schema: %w", err)
	}
	cmdTree := yang.BuildCommandTree(schema)
	if cmdTree == nil || cmdTree.Children == nil {
		return nil
	}

	walkCommandNode(root, cmdTree)
	return nil
}

// walkCommandNode recursively merges command.Node entries into the analysis tree.
func walkCommandNode(parent *AnalysisNode, node *command.Node) {
	if node == nil || node.Children == nil {
		return
	}

	for name, child := range node.Children {
		existing, exists := parent.Children[name]
		if exists {
			// Node exists from config -- mark as SourceBoth.
			if existing.Source == SourceConfig {
				existing.Source = SourceBoth
			}
			if existing.ShortHelp == "" && child.ShortHelp != "" {
				existing.ShortHelp = child.ShortHelp
			}
			if existing.Description == "" && child.Description != "" {
				existing.Description = child.Description
			}
		} else {
			kind := "branch"
			if len(child.Children) == 0 {
				kind = SourceCommand
			}
			existing = &AnalysisNode{
				Name:        name,
				Source:      SourceCommand,
				ShortHelp:   child.ShortHelp,
				Description: child.Description,
				NodeKind:    kind,
				Children:    make(map[string]*AnalysisNode),
			}
			parent.Children[name] = existing
		}

		walkCommandNode(existing, child)
	}
}

// collectCollisions walks the unified tree and returns all collision groups.
func collectCollisions(root *AnalysisNode, minPrefix int) []collisionGroup {
	var groups []collisionGroup
	collectCollisionsRecursive(root, nil, minPrefix, &groups)
	return groups
}

func collectCollisionsRecursive(node *AnalysisNode, path []string, minPrefix int, groups *[]collisionGroup) {
	if node == nil || len(node.Children) < 2 {
		return
	}

	siblings := make([]SiblingInfo, 0, len(node.Children))
	for _, child := range node.Children {
		siblings = append(siblings, SiblingInfo{
			Name:        child.Name,
			Source:      child.Source,
			Type:        child.Type,
			Description: child.ShortHelp,
		})
	}

	found := findCollisions(siblings, minPrefix)
	for i := range found {
		found[i].Path = append([]string{}, path...)
	}
	*groups = append(*groups, found...)

	// Sort children for deterministic walk order.
	names := make([]string, 0, len(node.Children))
	for name := range node.Children {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		child := node.Children[name]
		collectCollisionsRecursive(child, append(path, name), minPrefix, groups)
	}
}

// sortedChildren returns child names in sorted order.
func (n *AnalysisNode) sortedChildren() []string {
	names := make([]string, 0, len(n.Children))
	for name := range n.Children {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// yangTypeName extracts the YANG type name from an entry.
func yangTypeName(entry *model.Node) string {
	if entry.Type == nil {
		return ""
	}
	return entry.Type.Name
}

// yangEnumValues answers the values an enumeration leaf declares, in name
// order, each with the ze:help summary it declares, and nil for every other
// node. A union is read member by member, as value completion offers it.
func yangEnumValues(entry *model.Node) []EnumValue {
	names := yang.EnumValueNames(entry)
	if len(names) == 0 {
		return nil
	}
	summaries := yang.EnumValueSummaries(entry)
	values := make([]EnumValue, 0, len(names))
	for _, name := range names {
		values = append(values, EnumValue{Name: name, ShortHelp: summaries[name]})
	}
	return values
}

// yangDefault returns the first default value from a YANG entry, or empty string.
// It reads the defaults and their notation as the config schema does
// (yangToLeaf), so the default shown here is the value the config tree takes: a
// typedef's default when the leaf has none, and an integer default a module wrote
// in hexadecimal or octal in decimal. A default whose notation is refused is
// shown as written, because the schema build refuses the module for it.
//
// RFC 7950 Section 9.1.
func yangDefault(cursor yang.Cursor) string {
	entry := cursor.Node()
	defaults := entry.Defaults
	if len(defaults) == 0 && hasInheritedDefault(entry) {
		defaults = []string{entry.Type.Default}
	}
	if len(defaults) == 0 {
		return ""
	}
	canonical, err := yang.CanonicalModuleDefault(cursor, entry.Type, defaults[0])
	if err != nil {
		return defaults[0]
	}
	return canonical
}

func hasInheritedDefault(entry *model.Node) bool {
	switch {
	case entry.Type == nil, !entry.Type.HasDefault:
		return false
	}
	if entry.Kind == model.NodeLeaf {
		return entry.Mandatory != model.True
	}
	return entry.Kind == model.NodeLeafList && entry.List != nil && entry.List.MinElements == 0
}

// yangRange returns the leaf's intervals written in YANG range notation.
func yangRange(entry *model.Node) string {
	switch {
	case entry.Type == nil, len(entry.Type.Ranges) == 0:
		return ""
	}
	bounds := make([]string, 0, len(entry.Type.Ranges))
	for _, interval := range entry.Type.Ranges {
		bound := interval.Min.String()
		if interval.Min != interval.Max {
			bound += ".." + interval.Max.String()
		}
		bounds = append(bounds, bound)
	}
	return strings.Join(bounds, "|")
}

var analysisKinds = [...]string{
	model.NodeContainer: "container", model.NodeList: "list",
	model.NodeLeaf: "leaf", model.NodeLeafList: "leaf-list",
	model.NodeChoice: "choice", model.NodeCase: "case",
	model.NodeInput: "input", model.NodeOutput: "output",
	model.NodeAnyData: "anydata", model.NodeAnyXML: "anyxml",
}

// yangNodeKind returns a human-readable kind for a linked schema node.
func yangNodeKind(entry *model.Node) string {
	if entry.Kind == model.NodeList && entry.List != nil && entry.List.Key != "" {
		return "list[" + entry.List.Key + "]"
	}
	if int(entry.Kind) >= len(analysisKinds) {
		return "unknown"
	}
	return analysisKinds[entry.Kind]
}

// AllRPCDocs returns documentation for all registered operational commands.
// It loads YANG API modules to extract input/output parameter metadata.
func AllRPCDocs() ([]rPCDoc, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	wireToPath := yang.WireMethodToPath(schema)

	cmdTree := yang.BuildCommandTree(schema)

	rpcs := plugindispatch.AllBuiltinRPCs()
	docs := make([]rPCDoc, 0, len(rpcs))
	for _, reg := range rpcs {
		cliPath := wireToPath[reg.WireMethod]
		if cliPath == "" {
			continue
		}
		docs = append(docs, rPCDoc{
			CLICommand: cliPath,
			ShortHelp:  lookupYANGDesc(cmdTree, cliPath),
			ReadOnly:   plugindispatch.IsReadOnlyPath(cliPath),
			WireMethod: reg.WireMethod,
		})
	}

	// Load YANG API modules to get parameter info.
	paramIndex, err := loadRPCParams()
	if err != nil {
		return nil, fmt.Errorf("load RPC parameters: %w", err)
	}
	for i := range docs {
		if params, ok := paramIndex[docs[i].WireMethod]; ok {
			docs[i].Input = params.Input
			docs[i].Output = params.Output
		}
	}

	sort.Slice(docs, func(i, j int) bool {
		return docs[i].CLICommand < docs[j].CLICommand
	})
	return docs, nil
}

// rpcParams holds extracted input/output parameter leaves for matching.
type rpcParams struct {
	Input  []yang.LeafMeta
	Output []yang.LeafMeta
}

// loadRPCParams answers the parameters of every rpc a command node points at,
// keyed by that node's wire method (yang.PublishedRPCs).
func loadRPCParams() (map[string]rpcParams, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	pub, err := yang.PublishedRPCs(schema)
	if err != nil {
		return nil, fmt.Errorf("YANG rpc pointers: %w", err)
	}

	result := make(map[string]rpcParams, len(pub.Commands))
	for _, rpc := range pub.Commands {
		result[rpc.WireMethod] = rpcParams{
			Input:  rpc.Input,
			Output: rpc.Output,
		}
	}

	return result, nil
}

// lookupYANGDesc walks a command tree by CLI path and returns the leaf description.
func lookupYANGDesc(root *command.Node, cliPath string) string {
	if root == nil {
		return ""
	}
	node := root
	for part := range strings.FieldsSeq(cliPath) {
		if node.Children == nil {
			return ""
		}
		child, ok := node.Children[part]
		if !ok {
			return ""
		}
		node = child
	}
	return node.ShortHelp
}

// rPCDoc holds documentation for a single operational command.
type rPCDoc struct {
	CLICommand string
	ShortHelp  string
	ReadOnly   bool
	WireMethod string
	Input      []yang.LeafMeta // Input parameter leaves from YANG
	Output     []yang.LeafMeta // Output parameter leaves from YANG
}

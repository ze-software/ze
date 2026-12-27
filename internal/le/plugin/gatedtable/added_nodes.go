// Design: docs/architecture/plugin/feature-gates.md -- added nodes derived from committed YANG augments
// Related: gatedtable.go -- generates gated_plugins_gen.go from one committed snapshot

package gatedtable

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
	pluginimports "github.com/ze-software/ze/internal/le/plugin/imports"
	repoinventory "github.com/ze-software/ze/internal/le/repo/inventory"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// AddedNode is one config data node that a gated YANG module adds to another
// module's tree via augment, carrying the minimal build-tag sets missing when
// the target path is compiled in without the augmenting module.
type AddedNode struct {
	Path string     `json:"path"`
	Tags [][]string `json:"tags"`
}

// deriveAddedNodes answers every config data node contributed by a gated
// module's augment from one committed Linux source snapshot.
func deriveAddedNodes(root string) ([]AddedNode, error) {
	snapshot, err := repoinventory.ReadCommitted(context.Background(), root)
	if err != nil {
		return nil, err
	}
	return addedNodesFromSources(snapshot.Gates(), snapshot.YANGSources())
}

// addedNodesFromSources compiles the shipped daemon YANG sources from a
// committed snapshot and derives every config data node whose augmenting
// package requires build tags not already required by its augment target.
func addedNodesFromSources(gates pluginimports.GateIndex, yangBlobs map[string][]byte) ([]AddedNode, error) {
	var daemonFiles []string
	for _, filePath := range slices.Sorted(maps.Keys(yangBlobs)) {
		if yangglue.IsDaemonModule(filePath) {
			daemonFiles = append(daemonFiles, filePath)
		}
	}
	if len(daemonFiles) == 0 {
		return nil, nil
	}

	loader := compiler.NewLoader()
	var loadErrs []error
	for _, filePath := range daemonFiles {
		if err := loader.AddModuleFromText(filePath, string(yangBlobs[filePath])); err != nil {
			loadErrs = append(loadErrs, err)
		}
	}
	if err := errors.Join(loadErrs...); err != nil {
		return nil, err
	}
	modules, resolved, err := loader.Compile()
	if err != nil {
		return nil, err
	}
	return addedNodesOf(gates, modules, resolved)
}

// addedNodesOf extracts every config data node added by a gated module's
// augment whose required tags strictly exceed those already required along the
// target path.
func addedNodesOf(gates pluginimports.GateIndex, modules []*model.Module, resolved *configyang.Resolved) ([]AddedNode, error) {
	moduleReq := make(map[string][]string, len(modules))
	for _, mod := range modules {
		if len(mod.Sources) == 0 {
			continue
		}
		moduleReq[mod.Name] = gates.Requirement(path.Dir(mod.Sources[0].File))
	}

	byPath := make(map[string][][]string)
	for _, mod := range modules {
		augmentTags := moduleReq[mod.Name]
		if len(augmentTags) == 0 {
			continue
		}
		for i := range mod.Grafts {
			graft := &mod.Grafts[i]
			targetPath, targetTags, isConfig, err := resolveConfigTarget(resolved, graft.Target, moduleReq)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", mod.Name, err)
			}
			if !isConfig {
				continue
			}
			missing := missingTags(augmentTags, targetTags)
			if len(missing) == 0 {
				continue
			}
			var addedNames []string
			collectAddedDataNodeNames(graft.Nodes, &addedNames)
			for _, name := range addedNames {
				fullPath := joinSchemaPath(targetPath, name)
				byPath[fullPath] = appendSmallestTagSet(byPath[fullPath], missing)
			}
		}
	}

	paths := slices.Sorted(maps.Keys(byPath))
	result := make([]AddedNode, 0, len(paths))
	for _, nodePath := range paths {
		sets := byPath[nodePath]
		slices.SortFunc(sets, slices.Compare[[]string])
		result = append(result, AddedNode{Path: nodePath, Tags: sets})
	}
	return result, nil
}

// resolveConfigTarget walks an augment target in the linked schema, stripping
// choice and case schema-group wrappers and collecting the union of build tags
// required by every module referenced along the target path. Non-config roots
// and read-only or operation nodes answer isConfig false.
func resolveConfigTarget(
	resolved *configyang.Resolved,
	target []model.QualifiedName,
	moduleReq map[string][]string,
) (dataPath []string, targetTags map[string]bool, isConfig bool, err error) {
	if len(target) == 0 {
		return nil, nil, false, nil
	}
	rootName := target[0].Module
	if !strings.HasSuffix(rootName, "-conf") {
		return nil, nil, false, nil
	}
	rootMod, ok := resolved.Module(rootName)
	if !ok {
		return nil, nil, false, fmt.Errorf("augment target module %q is not in the linked schema", rootName)
	}

	nodes := rootMod.Nodes
	targetTags = make(map[string]bool)
	for _, step := range target {
		idx := slices.IndexFunc(nodes, func(n *model.Node) bool {
			return n.Module == step.Module && n.Name == step.Local
		})
		if idx < 0 {
			return nil, nil, false, fmt.Errorf("augment target step %s:%s not found in linked schema", step.Module, step.Local)
		}
		node := nodes[idx]
		if node.ReadOnly() {
			return nil, nil, false, nil
		}
		if node.IsOperation() {
			return nil, nil, false, nil
		}
		if node.IsOperationSection() {
			return nil, nil, false, nil
		}
		for _, tag := range moduleReq[step.Module] {
			targetTags[tag] = true
		}
		if !node.IsSchemaGroup() {
			dataPath = append(dataPath, node.Name)
		}
		nodes = node.Children
	}
	return dataPath, targetTags, true, nil
}

// missingTags returns the build tags in augmentTags that targetTags does not
// already hold, keeping augmentTags order.
func missingTags(augmentTags []string, targetTags map[string]bool) []string {
	var missing []string
	for _, tag := range augmentTags {
		if !targetTags[tag] {
			missing = append(missing, tag)
		}
	}
	return missing
}

// collectAddedDataNodeNames appends the operator-written names of the
// top-level config data nodes contributed by an augment body, descending
// through YANG choice and case wrappers (bounded by schema nesting depth) and
// skipping read-only or operation nodes.
func collectAddedDataNodeNames(nodes []*model.Node, out *[]string) {
	for _, node := range nodes {
		if node.ReadOnly() {
			continue
		}
		if node.IsOperation() {
			continue
		}
		if node.IsOperationSection() {
			continue
		}
		if node.IsSchemaGroup() {
			collectAddedDataNodeNames(node.Children, out)
			continue
		}
		*out = append(*out, node.Name)
	}
}

// joinSchemaPath joins parent segments and leaf with "/".
func joinSchemaPath(parent []string, leaf string) string {
	var tb textbuf.Buffer
	for _, seg := range parent {
		tb.Str(seg).Byte('/')
	}
	return tb.Str(leaf).String()
}

// appendSmallestTagSet keeps only minimal tag-set alternatives, matching
// registry.appendSmallestRequirement so the table holds no redundant supersets.
func appendSmallestTagSet(sets [][]string, candidate []string) [][]string {
	for _, held := range sets {
		if tagSetSubset(held, candidate) {
			return sets
		}
	}
	sets = slices.DeleteFunc(sets, func(held []string) bool { return tagSetSubset(candidate, held) })
	return append(sets, slices.Clone(candidate))
}

func tagSetSubset(small, large []string) bool {
	for _, tag := range small {
		if !slices.Contains(large, tag) {
			return false
		}
	}
	return true
}

// renderAddedNodes writes the fourth table: every config data node that a
// gated YANG module adds to another module's tree via augment, mapped to the
// minimal build-tag sets missing when the target is compiled in without the
// augmenting module.
func renderAddedNodes(b *textbuf.Buffer, added []AddedNode) {
	b.Str("\n// gatedAddedNodes maps every config data node that a gated YANG module adds\n")
	b.Str("// to another module's tree via augment (exact slash-joined schema path,\n")
	b.Str("// list keys and choice/case wrappers omitted) to the minimal build-tag sets\n")
	b.Str("// missing when the target path is compiled in without the augmenting module.\n")
	b.Str("var gatedAddedNodes = map[string][][]string{\n")
	for _, node := range added {
		b.Byte('\t').Str(strconv.Quote(node.Path)).Str(": {")
		for i, tags := range node.Tags {
			if i > 0 {
				b.Str(", ")
			}
			b.Byte('{')
			for j, tag := range tags {
				if j > 0 {
					b.Str(", ")
				}
				b.Str(strconv.Quote(tag))
			}
			b.Byte('}')
		}
		b.Str("},\n")
	}
	b.Str("}\n")
}

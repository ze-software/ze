// Design: docs/architecture/config/yang-config-design.md -- compiler statement metadata.

package compiler

import (
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"
)

// entryTypeStatement answers the type statement entry's leaf or leaf-list
// writes, or nil for an entry that is neither or declares none.
func entryTypeStatement(entry *gyang.Entry) *gyang.Type {
	if entry == nil {
		return nil
	}
	switch node := entry.Node.(type) {
	case *gyang.Leaf:
		return node.Type
	case *gyang.LeafList:
		return node.Type
	}
	return nil
}

// typeDepthMax bounds collectEnumSummaries. The walk follows the model's own
// structure, which goyang resolved before this reader runs, and a typedef
// chain that loops never resolves, so a model that reaches the bound is a
// goyang defect rather than a shape the model can declare.
const typeDepthMax = 16

// collectEnumSummaries puts into summaries the ze:help of every enum statement
// reachable from declared: its own, then each union member's, then those of
// the typedef its name references, which goyang's resolver left at
// YangType.Base as the typedef's type statement
// (vendor/github.com/openconfig/goyang/pkg/yang/types.go, Type.resolve). A
// typedef whose type is a builtin ends the chain with a Base of nil.
//
// The recursion is over the model, an internal structure, and typeDepthMax
// bounds it. A name declared twice keeps the first declaration, which is the
// statement nearest the leaf, as goyang's own resolution does.
func collectEnumSummaries(declared *gyang.Type, summaries map[string]string, depth int) {
	if declared == nil {
		return
	}
	if depth > typeDepthMax {
		return
	}
	for _, value := range declared.Enum {
		if value == nil {
			continue
		}
		summary := textHelpExtension(value)
		if summary == "" {
			continue
		}
		if _, held := summaries[value.Name]; held {
			continue
		}
		summaries[value.Name] = strings.Join(strings.Fields(summary), " ")
	}
	for _, member := range declared.Type {
		collectEnumSummaries(member, summaries, depth+1)
	}
	if declared.YangType == nil {
		return
	}
	collectEnumSummaries(declared.YangType.Base, summaries, depth+1)
}

// valueText reads an optional argument on a parsed statement.
func valueText(value *gyang.Value) string {
	if value == nil {
		return ""
	}
	return value.Name
}

// textHelpExtension reads an authored summary during compilation of an enum
// or typedef, whose statement is absent from the linked node tree.
func textHelpExtension(node gyang.Node) string {
	for _, extension := range node.Exts() {
		_, name, qualified := strings.Cut(extension.Keyword, ":")
		if qualified && name == "help" {
			return extension.Argument
		}
	}
	return ""
}

// Design: docs/architecture/web-interface.md -- the committed editor baseline.
// Related: editor.go -- construction retains known fields for inspection.
// Related: editor_resume.go -- recovery uses the same committed parse policy.
// Related: editor_unknown_lines.go -- what the operator is told of the skipped lines.

package cli

import "github.com/ze-software/ze/internal/component/config"

// parseEditingConfig preserves the committed-view policy shared by editor
// construction and recovery. A stale set field may be omitted for inspection;
// this does not validate that source for publication. Pending intent uses its
// own parsers, and commit keeps the strict committed-source reader.
func parseEditingConfig(content string, schema *config.Schema) (*config.Tree, *config.MetaTree, error) {
	tree, meta, _, err := parseEditingLines(content, schema)
	return tree, meta, err
}

// parseEditingLines is parseEditingConfig, also answering each line it left
// out of the tree. A caller whose tree can be written back to its source MUST
// keep them (Editor.unknownLines), so the write is refused.
func parseEditingLines(content string, schema *config.Schema) (*config.Tree, *config.MetaTree, []unknownLine, error) {
	tree, meta, err := parseConfigWithFormat(content, schema)
	if err == nil {
		return tree, meta, nil, nil
	}
	tree, meta, fields, err := parseSkippingUnknown(content, schema)
	if err != nil {
		return nil, nil, nil, err
	}
	return tree, meta, unknownLinesOf(content, fields), nil
}

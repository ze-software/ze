// Design: docs/architecture/config/change-file-structural-ops.md -- several edits recorded as one
// Related: contract.go -- Editor.ApplyEdits, which takes them

package contract

// Edit is one change of Editor.ApplyEdits, addressed by path tokens.
type Edit struct {
	// Path names the node that holds Leaf, or the node a deletion removes.
	Path []string
	// Leaf and Value are what a set writes. A deletion leaves both empty.
	Leaf, Value string
	// Delete removes whatever is at Path, as Editor.DeleteByPath does.
	Delete bool
}

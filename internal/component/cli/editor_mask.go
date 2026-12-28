// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- mask secret leaves on display
// Related: editor.go -- ContentAtPath / OriginalContentAtPath (unmasked; feed validation)

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// DisplayCommandAtPath masks a command using this editor's actual schema.
// History owners MUST bind this producer before loading or recording commands.
func (e *Editor) DisplayCommandAtPath(input string, path []string) string {
	return config.DisplayCommandWithSchema(input, path, e.schema)
}

// displayTreeOf parses raw config text and answers a tree whose secret leaves
// read as the display placeholder. It answers nil when nothing parses.
//
// The lenient retry is the one newEditor already uses. A config that carries a
// stale field reaches a masked tree, rather than falling back to its own text.
// Before that retry, one unknown field was enough to publish the file.
//
// A config that does not parse AT ALL still falls back to its raw text, in
// DisplayContentAtPath below. The schema resolves no leaf there, so there is
// nothing marked to mask, and the operator needs the offending line to repair
// the file. TestModelContextHighlighting (model_render_test.go) is that
// requirement.
//
// THAT TEXT CAN PUBLISH A SECRET. Editor.WorkingContent (editor.go) serializes
// the tree, commitContent (editor_commands.go) writes it to disk, and no
// serializer re-encodes $9$. A committed config therefore holds every
// ze:sensitive value in the clear. The fallback runs only when the strict parse
// AND the lenient retry both fail, which is the narrowest door left open.
func (e *Editor) displayTreeOf(raw string) *config.Tree {
	if e.schema == nil {
		return nil
	}
	tree, _, err := parseConfigWithFormat(raw, e.schema)
	if err != nil {
		if tree, _, err = parseConfigLenient(raw, e.schema); err != nil {
			return nil
		}
	}
	return config.MaskSecrets(tree, e.schema)
}

// displayTreeOfValidated parses validated config text while keeping API-refused
// leaf values as written (config.Parser.KeepRefusedValues), then masks every
// secret leaf in place. Falls back to displayTreeOf for non-hierarchical formats
// or structural parse failures.
func (e *Editor) displayTreeOfValidated(validated string) *config.Tree {
	if e.schema == nil {
		return nil
	}
	if config.DetectFormat(validated) == config.FormatHierarchical {
		parser := config.NewParser(e.schema)
		parser.KeepRefusedValues()
		if tree, err := parser.Parse(validated); err == nil {
			config.MaskSecretsInPlace(tree, e.schema)
			return tree
		}
	}
	return e.displayTreeOf(validated)
}

// serializeView renders a tree already prepared for its reader at path. Bare keyed-list paths
// render only that list's entries (or empty when none exist), and a path that
// ends on a leaf renders that leaf's statement. A path that holds nothing in
// tree answers "", never the whole tree: the show commands refuse a path the
// schema does not define before they render (Model.refuseUnknownShowPath), so
// "" here means the path is known and the tree holds nothing there.
//
// form is the caller's surface: config.FormScreen for a show an operator
// reads, config.FormFile for the two sides of a compare or of a change view,
// which never print a short form.
func (e *Editor) serializeView(tree *config.Tree, path []string, form config.Form) string {
	if tree == nil {
		return ""
	}
	if e.schema == nil {
		return ""
	}
	if len(path) == 0 {
		return form.Serialize(tree, e.schema)
	}
	subtree, schemaNode := e.walkPathWithSchemaFrom(tree, path)
	if subtree != nil && schemaNode != nil {
		return form.SerializeSubtree(subtree, schemaNode)
	}
	if content, ok := e.serializeBareListAtPath(tree, path, form); ok {
		return content
	}
	if content, ok := e.serializeLeafAtPath(tree, path); ok {
		return content
	}
	return ""
}

// serializeLeafAtPath renders the statement of the leaf a path ends on. The
// walk (walkSchemaNode) stops at the block that holds a value, so a path that
// names the value itself (`show bgp router-id`) is answered here. The leaf is
// read from its parent's tree, which the caller already prepared for its
// reader, so a secret leaf stays masked. ok is false when the path does not end
// on a leaf, or when the block that would hold it is absent: either way there
// is nothing to show. A one-token path reads the leaf from the root.
func (e *Editor) serializeLeafAtPath(tree *config.Tree, path []string) (string, bool) {
	parent := tree
	if len(path) > 1 {
		parent, _ = e.walkPathWithSchemaFrom(tree, path[:len(path)-1])
	}
	if parent == nil {
		return "", false
	}
	return config.SerializeLeaf(parent, path[len(path)-1], e.schema.LookupTokenPath(path))
}

// displayTree answers the whole working tree with every secret leaf masked, and
// nil when nothing can be masked. It is the tree half of DisplayContentAtPath,
// and both read it, so the text form and the JSON form of `ze config show`
// answer the same configuration.
//
// It FAILS CLOSED. config.MaskSecrets answers its input unchanged when the
// schema is nil. A caller that hands it a nil schema therefore gets the live
// tree, with every secret in it. A tree that parses nowhere answers nil as
// well: a masked tree cannot stand in for text the schema resolves no leaf in.
func (e *Editor) displayTree() *config.Tree {
	if e.schema == nil {
		return nil
	}
	if e.treeValid && e.tree != nil {
		return config.MaskSecrets(e.tree, e.schema)
	}
	return e.displayTreeOf(e.workingContent)
}

// DisplayTreeAtPath answers the tree at path with every secret leaf masked. A
// caller that renders the TREE, rather than the text serializeView writes,
// reads this instead of Tree(). A caller that renders the map, and a
// map built from the working tree carries the value the parser decoded.
//
// An empty path answers the whole tree, which is what the no-path form of that
// command prints. A path that does not resolve answers nil, so the caller can
// report a miss rather than fall back to the whole tree. A configuration that
// parses nowhere answers nil too, and the caller reports THAT rather than the
// empty tree newRawFallbackEditor substitutes.
func (e *Editor) DisplayTreeAtPath(path []string) *config.Tree {
	masked := e.displayTree()
	if masked == nil || len(path) == 0 {
		return masked
	}
	subtree, _ := e.walkPathWithSchemaFrom(masked, path)
	return subtree
}

// secretChangeLine is the one wording every surface uses for a secret whose
// value moved. It names the leaf and publishes neither value. The config view
// writes it (secretChangeLines, model_render.go), the commit diff writes it
// (Editor.Diff, editor.go), and the web writes the same words
// (changedSecretLines, internal/component/web/cli_terminal.go).
func secretChangeLine(leafPath string) string {
	var b textbuf.Buffer
	return b.Str("~ ").Str(leafPath).Byte(' ').Str(config.SecretDataPlaceholder).Str(" (secret changed)").String()
}

// prunedContentAtPath is the display body both filtered views share: clone the
// working tree, drop what the filter removes, mask every secret leaf, serialize.
// The clone is private to this call, so the in-place mask is safe and the
// working tree keeps the real value for validation and persistence.
//
// An unparsed tree answers nothing rather than the raw working text, which is
// the rule displayTreeOf states above.
// unparsed is what an invalid tree answers, and the two views differ. The
// active view falls back to the working text, so a broken config stays
// repairable. The inactive view has nothing to show.
func (e *Editor) prunedContentAtPath(path []string, prune func(*config.Tree, *config.Schema), unparsed string) string {
	if !e.treeValid || e.tree == nil || e.schema == nil {
		return unparsed
	}
	clone := e.tree.Clone()
	prune(clone, e.schema)
	config.MaskSecretsInPlace(clone, e.schema)
	return e.serializeView(clone, path, config.FormScreen)
}

// changedSecretsAt names every secret leaf under path whose value differs
// between the committed config and the working tree. It publishes neither value.
//
// The display masks both sides to the same placeholder, so the text diff reads
// them as equal and reports nothing. That is a false statement about a rotated
// credential. This function reports the change, and it reports no value.
func (e *Editor) changedSecretsAt(path []string) []string {
	if !e.treeValid || e.tree == nil {
		return nil
	}
	return e.changedSecretsBetween(e.committedTree(), e.tree, path)
}

// committedTree parses the on-disk config, unmasked. Nil when it cannot parse.
func (e *Editor) committedTree() *config.Tree {
	if e.schema == nil {
		return nil
	}
	tree, _, err := parseConfigWithFormat(e.originalContent, e.schema)
	if err != nil {
		if tree, _, err = parseConfigLenient(e.originalContent, e.schema); err != nil {
			return nil
		}
	}
	return tree
}

// changedSecretsBetween compares two UNMASKED trees under path. Every caller
// holds the real values here: the mask runs later, on the text.
func (e *Editor) changedSecretsBetween(base, work *config.Tree, path []string) []string {
	if base == nil || work == nil || e.schema == nil {
		return nil
	}
	if len(path) == 0 {
		return config.ChangedSecretPaths(base, work, e.schema)
	}
	baseSub, node := e.walkPathWithSchemaFrom(base, path)
	workSub, _ := e.walkPathWithSchemaFrom(work, path)
	if baseSub != nil && workSub != nil && node != nil {
		return config.ChangedSecretPathsSubtree(baseSub, workSub, e.schema, node)
	}
	// A path that resolves neither to a subtree nor to a bare list in both
	// trees holds no comparable secret leaves.
	baseParent, listName, listNode, baseOK := e.walkBareListFrom(base, path)
	workParent, _, _, workOK := e.walkBareListFrom(work, path)
	var changed []string
	if baseOK && workOK && baseParent != nil && workParent != nil {
		baseEntries := baseParent.GetList(listName)
		workEntries := workParent.GetList(listName)
		var tb textbuf.Buffer
		for _, item := range workParent.GetListOrdered(listName) {
			baseEntry := baseEntries[item.Key]
			workEntry := workEntries[item.Key]
			if baseEntry == nil {
				continue
			}
			if workEntry == nil {
				continue
			}
			for _, subPath := range config.ChangedSecretPathsSubtree(baseEntry, workEntry, e.schema, listNode) {
				changed = append(changed, tb.Reset().Str(item.Key).Byte('.').Str(subPath).String())
			}
		}
	}
	if len(changed) > 0 {
		return changed
	}
	return e.changedSecretAtLeaf(base, work, path)
}

// changedSecretAtLeaf checks a path that ends directly on a secret leaf (for
// example `show bgp peer edge connection md5-password`), or on a leaf that holds
// a configuration template, whose text can hold secrets. It delegates to
// ChangedSecretPaths or ChangedSecretPathsSubtree on its parent so bcrypt
// canonical/ephemeral pairs follow the same rule.
func (e *Editor) changedSecretAtLeaf(base, work *config.Tree, path []string) []string {
	leaf, isLeaf := e.schema.LookupTokenPath(path).(*config.LeafNode)
	// refuse-by-default: guards Editor.changedSecretsBetween -- non-leaf paths have no single leaf secret to compare.
	if !isLeaf {
		return nil
	}
	if !config.LeafHoldsSecret(leaf) && !leaf.ConfigTemplate {
		return nil
	}
	leafName := path[len(path)-1]
	var parentChanged []string
	if len(path) == 1 {
		parentChanged = config.ChangedSecretPaths(base, work, e.schema)
	} else {
		baseParent, parentNode := e.walkPathWithSchemaFrom(base, path[:len(path)-1])
		workParent, _ := e.walkPathWithSchemaFrom(work, path[:len(path)-1])
		if baseParent == nil {
			return nil
		}
		if workParent == nil {
			return nil
		}
		if parentNode == nil {
			return nil
		}
		parentChanged = config.ChangedSecretPathsSubtree(baseParent, workParent, e.schema, parentNode)
	}
	if slices.Contains(parentChanged, leafName) {
		return []string{leafName}
	}
	return nil
}

// DisplayContentAtPath mirrors ContentAtPath but masks every secret leaf value
// for display, and a path that holds nothing answers "" where ContentAtPath
// answers the whole tree (serializeView). It MUST NOT be used on the validation or persistence path:
// ContentAtPath stays unmasked there so the real value is validated and written.
// The display may add a password line for a write-only input the file
// serializer omits. The viewport maps validation diagnostics across that line.
//
// It prints the screen's short forms (config.FormScreen): it is what a show
// writes for an operator to read.
func (e *Editor) DisplayContentAtPath(path []string) string {
	return e.displayContentAtPath(path, config.FormScreen)
}

// displayContentAtPath is DisplayContentAtPath in the form the caller's
// surface prints: a compare and a change view pass config.FormFile.
func (e *Editor) displayContentAtPath(path []string, form config.Form) string {
	if masked := e.displayTree(); masked != nil {
		return e.serializeView(masked, path, form)
	}
	return e.workingContent
}

// DisplayOriginalContentAtPath mirrors OriginalContentAtPath but masks every
// secret leaf value. Used alongside DisplayContentAtPath so the config-view diff
// gutter compares masked against masked. An unchanged secret is not flagged as
// changed, and changedSecretsAt (editor.go) is what reports one that moved.
func (e *Editor) DisplayOriginalContentAtPath(path []string) string {
	return e.displayOriginalContentAtPath(path, config.FormScreen)
}

// displayOriginalContentAtPath is DisplayOriginalContentAtPath in the form the
// caller's surface prints, the same form as the text it is compared with.
func (e *Editor) displayOriginalContentAtPath(path []string, form config.Form) string {
	if masked := e.displayTreeOf(e.originalContent); masked != nil {
		return e.serializeView(masked, path, form)
	}
	if len(path) == 0 {
		return e.originalContent
	}
	return ""
}

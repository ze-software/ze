// Design: docs/architecture/config/change-file-structural-ops.md -- an activation is judged by the text it was typed against.
// Related: editor_draft.go -- applyPlanAroundEntries asks here before an activation waits.
// Related: editor_change_base.go -- the marks, and openedText.

package cli

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errChangeTextGone says that nothing stores the text a change was typed
// against any more, so nobody can tell what was in it.
var errChangeTextGone = errors.New("the configuration a pending change was made over is not stored any more")

// typedChanges are the settings a commit applies beside its operations. Their
// marks and previous values say what they were typed against. guard reads the
// texts that the marks name.
type typedChanges struct {
	entries []config.SessionEntry
	guard   storage.WriteGuard
}

// followedTree is a configuration as the session's own deletions and moves
// change it: what the session itself removed is no concurrent removal. done
// counts the operations looked at.
type followedTree struct {
	tree *config.Tree
	done int
}

// activationBaselines answers whether the missing target of an activation is
// new, for one run over ops. The text behind the view does not say it alone: a
// refresh can have replaced the one that still held the target.
type activationBaselines struct {
	editor *Editor
	ops    []config.StructuralOp
	// typed is nil for a caller whose changes carry no marks.
	typed *typedChanges
	// texts holds each text read, by its digest.
	texts map[string]*followedTree
}

func (e *Editor) activationBaselines(ops []config.StructuralOp, typed *typedChanges) *activationBaselines {
	return &activationBaselines{editor: e, ops: ops, typed: typed, texts: map[string]*followedTree{}}
}

// targetIsNew reports whether the first ancestor of target that tree lacks was
// in none of the texts that the session worked over: the one behind the view,
// and those that its changes in that ancestor were typed against. until counts
// the operations that ran, so ops has the activation there. It does not fit when
// one of those texts is gone, because nobody can tell then.
func (b *activationBaselines) targetIsNew(tree *config.Tree, target []string, until int) (bool, error) {
	schema := b.editor.schema
	opened, err := b.editor.openedText()
	if err != nil {
		return false, fmt.Errorf("read activation baseline: %w", err)
	}
	shown := b.text(opened.digest, opened.tree)
	if !activationTargetWasNew(tree, b.follow(shown, until), schema, target) {
		return false, nil
	}
	if b.typed == nil {
		return true, nil
	}
	missing := config.EditTokens(firstMissing(tree, schema, target))
	ancestor, err := config.ResolveEditPath(schema, missing.String())
	if err != nil {
		return false, fmt.Errorf("activation of %s: %w", missing, err)
	}
	around := []config.EditPath{ancestor}
	for i := range b.typed.entries {
		entry := &b.typed.entries[i]
		under, err := b.editor.underAny(entry.Path, around)
		if err != nil {
			return false, err
		}
		if !under {
			continue
		}
		over, err := b.typedOver(entry, missing)
		if errors.Is(err, errChangeTextGone) {
			return false, &unfitOperation{op: b.ops[until], cause: err}
		}
		if err != nil {
			return false, err
		}
		if over == nil {
			continue
		}
		if !activationTargetWasNew(tree, b.follow(over, until), schema, target) {
			return false, nil
		}
	}
	return true, nil
}

// typedOver answers what the setting entry was typed over, as far as the entry
// says it: the whole text that its mark names, or the place of its previous
// value. It is nil when neither is recorded.
func (b *activationBaselines) typedOver(entry *config.SessionEntry, missing config.EditTokens) (*followedTree, error) {
	if digest, marked := entry.Entry.Base.Text(); marked {
		return b.storedText(digest, missing)
	}
	if entry.Entry.Previous == "" {
		return nil, nil //nolint:nilnil // Nothing is recorded, which the caller passes over.
	}
	committed, err := committedPathOf(b.editor.schema, b.ops, entry.Path)
	if err != nil {
		return nil, err
	}
	place := config.NewTree()
	if _, err := b.editor.walkOrCreateIn(place, committed[:len(committed)-1]); err != nil {
		return nil, fmt.Errorf("place of the previous value of %s: %w", entry.Path, err)
	}
	return &followedTree{tree: place}, nil
}

// storedText reads the text that digest names: the committed one, or one that a
// commit replaced since. missing names the ancestor in question for a refusal.
func (b *activationBaselines) storedText(digest config.TextDigest, missing config.EditTokens) (*followedTree, error) {
	if text, read := b.texts[digest.String()]; read {
		return text, nil
	}
	content, err := b.editor.readCommitted(b.typed.guard)
	if err != nil {
		return nil, fmt.Errorf("read activation baseline: %w", err)
	}
	if config.DigestText(content) != digest {
		content, err = storage.ReadStoredTextLocked(b.typed.guard, digest.String())
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, b.textGone(missing)
	}
	if err != nil {
		return nil, fmt.Errorf("read activation baseline: %w", err)
	}
	tree, _, err := parseEditingConfig(string(content), b.editor.schema)
	if err != nil {
		return nil, fmt.Errorf("read activation baseline: %w", err)
	}
	return b.text(digest, tree), nil
}

func (b *activationBaselines) textGone(missing config.EditTokens) error {
	var problem, fix textbuf.Buffer
	return opererr.Wrap(errChangeTextGone,
		problem.Str("Ze cannot tell whether somebody removed ").Str(missing.String()).String(),
		"it is not in the configuration, and the one your change was made over is not stored any more",
		fix.Str("discard ").Str(missing.String()).String())
}

// text answers the tree kept for digest, a copy of tree the first time.
func (b *activationBaselines) text(digest config.TextDigest, tree *config.Tree) *followedTree {
	kept := b.texts[digest.String()]
	if kept == nil {
		kept = &followedTree{tree: tree.Clone()}
		b.texts[digest.String()] = kept
	}
	return kept
}

// follow applies the session's deletions and moves among the first until
// operations to text.
func (b *activationBaselines) follow(text *followedTree, until int) *config.Tree {
	for ; text.done < until; text.done++ {
		op := b.ops[text.done : text.done+1]
		if !deletesNode(op[0]) && !movesEntry(op[0]) {
			continue
		}
		if err := applyStructuralOps(text.tree, b.editor.schema, op); err != nil {
			continue // It found nothing to act on, so the text stays as it is.
		}
	}
	return text.tree
}

// firstMissing answers path up to the end of the first element that tree lacks,
// and the whole of path when tree lacks none.
func firstMissing(tree *config.Tree, schema *config.Schema, path []string) []string {
	current := tree
	var parent schemaGetter = schema
	for index := 0; index < len(path); {
		node := parent.Get(path[index])
		if node == nil {
			return path
		}
		navigable, next, step := walkSchemaNode(node, current, path[index], path, index)
		if !navigable {
			return path
		}
		index += step
		if next == nil {
			return path[:index]
		}
		nested, ok := node.(schemaGetter)
		if !ok {
			return path
		}
		parent, current = nested, next
	}
	return path
}

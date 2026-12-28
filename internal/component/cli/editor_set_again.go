// Design: docs/architecture/config/change-file-structural-ops.md -- a deletion whose entry was set again asks nothing about a colleague's change in it
// Related: editor_draft.go -- overlapsBetween, belowDeletion
// Related: editor_commit_questions.go -- the questions about the pairs that are left

package cli

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
)

// setAgainAround reports whether the session of mine deleted the entry around
// change and then set it again. The commit publishes that entry, so the change of
// the colleague has a place and stays pending (AC-22). In a deleted list each
// entry counts for itself: one that was not set again is gone.
func setAgainAround(schema *config.Schema, mine []config.PendingChange, deletion, change config.PendingChange) (bool, error) {
	if isEntryMove(change.Kind) {
		return false, nil
	}
	inside, err := belowDeletion(schema, deletion, change)
	if err != nil {
		return false, err
	}
	if !inside {
		return false, nil
	}
	around, err := deletedAround(schema, deletion.Path, change.Path)
	if err != nil {
		return false, err
	}
	for i := range mine {
		if mine[i].Kind == config.PendingChangeDelete {
			continue
		}
		within, err := config.EditPathHasPrefix(schema, mine[i].Path, around)
		if err != nil {
			return false, err
		}
		if within {
			return true, nil
		}
	}
	return false, nil
}

// deletedAround answers the outermost list entry around path that went with the
// node at deleted, or deleted itself where no list is between the two. path MUST
// be below deleted.
func deletedAround(schema *config.Schema, deleted, path string) (string, error) {
	top, err := canonicalTokens(schema, deleted)
	if err != nil {
		return "", err
	}
	tokens, err := canonicalTokens(schema, path)
	if err != nil {
		return "", err
	}
	var current schemaGetter = schema
	for i := 0; i < len(tokens); {
		name := tokens[i]
		i++
		switch node := current.Get(name).(type) {
		case *config.ContainerNode:
			current = node
		case *config.FlexNode:
			current = node
		case *config.ListNode:
			addr, err := config.ListPathStep(name, node, tokens[i:])
			if err != nil {
				return "", err
			}
			i += addr.Tokens
			if addr.Tokens != 0 && i >= len(top) {
				return config.FormatEditPath(tokens[:i]), nil
			}
			current = node
		case *config.InlineListNode:
			if i < len(tokens) && node.Get(tokens[i]) == nil {
				i++
				if i >= len(top) {
					return config.FormatEditPath(tokens[:i]), nil
				}
			}
			current = node
		case *config.LeafNode, *config.FreeformNode, *config.MultiLeafNode,
			*config.BracketLeafListNode, *config.ValueOrArrayNode:
			return config.FormatEditPath(top), nil // No entry is below a value.
		default:
			return "", fmt.Errorf("unknown path element %s in %s", name, path)
		}
	}
	return config.FormatEditPath(top), nil
}

func canonicalTokens(schema *config.Schema, path string) ([]string, error) {
	tokens, err := config.ParseEditPath(path)
	if err != nil {
		return nil, err
	}
	return config.CanonicalEditPath(schema, tokens)
}

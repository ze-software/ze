// Design: docs/architecture/config/change-file-structural-ops.md -- a deletion whose entry was set again asks nothing about a colleague's change in it
// Related: editor_draft.go -- overlapsBetween, belowDeletion
// Related: editor_commit_questions.go -- the questions about the pairs that are left

package cli

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
)

// setAgain judges which deletions of one session were followed by a new setting.
type setAgain struct {
	schema *config.Schema
	mine   []config.PendingChange // Every pending change of the session.
	ops    []config.StructuralOp  // Its operations, in the order typed.
	known  map[string]bool        // The answers so far, by entry.
}

// around reports whether the session deleted the entry around change and then set
// it again. The commit publishes that entry, so the change of the colleague has a
// place and stays pending (AC-22). In a deleted list each entry counts for itself:
// one that was not set again is gone.
func (s *setAgain) around(deletion, change config.PendingChange) (bool, error) {
	if isEntryMove(change.Kind) {
		return false, nil
	}
	inside, err := belowDeletion(s.schema, deletion, change)
	if err != nil {
		return false, err
	}
	if !inside {
		return false, nil
	}
	entry, err := deletedAround(s.schema, deletion.Path, change.Path)
	if err != nil {
		return false, err
	}
	again, judged := s.known[entry]
	if judged {
		return again, nil
	}
	again, err = s.sets(entry)
	if err != nil {
		return false, err
	}
	s.known[entry] = again
	return again, nil
}

// sets reports whether a change of the session after its last deletion of entry is
// in entry. A deletion takes the settings along, but the operations typed before it
// stay recorded: an entry that was deactivated and then deleted is gone.
func (s *setAgain) sets(entry string) (bool, error) {
	spent := make(map[string]bool)
	for i := range s.ops {
		change := s.ops[i].PendingChange(s.schema)
		if !deletesNode(s.ops[i]) {
			spent[pendingChangeKey(change)] = false
			continue
		}
		takes, err := config.EditPathHasPrefix(s.schema, entry, change.Path)
		if err != nil {
			return false, err
		}
		if !takes {
			continue
		}
		for key := range spent {
			spent[key] = true
		}
	}
	for i := range s.mine {
		if s.mine[i].Kind == config.PendingChangeDelete {
			continue
		}
		if spent[pendingChangeKey(s.mine[i])] {
			continue
		}
		within, err := config.EditPathHasPrefix(s.schema, s.mine[i].Path, entry)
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

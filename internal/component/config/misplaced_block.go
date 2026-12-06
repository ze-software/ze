// Design: docs/architecture/config/syntax.md -- refusal hint for a block written under a parent that forbids it
// Related: retired_leaf.go -- retired leaf hint registry
// Related: parser.go -- hierarchical parse, unknown-field refusal
// Related: parser_list.go -- list entry parse, unknown-field refusal
// Related: setparser.go -- set-format parse, unknown-field refusal

package config

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// misplacedBlock records a block name that is intentionally forbidden under
// path (schema names only, no list keys: "bgp", "peer"), together with the
// replacement form the operator should write instead.
type misplacedBlock struct {
	path        []string
	name        string
	replacement string
}

var (
	misplacedBlocksMu sync.RWMutex
	misplacedBlocks   []misplacedBlock
)

// MustRegisterMisplacedBlock records that blockName is not allowed under the
// schema node at path (schema names only, no list keys), and names what the
// operator should write instead. The owning package calls it from init().
// A second registration of the same path and block name is a Ze defect and
// panics.
func MustRegisterMisplacedBlock(path []string, blockName, replacement string) {
	if len(path) == 0 {
		panic("BUG: config: MustRegisterMisplacedBlock requires a non-empty path")
	}
	if blockName == "" {
		panic("BUG: config: MustRegisterMisplacedBlock requires a non-empty blockName")
	}
	if replacement == "" {
		panic("BUG: config: MustRegisterMisplacedBlock requires a non-empty replacement")
	}
	misplacedBlocksMu.Lock()
	defer misplacedBlocksMu.Unlock()
	for _, m := range misplacedBlocks {
		if m.name == blockName && slices.Equal(m.path, path) {
			panic("BUG: config: misplaced block " + strings.Join(path, " ") + " " + blockName + " registered twice")
		}
	}
	misplacedBlocks = append(misplacedBlocks, misplacedBlock{
		path:        slices.Clone(path),
		name:        blockName,
		replacement: replacement,
	})
}

// RegisterMisplacedBlockForTest registers a misplaced-block hint as
// MustRegisterMisplacedBlock does, makes every later YANGSchema build carry
// it, and answers the function that restores the registered set and schema
// without it. The caller MUST call the restore function when its test ends.
// Only for use in tests.
func RegisterMisplacedBlockForTest(path []string, blockName, replacement string) (restore func()) {
	misplacedBlocksMu.RLock()
	previous := slices.Clone(misplacedBlocks)
	misplacedBlocksMu.RUnlock()
	MustRegisterMisplacedBlock(path, blockName, replacement)
	yangSchemaCache.reset()
	return func() {
		misplacedBlocksMu.Lock()
		misplacedBlocks = previous
		misplacedBlocksMu.Unlock()
		yangSchemaCache.reset()
	}
}

// registeredMisplacedBlocks answers a copy of the registered misplaced blocks.
func registeredMisplacedBlocks() []misplacedBlock {
	misplacedBlocksMu.RLock()
	defer misplacedBlocksMu.RUnlock()
	return slices.Clone(misplacedBlocks)
}

// markMisplacedBlocks records each misplaced block on its parent schema node so
// hierarchical and set parsers surface the registered fix instead of a generic
// closest-key guess. A parent the build does not carry is skipped.
func markMisplacedBlocks(schema *Schema) {
	for _, m := range registeredMisplacedBlocks() {
		switch parent := schema.LookupTokenPath(m.path).(type) {
		case *ContainerNode:
			parent.misplaced = withMisplaced(parent.misplaced, m)
		case *ListNode:
			parent.misplaced = withMisplaced(parent.misplaced, m)
		}
	}
}

func withMisplaced(marks map[string]string, m misplacedBlock) map[string]string {
	if marks == nil {
		marks = make(map[string]string)
	}
	marks[m.name] = misplacedBlockHint(m)
	return marks
}

func misplacedBlockHint(m misplacedBlock) string {
	var b textbuf.Buffer
	b.Str("\n  ").Str(m.name).Str(" is not allowed under ").Str(strings.Join(m.path, " ")).
		Str(": write ").Str(m.replacement).Str(" instead")
	return b.String()
}

// misplacedHint answers the refusal text for name when it is a registered
// misplaced block of this container, or "" when it is not.
func (n *ContainerNode) misplacedHint(name string) string { return n.misplaced[name] }

// misplacedHint answers the refusal text for name when it is a registered
// misplaced block of this list's entries, or "" when it is not.
func (n *ListNode) misplacedHint(name string) string { return n.misplaced[name] }

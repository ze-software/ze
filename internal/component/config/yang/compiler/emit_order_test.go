// Design: docs/architecture/config/syntax.md -- child order in formatted config.

package compiler

import (
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestDefinitionPositionRefusesUnplacedChild builds a malformed resolved
// Entry with a child but no declaration. The emitter must refuse rather than
// guess a position for the child.
func TestDefinitionPositionRefusesUnplacedChild(t *testing.T) {
	block := &gyang.Entry{Name: "block", Kind: gyang.DirectoryEntry, Dir: map[string]*gyang.Entry{}}
	block.Dir["lost"] = &gyang.Entry{
		Name: "lost", Kind: gyang.LeafEntry, Parent: block, Type: &gyang.YangType{Kind: gyang.Ystring},
	}

	var emitter schemaEmitter
	nodes, err := emitter.children(block, &model.Module{}, nil, false)
	require.ErrorContains(t, err, "definition position: lost")
	require.Empty(t, nodes)
}

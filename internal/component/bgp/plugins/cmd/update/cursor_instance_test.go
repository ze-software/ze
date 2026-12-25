package update

import (
	"testing"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: the end of a process clears its own cursors and no other: those of
// a process whose name begins with its name and a colon stay, and so do those
// of its copy in another network instance and those of the operator.
// PREVENTS: a process losing its cursors in the middle of a batch because
// another process ended, which makes its next command fail for want of
// attributes. The key was one text, "name:peer", cleared by the prefix "name:".
//
// MUTATION: in clearCursorsOf, compare the text id.process.Name()+":"+id.peer
// with the prefix process.Name()+":", or compare only the names of the keys.
func TestCursorCleanupStopsAtItsOwnProcess(t *testing.T) {
	const peer = "192.0.2.1"
	ended := cursorID{process: keytest.Default("name"), peer: peer}
	kept := map[string]cursorID{
		"a longer name":       {process: keytest.Default("name:x"), peer: peer},
		"another instance":    {process: keytest.Named("red", "name"), peer: peer},
		"the operator":        {process: instancekey.Key{}, peer: peer},
		"a peer of that text": {process: keytest.Default("other"), peer: "name:" + peer},
	}
	cursors.Store(ended, &parsedAttrs{})
	for _, id := range kept {
		cursors.Store(id, &parsedAttrs{})
	}
	t.Cleanup(func() {
		cursors.Delete(ended)
		for _, id := range kept {
			cursors.Delete(id)
		}
	})

	clearCursorsOf(ended.process)

	if _, ok := cursors.Load(ended); ok {
		t.Error("the cursor of the process that ended is still held")
	}
	for name, id := range kept {
		if _, ok := cursors.Load(id); !ok {
			t.Errorf("%s: its cursor was cleared with that of another process", name)
		}
	}
}

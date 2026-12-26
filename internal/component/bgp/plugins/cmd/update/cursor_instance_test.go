package update

import "testing"

// VALIDATES: the end of a process clears its own cursors and no other: those of
// a process whose name begins with its name and a colon stay, and so do those
// of the operator and of another process whose peer text begins with its name.
// PREVENTS: a process losing its cursors in the middle of a batch because
// another process ended, which makes its next command fail for want of
// attributes. The key was one text, "name:peer", cleared by the prefix "name:".
//
// MUTATION: in clearCursorsOf, compare the text id.process+":"+id.peer with the
// prefix process+":".
func TestCursorCleanupStopsAtItsOwnProcess(t *testing.T) {
	const peer = "192.0.2.1"
	ended := cursorID{process: "name", peer: peer}
	kept := map[string]cursorID{
		"a longer name":       {process: "name:x", peer: peer},
		"the operator":        {process: "", peer: peer},
		"a peer of that text": {process: "other", peer: "name:" + peer},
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

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestFindFieldInPeerKeyOnlyEntry checks the field search of a peer the
// printer wrote as its key line.
//
// VALIDATES: a key-only `peer A` line, and a `bgp peer A` line its container
// folded onto, hold no field, so the search answers 0 (the caller then marks
// the peer line); a peer block still answers its own field's line.
// PREVENTS: the brace count staying at zero after `peer A`, so the scan runs
// into `peer B {` and marks peer B's line for peer A's error.
func TestFindFieldInPeerKeyOnlyEntry(t *testing.T) {
	lines := strings.Split("bgp {\n\tpeer A\n\tpeer B {\n\t\tdescription b\n\t}\n}", "\n")
	assert.Equal(t, 0, findFieldInPeer(lines, entryAddress{key: "A", written: "A"}, "description"),
		"peer A holds no description; line 4 is peer B's")
	assert.Equal(t, 4, findFieldInPeer(lines, entryAddress{key: "B", written: "B"}, "description"))

	folded := strings.Split("bgp peer A\nsystem {\n\tdescription s\n}", "\n")
	assert.Equal(t, 0, findFieldInPeer(folded, entryAddress{key: "A", written: "A"}, "description"),
		"the folded bgp line is the whole peer")

	// `peer A1` also holds the needle `peer A`; the search goes on to A's block.
	prefixed := strings.Split("bgp {\n\tpeer A1\n\tpeer A {\n\t\tdescription a\n\t}\n}", "\n")
	assert.Equal(t, 4, findFieldInPeer(prefixed, entryAddress{key: "A", written: "A"}, "description"))
}

// TestFindFieldLineFoldedBlock checks the field search of a block the printer
// wrote on one line.
//
// VALIDATES: `bgp router-id 192.0.2.1` answers its own line for router-id and
// 0 for a field it does not carry; `bgp peer A` answers 0; a block answers the
// field's line at depth 1.
// PREVENTS: the scan running past the folded line into the next top-level
// block, which marks a line of another section for a bgp error.
func TestFindFieldLineFoldedBlock(t *testing.T) {
	routerID := strings.Split("bgp router-id 192.0.2.1\nsystem {\n\tlocal-as 1\n}", "\n")
	assert.Equal(t, 1, findFieldLine(routerID, "bgp", "router-id"))
	assert.Equal(t, 0, findFieldLine(routerID, "bgp", "local-as"),
		"line 3 is system's, not bgp's")
	assert.Equal(t, 3, findFieldLine(routerID, "system", "local-as"),
		"a folded bgp line before it must not hide another block's field")

	peer := strings.Split("bgp peer A\nsystem {\n\trouter-id 192.0.2.1\n}", "\n")
	assert.Equal(t, 0, findFieldLine(peer, "bgp", "router-id"))

	block := strings.Split("bgp {\n\trouter-id 192.0.2.1\n}", "\n")
	assert.Equal(t, 2, findFieldLine(block, "bgp", "router-id"))
}

// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: validator.go — findErrorLine, findFoldedFieldInPeer
// Related: validator_fold_test.go — the folded block and the key-only entry

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// TestValueErrorUnderAFoldedContainer checks the line of a value error whose
// leaf sits in a container the screen folds onto one line.
//
// VALIDATES: a value error at bgp/peer/timer/receive-hold-time, written
// `timer receive-hold-time 2` inside the peer block, is placed on that line,
// the way findFieldLine places a folded `bgp router-id 192.0.2.1`; a missing
// field is still marked on the peer header.
// PREVENTS: the search matching only a line that starts with the field, so
// the error of the folded statement falls back to the peer header and reads
// as a fault of the whole peer.
func TestValueErrorUnderAFoldedContainer(t *testing.T) {
	peer := entryAddress{key: "A", written: "A"}
	lines := strings.Split("bgp {\n\tpeer A {\n\t\tdescription a\n\t\ttimer receive-hold-time 2\n\t}\n}", "\n")
	const path = "bgp/peer/timer/receive-hold-time"

	line := findErrorLine(lines, peer, path, yang.ErrTypeRange)
	assert.Equal(t, 4, line, "the error belongs on the folded line, not on the peer header (line 2)")
	assert.Equal(t, 2, findErrorLine(lines, peer, path, yang.ErrTypeMissing))

	block := strings.Split("bgp {\n\tpeer A {\n\t\ttimer {\n\t\t\treceive-hold-time 2\n\t\t}\n\t}\n}", "\n")
	assert.Equal(t, 4, findErrorLine(block, peer, path, yang.ErrTypeRange), "the field on its own line still answers")
}

// TestFoldedValueErrorNamesItsOwnContainer checks two folded lines that end
// on a leaf of the same name.
//
// VALIDATES: with `local ip 192.0.2.9` and `remote ip 192.0.2.1` in one
// block, an error at .../local/ip is placed on the first line and one at
// .../remote/ip on the second; an error on a leaf the block writes on no
// line is placed on the peer header.
// PREVENTS: the folded match keyed on the leaf name alone, which puts the
// error of the second ip, or of an ip the peer inherits from its group, on
// the first line that ends on an ip.
func TestFoldedValueErrorNamesItsOwnContainer(t *testing.T) {
	peer := entryAddress{key: "A", written: "A"}
	lines := strings.Split("bgp {\n\tpeer A {\n\t\tconnection {\n\t\t\tlocal ip 192.0.2.9\n\t\t\tremote ip 192.0.2.1\n\t\t}\n\t}\n}", "\n")

	assert.Equal(t, 4, findErrorLine(lines, peer, "bgp/peer/connection/local/ip", yang.ErrTypeType))
	assert.Equal(t, 5, findErrorLine(lines, peer, "bgp/peer/connection/remote/ip", yang.ErrTypeType))
	assert.Equal(t, 2, findErrorLine(lines, peer, "bgp/peer/connection/md5/ip", yang.ErrTypeType),
		"no line of the block holds an ip under md5, so the peer header is marked")
	assert.Equal(t, 2, findErrorLine(lines, peer, "bgp/peer/timer/receive-hold-time", yang.ErrTypeRange),
		"a field the block does not write is marked on the peer header")
}

// TestFindFoldedFieldInPeer checks what the folded match accepts and what it
// leaves alone.
//
// VALIDATES: the folded line is the container and its one statement, so a
// field the line does not hold answers 0, a line that opens a block folds
// nothing, and a line of the peer written after this one is not searched.
// PREVENTS: the folded match taking a line of another statement: a block
// header, or a line of another peer.
func TestFindFoldedFieldInPeer(t *testing.T) {
	peer := entryAddress{key: "A", written: "A"}

	folded := strings.Split("bgp {\n\tpeer A {\n\t\ttimer receive-hold-time 2\n\t}\n}", "\n")
	assert.Equal(t, 3, findFoldedFieldInPeer(folded, peer, "timer", "receive-hold-time"))
	assert.Equal(t, 0, findFoldedFieldInPeer(folded, peer, "timer", "send-hold-time"))
	assert.Equal(t, 0, findFoldedFieldInPeer(folded, peer, "", "receive-hold-time"),
		"a path of one segment names no container")
	assert.Equal(t, 0, findFieldInPeer(folded, peer, "receive-hold-time"),
		"the search by first word still answers only a line that starts with the field")

	// `timer receive-hold-time {` opens a block: it is an entry's header, not
	// a container folded onto its statement.
	opens := strings.Split("bgp {\n\tpeer A {\n\t\ttimer receive-hold-time {\n\t\t\tdescription a\n\t\t}\n\t}\n}", "\n")
	assert.Equal(t, 0, findFoldedFieldInPeer(opens, peer, "timer", "receive-hold-time"))

	next := strings.Split("bgp {\n\tpeer A {\n\t\tdescription a\n\t}\n\tpeer B {\n\t\ttimer receive-hold-time 2\n\t}\n}", "\n")
	assert.Equal(t, 0, findFoldedFieldInPeer(next, peer, "timer", "receive-hold-time"), "line 6 is peer B's")
}

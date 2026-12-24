// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: bfd_row_fixture.go -- the barrier under test

package fixture

import (
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: the barrier reads the one row of its peer, refuses none and two, and reads back what
// it saved.
// PREVENTS: a .ci that compares the session of another network instance, or an empty row.
// MUTATION: answer rows[0] in findBFDRow.
func TestBFDRowIsTheOneOfItsPeer(t *testing.T) {
	const answer = `[{"peer":"192.0.2.1","state":"down","local-discriminator":1,"tx-packets":9,"rx-packets":8},` +
		`{"peer":"192.0.2.2","state":"up","local-discriminator":2,"tx-packets":7,"rx-packets":6}]`
	want := bfdRow{Peer: "192.0.2.2", State: "up", LocalDiscr: 2, TxPackets: 7, RxPackets: 6}
	got, err := findBFDRow(answer, "192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("row = %+v, want %+v", got, want)
	}
	file := filepath.Join(t.TempDir(), "row")
	if err := saveBFDRow(file, got); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadBFDRow(file)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != want {
		t.Errorf("loaded = %+v, want %+v", loaded, want)
	}
	for peer, text := range map[string]string{
		"192.0.2.3": answer,
		"192.0.2.1": strings.ReplaceAll(answer, "192.0.2.2", "192.0.2.1"),
		"not JSON":  "Error: no such command",
	} {
		if row, err := findBFDRow(text, peer); err == nil {
			t.Errorf("%s: row = %+v, want an error", peer, row)
		}
	}
}

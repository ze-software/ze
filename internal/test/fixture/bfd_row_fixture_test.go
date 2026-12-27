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

// VALIDATES: `<peer>@<network-instance>` disambiguates overlapping peer
// addresses across instances, and requireDistinctBFDDiscriminators accepts
// distinct non-zero discriminators while refusing identical or zero ones.
// PREVENTS: a multi-VRF test comparing the wrong instance's row or missing
// duplicate discriminators.
func TestBFDRowSelectsInstanceAndChecksDistinctDiscriminators(t *testing.T) {
	const answer = `[{"peer":"192.0.2.2","network-instance":"red","state":"up","local-discriminator":3,"tx-packets":10,"rx-packets":11},` +
		`{"peer":"192.0.2.2","network-instance":"default","state":"up","local-discriminator":4,"tx-packets":20,"rx-packets":21}]`

	red, err := findBFDRow(answer, "192.0.2.2@red")
	if err != nil {
		t.Fatalf("find red: %v", err)
	}
	if red.Instance != "red" || red.LocalDiscr != 3 {
		t.Fatalf("red = %+v, want instance red discr 3", red)
	}
	def, err := findBFDRow(answer, "192.0.2.2@default")
	if err != nil {
		t.Fatalf("find default: %v", err)
	}
	if def.Instance != "default" || def.LocalDiscr != 4 {
		t.Fatalf("def = %+v, want instance default discr 4", def)
	}
	if _, err := findBFDRow(answer, "192.0.2.2"); err == nil {
		t.Fatal("ambiguous bare peer should fail when two instances share the peer")
	}
	if err := requireDistinctBFDDiscriminators(answer, "192.0.2.2@red", "192.0.2.2@default"); err != nil {
		t.Fatalf("distinct discriminators refused: %v", err)
	}
	same := strings.Replace(answer, `"local-discriminator":4`, `"local-discriminator":3`, 1)
	if err := requireDistinctBFDDiscriminators(same, "192.0.2.2@red", "192.0.2.2@default"); err == nil {
		t.Fatal("identical discriminators must be refused")
	}
	zero := strings.Replace(answer, `"local-discriminator":4`, `"local-discriminator":0`, 1)
	if err := requireDistinctBFDDiscriminators(zero, "192.0.2.2@red", "192.0.2.2@default"); err == nil {
		t.Fatal("zero discriminator must be refused")
	}
}

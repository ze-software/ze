// Design: docs/contributing/spec-workflow.md -- immutable roadmap contract.
// Related: roadmap_test.go -- fixtureRepository and fixtureCommit, the isolated Git store

package roadmap

import (
	"encoding/json"
	"testing"
)

// TestRoadmapItemCarriesTheSubsystemRow proves the committed roadmap carries
// each spec's Subsystem row as its item's subsystem.
//
// VALIDATES: a committed spec whose header holds `| Subsystem | forwarding |`
// yields an item with Subsystem "forwarding", encoded under the
// kebab-case key "subsystem"; a spec with no such row yields "".
// PREVENTS: the roadmap snapshot the website reads dropping the component a
// spec names, so a release spec is shown as unassigned.
func TestRoadmapItemCarriesTheSubsystemRow(t *testing.T) {
	root := fixtureRepository(t)
	revision := fixtureCommit(t, root, map[string]string{
		"plan/release/fixes/spec-named.md":   fixtureCurrentSpec("Named", "design", "-", "P1") + "| Subsystem | forwarding |\n",
		"plan/release/fixes/spec-unnamed.md": fixtureCurrentSpec("Unnamed", "design", "-", "P1"),
	})
	snapshot, err := Collect(t.Context(), root, revision)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"named": "forwarding", "unnamed": ""}
	if len(snapshot.Items) != len(want) {
		t.Fatalf("items = %d, want %d", len(snapshot.Items), len(want))
	}
	for _, item := range snapshot.Items {
		expected, listed := want[item.Name]
		if !listed {
			t.Errorf("unexpected item %q", item.Name)
			continue
		}
		if item.Subsystem != expected {
			t.Errorf("the subsystem of %s = %q, want %q", item.Name, item.Subsystem, expected)
		}
		raw, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatal(err)
		}
		encoded, present := record["subsystem"]
		if !present {
			t.Errorf("the item of %s has no subsystem key: %s", item.Name, raw)
			continue
		}
		if encoded != expected {
			t.Errorf("the encoded subsystem of %s = %v, want %q", item.Name, encoded, expected)
		}
	}
}

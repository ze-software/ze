// Design: docs/architecture/command-ownership.md -- YANG as data, generated glue wires it in.
// Related: sources.go -- IsDaemonModule and DaemonSchemaPackages, which share one rule

package yangglue

import (
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: over every YANG file of this checkout, the rule that judges a path
// names exactly the directories the walk of the disk answers.
// PREVENTS: the two giving different answers about which module Ze ships.
func TestIsDaemonModuleAgreesWithTheWalkOverThisCheckout(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find the checkout: %v", err)
	}
	want, err := DaemonSchemaPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("the walk found no schema package, so there is nothing to agree with")
	}

	shipped := make(map[string]bool)
	refused := 0
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative := relativeTo(root, filename)
		if IsDaemonModule(relative) {
			shipped[path.Dir(relative)] = true
			return nil
		}
		if strings.HasSuffix(relative, ".yang") {
			refused++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(shipped)); !slices.Equal(got, want) {
		t.Fatalf("the paths name %q\nthe walk names %q", got, want)
	}
	if refused == 0 {
		t.Fatal("no YANG file was refused, so the fixtures and the migration schema were not judged")
	}
}

// VALIDATES: each kind of place that holds YANG is judged from its path.
// PREVENTS: a test plugin, a fixture or the ExaBGP schema reading as a setting.
func TestIsDaemonModuleJudgesThePathAlone(t *testing.T) {
	for filename, want := range map[string]bool{
		bootstrapSchema: true,
		bgpSchema:       true,
		"internal/plugins/removed/yang/ze-removed-conf.yang": true,
		migrationSchema: false,
		"internal/test/plugins/fakel2tp/yang/ze-fakel2tp-cmd.yang":      false,
		"internal/test/other/yang/ze-other.yang":                        false,
		"internal/component/config/yang/ze-registry.yang":               false,
		"internal/component/config/testdata/yang/ze-fixture-conf.yang":  false,
		"internal/component/thing/yang/nested/yang/ze-nested-conf.yang": false,
		"internal/component/thing/ze-thing-conf.yang":                   false,
		"internal/component/bgp/yang/register.go":                       false,
		"vendor/example.test/internal/component/bgp/yang/ze-bgp.yang":   false,
		"yang/ze-top.yang": false,
		"internal/component/config/yang/coreyang/testdata/yang/ze-fixture.yang": false,
	} {
		if got := IsDaemonModule(filename); got != want {
			t.Errorf("IsDaemonModule(%q) = %t, want %t", filename, got, want)
		}
	}
}

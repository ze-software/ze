package docreach

import (
	"os"
	"path/filepath"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: every comparison page of this checkout is mapped to a data file
// it holds, the one whose manifest row names its data by a constant included.
// PREVENTS: a page whose data moves unseen after the manifest is rewritten.
func TestComparisonDataReadsThisCheckout(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))) //nolint:gosec // a file of this checkout
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	data, err := ComparisonData(read(ManifestFile), read(ManifestConstantsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"website/compare/bgp.md", "website/compare/igp.md", "website/compare/nos.md", "website/compare/bgp/policy.md", "website/compare/nos/routing.md"} {
		file, mapped := data[page]
		if !mapped {
			t.Errorf("%s has no data file in %v", page, data)
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Errorf("%s: %v", page, err)
		}
	}
}

// VALIDATES: a row whose data name cannot be read is an error.
// PREVENTS: that page read as unchanged when only its data changed.
func TestComparisonDataRefusesANameItCannotRead(t *testing.T) {
	const manifest = "package site\n\nvar pages = []row{{Source: \"website/compare/igp.md\", Comparison: comparisonIGP}}\n"
	if data, err := ComparisonData(manifest, ""); err == nil {
		t.Errorf("accepted as %v", data)
	}
}

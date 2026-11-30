package site

import (
	"os"
	"path/filepath"
	"testing"
)

// TestADatedUpdateReportKeepsTheFiguresOfItsDay builds an artifact whose live
// facts equal the figures a dated update report printed on its day. The report
// is history, so the guard leaves it alone, while the same sentence on the
// changes index, which is not dated, is still refused.
func TestADatedUpdateReportKeepsTheFiguresOfItsDay(t *testing.T) {
	output := t.TempDir()
	page := "<!doctype html><html><head><title>t</title></head><body><main><p>Ze answers 490 commands.</p></main></body></html>"
	files := map[string]string{
		"data/site-facts.json":                  `{"cli_commands":490}`,
		"project/changes/2026-11-23/index.html": page,
		"project/changes/index.html":            page,
	}
	for name, content := range files {
		path := filepath.Join(output, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := plainFiguresOfArtifact(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Page != "project/changes/index.html" {
		t.Errorf("the guard found %+v, want one figure, on project/changes/index.html only", findings)
	}
}

// TestOnlyADatedReportPageIsHistory pins what counts as a dated report.
func TestOnlyADatedReportPageIsHistory(t *testing.T) {
	for page, want := range map[string]bool{
		"project/changes/2026-11-23/index.html": true,
		"project/changes/index.html":            false,
		"project/changes/2026-11-23/other.html": false,
		"project/changes/latest/index.html":     false,
		"quality/2026-11-23/index.html":         false,
	} {
		if got := datedUpdateReport(page); got != want {
			t.Errorf("datedUpdateReport(%q) = %v, want %v", page, got, want)
		}
	}
}

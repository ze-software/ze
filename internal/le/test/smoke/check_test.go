// VALIDATES: AC-1 and AC-2 -- CheckFixtures refuses a registered plugin without
// <package>/testdata/smoke.ci and refuses a fixture with an empty or
// whitespace-only # smoke-opt-out: reason.
// PREVENTS: a registered plugin shipping without smoke coverage or silencing
// the fixture check with a blank opt-out directive.
package testsmoke

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSmokeCheckRefusesPluginWithoutFixture(t *testing.T) {
	pkgDir := t.TempDir()
	entry := PluginEntry{
		Name:        "example-missing",
		PackagePath: "github.com/ze-software/ze/internal/plugins/examplemissing",
		PackageDir:  pkgDir,
	}

	report, err := CheckFixtures([]PluginEntry{entry})
	if err != nil {
		t.Fatalf("CheckFixtures returned unexpected error: %v", err)
	}
	if report.OK {
		t.Fatalf("CheckFixtures.OK = true for plugin without smoke.ci, want false")
	}
	if report.ExitCode() == 0 {
		t.Fatalf("CheckFixtures.ExitCode() = 0, want non-zero")
	}
	if len(report.Missing) != 1 {
		t.Fatalf("len(report.Missing) = %d, want 1", len(report.Missing))
	}

	got := report.Missing[0]
	wantPath := filepath.Join(pkgDir, "testdata", "smoke.ci")
	if got.Plugin != entry.Name {
		t.Errorf("Missing[0].Plugin = %q, want %q", got.Plugin, entry.Name)
	}
	if got.PackagePath != entry.PackagePath {
		t.Errorf("Missing[0].PackagePath = %q, want %q", got.PackagePath, entry.PackagePath)
	}
	if got.ExpectedPath != wantPath {
		t.Errorf("Missing[0].ExpectedPath = %q, want %q", got.ExpectedPath, wantPath)
	}

	text := report.Text()
	for _, want := range []string{entry.Name, entry.PackagePath, wantPath} {
		if !strings.Contains(text, want) {
			t.Errorf("CheckReport.Text() missing %q:\n%s", want, text)
		}
	}
}

func TestSmokeCheckRefusesEmptyOptOutReason(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "empty-reason", content: "# smoke-opt-out:\n"},
		{name: "whitespace-reason", content: "# smoke-opt-out:   \t  \n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkgDir := t.TempDir()
			fixtureDir := filepath.Join(pkgDir, "testdata")
			if err := os.MkdirAll(fixtureDir, 0o750); err != nil {
				t.Fatalf("create testdata dir: %v", err)
			}
			fixturePath := filepath.Join(fixtureDir, "smoke.ci")
			if err := os.WriteFile(fixturePath, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write smoke.ci: %v", err)
			}

			entry := PluginEntry{
				Name:        "example-optout",
				PackagePath: "github.com/ze-software/ze/internal/plugins/exampleoptout",
				PackageDir:  pkgDir,
			}
			report, err := CheckFixtures([]PluginEntry{entry})
			if err != nil {
				t.Fatalf("CheckFixtures returned unexpected error: %v", err)
			}
			if report.OK {
				t.Fatalf("CheckFixtures.OK = true for empty opt-out, want false")
			}
			if report.ExitCode() == 0 {
				t.Fatalf("CheckFixtures.ExitCode() = 0, want non-zero")
			}
			if len(report.InvalidOptOuts) != 1 {
				t.Fatalf("len(report.InvalidOptOuts) = %d, want 1", len(report.InvalidOptOuts))
			}
			if report.InvalidOptOuts[0].FixturePath != fixturePath {
				t.Errorf("InvalidOptOuts[0].FixturePath = %q, want %q", report.InvalidOptOuts[0].FixturePath, fixturePath)
			}
			if !strings.Contains(report.Text(), fixturePath) {
				t.Errorf("CheckReport.Text() does not name fixture path %q:\n%s", fixturePath, report.Text())
			}
		})
	}
}

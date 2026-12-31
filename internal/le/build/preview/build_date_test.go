// VALIDATES: both targets and the checked preview use the UTC day preparation starts.
// PREVENTS: a build of yesterday's commit reusing yesterday's nightly version.
package buildpreview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
)

func TestPreviewUsesUTCStartAcrossMidnight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root, inputs := fixture(t)
		checkout, err := inputs.source(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		checkout.Dirty = false
		checkout.BuildDate = "2026-12-18T18:33:12Z"

		// Advance the virtual clock to Saturday of ISO week 51. Reading
		// the inputs crosses midnight before the first binary is built.
		start := time.Date(2026, time.December, 19, 23, 59, 59, 0, time.UTC)
		time.Sleep(time.Until(start))
		const wantVersion = "nightly-26.51.60"
		wantDate := start.Format(time.RFC3339)
		deps := realDependencies()
		deps.source = func(context.Context, string) (Source, error) {
			time.Sleep(time.Second)
			return checkout, nil
		}
		deps.vpp = inputs.vpp
		deps.build = func(_ context.Context, _ string, build buildcompile.DaemonBuild) error {
			if build.Version != wantVersion {
				t.Fatalf("%s version = %s, want %s", build.Arch, build.Version, wantVersion)
			}
			if build.Date != wantDate {
				t.Fatalf("%s build date = %s, want %s", build.Arch, build.Date, wantDate)
			}
			if build.Commit != checkout.Commit {
				t.Fatalf("%s commit = %s, want %s", build.Arch, build.Commit, checkout.Commit)
			}
			return os.WriteFile(build.Output, fixtureBinary(build), 0o755)
		}
		deps.inspect = inputs.inspect
		deps.completions = inputs.completions
		output := filepath.Join(t.TempDir(), "preview")
		if _, err := prepare(t.Context(), root, output, false, 0, deps); err != nil {
			t.Fatal(err)
		}
		checked, err := check(output, deps.inspect)
		if err != nil {
			t.Fatal(err)
		}
		if checked.Version != wantVersion {
			t.Errorf("checked version = %s, want %s", checked.Version, wantVersion)
		}
		if checked.Source.BuildDate != wantDate {
			t.Errorf("checked build date = %s, want %s", checked.Source.BuildDate, wantDate)
		}
		if checked.Source.Commit != checkout.Commit {
			t.Errorf("checked commit = %s, want %s", checked.Source.Commit, checkout.Commit)
		}
	})
}

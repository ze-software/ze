// VALIDATES: a prepared preview binds its exact inputs and both Linux targets.
// PREVENTS: mislabeled previews, partial publication and undetected corruption.
package buildpreview

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

func put(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSelectedInputIdentityIncludesNewRuntimeSource(t *testing.T) {
	root := t.TempDir()
	put(t, root, "cmd/ze/main.go", "original")
	put(t, root, "cmd/ze/new_runtime.go", "untracked runtime")
	put(t, root, "private.env", "secret")
	paths := []string{"cmd/ze/new_runtime.go", "cmd/ze/main.go"}
	_, first, err := fingerprintInputs(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "private.env", "new secret")
	_, unchanged, err := fingerprintInputs(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	if first != unchanged {
		t.Fatal("an unrelated secret entered source identity")
	}
	put(t, root, "cmd/ze/new_runtime.go", "changed runtime")
	inputs, changed, err := fingerprintInputs(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	if first == changed {
		t.Fatal("new runtime input was omitted")
	}
	if len(inputs) != 2 || inputs[0].Path != "cmd/ze/main.go" {
		t.Fatalf("inputs = %#v", inputs)
	}
	if _, _, err := fingerprintInputs(root, []string{"../escape"}); err == nil {
		t.Fatal("escaping input admitted")
	}
	if err := os.Symlink(filepath.Join(root, "private.env"), filepath.Join(root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fingerprintInputs(root, []string{"linked.go"}); err == nil {
		t.Fatal("symlink input admitted")
	}
}

func fixtureLicense(t *testing.T, root string) Input {
	t.Helper()
	sum, err := fileSum(filepath.Join(root, "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	return Input{Path: "LICENSE", SHA256: sum}
}

func fixture(t *testing.T) (string, dependencies) {
	t.Helper()
	root := t.TempDir()
	put(t, root, "LICENSE", "GPL source license")
	put(t, root, "vendor/modules.txt", fixtureModules)
	fixturePin(t, root)
	start := time.Date(2026, time.November, 11, 0, 0, 0, 0, time.UTC)
	source := Source{Commit: strings.Repeat("a", 40), Dirty: true, BuildDate: start.Format(time.RFC3339), Toolchain: "go1.27.2", Tags: []string{"ze_core", "ze_distro", "ze_bgp", "ze_vpp_runtime"}, VPP: fixtureVPP(t), Inputs: []Input{{Path: "cmd/ze/main.go", SHA256: strings.Repeat("b", 64)}}}
	source.Inputs = append(source.Inputs, fixtureModuleInput(t, root), fixtureLicense(t, root), fixturePinInput(t, root))
	source.Digest = sourceDigest(inputDigest(source.Inputs), source.Toolchain, source.Tags)
	deps := dependencies{
		now:    func() time.Time { return start },
		source: func(context.Context, string) (Source, error) { return source, nil },
		vpp:    fixtureStage,
		build: func(_ context.Context, _ string, build buildcompile.DaemonBuild) error {
			// 2026-11-11 is Wednesday of ISO week 46: the day's first nightly.
			if build.Version != "nightly-26.46.30-dirty" || build.Commit != source.Commit || build.Date != source.BuildDate {
				t.Fatalf("wrong identity %s %s %s", build.Version, build.Commit, build.Date)
			}
			return os.WriteFile(build.Output, fixtureBinary(build), 0o755)
		},
		inspect: func(string, string, Source, string) error { return nil },
		completions: func(context.Context, string, string, string, Source) (buildrelease.PackageCompletions, error) {
			return fixtureCompletions(), nil
		},
	}
	return root, deps
}

// versionOf names source as prepare does for the day's first build.
func versionOf(t *testing.T, source Source) string {
	t.Helper()
	name, err := previewVersion(source, 0)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// VALIDATES: a preview build is named nightly-YY.WW.DR from its UTC build
// day, the release name docs/contributing/releasing.md defines, with the
// requested release digit and -dirty for an uncommitted tree, and carries
// no commit; the checker reads the digit back from the name.
// PREVENTS: a name that hides the build day, a second date formatter beside
// zeversion.DayRelease, and an index or date no release name can carry
// being accepted.
func TestPreviewVersionNamesTheBuildDay(t *testing.T) {
	const commit = "cc0347c5011aa9253dd53c85257cad0dbc7a0671"
	for _, tc := range []struct {
		date  string
		dirty bool
		index int
		want  string
	}{
		{"2026-12-17T00:21:18Z", false, 0, "nightly-26.51.40"},
		{"2026-12-17T00:21:18Z", true, 0, "nightly-26.51.40-dirty"},
		{"2026-12-17T00:21:18Z", false, 1, "nightly-26.51.41"},
		// Friday 1 January 2027 lies in ISO week 53 of 2026.
		{"2027-01-01T03:00:00Z", false, 0, "nightly-26.53.50"},
	} {
		source := Source{Commit: commit, Dirty: tc.dirty, BuildDate: tc.date}
		got, err := previewVersion(source, tc.index)
		if err != nil {
			t.Fatalf("%s index %d: %v", tc.date, tc.index, err)
		}
		if got != tc.want {
			t.Fatalf("%s dirty=%v index %d named %q, want %q", tc.date, tc.dirty, tc.index, got, tc.want)
		}
		if strings.Contains(got, commit[:12]) {
			t.Fatalf("version %q carries the commit", got)
		}
		index, err := versionIndex(got)
		if err != nil {
			t.Fatalf("%q: %v", got, err)
		}
		if index != tc.index {
			t.Fatalf("%q read back index %d, want %d", got, index, tc.index)
		}
	}
	source := Source{Commit: commit, BuildDate: "2026-12-17T00:21:18Z"}
	if _, err := previewVersion(source, 10); err == nil {
		t.Fatal("release index 10 accepted")
	}
	if _, err := previewVersion(Source{Commit: commit, BuildDate: "17 December 2026"}, 0); err == nil {
		t.Fatal("a build date that is not RFC 3339 accepted")
	}
	for _, name := range []string{"preview-cc0347c5011a-3f641ae780c0", "nightly-26.51.4", "nightly-26.51.80"} {
		if _, err := versionIndex(name); err == nil {
			t.Fatalf("version %q accepted", name)
		}
	}
}

func TestPrepareAndCheckBindBothTargetsAndRejectTampering(t *testing.T) {
	root, deps := fixture(t)
	out := filepath.Join(t.TempDir(), "preview")
	manifest, err := prepare(context.Background(), root, out, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Channel != "preview" {
		t.Fatalf("manifest channel = %q, want preview", manifest.Channel)
	}
	if manifest.Published {
		t.Fatal("preview marked as published")
	}
	if len(manifest.Artifacts) != fixtureArtifacts {
		t.Fatalf("manifest contains %d artifacts, want %d", len(manifest.Artifacts), fixtureArtifacts)
	}
	if _, err := check(out, deps.inspect); err != nil {
		t.Fatal(err)
	}
	var binary string
	for _, artifact := range manifest.Artifacts {
		if artifact.Kind == "binary" && artifact.Arch == "arm64" {
			binary = artifact.File
		}
	}
	if binary == "" {
		t.Fatal("arm64 binary missing")
	}
	put(t, out, binary, "tampered")
	if _, err := check(out, deps.inspect); err == nil {
		t.Fatal("tampered binary accepted")
	}
	if _, err := prepare(context.Background(), root, out, false, 0, deps); err == nil {
		t.Fatal("existing output overwritten")
	}
}

// VALIDATES: each target carries the licence captured before compilation.
// PREVENTS: a later restoration hiding different licences in the two archives.
func TestPreviewRefusesTransientLicenseChange(t *testing.T) {
	root, deps := fixture(t)
	build := deps.build
	deps.build = func(ctx context.Context, root string, target buildcompile.DaemonBuild) error {
		license := "GPL source license"
		if target.Arch == archAMD64 {
			license = "temporary license"
		}
		put(t, root, "LICENSE", license)
		return build(ctx, root, target)
	}
	out := filepath.Join(t.TempDir(), "preview")
	if _, err := prepare(t.Context(), root, out, false, 0, deps); err == nil || !strings.Contains(err.Error(), "LICENSE") {
		t.Fatalf("expected refusal for a different archived LICENSE, got %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed preview left output behind: %v", err)
	}
}

// VALIDATES: the portable checker requires exactly one captured licence.
// PREVENTS: a missing or ambiguous input passing with fresh outer checksums.
func TestPreviewRequiresOneLicenseInput(t *testing.T) {
	root, deps := fixture(t)
	out := filepath.Join(t.TempDir(), "preview")
	manifest, err := prepare(t.Context(), root, out, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, 2} {
		source := &manifest.Source
		source.Inputs = source.Inputs[:2] // main.go and vendor/modules.txt
		for range count {
			source.Inputs = append(source.Inputs, fixtureLicense(t, root))
		}
		source.Digest = sourceDigest(inputDigest(source.Inputs), source.Toolchain, source.Tags)
		rewriteManifest(t, out, manifest)
		if _, err := check(out, deps.inspect); err == nil || !strings.Contains(err.Error(), "LICENSE") {
			t.Errorf("expected refusal for %d LICENSE inputs, got %v", count, err)
		}
	}
}

func TestSourceMovementRefusesACompletedBundle(t *testing.T) {
	root, deps := fixture(t)
	read := deps.source
	calls := 0
	deps.source = func(ctx context.Context, root string) (Source, error) {
		source, err := read(ctx, root)
		calls++
		if calls > 1 {
			source.Digest = strings.Repeat("c", 64)
		}
		return source, err
	}
	out := filepath.Join(t.TempDir(), "preview")
	if _, err := prepare(context.Background(), root, out, false, 0, deps); err == nil {
		t.Fatal("moving source accepted")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed bundle became available: %v", err)
	}
}

func TestGeneratedOutputDoesNotInvalidateSelectedInputs(t *testing.T) {
	root, deps := fixture(t)
	deps.build = func(_ context.Context, _ string, build buildcompile.DaemonBuild) error {
		if strings.HasSuffix(build.Version, "-dirty") {
			t.Fatal("clean starting source was labeled dirty")
		}
		return os.WriteFile(build.Output, fixtureBinary(build), 0o755)
	}
	read := deps.source
	calls := 0
	deps.source = func(ctx context.Context, root string) (Source, error) {
		source, err := read(ctx, root)
		calls++
		// An untracked output directory can change checkout dirtiness while
		// selected compiler inputs remain exactly the captured population.
		source.Dirty = calls > 1
		return source, err
	}
	manifest, err := prepare(t.Context(), root, filepath.Join(t.TempDir(), "preview"), false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Source.Dirty || strings.HasSuffix(manifest.Version, "-dirty") {
		t.Fatal("preview changed its captured starting identity")
	}
}

func TestArchivesHaveFixedHeadersAndOnlyPublicFiles(t *testing.T) {
	root, deps := fixture(t)
	first := filepath.Join(t.TempDir(), "one")
	second := filepath.Join(t.TempDir(), "two")
	a, err := prepare(context.Background(), root, first, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	b, err := prepare(context.Background(), root, second, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same source produced different manifests")
	}
	for _, artifact := range a.Artifacts {
		if artifact.Kind != "archive" {
			continue
		}
		x, err := os.ReadFile(filepath.Join(first, artifact.File))
		if err != nil {
			t.Fatal(err)
		}
		y, err := os.ReadFile(filepath.Join(second, artifact.File))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(x, y) {
			t.Fatal("archive contains wall-clock or destination identity")
		}
	}
}

func TestPreviewGrammarRefusesMissingOutput(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"check"}, {"run", "output", "x", "publish"}} {
		if _, code := Answer(args); code == 0 {
			t.Fatalf("accepted %v", args)
		}
	}
}

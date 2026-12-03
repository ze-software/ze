package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

func TestShort(t *testing.T) {
	Stamp("1.2.3", "2026-01-01")
	defer Stamp("dev", "unknown")

	got := Short()
	if got != "ze 1.2.3 (built 2026-01-01)" {
		t.Errorf("Short() = %q, want %q", got, "ze 1.2.3 (built 2026-01-01)")
	}
}

func TestExtended(t *testing.T) {
	Stamp("1.2.3", "2026-01-01")
	defer Stamp("dev", "unknown")

	got := Extended()
	if !strings.HasPrefix(got, "ze 1.2.3 (built 2026-01-01)") {
		t.Errorf("Extended() should start with short version, got:\n%s", got)
	}
	if !strings.Contains(got, "go:") {
		t.Errorf("Extended() should contain go version, got:\n%s", got)
	}
	if !strings.Contains(got, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Errorf("Extended() should contain os/arch, got:\n%s", got)
	}
}

func TestHTTPHeader(t *testing.T) {
	Stamp("1.2.3", "2026-01-01")
	defer Stamp("dev", "unknown")

	got := HTTPHeader()
	if !strings.HasPrefix(got, "ze/1.2.3 (") {
		t.Errorf("HTTPHeader() should start with ze/1.2.3, got %q", got)
	}
	if !strings.Contains(got, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Errorf("HTTPHeader() should contain os/arch, got %q", got)
	}
}

func TestCompareReleases(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"26.05.26", "26.05.26", 0},
		{"26.05.25", "26.05.26", -1},
		{"26.05.27", "26.05.26", 1},
		{"26.04.30", "26.05.01", -1},
		{"25.12.31", "26.01.01", -1},
		{"27.01.01", "26.12.31", 1},
	}
	for _, tc := range cases {
		if got := CompareReleases(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareReleases(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCompareReleasesUnparseable(t *testing.T) {
	if got := CompareReleases("dev", "26.05.26"); got != -1 {
		t.Errorf("unparseable a is infinitely old, want -1, got %d", got)
	}
	if got := CompareReleases("26.05.26", "dev"); got != 1 {
		t.Errorf("unparseable b is infinitely old, want 1, got %d", got)
	}
	if got := CompareReleases("dev", "dev"); got != 0 {
		t.Errorf("both unparseable should be equal, got %d", got)
	}
}

func TestIsValidRelease(t *testing.T) {
	if !IsValidRelease("26.05.26") {
		t.Error("26.05.26 should be valid")
	}
	if IsValidRelease("dev") {
		t.Error("dev should be invalid")
	}
	if IsValidRelease("") {
		t.Error("empty should be invalid")
	}
	if IsValidRelease("126.05.26") {
		t.Error("9-char should be invalid")
	}
}

// TestHTTPHeaderHidden checks the toggle every HTTP surface consults before it
// writes X-Ze-Version. The default answer is false, so an operator who says
// nothing keeps the banner.
//
// VALIDATES: the ze.hide-version key is registered in this package and reads
// as a boolean; the default preserves today's behavior.
// PREVENTS: a key typo that leaves the toggle unreachable, and a default that
// hides the banner nobody asked to hide.
func TestHTTPHeaderHidden(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "unset keeps the banner", value: "", want: false},
		{name: "false keeps the banner", value: "false", want: false},
		{name: "true hides the banner", value: "true", want: true},
		{name: "enabled hides the banner", value: "enabled", want: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(EnvKeyHideVersion, c.value)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			if got := HTTPHeaderHidden(); got != c.want {
				t.Errorf("HTTPHeaderHidden() with %q = %v, want %v", c.value, got, c.want)
			}
		})
	}
}

// TestBuildIdentityFields checks BuildIdentity returns structured provenance
// including stamped release metadata, Go runtime fields, and optional appliance
// image manifest data.
//
// VALIDATES: AC-4 -- BuildIdentity() exposes release, build-date, go, os, arch,
// and optional image manifest fields as a structured Identity value.
// PREVENTS: show system triage falling back to parsing multi-line version text
// or omitting stamped build and appliance provenance.
func TestBuildIdentityFields(t *testing.T) {
	prevRelease, prevDate := Release(), BuildDate()
	t.Cleanup(func() { Stamp(prevRelease, prevDate) })

	prevManifest := imageManifestPath
	t.Cleanup(func() { imageManifestPath = prevManifest })

	const (
		wantRelease   = "26.11.27"
		wantBuildDate = "2026-11-27T05:00:00Z"
	)
	Stamp(wantRelease, wantBuildDate)

	manifestDir := t.TempDir()
	manifestPath := filepath.Join(manifestDir, "build.json")
	manifestJSON := `{"appliance":"ze-router","timestamp":"2026-11-27T04:55:00Z","ze-version":"26.11.27","arch":"amd64","image":"ze-26.11.27.img","image-sha256":"deadbeef"}`
	if err := os.WriteFile(manifestPath, []byte(manifestJSON), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	t.Run("with image manifest", func(t *testing.T) {
		imageManifestPath = manifestPath

		got := BuildIdentity()
		if got.Release != wantRelease {
			t.Errorf("Release = %q, want %q", got.Release, wantRelease)
		}
		if got.BuildDate != wantBuildDate {
			t.Errorf("BuildDate = %q, want %q", got.BuildDate, wantBuildDate)
		}
		if !strings.HasPrefix(got.Go, "go") {
			t.Errorf("Go = %q, want prefix %q", got.Go, "go")
		}
		if got.OS != runtime.GOOS {
			t.Errorf("OS = %q, want %q", got.OS, runtime.GOOS)
		}
		if got.Arch != runtime.GOARCH {
			t.Errorf("Arch = %q, want %q", got.Arch, runtime.GOARCH)
		}
		if got.CGO != "" && got.CGO != "enabled" && got.CGO != "disabled" {
			t.Errorf("CGO = %q, want empty, enabled, or disabled", got.CGO)
		}
		if got.Image == nil {
			t.Fatalf("Image = nil, want manifest from %s", manifestPath)
		}
		if got.Image.Image != "ze-26.11.27.img" {
			t.Errorf("Image.Image = %q, want %q", got.Image.Image, "ze-26.11.27.img")
		}
		if got.Image.Appliance != "ze-router" {
			t.Errorf("Image.Appliance = %q, want %q", got.Image.Appliance, "ze-router")
		}
		if got.Image.Timestamp != "2026-11-27T04:55:00Z" {
			t.Errorf("Image.Timestamp = %q, want %q", got.Image.Timestamp, "2026-11-27T04:55:00Z")
		}
		if got.Image.ZeVersion != wantRelease {
			t.Errorf("Image.ZeVersion = %q, want %q", got.Image.ZeVersion, wantRelease)
		}
		if got.Image.Arch != "amd64" {
			t.Errorf("Image.Arch = %q, want %q", got.Image.Arch, "amd64")
		}
		if got.Image.SHA256 != "deadbeef" {
			t.Errorf("Image.SHA256 = %q, want %q", got.Image.SHA256, "deadbeef")
		}

		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("marshal Identity: %v", err)
		}
		var wire map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("unmarshal Identity: %v", err)
		}
		if wire["build-date"] != wantBuildDate {
			t.Errorf("JSON build-date = %v, want %q", wire["build-date"], wantBuildDate)
		}
		if _, ok := wire["image"]; !ok {
			t.Errorf("JSON missing image field when manifest present: %s", raw)
		}
	})

	t.Run("without image manifest", func(t *testing.T) {
		imageManifestPath = filepath.Join(manifestDir, "missing.json")

		withoutImage := BuildIdentity()
		if withoutImage.Release != wantRelease {
			t.Errorf("Release = %q, want %q", withoutImage.Release, wantRelease)
		}
		if withoutImage.Image != nil {
			t.Errorf("Image = %+v when manifest missing, want nil", withoutImage.Image)
		}

		raw, err := json.Marshal(withoutImage)
		if err != nil {
			t.Fatalf("marshal Identity without image: %v", err)
		}
		var wire map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("unmarshal Identity without image: %v", err)
		}
		if _, ok := wire["image"]; ok {
			t.Errorf("JSON included image field when manifest absent: %s", raw)
		}
	})
}

// TestCompareReleasesDayCounter checks numerical ordering across YY.MM.DD and
// YY.MM.DD.N same-day counter releases, including multi-digit counters.
//
// VALIDATES: CompareReleases orders YY.MM.DD < YY.MM.DD.1 < YY.MM.DD.2 <
// YY.MM.DD.10 numerically rather than lexicographically.
// PREVENTS: lexicographical ordering bugs where 26.11.28.10 sorts older than
// 26.11.28.2 or same-day rebuilds fail downgrade checks.
func TestCompareReleasesDayCounter(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"26.11.28", "26.11.28.1", -1},
		{"26.11.28.1", "26.11.28", 1},
		{"26.11.28.1", "26.11.28.1", 0},
		{"26.11.28.1", "26.11.28.2", -1},
		{"26.11.28.2", "26.11.28.10", -1},
		{"26.11.28.10", "26.11.28.2", 1},
		{"26.11.28.99", "26.11.29", -1},
		{"26.11.29", "26.11.28.99", 1},
		{"dev", "26.11.28.1", -1},
		{"26.11.28.1", "dev", 1},
		{"26.11.28.0", "26.11.28", -1},
	}
	for _, tc := range cases {
		if got := CompareReleases(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareReleases(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// TestIsValidReleaseDayCounter checks acceptance and refusal of YY.MM.DD and
// YY.MM.DD.N release strings.
//
// VALIDATES: IsValidRelease accepts YY.MM.DD and YY.MM.DD.N (N >= 1, no leading
// zero) and refuses zero, leading zeros, empty suffixes, non-digits, 4-digit
// years, and v-prefixed strings.
// PREVENTS: malformed release strings entering update statements or sorting as
// valid releases.
func TestIsValidReleaseDayCounter(t *testing.T) {
	cases := []struct {
		v    string
		want bool
	}{
		{"26.11.28", true},
		{"26.11.28.1", true},
		{"26.11.28.2", true},
		{"26.11.28.10", true},
		{"26.11.28.123", true},
		{"26.11.28.0", false},
		{"26.11.28.01", false},
		{"26.11.28.", false},
		{"26.11.28.1a", false},
		{"26.11.28.1.2", false},
		{"2026.11.28", false},
		{"v26.11.28", false},
		{"ab.cd.ef", false},
		{"26.11.28.-1", false},
	}
	for _, tc := range cases {
		if got := IsValidRelease(tc.v); got != tc.want {
			t.Errorf("IsValidRelease(%q) = %v, want %v", tc.v, got, tc.want)
		}
	}
}

// TestFlavor checks that Flavor returns the build flavor matching the active
// compile-time build tags ("distro", "appliance", or "dev").
//
// VALIDATES: A-5 / AC-9 -- version.Flavor() accurately reflects ze_distro,
// ze_appliance, and default build tags.
// PREVENTS: flavor mismatch enforcement receiving an empty or wrong flavor
// string under any release or dev build tag.
func TestFlavor(t *testing.T) {
	want := "dev"
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key != "-tags" {
				continue
			}
			tags := strings.Split(s.Value, ",")
			if slices.Contains(tags, "ze_distro") {
				want = "distro"
			} else if slices.Contains(tags, "ze_appliance") {
				want = "appliance"
			}
		}
	}
	if got := Flavor(); got != want {
		t.Errorf("Flavor() = %q, want %q", got, want)
	}
}

// TestParseRelease validates strict CalVer parsing across AC-3, AC-4, and all
// numeric boundary rows (year 00-99, month 01-12, calendar day including leap
// years, and same-day counter 1-999 with no leading zero).
//
// VALIDATES: spec-release-build AC-3, AC-4, and Boundary Tests (year, month,
// day, leap year 28.02.29 vs non-leap 26.02.29, counter 1-999).
// PREVENTS: invalid calendar dates (99.99.99, 26.02.29, 26.13.01), counters
// above 999 or with leading zeros, four-digit years, or dev stamps passing as
// valid releases, or error messages omitting the expected form.
func TestParseRelease(t *testing.T) {
	valid := []struct {
		input   string
		year    int
		month   int
		day     int
		counter int
	}{
		// AC-3 examples.
		{"26.09.28", 26, 9, 28, 0},
		{"26.09.28.1", 26, 9, 28, 1},
		{"26.09.28.12", 26, 9, 28, 12},
		// Boundary: year 00 and 99.
		{"00.01.01", 0, 1, 1, 0},
		{"99.12.31", 99, 12, 31, 0},
		// Boundary: month 01 and 12.
		{"26.01.01", 26, 1, 1, 0},
		{"26.12.31", 26, 12, 31, 0},
		// Boundary: leap year vs non-leap February and 30-day months.
		{"00.02.29", 0, 2, 29, 0},
		{"28.02.29", 28, 2, 29, 0},
		{"26.02.28", 26, 2, 28, 0},
		{"26.04.30", 26, 4, 30, 0},
		// Boundary: counter 1 and 999.
		{"26.09.28.999", 26, 9, 28, 999},
		{"99.12.31.999", 99, 12, 31, 999},
	}
	for _, tc := range valid {
		t.Run("valid_"+tc.input, func(t *testing.T) {
			got, err := ParseRelease(tc.input)
			if err != nil {
				t.Fatalf("ParseRelease(%q) unexpected error: %v", tc.input, err)
			}
			if got.Year() != tc.year || got.Month() != tc.month || got.Day() != tc.day || got.Counter() != tc.counter {
				t.Errorf("ParseRelease(%q) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					tc.input, got.Year(), got.Month(), got.Day(), got.Counter(),
					tc.year, tc.month, tc.day, tc.counter)
			}
			if got.String() != tc.input {
				t.Errorf("ParseRelease(%q).String() = %q, want %q", tc.input, got.String(), tc.input)
			}
			if !IsValidRelease(tc.input) {
				t.Errorf("IsValidRelease(%q) = false, want true", tc.input)
			}
		})
	}

	invalid := []string{
		// AC-4 required refusals.
		"2026.09.28",
		"26.9.28",
		"26.09.28.0",
		"26.09.28.01",
		"26.13.01",
		"26.02.30",
		"v26.09.28",
		"26.09.28-1",
		// Boundary invalid below / above.
		"100.01.01",
		"26.00.01",
		"26.01.00",
		"26.02.29",
		"26.04.31",
		"26.01.32",
		"99.99.99",
		"00.00.01",
		"26.09.28.1000",
		// Non-release and malformed strings.
		"",
		"dev",
		"dev-26.12.03",
		"26.09.28.",
		"26.09.28.1.2",
		"26.09.28.1a",
	}
	for _, input := range invalid {
		t.Run("invalid_"+input, func(t *testing.T) {
			if _, err := ParseRelease(input); err == nil {
				t.Errorf("ParseRelease(%q) succeeded, want refusal", input)
			} else if !strings.Contains(err.Error(), "YY.MM.DD") {
				t.Errorf("ParseRelease(%q) error %q does not name expected form YY.MM.DD", input, err.Error())
			}
			if IsValidRelease(input) {
				t.Errorf("IsValidRelease(%q) = true, want false", input)
			}
		})
	}
}

// TestCompareReleasesNumeric checks numeric ordering across year, month, day,
// and same-day counter, plus AC-6 handling of older stamps and non-release strings.
//
// VALIDATES: spec-release-build AC-5 and AC-6.
// PREVENTS: lexicographic ordering mistakes (26.09.28.10 < 26.09.28.2),
// misordered absent counters, or dev-YY.MM.DD sorting as a real release.
func TestCompareReleasesNumeric(t *testing.T) {
	ordered := []string{
		"00.01.01",
		"26.02.28",
		"26.09.28",
		"26.09.28.1",
		"26.09.28.2",
		"26.09.28.10",
		"26.09.28.999",
		"26.09.29",
		"26.09.30",
		"26.10.01",
		"28.02.29",
		"99.12.31",
		"99.12.31.999",
	}
	for i := range ordered {
		if got := CompareReleases(ordered[i], ordered[i]); got != 0 {
			t.Errorf("CompareReleases(%q, %q) = %d, want 0", ordered[i], ordered[i], got)
		}
		for j := i + 1; j < len(ordered); j++ {
			if got := CompareReleases(ordered[i], ordered[j]); got != -1 {
				t.Errorf("CompareReleases(%q, %q) = %d, want -1", ordered[i], ordered[j], got)
			}
			if got := CompareReleases(ordered[j], ordered[i]); got != 1 {
				t.Errorf("CompareReleases(%q, %q) = %d, want 1", ordered[j], ordered[i], got)
			}
		}
	}

	// AC-6: dev, dev-YY.MM.DD, and unparseable strings sort oldest (-1).
	for _, unparseable := range []string{"", "dev", "dev-26.12.03", "26.02.29", "26.09.28.1000"} {
		if got := CompareReleases(unparseable, "00.01.01"); got != -1 {
			t.Errorf("CompareReleases(%q, 00.01.01) = %d, want -1", unparseable, got)
		}
		if got := CompareReleases("00.01.01", unparseable); got != 1 {
			t.Errorf("CompareReleases(00.01.01, %q) = %d, want 1", unparseable, got)
		}
		if got := CompareReleases(unparseable, "dev"); got != 0 {
			t.Errorf("CompareReleases(%q, dev) = %d, want 0", unparseable, got)
		}
	}
}

// TestCommitStamp verifies that SetCommit populates Commit, BuildIdentity,
// Short, Extended, and HTTPHeader under -buildvcs=false, truncating to 12 chars
// and falling back to vcs.revision from debug.ReadBuildInfo when unset.
//
// VALIDATES: spec-release-build AC-10.
// PREVENTS: reproducible release builds built with -buildvcs=false reporting
// "unknown" commit or losing stamped commit identity across ze version and
// BuildIdentity.
func TestCommitStamp(t *testing.T) {
	prevRelease, prevDate := Release(), BuildDate()
	mu.RLock()
	prevCommit := commit
	mu.RUnlock()
	t.Cleanup(func() {
		Stamp(prevRelease, prevDate)
		SetCommit(prevCommit)
	})

	Stamp("26.11.28", "2026-11-28T12:34:56Z")
	SetCommit("")

	// Fallback to debug.ReadBuildInfo when stamped commit is unset.
	fallbackRev, fallbackMod := resolvedCommit(info{commit: "fedcba987654", modified: true})
	if fallbackRev != "fedcba987654" || !fallbackMod {
		t.Errorf("resolvedCommit(unset) = (%q, %v), want (fedcba987654, true)", fallbackRev, fallbackMod)
	}
	if Short() != "ze 26.11.28 (built 2026-11-28T12:34:56Z)" {
		t.Errorf("Short() without stamped commit = %q", Short())
	}
	if readInfo().commit == "" && Commit() != "unknown" {
		t.Errorf("Commit() with neither stamp nor vcs.revision = %q, want unknown", Commit())
	}

	// Stamped commit (40-char input truncated to 12) wins over vcs.revision.
	SetCommit("0123456789abcdef0123456789abcdef01234567")
	const wantCommit = "0123456789ab"

	if got := Commit(); got != wantCommit {
		t.Errorf("Commit() = %q, want %q", got, wantCommit)
	}
	stampedRev, stampedMod := resolvedCommit(info{commit: "fedcba987654", modified: true})
	if stampedRev != wantCommit || stampedMod {
		t.Errorf("resolvedCommit(stamped) = (%q, %v), want (%q, false)", stampedRev, stampedMod, wantCommit)
	}
	id := BuildIdentity()
	if id.Release != "26.11.28" || id.Commit != wantCommit || id.BuildDate != "2026-11-28T12:34:56Z" || id.Modified {
		t.Errorf("BuildIdentity() = %+v, want release=26.11.28 commit=%s build-date=2026-11-28T12:34:56Z modified=false", id, wantCommit)
	}
	if got := Short(); got != "ze 26.11.28 "+wantCommit+" (built 2026-11-28T12:34:56Z)" {
		t.Errorf("Short() = %q, want commit and build date included", got)
	}
	ext := Extended()
	if !strings.Contains(ext, "  commit:   "+wantCommit+"\n") {
		t.Errorf("Extended() missing stamped commit line:\n%s", ext)
	}
	if !strings.Contains(HTTPHeader(), wantCommit) {
		t.Errorf("HTTPHeader() = %q, want commit %q", HTTPHeader(), wantCommit)
	}

	// Clearing via "unknown" restores fallback behavior.
	SetCommit("unknown")
	clearedRev, clearedMod := resolvedCommit(info{commit: "fedcba987654", modified: false})
	if clearedRev != "fedcba987654" || clearedMod {
		t.Errorf("resolvedCommit after SetCommit(unknown) = (%q, %v), want (fedcba987654, false)", clearedRev, clearedMod)
	}
}

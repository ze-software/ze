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
	"time"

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
// PREVENTS: show system diagnostics falling back to parsing multi-line version text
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

// TestParseRelease validates strict YY.WW.DR parsing: fields, length, dots,
// digits, the ISO week bound of each ISO year, the weekday 1-7 and the release
// digit 0-9.
//
// VALIDATES: a release name is exactly 8 characters with dots at index 2 and 5;
// WW runs from 01 to the last ISO week of its ISO year (53 for 2026, 2020 and
// 2004, 52 for 2027 and 2000); D is the ISO weekday 1 (Monday) to 7 (Sunday);
// R is 0 (the day's nightly) to 9; String round-trips.
// PREVENTS: week 00, week 53 of a 52-week year, weekday 0, 8 or 9, the
// superseded YY.MM.DD.N form, a v prefix, a four-digit year, or a dev stamp
// passing as a release, or an error that omits the expected form.
func TestParseRelease(t *testing.T) {
	valid := []struct {
		input   string
		year    int
		week    int
		weekday int
		index   int
	}{
		{"26.50.30", 26, 50, 3, 0},
		{"26.50.31", 26, 50, 3, 1},
		{"26.01.10", 26, 1, 1, 0},
		{"26.01.79", 26, 1, 7, 9},
		{"00.01.10", 0, 1, 1, 0},
		{"00.52.79", 0, 52, 7, 9},
		{"99.52.79", 99, 52, 7, 9},
		// 53-week ISO years.
		{"26.53.10", 26, 53, 1, 0},
		{"20.53.47", 20, 53, 4, 7},
		{"04.53.79", 4, 53, 7, 9},
		{"27.52.11", 27, 52, 1, 1},
	}
	for _, tc := range valid {
		t.Run("valid_"+tc.input, func(t *testing.T) {
			got, err := ParseRelease(tc.input)
			if err != nil {
				t.Fatalf("ParseRelease(%q) unexpected error: %v", tc.input, err)
			}
			if got.Year() != tc.year || got.Week() != tc.week || got.Weekday() != tc.weekday || got.Index() != tc.index {
				t.Errorf("ParseRelease(%q) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					tc.input, got.Year(), got.Week(), got.Weekday(), got.Index(),
					tc.year, tc.week, tc.weekday, tc.index)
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
		// Week 00, and week 53 of a 52-week ISO year.
		"26.00.10",
		"27.53.10",
		"00.53.10",
		"26.54.10",
		"26.99.10",
		// Weekday 0, 8 and 9.
		"26.50.00",
		"26.50.09",
		"26.50.80",
		"26.50.85",
		"26.50.99",
		// Wrong length: 7, 9 and 10 characters.
		"26.50.3",
		"26.5.30",
		"126.50.30",
		"26.50.300",
		"26.50.30.1",
		"2026.50.30",
		// The superseded YY.MM.DD.N form, and a v prefix.
		"26.09.28.1",
		"26.11.28.10",
		"v26.50.30",
		// Misplaced dots and non-digits.
		"26-50-30",
		"2650.30.",
		"ab.cd.ef",
		"26.5a.30",
		"26.50.3x",
		"26.50.x0",
		"2a.50.30",
		"26.+5.30",
		"26.50.-1",
		// Non-release strings.
		"",
		"dev",
		"dev-26.12.03",
	}
	for _, input := range invalid {
		t.Run("invalid_"+input, func(t *testing.T) {
			_, err := ParseRelease(input)
			if err == nil {
				t.Fatalf("ParseRelease(%q) succeeded, want refusal", input)
			}
			if !strings.Contains(err.Error(), "YY.WW.DR") {
				t.Errorf("ParseRelease(%q) error %q does not name expected form YY.WW.DR", input, err.Error())
			}
			if IsValidRelease(input) {
				t.Errorf("IsValidRelease(%q) = true, want false", input)
			}
		})
	}
}

// TestCompareReleasesOrder checks field ordering, ordering across days and the
// ISO new year, and that comparing the names as text gives the same order.
//
// VALIDATES: CompareReleases orders by ISO year, week, weekday, then release
// digit; the last week of ISO year 2026 (which holds 2027-01-01) sorts before
// week 01 of 2027; strings.Compare agrees with CompareReleases on every pair.
// PREVENTS: a name ordered by calendar year, or a comparison that disagrees
// with the text order operators and package managers see.
func TestCompareReleasesOrder(t *testing.T) {
	ordered := []string{
		"00.01.10",
		"00.52.79",
		"04.53.10",
		"26.01.10",
		"26.09.28",
		"26.50.10",
		"26.50.19",
		"26.50.20",
		"26.50.30",
		"26.50.31",
		"26.50.39",
		"26.50.79",
		"26.51.10",
		"26.53.10",
		"26.53.79",
		"27.01.10",
		"27.52.79",
		"99.52.79",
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
	for _, a := range ordered {
		for _, b := range ordered {
			if got, text := CompareReleases(a, b), strings.Compare(a, b); got != text {
				t.Errorf("CompareReleases(%q, %q) = %d, text order %d", a, b, got, text)
			}
		}
	}
}

// TestCompareReleasesUnparseable checks that a dev stamp, an empty string and
// a malformed name sort as infinitely old.
//
// VALIDATES: an unparseable release compares -1 against any valid release and
// 0 against another unparseable one.
// PREVENTS: a dev-YY.MM.DD stamp or the superseded YY.MM.DD.N form sorting as
// a real release.
func TestCompareReleasesUnparseable(t *testing.T) {
	for _, unparseable := range []string{"", "dev", "dev-26.12.03", "26.09.28.1", "27.53.10", "26.50.00", "26.50.80"} {
		if got := CompareReleases(unparseable, "00.01.10"); got != -1 {
			t.Errorf("CompareReleases(%q, 00.01.10) = %d, want -1", unparseable, got)
		}
		if got := CompareReleases("00.01.10", unparseable); got != 1 {
			t.Errorf("CompareReleases(00.01.10, %q) = %d, want 1", unparseable, got)
		}
		if got := CompareReleases(unparseable, "dev"); got != 0 {
			t.Errorf("CompareReleases(%q, dev) = %d, want 0", unparseable, got)
		}
	}
}

// TestDayRelease checks that a date names the release of its UTC day.
//
// VALIDATES: DayRelease takes the ISO week-year, never the calendar year
// (Friday 2027-01-01 is 26.53.5, Monday 2024-12-30 is 25.01.1), numbers Sunday
// 7, reads t in UTC, and refuses a release digit outside 0-9 or an ISO
// week-year outside 2000-2099.
// PREVENTS: a release named from the calendar year, Sunday numbered 0, or a
// local-time date that lands on the neighboring day.
func TestDayRelease(t *testing.T) {
	cases := []struct {
		at    time.Time
		index int
		want  string
	}{
		{time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC), 0, "26.50.30"},
		{time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC), 1, "26.50.31"},
		{time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC), 3, "26.53.13"},
		{time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), 0, "26.53.50"},
		{time.Date(2027, time.January, 3, 23, 59, 59, 0, time.UTC), 9, "26.53.79"},
		{time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC), 1, "27.01.11"},
		{time.Date(2024, time.December, 30, 0, 0, 0, 0, time.UTC), 1, "25.01.11"},
		// Sunday 23:30 at UTC-2 is Monday 01:30 UTC, the next ISO week.
		{time.Date(2027, time.January, 3, 23, 30, 0, 0, time.FixedZone("UTC-2", -2*3600)), 1, "27.01.11"},
	}
	for _, tc := range cases {
		got, err := DayRelease(tc.at, tc.index)
		if err != nil {
			t.Fatalf("DayRelease(%s, %d) unexpected error: %v", tc.at, tc.index, err)
		}
		if got.String() != tc.want {
			t.Errorf("DayRelease(%s, %d) = %q, want %q", tc.at, tc.index, got.String(), tc.want)
		}
		if !IsValidRelease(got.String()) {
			t.Errorf("DayRelease(%s, %d) = %q, which ParseRelease refuses", tc.at, tc.index, got.String())
		}
	}

	refused := []struct {
		at    time.Time
		index int
	}{
		{time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC), -1},
		{time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC), 10},
		{time.Date(1999, time.December, 31, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2100, time.January, 4, 0, 0, 0, 0, time.UTC), 1},
	}
	for _, tc := range refused {
		if got, err := DayRelease(tc.at, tc.index); err == nil {
			t.Errorf("DayRelease(%s, %d) = %q, want refusal", tc.at, tc.index, got.String())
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

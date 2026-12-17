// Design: third_party/unkernel/README.md -- the digit the next nightly of a day takes
// Related: nightly_publish_test.go -- nightlyRoot and nightlyWrite, which locate the script and write the fixtures

package site

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nightlyIndexDate is the UTC day every next-index case counts, Thursday
// 17 December 2026, whose build name is 26.51.4. The date is fixed, so no
// case races midnight.
const nightlyIndexDate = "2026-12-17"

// nightlyLiveBuildFix is the fix every refusal of the live build.json names.
const nightlyLiveBuildFix = "curl -s https://nightly.ze-software.net/ze/build.json"

// nightlyNextIndex runs next-index for nightlyIndexDate with liveBuild as the
// live ze/build.json, a path that may name no file, and a checkout holding
// tags. It answers the trimmed standard output, the standard error and the
// error of the run.
func nightlyNextIndex(t *testing.T, liveBuild string, tags []string) (digit, explanation string, err error) {
	t.Helper()
	checkout := t.TempDir()
	roadmapGit(t, checkout, "init", "-q", "-b", "main")
	roadmapGit(t, checkout, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "fixture")
	for _, tag := range tags {
		roadmapGit(t, checkout, "-c", "tag.gpgsign=false", "tag", tag)
	}
	script := filepath.Join(nightlyRoot(t), "third_party", "unkernel", "nightly.py")
	command := exec.CommandContext(t.Context(), "python3", "-I", script, "next-index", liveBuild, checkout, nightlyIndexDate)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err = command.Run()
	return strings.TrimSpace(stdout.String()), stderr.String(), err
}

// nightlyLiveBuild writes content as a live ze/build.json and answers its
// path. An empty content answers a path that names no file, as the nightly
// workflow leaves when the site answers 404.
func nightlyLiveBuild(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live-ze.json")
	if content != "" {
		nightlyWrite(t, path, []byte(content))
	}
	return path
}

// nightlyLiveVersion is a live ze/build.json naming version.
func nightlyLiveVersion(version string) string {
	return `{"project": "ze", "version": "` + version + `", "commit": "` + strings.Repeat("1", 40) + `"}`
}

// VALIDATES: next-index prints one more than the highest digit the day's
// builds used, counting the live nightly only when it was built that day and
// only the release tags named exactly YY.WW.D[1-9] for that day, and 0 when
// the day has no build; a dirty live nightly and the version the producer
// wrote before builds were named for their day both parse.
// PREVENTS: a nightly taking a digit a build of the same day already holds,
// or names of one day that do not follow time.
func TestNightlyNextIndex(t *testing.T) {
	for _, test := range []struct {
		name  string
		live  string
		tags  []string
		digit string
	}{
		{"no live build", "", nil, "0"},
		{"live nightly of the day", nightlyLiveVersion("nightly-26.51.40"), nil, "1"},
		{"live nightly and release of another day", nightlyLiveVersion("nightly-26.51.35"), []string{"26.51.31"}, "0"},
		{"release after the live nightly", nightlyLiveVersion("nightly-26.51.40"), []string{"26.51.41"}, "2"},
		{"release with no live build", "", []string{"26.51.41"}, "2"},
		{"dirty live nightly", nightlyLiveVersion("nightly-26.51.43-dirty"), nil, "4"},
		{"tags not named for the day", "",
			[]string{"v26.51.45", "26.51.47-rc", "26.51.405", "2026.51.46", "26.51.40"}, "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			digit, explanation, err := nightlyNextIndex(t, nightlyLiveBuild(t, test.live), test.tags)
			if err != nil {
				t.Fatalf("next-index: %v\n%s", err, explanation)
			}
			if digit != test.digit {
				t.Errorf("next-index printed %q, want %q\n%s", digit, test.digit, explanation)
			}
			if !strings.Contains(explanation, "(26.51.4)") {
				t.Errorf("the explanation does not name the day 26.51.4:\n%s", explanation)
			}
		})
	}
}

// VALIDATES: next-index refuses, printing no digit, a day whose builds used
// digit 9, naming why and when to build again, and a live build.json whose
// version it cannot read, naming the live file to read.
// PREVENTS: a tenth build of a day named with a digit out of order, or a
// broken live version read as no build, which could name a second build of
// the day like the first.
func TestNightlyNextIndexRefuses(t *testing.T) {
	for _, test := range []struct {
		name    string
		live    string
		tags    []string
		phrases []string
	}{
		{"digit 9 by the live nightly", nightlyLiveVersion("nightly-26.51.49"), nil,
			[]string{"already used digit 9", "the live nightly nightly-26.51.49", "digits 0 to 9", "after 00:00 UTC"}},
		{"digit 9 by a release", nightlyLiveVersion("nightly-26.51.40"), []string{"26.51.49"},
			[]string{"already used digit 9", "the release tag 26.51.49", "digits 0 to 9", "after 00:00 UTC"}},
		{"version without its digit", nightlyLiveVersion("nightly-26.51.4"), nil,
			[]string{"is not a nightly name", nightlyLiveBuildFix}},
		{"version with a commit", nightlyLiveVersion("nightly-26.51.40-55aa07e19df9"), nil,
			[]string{"is not a nightly name", nightlyLiveBuildFix}},
		{"version named before day numbering", nightlyLiveVersion("preview-55aa07e19df9-c2cc5e6c4bf2"), nil,
			[]string{"is not a nightly name", nightlyLiveBuildFix}},
		{"not JSON", "<html><body>404 Not Found</body></html>\n", nil,
			[]string{"is not a readable Ze build.json", nightlyLiveBuildFix}},
		{"no version", `{"project": "ze"}`, nil,
			[]string{"holds no version string", nightlyLiveBuildFix}},
	} {
		t.Run(test.name, func(t *testing.T) {
			digit, explanation, err := nightlyNextIndex(t, nightlyLiveBuild(t, test.live), test.tags)
			if err == nil {
				t.Fatalf("next-index accepted the day and printed %q:\n%s", digit, explanation)
			}
			if digit != "" {
				t.Errorf("a refused next-index printed the digit %q", digit)
			}
			for _, phrase := range test.phrases {
				if !strings.Contains(explanation, phrase) {
					t.Errorf("the refusal lacks %q:\n%s", phrase, explanation)
				}
			}
		})
	}
}

// VALIDATES: spec-release-build AC-1 (the single authoritative target matrix
// covers 5 OS x 4 arch minus the 4 tuios exclusions with no duplicates and a
// concrete blocker on every unsupported target), AC-2 (unsupported and unknown
// targets are refused by name and reason), and Phase 1 command wiring for
// `le build release`.
// PREVENTS: a missing or duplicated matrix pair, a silent fallback or blank
// blocker reason for an unsupported platform, or an unwired stub verb.
package buildrelease

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

func TestTargetTableCoversMatrix(t *testing.T) {
	all := AllTargets()

	oses := []string{"linux", "darwin", "windows", "freebsd", "openbsd"}
	arches := []string{"amd64", "arm64", "arm", "386"}
	excluded := map[string]bool{
		"windows/arm":   true,
		"windows/arm64": true,
		"freebsd/arm":   true,
		"openbsd/arm":   true,
	}

	// 5 OSes x 4 arches - 4 tuios exclusions = 16 pairs.
	wantTotal := len(oses)*len(arches) - len(excluded)
	if len(all) != wantTotal {
		t.Fatalf("AllTargets() returned %d pairs, want %d", len(all), wantTotal)
	}

	seen := make(map[string]Target, len(all))
	for _, target := range all {
		pair := target.Pair()
		if _, duplicate := seen[pair]; duplicate {
			t.Errorf("duplicate target %q in AllTargets()", pair)
		}
		seen[pair] = target
		if excluded[pair] {
			t.Errorf("excluded target %q must not appear in AllTargets()", pair)
		}
		checkTargetMetadata(t, target)
	}

	for _, goos := range oses {
		for _, goarch := range arches {
			pair := goos + "/" + goarch
			if excluded[pair] {
				if _, present := seen[pair]; present {
					t.Errorf("excluded pair %q is present in AllTargets()", pair)
				}
				continue
			}
			if _, present := seen[pair]; !present {
				t.Errorf("matrix pair %q is missing from AllTargets()", pair)
			}
		}
	}

	wantSupported := []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"}
	supported := SupportedTargets()
	gotSupported := make([]string, 0, len(supported))
	for _, target := range supported {
		gotSupported = append(gotSupported, target.Pair())
	}
	if !slices.Equal(gotSupported, wantSupported) {
		t.Errorf("SupportedTargets() = %v, want %v", gotSupported, wantSupported)
	}

	// Mutating the returned slice must not alter the authoritative table.
	all[0].OS = "mutated"
	if AllTargets()[0].OS == "mutated" {
		t.Errorf("AllTargets() returned a backing slice alias instead of a clone")
	}
}

func checkTargetMetadata(t *testing.T, target Target) {
	t.Helper()
	pair := target.Pair()
	if target.Supported {
		if target.UnsupportedReason != "" {
			t.Errorf("supported target %q carries unexpected UnsupportedReason %q", pair, target.UnsupportedReason)
		}
	} else {
		if strings.TrimSpace(target.UnsupportedReason) == "" {
			t.Errorf("unsupported target %q has empty UnsupportedReason", pair)
		}
	}

	wantFormat := archiveTarGz
	if target.OS == osWindows {
		wantFormat = archiveZip
	}
	if target.ArchiveFormat != wantFormat {
		t.Errorf("target %q ArchiveFormat = %q, want %q", pair, target.ArchiveFormat, wantFormat)
	}

	checkLinuxPackageArches(t, target)
	checkArchPins(t, target)
}

func checkLinuxPackageArches(t *testing.T, target Target) {
	t.Helper()
	pair := target.Pair()
	if target.OS != osLinux {
		if target.DebArch != "" {
			t.Errorf("non-Linux target %q has DebArch %q, want empty", pair, target.DebArch)
		}
		if target.RPMArch != "" {
			t.Errorf("non-Linux target %q has RPMArch %q, want empty", pair, target.RPMArch)
		}
		return
	}

	wantDeb := map[string]string{
		archAMD64: "amd64",
		archARM64: "arm64",
		archARM:   "armhf",
		arch386:   "i386",
	}
	wantRPM := map[string]string{
		archAMD64: "x86_64",
		archARM64: "aarch64",
		archARM:   "armv7hl",
		arch386:   "i686",
	}
	if target.DebArch != wantDeb[target.Arch] {
		t.Errorf("target %q DebArch = %q, want %q", pair, target.DebArch, wantDeb[target.Arch])
	}
	if target.RPMArch != wantRPM[target.Arch] {
		t.Errorf("target %q RPMArch = %q, want %q", pair, target.RPMArch, wantRPM[target.Arch])
	}
}

func checkArchPins(t *testing.T, target Target) {
	t.Helper()
	pair := target.Pair()
	switch target.Arch {
	case archAMD64:
		if target.GOAMD64 != pinGOAMD64 {
			t.Errorf("target %q GOAMD64 = %q, want %q", pair, target.GOAMD64, pinGOAMD64)
		}
	case archARM:
		if target.GOARM != pinGOARM {
			t.Errorf("target %q GOARM = %q, want %q", pair, target.GOARM, pinGOARM)
		}
	case archARM64:
		if target.GOARM64 != pinGOARM64 {
			t.Errorf("target %q GOARM64 = %q, want %q", pair, target.GOARM64, pinGOARM64)
		}
	case arch386:
		if target.GO386 != pinGO386 {
			t.Errorf("target %q GO386 = %q, want %q", pair, target.GO386, pinGO386)
		}
	default:
		t.Errorf("target %q has unexpected arch %q", pair, target.Arch)
	}
}

func TestUnsupportedTargetRefusedByName(t *testing.T) {
	for _, target := range AllTargets() {
		got, err := LookupTarget(target.OS, target.Arch)
		if target.Supported {
			if err != nil {
				t.Errorf("LookupTarget(%q, %q) returned unexpected error: %v", target.OS, target.Arch, err)
				continue
			}
			if got != target {
				t.Errorf("LookupTarget(%q, %q) = %+v, want %+v", target.OS, target.Arch, got, target)
			}
			continue
		}
		if err == nil {
			t.Errorf("LookupTarget(%q, %q) succeeded for unsupported target", target.OS, target.Arch)
			continue
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Errorf("LookupTarget(%q, %q) error is %T, want *opererr.Error", target.OS, target.Arch, err)
		}
		rendered := err.Error()
		if !strings.Contains(rendered, target.Pair()) {
			t.Errorf("refusal for %q does not name target:\n%s", target.Pair(), rendered)
		}
		if !strings.Contains(rendered, target.UnsupportedReason) {
			t.Errorf("refusal for %q does not include recorded reason %q:\n%s", target.Pair(), target.UnsupportedReason, rendered)
		}
		if !strings.Contains(rendered, "fix: ") {
			t.Errorf("refusal for %q lacks a fix line:\n%s", target.Pair(), rendered)
		}
	}

	for _, unknown := range [][2]string{
		{"windows", "arm"},
		{"windows", "arm64"},
		{"plan9", "amd64"},
		{"", "amd64"},
		{"linux", ""},
	} {
		_, err := LookupTarget(unknown[0], unknown[1])
		if err == nil {
			t.Errorf("LookupTarget(%q, %q) succeeded for unknown/invalid target", unknown[0], unknown[1])
			continue
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Errorf("LookupTarget(%q, %q) error is %T, want *opererr.Error", unknown[0], unknown[1], err)
		}
	}
}

func TestReleaseActionsDispatch(t *testing.T) {
	payload, code := Answer([]string{"targets"})
	if code != 0 {
		t.Fatalf("Answer([targets]) exit = %d, want 0", code)
	}
	result, ok := payload.(TargetsResult)
	if !ok {
		t.Fatalf("Answer([targets]) payload is %T, want TargetsResult", payload)
	}
	if result.Total != 16 {
		t.Errorf("TargetsResult.Total = %d, want 16", result.Total)
	}
	if result.Supported != 4 {
		t.Errorf("TargetsResult.Supported = %d, want 4", result.Supported)
	}
	if result.Unsupported != 12 {
		t.Errorf("TargetsResult.Unsupported = %d, want 12", result.Unsupported)
	}
	if len(result.Targets) != 16 {
		t.Errorf("len(TargetsResult.Targets) = %d, want 16", len(result.Targets))
	}

	rendered := result.Text()
	for _, token := range []string{"linux/amd64", "darwin/arm64", "windows/amd64", "supported", "unsupported"} {
		if !strings.Contains(rendered, token) {
			t.Errorf("TargetsResult.Text() missing %q:\n%s", token, rendered)
		}
	}

	// Phase 8 verbs (build, rebuild) dispatch through real tag validation.
	for _, verb := range []string{"build", "rebuild"} {
		stderr, exitCode := captureStderr(t, func() int {
			_, got := Answer([]string{verb, "tag", "not-a-calver"})
			return got
		})
		if exitCode == 0 {
			t.Errorf("Answer([%s tag not-a-calver]) exited 0, want non-zero gate refusal", verb)
		}
		if !strings.Contains(stderr, "invalid release version") {
			t.Errorf("%q stderr missing 'invalid release version':\n%s", verb, stderr)
		}
		if !strings.Contains(stderr, "fix: ") {
			t.Errorf("%q stderr missing 'fix: ' line:\n%s", verb, stderr)
		}
	}

	// Phase 11 verbs remain stubs until Phase 11 lands.
	for _, verb := range []string{"draft", "publish", "smoke"} {
		stderr, exitCode := captureStderr(t, func() int {
			_, got := Answer([]string{verb, "tag", "26.12.03"})
			return got
		})
		if exitCode == 0 {
			t.Errorf("Answer([%s tag 26.12.03]) exited 0, want non-zero stub refusal", verb)
		}
		if !strings.Contains(stderr, "not yet implemented") {
			t.Errorf("stub %q stderr missing 'not yet implemented':\n%s", verb, stderr)
		}
		if !strings.Contains(stderr, "fix: ") {
			t.Errorf("stub %q stderr missing 'fix: ' line:\n%s", verb, stderr)
		}
	}

	list := Actions()
	wantVerbs := []string{"targets", "build", "draft", "rebuild", "publish", "smoke"}
	gotVerbs := make([]string, 0, len(list.Actions))
	for _, row := range list.Actions {
		gotVerbs = append(gotVerbs, row.Verb)
	}
	if !slices.Equal(gotVerbs, wantVerbs) {
		t.Errorf("Actions() verbs = %v, want %v", gotVerbs, wantVerbs)
	}
	subs := Subs()
	for _, verb := range wantVerbs {
		if !strings.Contains(subs, verb) {
			t.Errorf("Subs() = %q does not contain verb %q", subs, verb)
		}
	}
}

func captureStderr(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	readPipe, writePipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("open pipe: %v", err)
	}
	saved := os.Stderr
	os.Stderr = writePipe

	done := make(chan string, 1)
	go func() {
		var buf strings.Builder
		_, _ = io.Copy(&buf, readPipe) //nolint:errcheck // test pipe closes after fn returns
		done <- buf.String()
	}()

	code := fn()
	os.Stderr = saved
	_ = writePipe.Close() //nolint:errcheck // test pipe owned by this helper
	out := <-done
	_ = readPipe.Close() //nolint:errcheck // test pipe owned by this helper
	return out, code
}

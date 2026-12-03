// VALIDATES: spec-release-build AC-19, AC-34, AC-56, and Q-10(a) —
// RenderFormula emits one URL and SHA-256 block per supported macOS and Linux
// target derived strictly from the target slice, installs bin/ze and
// lib/ze/<T>/{ze,LICENSE,README.md} with no vpp/ directory, writes
// share/ze/install-method holding "homebrew", defines a service do block
// running ze start with keep_alive true, and refuses missing target hashes.
// PREVENTS: hardcoded Homebrew target lists drifting from targets.go, missing
// install-method markers allowing self-update inside Homebrew Cellar, or
// unsigned/unhashed download URLs.
package buildrelease

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

const testFormulaTag = "26.12.03"

func sampleFormulaHashes(tag string, targets []Target) map[string]string {
	hashes := make(map[string]string, len(targets))
	for i := range targets {
		name := ArchiveName(tag, targets[i])
		hashes[name] = strings.Repeat("a", 60) + "000" + string(rune('1'+i))
	}
	return hashes
}

func TestFormulaCoversSupportedTargets(t *testing.T) {
	supported := SupportedTargets()
	hashes := sampleFormulaHashes(testFormulaTag, supported)

	formula, err := RenderFormula(&FormulaOptions{
		Tag:    testFormulaTag,
		Hashes: hashes,
	})
	if err != nil {
		t.Fatalf("RenderFormula: %v", err)
	}

	// Every supported macOS and Linux target appears with its download URL and SHA-256.
	for i := range supported {
		target := supported[i]
		archiveName := ArchiveName(testFormulaTag, target)
		wantURL := `url "https://github.com/` + DefaultGitHubRepo + `/releases/download/` + testFormulaTag + `/` + archiveName + `"`
		wantSHA := `sha256 "` + hashes[archiveName] + `"`
		if !strings.Contains(formula, wantURL) {
			t.Errorf("formula missing URL for %s:\nwant %s\ngot:\n%s", target.Pair(), wantURL, formula)
		}
		if !strings.Contains(formula, wantSHA) {
			t.Errorf("formula missing SHA-256 for %s:\nwant %s\ngot:\n%s", target.Pair(), wantSHA, formula)
		}
	}

	for _, required := range []string{
		`class Ze < Formula`,
		`version "` + testFormulaTag + `"`,
		`on_macos do`,
		`on_linux do`,
		`on_arm do`,
		`on_intel do`,
		`bin.install "usr/local/bin/ze"`,
		`(lib/"ze"/"` + testFormulaTag + `").install "usr/local/lib/ze/` + testFormulaTag + `/ze"`,
		`(lib/"ze"/"` + testFormulaTag + `").install "usr/local/lib/ze/` + testFormulaTag + `/LICENSE"`,
		`(lib/"ze"/"` + testFormulaTag + `").install "usr/local/lib/ze/` + testFormulaTag + `/README.md"`,
		`(share/"ze/install-method").write("homebrew\n")`,
		`service do`,
		`run [opt_bin/"ze", "start"]`,
		`keep_alive true`,
		`assert_match version.to_s, shell_output("#{bin}/ze version")`,
	} {
		if !strings.Contains(formula, required) {
			t.Errorf("formula missing %q:\n%s", required, formula)
		}
	}
	if strings.Contains(formula, "share/share/") {
		t.Errorf("formula doubled share/ prefix:\n%s", formula)
	}
	if strings.Contains(strings.ToLower(formula), "vpp") {
		t.Errorf("formula must not reference vpp:\n%s", formula)
	}

	// AC-34: adding a target to the target slice includes it without editing formula.go.
	extra := Target{
		OS:            osLinux,
		Arch:          archARM,
		Supported:     true,
		ArchiveFormat: archiveTarGz,
	}
	extendedTargets := append(SupportedTargets(), extra)
	extendedHashes := sampleFormulaHashes(testFormulaTag, extendedTargets)
	extendedFormula, err := RenderFormula(&FormulaOptions{
		Tag:     testFormulaTag,
		Repo:    "example/ze-test",
		Targets: extendedTargets,
		Hashes:  extendedHashes,
	})
	if err != nil {
		t.Fatalf("RenderFormula(extended): %v", err)
	}
	extraArchive := ArchiveName(testFormulaTag, extra)
	if !strings.Contains(extendedFormula, `https://github.com/example/ze-test/releases/download/`+testFormulaTag+`/`+extraArchive) {
		t.Errorf("extended formula did not derive extra target %s:\n%s", extra.Pair(), extendedFormula)
	}
	if !strings.Contains(extendedFormula, `sha256 "`+extendedHashes[extraArchive]+`"`) {
		t.Errorf("extended formula missing SHA-256 for extra target %s:\n%s", extra.Pair(), extendedFormula)
	}

	// Missing hash for a supported target is refused with an operator error.
	delete(hashes, ArchiveName(testFormulaTag, supported[0]))
	_, err = RenderFormula(&FormulaOptions{
		Tag:    testFormulaTag,
		Hashes: hashes,
	})
	if err == nil {
		t.Fatal("RenderFormula succeeded with missing archive SHA-256, want refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("missing hash error is %T, want *opererr.Error", err)
	}

	// WriteFormula publishes atomically to disk.
	dest := filepath.Join(t.TempDir(), FormulaFile)
	if err := WriteFormula(dest, &FormulaOptions{
		Tag:    testFormulaTag,
		Hashes: sampleFormulaHashes(testFormulaTag, supported),
	}); err != nil {
		t.Fatalf("WriteFormula: %v", err)
	}
	diskBytes, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read written ze.rb: %v", err)
	}
	if string(diskBytes) != formula {
		t.Errorf("WriteFormula output differs from RenderFormula")
	}
}

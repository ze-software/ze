package vpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/programbundle"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

// VALIDATES: the build details say that ze carries no VPP, carries it inside
// the binary, or has it in the Ze folder as an appliance image does.
// PREVENTS: an appliance with VPP reported as having none, because its ze
// embeds nothing, and a local build that says nothing about its missing VPP.
func TestVersionSaysWhetherVPPIsCarried(t *testing.T) {
	folder := t.TempDir()
	setupTestZeFolder(t, folder)
	setupTestEmbedDir(t, "")
	if got := describeCarriedVPP(); got != "none" {
		t.Errorf("without a bundle: %q, want none", got)
	}

	installed := filepath.Join(folder, componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), false)
	if got, want := describeCarriedVPP(), PinnedVPPVersion+" (in "+installed+")"; got != want {
		t.Errorf("with a bundle in the Ze folder: %q, want %q", got, want)
	}

	embedDir := t.TempDir()
	manifest, _, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 64)
	path := filepath.Join(embedDir, programbundle.ManifestFileName)
	if err := os.WriteFile(path, manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	setupTestEmbedDir(t, embedDir)
	if got, want := describeCarriedVPP(), PinnedVPPVersion+" (in "+installed+")"; got != want {
		t.Errorf("with an embedded bundle and ZE_FOLDER: %q, want %q", got, want)
	}
	setupTestZeFolder(t, "")
	want := PinnedVPPVersion + " (inside this ze)"
	if got := describeCarriedVPP(); got != want {
		t.Errorf("with an embedded bundle: %q, want %q", got, want)
	}
	if line := "\n  vpp:      " + want; !strings.Contains(zeversion.Extended(), line) {
		t.Errorf("ze version --extended lacks %q:\n%s", line, zeversion.Extended())
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := describeCarriedVPP(); !strings.HasPrefix(got, "damaged") {
		t.Errorf("with a damaged manifest: %q", got)
	}
}

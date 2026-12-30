//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- staged VPP extraction before atomic rename (AC-33, AC-42).

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
)

func makeFakeZeVPPUnpackScript(release string, unpackOK bool) []byte {
	var body string
	body = "#!/bin/sh\n" +
		"if [ \"$1\" = \"version\" ]; then\n" +
		"  printf 'ze " + release + " (built test)\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"config\" ]; then\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"vpp\" ] && [ \"$2\" = \"bundle\" ] && [ \"$3\" = \"unpack\" ]; then\n"
	if unpackOK {
		body += "  dest=\"$5\"\n" +
			"  mkdir -p \"$dest/runtime\"\n" +
			"  printf '{\"program\":\"vpp\",\"arch\":\"amd64\"}\\n' > \"$dest/runtime/manifest.json\"\n" +
			"  exit 0\n"
	} else {
		body += "  printf 'error: insufficient space in %s\\n' \"$5\" >&2\n" +
			"  exit 1\n"
	}
	body += "fi\nexit 1\n"
	return []byte(body)
}

// VALIDATES: spec-vpp-embedded-runtime AC-33 and AC-42: when VPP is enabled
// in the active configuration, stageVersionDirectory unpacks VPP into
// <stagingDir>/vpp before atomic rename; a failed VPP unpack refuses the update
// and leaves the running version and its VPP files untouched.
// PREVENTS: activating an upgraded release without its VPP runtime or
// removing/corrupting the running version's VPP files on unpack failure.
func TestStagedUpdateWritesVPPFirst(t *testing.T) {
	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	runningDir := filepath.Dir(target)
	runningVPPRuntime := filepath.Join(runningDir, "vpp", "runtime")
	if err := os.MkdirAll(runningVPPRuntime, 0o750); err != nil {
		t.Fatal(err)
	}
	runningManifest := filepath.Join(runningVPPRuntime, "manifest.json")
	wantRunningManifest := []byte(`{"program":"vpp","arch":"amd64","prior":"yes"}`)
	if err := os.WriteFile(runningManifest, wantRunningManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "ze.conf")
	if err := os.WriteFile(cfgPath, []byte("vpp {\n  enabled true;\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{
		ConfigFilePath: cfgPath,
		ConfigDir:      configDir,
	})
	su.targetPath = target
	su.setPrefix(prefix)

	// Case 1: failed VPP unpack refuses update and leaves running version + VPP files untouched.
	failingArchive := makeTestReleaseArchive(t, "26.21.31", nil, makeFakeZeVPPUnpackScript("26.21.31", false))
	failTmp := filepath.Join(zeHome, archiveTempPrefix+"vpp-fail")
	if err := os.WriteFile(failTmp, failingArchive, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := su.stageVersionDirectory(context.Background(), failTmp, "26.21.31")
	if err == nil {
		t.Fatal("stageVersionDirectory succeeded when VPP unpack failed")
	}
	if !errors.Is(err, errVPPUnpackFailed) {
		t.Errorf("error %v does not wrap errVPPUnpackFailed", err)
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("error type %T is not *opererr.Error", err)
	}
	if _, statErr := os.Stat(filepath.Join(zeHome, "26.21.31")); !os.IsNotExist(statErr) {
		t.Errorf("failed update created target release directory 26.21.31")
	}
	assertNoStagingDirs(t, zeHome)
	gotRunningManifest, err := os.ReadFile(runningManifest)
	if err != nil {
		t.Fatalf("read running VPP manifest: %v", err)
	}
	if !bytes.Equal(gotRunningManifest, wantRunningManifest) {
		t.Fatalf("running VPP manifest altered after failed update: got=%q", gotRunningManifest)
	}

	// Case 2: successful VPP unpack writes <stagingDir>/vpp before atomic rename.
	okArchive := makeTestReleaseArchive(t, "26.21.31", nil, makeFakeZeVPPUnpackScript("26.21.31", true))
	okTmp := filepath.Join(zeHome, archiveTempPrefix+"vpp-ok")
	if err := os.WriteFile(okTmp, okArchive, 0o600); err != nil {
		t.Fatal(err)
	}
	destDir, err := su.stageVersionDirectory(context.Background(), okTmp, "26.21.31")
	if err != nil {
		t.Fatalf("stageVersionDirectory failed: %v", err)
	}
	newManifest, err := os.ReadFile(filepath.Join(destDir, "vpp", "runtime", "manifest.json"))
	if err != nil {
		t.Fatalf("staged release missing unpacked VPP manifest: %v", err)
	}
	if string(newManifest) != "{\"program\":\"vpp\",\"arch\":\"amd64\"}\n" {
		t.Errorf("unexpected new VPP manifest %q", newManifest)
	}
	gotRunningManifest, err = os.ReadFile(runningManifest)
	if err != nil {
		t.Fatalf("read running VPP manifest: %v", err)
	}
	if !bytes.Equal(gotRunningManifest, wantRunningManifest) {
		t.Fatalf("running VPP manifest altered during sibling install: got=%q", gotRunningManifest)
	}
}

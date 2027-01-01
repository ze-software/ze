//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- a staged release holds ze and no VPP folder.

package system

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// VALIDATES: spec-vpp-runs-from-the-ze-binary AC-11: with VPP enabled in the
// active configuration, a staged release holds no vpp folder, the staged ze is
// asked nothing about VPP, and the VPP files of the running version stay as
// they are.
// PREVENTS: a self-update that unpacks VPP again, or that touches the files a
// running VPP was started from.
func TestStagedUpdateHoldsNoVPPFolder(t *testing.T) {
	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	runningVPP := filepath.Join(filepath.Dir(target), "vpp")
	if err := os.MkdirAll(runningVPP, 0o750); err != nil {
		t.Fatal(err)
	}
	runningManifest := filepath.Join(runningVPP, "manifest.json")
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

	// The staged ze records each command it gets, and makes the folder when it
	// is asked to unpack.
	asked := filepath.Join(t.TempDir(), "asked")
	staged := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> '" + asked + "'\n" +
		"case \"$1\" in\n" +
		"  version) printf 'ze 26.21.31 (built test)\\n' ;;\n" +
		"  vpp) mkdir -p \"$5\" ;;\n" +
		"esac\n"
	archive := makeTestReleaseArchive(t, "26.21.31", nil, []byte(staged))
	archivePath := filepath.Join(zeHome, archiveTempPrefix+"vpp")
	if err := os.WriteFile(archivePath, archive, 0o600); err != nil {
		t.Fatal(err)
	}

	destDir, err := su.stageVersionDirectory(context.Background(), archivePath, "26.21.31")
	if err != nil {
		t.Fatalf("stageVersionDirectory failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, installlayout.BinaryName)); err != nil {
		t.Errorf("staged release holds no ze: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(destDir, "vpp")); !os.IsNotExist(err) {
		t.Errorf("staged release holds a vpp folder (lstat error %v)", err)
	}
	assertNoStagingDirs(t, zeHome)

	commands, err := os.ReadFile(asked)
	if err != nil {
		t.Fatalf("the staged ze recorded no command: %v", err)
	}
	if !bytes.Contains(commands, []byte("config validate --local")) {
		t.Errorf("the staged ze did not check the active configuration: %q", commands)
	}
	if bytes.Contains(commands, []byte("vpp bundle")) {
		t.Errorf("the update asked the staged ze about VPP: %q", commands)
	}

	gotRunningManifest, err := os.ReadFile(runningManifest)
	if err != nil {
		t.Fatalf("read the running version's VPP manifest: %v", err)
	}
	if !bytes.Equal(gotRunningManifest, wantRunningManifest) {
		t.Errorf("the update changed the running version's VPP manifest: got %q", gotRunningManifest)
	}
}

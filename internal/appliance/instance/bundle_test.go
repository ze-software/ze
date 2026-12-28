// Design: docs/research/vpp-deployment-reference.md -- tests for Prepare adding VPP ExtraFilePaths and ZE_FOLDER.

package instance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-1 / AC-8: Prepare adds ExtraFilePaths["/usr/lib/ze/vpp"] and
// ZE_FOLDER=/usr/lib/ze under PackageConfig["github.com/ze-software/ze/cmd/ze"]
// while preserving every other field in config.json.
// PREVENTS: appliance images missing /usr/lib/ze/vpp or ZE_FOLDER, or dropping existing config fields.
func TestPrepareAddsBundleEntry(t *testing.T) {
	parent, cleanup := setupPreparedFixture(t, false)
	t.Cleanup(cleanup)

	archiveDir := t.TempDir()
	archivePath := filepath.Join(archiveDir, "vpp-bundle.tar.zst")
	wantPrefix := filepath.Join(archiveDir, "vpp-bundle")

	opts := testOptions(t, "loglevel=8")
	opts.RepoRoot = t.TempDir()
	opts.VPPBundleArchive = archivePath

	prepared, prepCleanup, err := Prepare(parent, opts)
	if err != nil {
		t.Fatalf("Prepare with VPPBundleArchive: %v", err)
	}
	t.Cleanup(prepCleanup)

	raw, err := os.ReadFile(filepath.Join(prepared, Name, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hostname      string `json:"Hostname"`
		FutureField   string `json:"FutureField"`
		Packages      []string
		PackageConfig map[string]struct {
			CommandLineFlags []string
			Environment      []string
			ExtraFilePaths   map[string]string
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Hostname != "ze-test" {
		t.Errorf("Hostname = %q, want ze-test", doc.Hostname)
	}
	zePkg := doc.PackageConfig[VPPBundlePackage]
	if got := zePkg.ExtraFilePaths[VPPBundleDest]; got != wantPrefix {
		t.Fatalf("ExtraFilePaths[%q] = %q, want %q", VPPBundleDest, got, wantPrefix)
	}
	if !slices.Contains(zePkg.Environment, VPPBundleFolderEnv) {
		t.Fatalf("Environment %v missing %q", zePkg.Environment, VPPBundleFolderEnv)
	}
	if !slices.Contains(zePkg.Environment, "GOOS=linux") {
		t.Fatalf("Environment %v dropped existing GOOS=linux entry", zePkg.Environment)
	}
	if len(zePkg.CommandLineFlags) != 1 || zePkg.CommandLineFlags[0] != "start" {
		t.Fatalf("CommandLineFlags = %v, want [start]", zePkg.CommandLineFlags)
	}
}

// VALIDATES: AC-8: Prepare refuses when ExtraFilePaths["/usr/lib/ze/vpp"] is
// already taken in config.json, naming the config file and key to remove.
// PREVENTS: silently overwriting or shadowing the placed VPP bundle path.
func TestPrepareRefusesTakenDestination(t *testing.T) {
	parent, cleanup := setupPreparedFixture(t, false)
	t.Cleanup(cleanup)

	configPath := filepath.Join(parent, Name, "config.json")
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	pkgCfg, _ := doc["PackageConfig"].(map[string]any)
	zeCfg, _ := pkgCfg[VPPBundlePackage].(map[string]any)
	zeCfg["ExtraFilePaths"] = map[string]string{VPPBundleDest: "/some/other/vpp"}
	patched, err := json.MarshalIndent(doc, "", "    ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, patched, 0o600); err != nil {
		t.Fatal(err)
	}

	opts := Options{
		RepoRoot:         t.TempDir(),
		Instance:         Name,
		KernelTree:       writeKernelTree(t, runtime.GOARCH),
		Arch:             runtime.GOARCH,
		VPPBundleArchive: filepath.Join(t.TempDir(), "vpp-bundle.tar.zst"),
	}
	_, prepCleanup, err := Prepare(parent, opts)
	if prepCleanup != nil {
		prepCleanup()
	}
	if err == nil {
		t.Fatal("expected Prepare to refuse taken /usr/lib/ze/vpp destination")
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	msg := opErr.Error()
	for _, want := range []string{VPPBundleDest, "config.json", "ExtraFilePaths"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q missing %q", msg, want)
		}
	}
}

func setupPreparedFixture(t *testing.T, withExtraEnv bool) (string, func()) {
	t.Helper()
	root := t.TempDir()
	parent := filepath.Join(root, "deploy", "appliance")
	mod := filepath.Join(parent, Name, buildDirName, "github.com", "ze-software", "ze")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, GoModName), []byte("module gokrazy/build/github.com/ze-software/ze\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kernelMod := filepath.Join(parent, Name, buildDirName, filepath.FromSlash(KernelModule))
	if err := os.MkdirAll(kernelMod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kernelMod, GoModName), []byte("module gokrazy/build/ze\n\ngo 1.26\n\nrequire "+KernelModule+" v0.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envList := []string{"GOOS=linux"}
	if withExtraEnv {
		envList = append(envList, VPPBundleFolderEnv)
	}
	cfg := map[string]any{
		"Hostname": "ze-test",
		"PackageConfig": map[string]any{
			VPPBundlePackage: map[string]any{
				"CommandLineFlags": []string{"start"},
				"Environment":      envList,
			},
		},
	}
	data, err := json.MarshalIndent(cfg, "", "    ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, Name, "config.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return parent, func() { _ = os.RemoveAll(root) }
}

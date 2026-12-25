package instance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-8 of spec-show-system-kernel. Prepare validates
// <kernel-tree>/kernel-manifest.json and places its exact bytes at
// /etc/ze/kernel-manifest.json in the read-only root slot via
// PackageConfig["github.com/ze-software/ze/cmd/ze"].ExtraFileContents beside
// /etc/linux-gpl-notice, while refusing missing, malformed, oversized,
// invalid-digest, arch-mismatched, or colliding pre-existing entries with
// actionable opererr messages.
// PREVENTS: appliance images shipping without slot-bound kernel provenance,
// with corrupted manifests, or silently overwriting operator-declared files.
func TestPrepareEmbedsKernelManifestInRootSlot(t *testing.T) {
	t.Run("embeds-verbatim-beside-linux-notice", func(t *testing.T) {
		_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze","PackageConfig":{"`+noticePackage+`":{"CommandLineFlags":["start"]}}}`))
		opts := testOptions(t)
		wantManifest, err := os.ReadFile(filepath.Join(opts.KernelTree, kernelbuilder.ManifestName))
		if err != nil {
			t.Fatal(err)
		}

		parent, cleanup, err := Prepare(srcParent, opts)
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		defer cleanup()

		data, err := os.ReadFile(filepath.Join(parent, Name, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			PackageConfig map[string]struct {
				CommandLineFlags  []string
				ExtraFileContents map[string]string
			}
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			t.Fatalf("parse prepared config: %v", err)
		}
		pkg := cfg.PackageConfig[noticePackage]
		if got := pkg.ExtraFileContents[kernelManifestPath]; got != string(wantManifest) {
			t.Errorf("ExtraFileContents[%s] = %q, want verbatim manifest %q", kernelManifestPath, got, string(wantManifest))
		}
		if pkg.ExtraFileContents[linuxNoticePath] == "" {
			t.Errorf("ExtraFileContents[%s] was dropped", linuxNoticePath)
		}
		if len(pkg.CommandLineFlags) != 1 || pkg.CommandLineFlags[0] != "start" {
			t.Errorf("CommandLineFlags = %v, want [start]", pkg.CommandLineFlags)
		}
	})

	t.Run("refuses-missing-manifest", func(t *testing.T) {
		root, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
		opts := testOptions(t)
		if err := os.Remove(filepath.Join(opts.KernelTree, kernelbuilder.ManifestName)); err != nil {
			t.Fatal(err)
		}

		_, cleanup, err := Prepare(srcParent, opts)
		if cleanup != nil {
			cleanup()
		}
		assertManifestRefusal(t, err, kernelbuilder.ManifestName, "fix: rm -r "+opts.KernelTree)
		if _, statErr := os.Stat(filepath.Join(root, "tmp")); !os.IsNotExist(statErr) {
			t.Errorf("refused Prepare created project tmp/: %v", statErr)
		}
	})

	t.Run("refuses-malformed-json", func(t *testing.T) {
		_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
		opts := testOptions(t)
		if err := os.WriteFile(filepath.Join(opts.KernelTree, kernelbuilder.ManifestName), []byte("{not-json"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, cleanup, err := Prepare(srcParent, opts)
		if cleanup != nil {
			cleanup()
		}
		assertManifestRefusal(t, err, "malformed JSON", "fix: rm -r "+opts.KernelTree)
	})

	t.Run("refuses-oversized-manifest", func(t *testing.T) {
		_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
		opts := testOptions(t)
		oversized := make([]byte, kernelbuilder.ManifestMaxBytes+1)
		for i := range oversized {
			oversized[i] = ' '
		}
		if err := os.WriteFile(filepath.Join(opts.KernelTree, kernelbuilder.ManifestName), oversized, 0o600); err != nil {
			t.Fatal(err)
		}

		_, cleanup, err := Prepare(srcParent, opts)
		if cleanup != nil {
			cleanup()
		}
		assertManifestRefusal(t, err, "exceeds 1 MiB", "fix: rm -r "+opts.KernelTree)
	})

	t.Run("refuses-invalid-schema-and-fields", func(t *testing.T) {
		otherArch := "arm64"
		if runtime.GOARCH == "arm64" {
			otherArch = "amd64"
		}
		cases := []struct {
			name   string
			mutate func(*kernelbuilder.KernelManifest)
			want   string
		}{
			{
				name:   "wrong-schema-version",
				mutate: func(m *kernelbuilder.KernelManifest) { m.SchemaVersion = 2 },
				want:   "unsupported schema-version 2",
			},
			{
				name:   "missing-kernel-release",
				mutate: func(m *kernelbuilder.KernelManifest) { m.KernelRelease = "" },
				want:   "missing required field kernel-release",
			},
			{
				name:   "missing-source-revision",
				mutate: func(m *kernelbuilder.KernelManifest) { m.SourceRevision = "" },
				want:   "missing required field source-revision",
			},
			{
				name:   "invalid-config-sha256",
				mutate: func(m *kernelbuilder.KernelManifest) { m.ConfigSHA256 = "not-a-sha256" },
				want:   "invalid SHA-256 in field config-sha256",
			},
			{
				name:   "uppercase-vmlinuz-sha256",
				mutate: func(m *kernelbuilder.KernelManifest) { m.VmlinuzSHA256 = strings.Repeat("A", 64) },
				want:   "invalid SHA-256 in field vmlinuz-sha256",
			},
			{
				name:   "mismatched-architecture",
				mutate: func(m *kernelbuilder.KernelManifest) { m.Architecture = otherArch },
				want:   "does not match target architecture",
			},
			{
				name: "invalid-patch-sha256",
				mutate: func(m *kernelbuilder.KernelManifest) {
					m.Patches = []kernelbuilder.KernelPatch{{Name: "0001.patch", SHA256: "short"}}
				},
				want: `patch "0001.patch" has invalid sha256`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, srcParent := writePreparedParentFixture(t, []byte(`{"Hostname":"ze"}`))
				opts := testOptions(t)
				path := filepath.Join(opts.KernelTree, kernelbuilder.ManifestName)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var m kernelbuilder.KernelManifest
				if err := json.Unmarshal(raw, &m); err != nil {
					t.Fatal(err)
				}
				tc.mutate(&m)
				encoded, err := json.MarshalIndent(m, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, encoded, 0o600); err != nil {
					t.Fatal(err)
				}

				_, cleanup, err := Prepare(srcParent, opts)
				if cleanup != nil {
					cleanup()
				}
				assertManifestRefusal(t, err, tc.want, "fix: rm -r "+opts.KernelTree)
			})
		}
	})

	t.Run("refuses-colliding-extra-file", func(t *testing.T) {
		config := `{"Hostname":"ze","PackageConfig":{"` + noticePackage + `":{"ExtraFileContents":{"` + kernelManifestPath + `":"custom"}}}}`
		_, srcParent := writePreparedParentFixture(t, []byte(config))

		_, cleanup, err := Prepare(srcParent, testOptions(t))
		if cleanup != nil {
			cleanup()
		}
		configPath := filepath.Join(srcParent, Name, "config.json")
		entry := `PackageConfig["` + noticePackage + `"].ExtraFileContents["` + kernelManifestPath + `"]`
		assertManifestRefusal(t, err, entry, "fix: remove "+entry+" from "+configPath)
	})
}

func assertManifestRefusal(t *testing.T, err error, wantSubstrings ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("Prepare accepted invalid kernel manifest state")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("refusal is not an *opererr.Error: %T (%v)", err, err)
	}
	msg := err.Error()
	for _, want := range wantSubstrings {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal does not contain %q:\n%s", want, msg)
		}
	}
}

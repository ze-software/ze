// Design: docs/architecture/appliance/release-build.md -- release manifest and closed envelope verification tests.
// VALIDATES: spec-release-package-lifecycle AC-5 — WriteReleaseManifest emits deterministic
// schema=1 release-manifest.json and VerifyReleaseEnvelope rejects missing, extra,
// path-traversal, symlink, self-referencing, size-mismatched, tampered, and invalid-schema envelopes.
// PREVENTS: incomplete direct releases, untracked files leaking into release directories,
// or tampered payload/manifest digests passing envelope verification.
package buildrelease

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

func buildValidEnvelopeFixture(t *testing.T) (dir string, meta TagMetadata, artifacts []ArtifactRecord) {
	t.Helper()
	dir = t.TempDir()
	commitTime := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	meta = TagMetadata{
		Tag:        "26.12.06",
		Commit:     "0123456789ab",
		CommitFull: "0123456789abcdef0123456789abcdef01234567",
		CommitTime: commitTime,
	}

	payloads := []struct {
		name string
		kind string
		os   string
		arch string
		body []byte
	}{
		{
			name: "ze_26.12.06_linux_amd64.tar.gz",
			kind: artifactKindArchive,
			os:   osLinux,
			arch: archAMD64,
			body: []byte("archive-payload-linux-amd64\n"),
		},
		{
			name: "ze_26.12.06_linux_amd64.spdx.json",
			kind: artifactKindSBOM,
			os:   osLinux,
			arch: archAMD64,
			body: []byte(`{"spdxVersion":"SPDX-2.3"}` + "\n"),
		},
		{
			name: ChangelogFile,
			kind: artifactKindChangelog,
			body: []byte("# Release 26.12.06\n"),
		},
	}

	artifacts = make([]ArtifactRecord, 0, len(payloads))
	for _, p := range payloads {
		full := filepath.Join(dir, p.name)
		if err := os.WriteFile(full, p.body, 0o644); err != nil { //nolint:gosec // test release payload fixture
			t.Fatalf("write %s: %v", p.name, err)
		}
		sum, err := FileSHA256(full)
		if err != nil {
			t.Fatalf("FileSHA256(%s): %v", p.name, err)
		}
		artifacts = append(artifacts, ArtifactRecord{
			Name:   p.name,
			Kind:   p.kind,
			OS:     p.os,
			Arch:   p.arch,
			SHA256: sum,
		})
	}

	if _, err := WriteReleaseManifest(dir, meta, artifacts); err != nil {
		t.Fatalf("WriteReleaseManifest: %v", err)
	}
	if _, err := WriteSHA256SUMS(dir, artifactNames(artifacts)); err != nil {
		t.Fatalf("WriteSHA256SUMS: %v", err)
	}
	return dir, meta, artifacts
}

func copyTestDir(t *testing.T, srcDir string) string {
	t.Helper()
	dstDir := t.TempDir()
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", srcDir, err)
	}
	for _, entry := range entries {
		raw, err := os.ReadFile(filepath.Join(srcDir, entry.Name()))
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", entry.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, entry.Name()), raw, 0o644); err != nil { //nolint:gosec // test fixture copy
			t.Fatalf("WriteFile(%s): %v", entry.Name(), err)
		}
	}
	return dstDir
}

func TestWriteReleaseManifestDeterministicAndValid(t *testing.T) {
	dirA, meta, artifacts := buildValidEnvelopeFixture(t)
	dirB := t.TempDir()

	// Write same payload files in reverse order into dirB to confirm sorted output.
	for _, art := range slices.Backward(artifacts) {
		raw, err := os.ReadFile(filepath.Join(dirA, art.Name))
		if err != nil {
			t.Fatalf("read %s: %v", art.Name, err)
		}
		if err := os.WriteFile(filepath.Join(dirB, art.Name), raw, 0o644); err != nil { //nolint:gosec // test fixture copy
			t.Fatalf("write %s: %v", art.Name, err)
		}
	}
	reversed := []ArtifactRecord{artifacts[2], artifacts[1], artifacts[0]}
	if _, err := WriteReleaseManifest(dirB, meta, reversed); err != nil {
		t.Fatalf("WriteReleaseManifest(dirB): %v", err)
	}

	rawA, err := os.ReadFile(filepath.Join(dirA, ReleaseManifestFile))
	if err != nil {
		t.Fatalf("read manifest A: %v", err)
	}
	rawB, err := os.ReadFile(filepath.Join(dirB, ReleaseManifestFile))
	if err != nil {
		t.Fatalf("read manifest B: %v", err)
	}
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("release-manifest.json differs when input slice order changes:\nA:\n%s\nB:\n%s", rawA, rawB)
	}

	var manifest ReleaseManifest
	if err := json.Unmarshal(rawA, &manifest); err != nil {
		t.Fatalf("unmarshal release-manifest.json: %v", err)
	}
	if manifest.Schema != 1 {
		t.Errorf("manifest schema = %d, want 1", manifest.Schema)
	}
	if manifest.Tag != meta.Tag {
		t.Errorf("manifest tag = %q, want %q", manifest.Tag, meta.Tag)
	}
	if manifest.Commit != meta.Commit {
		t.Errorf("manifest commit = %q, want %q", manifest.Commit, meta.Commit)
	}
	if manifest.BuildDate != "2026-12-06T10:00:00Z" {
		t.Errorf("build-date = %q, want 2026-12-06T10:00:00Z", manifest.BuildDate)
	}
	if len(manifest.Artifacts) != 3 {
		t.Fatalf("len(manifest.Artifacts) = %d, want 3", len(manifest.Artifacts))
	}
	if manifest.Artifacts[0].Path != ChangelogFile {
		t.Errorf("first sorted artifact path = %q, want %q", manifest.Artifacts[0].Path, ChangelogFile)
	}
	if manifest.Artifacts[0].Mode != "0644" {
		t.Errorf("first sorted artifact mode = %q, want 0644", manifest.Artifacts[0].Mode)
	}

	if err := VerifyReleaseEnvelope(dirA); err != nil {
		t.Fatalf("VerifyReleaseEnvelope(dirA): %v", err)
	}

	// Optional signed/compat envelope files in dirA are permitted.
	for _, optName := range []string{ReleaseManifestSigFile, SHA256SUMSSigFile, ChecksumsFile, ChecksumsSigFile, HashListFile} {
		if err := os.WriteFile(filepath.Join(dirA, optName), []byte("meta"), 0o644); err != nil { //nolint:gosec // test envelope file
			t.Fatalf("write %s: %v", optName, err)
		}
	}
	if err := VerifyReleaseEnvelope(dirA); err != nil {
		t.Fatalf("VerifyReleaseEnvelope with recognized envelope files failed: %v", err)
	}

	// Negative WriteReleaseManifest input checks.
	if _, err := WriteReleaseManifest(dirA, meta, nil); err == nil {
		t.Error("WriteReleaseManifest accepted empty artifacts")
	}
	if _, err := WriteReleaseManifest(dirA, meta, []ArtifactRecord{artifacts[0], artifacts[0]}); err == nil {
		t.Error("WriteReleaseManifest accepted duplicate artifacts")
	}
	for _, badName := range []string{"../evil", "sub/file", ReleaseManifestFile, SHA256SUMSFile} {
		if _, err := WriteReleaseManifest(dirA, meta, []ArtifactRecord{{Name: badName, Kind: artifactKindArchive}}); err == nil {
			t.Errorf("WriteReleaseManifest accepted unsafe/envelope name %q", badName)
		}
	}
}

func TestVerifyReleaseEnvelopeNegatives(t *testing.T) {
	baseDir, _, _ := buildValidEnvelopeFixture(t)
	if err := VerifyReleaseEnvelope(baseDir); err != nil {
		t.Fatalf("baseline VerifyReleaseEnvelope failed: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(t *testing.T, dir string)
	}{
		{
			name: "missing payload file",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.Remove(filepath.Join(dir, ChangelogFile)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "extra untracked file in dir",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "unexpected-extra.txt"), []byte("noise"), 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
			},
		},
		{
			name: "path traversal in manifest",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				rewriteManifest(t, dir, func(m *ReleaseManifest) {
					m.Artifacts[0].Path = "../evil"
				})
			},
		},
		{
			name: "symlink payload file",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				targetPath := filepath.Join(t.TempDir(), "real-changelog.md")
				body, err := os.ReadFile(filepath.Join(dir, ChangelogFile))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(targetPath, body, 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(dir, ChangelogFile)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(targetPath, filepath.Join(dir, ChangelogFile)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "self-referencing release-manifest.json in manifest",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				sum, err := FileSHA256(filepath.Join(dir, ReleaseManifestFile))
				if err != nil {
					t.Fatal(err)
				}
				rewriteManifest(t, dir, func(m *ReleaseManifest) {
					m.Artifacts = append(m.Artifacts, ReleaseManifestArtifact{
						Path:   ReleaseManifestFile,
						Kind:   "manifest",
						Size:   10,
						Mode:   "0644",
						SHA256: sum,
					})
				})
			},
		},
		{
			name: "self-referencing SHA256SUMS in SHA256SUMS",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				sumsPath := filepath.Join(dir, SHA256SUMSFile)
				raw, err := os.ReadFile(sumsPath)
				if err != nil {
					t.Fatal(err)
				}
				extraLine := strings.Repeat("a", 64) + "  " + SHA256SUMSFile + "\n"
				if err := os.WriteFile(sumsPath, append(raw, []byte(extraLine)...), 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
			},
		},
		{
			name: "wrong size in manifest",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				rewriteManifest(t, dir, func(m *ReleaseManifest) {
					m.Artifacts[0].Size += 1
				})
				refreshSHA256SUMSManifestDigest(t, dir)
			},
		},
		{
			name: "tampered payload byte",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				target := filepath.Join(dir, ChangelogFile)
				body, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				body[0] ^= 0x01
				if err := os.WriteFile(target, body, 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
			},
		},
		{
			name: "tampered digest in SHA256SUMS",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				sumsPath := filepath.Join(dir, SHA256SUMSFile)
				raw, err := os.ReadFile(sumsPath)
				if err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
				lines[0] = strings.Repeat("f", 64) + "  " + strings.SplitN(lines[0], "  ", 2)[1]
				if err := os.WriteFile(sumsPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing release-manifest.json entry in SHA256SUMS",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				sumsPath := filepath.Join(dir, SHA256SUMSFile)
				raw, err := os.ReadFile(sumsPath)
				if err != nil {
					t.Fatal(err)
				}
				var kept []string
				for line := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\n"), "\n") {
					if strings.HasSuffix(line, "  "+ReleaseManifestFile) {
						continue
					}
					kept = append(kept, line)
				}
				if err := os.WriteFile(sumsPath, []byte(strings.Join(kept, "\n")+"\n"), 0o644); err != nil { //nolint:gosec // negative fixture
					t.Fatal(err)
				}
			},
		},
		{
			name: "invalid schema version 0",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				rewriteManifest(t, dir, func(m *ReleaseManifest) {
					m.Schema = 0
				})
				refreshSHA256SUMSManifestDigest(t, dir)
			},
		},
		{
			name: "invalid schema version 2",
			mutate: func(t *testing.T, dir string) {
				t.Helper()
				rewriteManifest(t, dir, func(m *ReleaseManifest) {
					m.Schema = 2
				})
				refreshSHA256SUMSManifestDigest(t, dir)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := copyTestDir(t, baseDir)
			tc.mutate(t, workDir)
			err := VerifyReleaseEnvelope(workDir)
			if err == nil {
				t.Fatalf("VerifyReleaseEnvelope succeeded for %s, want refusal", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("VerifyReleaseEnvelope error for %s is %T, want *opererr.Error", tc.name, err)
			}
		})
	}
}

func rewriteManifest(t *testing.T, dir string, mutate func(m *ReleaseManifest)) {
	t.Helper()
	path := filepath.Join(dir, ReleaseManifestFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m ReleaseManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	mutate(&m)
	updated, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	updated = append(updated, '\n')
	if err := os.WriteFile(path, updated, 0o644); err != nil { //nolint:gosec // negative fixture
		t.Fatal(err)
	}
}

func refreshSHA256SUMSManifestDigest(t *testing.T, dir string) {
	t.Helper()
	manifestSHA, err := FileSHA256(filepath.Join(dir, ReleaseManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	sumsPath := filepath.Join(dir, SHA256SUMSFile)
	entries, err := ParseChecksumsFile(sumsPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := range entries {
		if entries[i].Name == ReleaseManifestFile {
			entries[i].SHA256 = manifestSHA
		}
	}
	if err := os.WriteFile(sumsPath, []byte(FormatChecksums(entries)), 0o644); err != nil { //nolint:gosec // negative fixture
		t.Fatal(err)
	}
}

// VALIDATES: spec-release-build AC-2, AC-9, AC-11, AC-12, AC-13, AC-18, AC-27,
// and AC-56 — Build and Rebuild extract the tagged commit via git archive,
// produce every supported target archive and checksums.txt (plus hashes.json
// on Rebuild), produce byte-identical artifacts across directories and umasks,
// refuse unsupported targets before any build, and carry zero VPP inputs or
// vpp/ archive members.
// PREVENTS: working-tree contamination, umask-dependent archive drift,
// silently building unsupported targets, or shipping VPP artifacts in release 1.
package buildrelease

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

const testBuildTag = "26.12.03"

func initTestGitRepo(t *testing.T) (repoDir, commitSHA string, commitTime time.Time) {
	t.Helper()
	repoDir = t.TempDir()
	commitTime = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	files := map[string]string{
		"LICENSE":   "Apache-2.0\n",
		"README.md": "# Ze Release Fixture\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(repoDir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	runGit := func(extraEnv []string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), extraEnv...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	runGit(nil, "init", "-b", "main")
	runGit(nil, "config", "user.name", "Ze Test")
	runGit(nil, "config", "user.email", "test@ze.invalid")
	runGit(nil, "config", "commit.gpgsign", "false")
	runGit(nil, "config", "tag.gpgsign", "false")
	runGit(nil, "add", "LICENSE", "README.md")
	dateEnv := []string{
		"GIT_AUTHOR_DATE=" + commitTime.Format(time.RFC3339),
		"GIT_COMMITTER_DATE=" + commitTime.Format(time.RFC3339),
	}
	runGit(dateEnv, "commit", "-m", "initial release fixture")
	runGit(dateEnv, "tag", testBuildTag)
	commitSHA = runGit(nil, "rev-parse", testBuildTag+"^{commit}")
	return repoDir, commitSHA, commitTime
}

func fakeDeterministicBuilder(_ context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
	// Verify we were handed an extracted git archive containing committed files.
	if _, err := os.Stat(filepath.Join(srcDir, "LICENSE")); err != nil {
		return err
	}
	content := "ze-binary:" + meta.Tag + ":" + meta.Commit + ":" + target.Pair() + "\n"
	return os.WriteFile(outputPath, []byte(content), 0o755) //nolint:gosec // synthetic executable fixture
}

func deterministicFakeUpdateSigner() *fakeUpdateSigner {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	edPub, _ := priv.Public().(ed25519.PublicKey)
	pub, err := updatesig.PublicKeyFromEd25519(edPub, "ze-test-release")
	if err != nil {
		panic("BUG: deterministicFakeUpdateSigner: " + err.Error())
	}
	return &fakeUpdateSigner{pub: pub, priv: priv}
}

func testBuildOptions(repoDir, commitSHA string, commitTime time.Time, outputDir string) BuildOptions {
	return BuildOptions{
		RepoRoot:  repoDir,
		Tag:       testBuildTag,
		OutputDir: outputDir,
		GateDeps: GateDeps{
			Now:          func() time.Time { return commitTime.Add(time.Hour) },
			StatusClean:  func(context.Context, string) (string, error) { return "", nil },
			TagExists:    func(context.Context, string, string) (bool, error) { return true, nil },
			VerifyTag:    func(context.Context, string, string) error { return nil },
			ResolveTag:   func(context.Context, string, string) (string, time.Time, error) { return commitSHA, commitTime, nil },
			VerifyCommit: func(context.Context, string, string) error { return nil },
		},
		GPGSigner:    &fakeGPGSigner{},
		UpdateSigner: deterministicFakeUpdateSigner(),
		BuildBinary:  fakeDeterministicBuilder,
	}
}

func TestReleaseBuildProducesEveryArtifact(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)

	// Add an untracked file in working tree (with fake clean gate) to confirm
	// git archive extraction excludes untracked files from the build tree.
	untrackedMarker := "untracked-working-tree-only.txt"
	if err := os.WriteFile(filepath.Join(repoDir, untrackedMarker), []byte("noise"), 0o600); err != nil {
		t.Fatalf("write untracked marker: %v", err)
	}

	outDir := filepath.Join(t.TempDir(), "dist", testBuildTag)
	opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)
	opts.BuildBinary = func(ctx context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		if _, err := os.Stat(filepath.Join(srcDir, untrackedMarker)); err == nil {
			t.Errorf("untracked file %q leaked into extracted git archive dir %s", untrackedMarker, srcDir)
		}
		return fakeDeterministicBuilder(ctx, srcDir, meta, target, outputPath)
	}

	res, err := Build(t.Context(), &opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	supported := SupportedTargets()
	linuxCount := 0
	for i := range supported {
		if supported[i].OS == osLinux {
			linuxCount++
		}
	}
	wantRebuildCount := len(supported) + linuxCount*2 + 2 // archives + debs + rpms + ze.rb + CHANGELOG.md
	wantBuildCount := len(supported)*3 + linuxCount*2 + 2 // archives + debs + rpms + update statements + update sigs + ze.rb + CHANGELOG.md
	if len(res.Artifacts) != wantBuildCount {
		t.Fatalf("len(Artifacts) = %d, want %d", len(res.Artifacts), wantBuildCount)
	}
	for i := range supported {
		wantFile := ArchiveName(testBuildTag, supported[i])
		if _, err := os.Stat(filepath.Join(outDir, wantFile)); err != nil {
			t.Errorf("missing expected archive %s: %v", wantFile, err)
		}
		if supported[i].OS == osLinux {
			debFile := DebName(testBuildTag, supported[i])
			if _, err := os.Stat(filepath.Join(outDir, debFile)); err != nil {
				t.Errorf("missing expected deb %s: %v", debFile, err)
			}
			rpmFile := RPMName(testBuildTag, supported[i])
			if _, err := os.Stat(filepath.Join(outDir, rpmFile)); err != nil {
				t.Errorf("missing expected rpm %s: %v", rpmFile, err)
			}
		}
		stmtFile := UpdateStatementName(testBuildTag, supported[i])
		if _, err := os.Stat(filepath.Join(outDir, stmtFile)); err != nil {
			t.Errorf("missing expected update statement %s: %v", stmtFile, err)
		}
		sigFile := UpdateStatementSigName(testBuildTag, supported[i])
		if _, err := os.Stat(filepath.Join(outDir, sigFile)); err != nil {
			t.Errorf("missing expected update statement sig %s: %v", sigFile, err)
		}
	}
	for _, extraFile := range []string{FormulaFile, ChangelogFile, ChecksumsFile, ChecksumsSigFile} {
		if _, err := os.Stat(filepath.Join(outDir, extraFile)); err != nil {
			t.Errorf("missing %s: %v", extraFile, err)
		}
	}
	if res.ChecksumsSig != filepath.Join(outDir, ChecksumsSigFile) {
		t.Errorf("ChecksumsSig = %q, want %q", res.ChecksumsSig, filepath.Join(outDir, ChecksumsSigFile))
	}
	checksumsBytes, err := os.ReadFile(filepath.Join(outDir, ChecksumsFile))
	if err != nil {
		t.Fatalf("read %s: %v", ChecksumsFile, err)
	}
	for _, listed := range []string{FormulaFile, ChangelogFile} {
		if !strings.Contains(string(checksumsBytes), "  "+listed+"\n") {
			t.Errorf("%s missing %s:\n%s", ChecksumsFile, listed, checksumsBytes)
		}
	}
	if _, err := os.Stat(filepath.Join(outDir, "install.sh")); err == nil {
		t.Errorf("dist directory must not contain withdrawn install.sh")
	}

	// Unsupported target is refused BEFORE any gate or build runs (AC-2).
	gateCalled := false
	badOpts := testBuildOptions(repoDir, commitSHA, commitTime, filepath.Join(t.TempDir(), "out-bad"))
	badOpts.Targets = []string{"windows/amd64"}
	badOpts.GateDeps.StatusClean = func(context.Context, string) (string, error) {
		gateCalled = true
		return "", nil
	}
	_, err = Build(t.Context(), &badOpts)
	if err == nil {
		t.Fatal("Build(windows/amd64) succeeded, want AC-2 refusal")
	}
	if gateCalled {
		t.Errorf("Build ran gate checks before refusing unsupported target")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("unsupported target error is %T, want *opererr.Error", err)
	}
	if !strings.Contains(err.Error(), "windows/amd64") {
		t.Errorf("refusal does not name windows/amd64:\n%s", err.Error())
	}

	// Rebuild produces unsigned artifacts and hashes.json without requiring signing keys.
	rebuildDir := filepath.Join(t.TempDir(), "rebuild")
	rebuildOpts := testBuildOptions(repoDir, commitSHA, commitTime, rebuildDir)
	rebuildOpts.GPGSigner = nil
	rebuildOpts.UpdateSigner = nil
	rebuildOpts.RunID = "987654321"
	rebuildRes, err := Rebuild(t.Context(), &rebuildOpts)
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	rawHashes, err := os.ReadFile(rebuildRes.HashListPath)
	if err != nil {
		t.Fatalf("read hashes.json: %v", err)
	}
	var hl HashList
	if err := json.Unmarshal(rawHashes, &hl); err != nil {
		t.Fatalf("unmarshal hashes.json: %v", err)
	}
	if hl.Tag != testBuildTag || hl.Commit != commitSHA || hl.RunID != "987654321" || hl.GoVersion == "" {
		t.Errorf("unexpected HashList header: %+v", hl)
	}
	if len(hl.Hashes) != wantRebuildCount {
		t.Errorf("len(HashList.Hashes) = %d, want %d", len(hl.Hashes), wantRebuildCount)
	}
}

func TestArtifactsReproducible(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)

	outA := filepath.Join(t.TempDir(), "dir-alpha", testBuildTag)
	outB := filepath.Join(t.TempDir(), "dir-beta-longer-path", testBuildTag)

	origMask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(origMask) })

	optsA := testBuildOptions(repoDir, commitSHA, commitTime, outA)
	resA, err := Build(t.Context(), &optsA)
	if err != nil {
		t.Fatalf("Build A: %v", err)
	}

	syscall.Umask(0o077)
	optsB := testBuildOptions(repoDir, commitSHA, commitTime, outB)
	resB, err := Build(t.Context(), &optsB)
	if err != nil {
		t.Fatalf("Build B: %v", err)
	}

	if len(resA.Artifacts) != len(resB.Artifacts) {
		t.Fatalf("artifact counts differ: %d vs %d", len(resA.Artifacts), len(resB.Artifacts))
	}
	for _, art := range resA.Artifacts {
		pathA := filepath.Join(outA, art.Name)
		pathB := filepath.Join(outB, art.Name)
		if strings.HasSuffix(art.Name, rpmFileSuffix) {
			sumA, err := HashRPMFileWithoutSignatureHeader(pathA)
			if err != nil {
				t.Fatalf("HashRPMFileWithoutSignatureHeader A %s: %v", art.Name, err)
			}
			sumB, err := HashRPMFileWithoutSignatureHeader(pathB)
			if err != nil {
				t.Fatalf("HashRPMFileWithoutSignatureHeader B %s: %v", art.Name, err)
			}
			if sumA != sumB {
				t.Errorf("RPM %s differs past signature header across directories/umasks: %s vs %s", art.Name, sumA, sumB)
			}
		}
		bytesA, err := os.ReadFile(pathA)
		if err != nil {
			t.Fatalf("read A %s: %v", art.Name, err)
		}
		bytesB, err := os.ReadFile(pathB)
		if err != nil {
			t.Fatalf("read B %s: %v", art.Name, err)
		}
		if !bytes.Equal(bytesA, bytesB) {
			t.Errorf("artifact %s is NOT byte-identical across directories/umasks", art.Name)
		}
	}

	sumA, err := os.ReadFile(resA.Checksums)
	if err != nil {
		t.Fatalf("read checksums A: %v", err)
	}
	sumB, err := os.ReadFile(resB.Checksums)
	if err != nil {
		t.Fatalf("read checksums B: %v", err)
	}
	if !bytes.Equal(sumA, sumB) {
		t.Errorf("checksums.txt differs across runs:\nA:\n%s\nB:\n%s", sumA, sumB)
	}
}

func TestReleaseArtifactsCarryNoVPP(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)
	outDir := filepath.Join(t.TempDir(), "dist", testBuildTag)
	opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)

	res, err := Build(t.Context(), &opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	for _, entry := range entries {
		lower := strings.ToLower(entry.Name())
		if strings.Contains(lower, "vpp") {
			t.Errorf("output directory contains forbidden VPP asset %q", entry.Name())
		}
	}
	for _, art := range res.Artifacts {
		if !strings.HasSuffix(art.Name, ".tar.gz") {
			continue
		}
		_, tarEntries := readTarGzEntries(t, filepath.Join(outDir, art.Name))
		for i := range tarEntries {
			if strings.Contains(strings.ToLower(tarEntries[i].hdr.Name), "vpp") {
				t.Errorf("archive %s contains forbidden VPP member %q", art.Name, tarEntries[i].hdr.Name)
			}
		}
	}
}

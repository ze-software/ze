// VALIDATES: spec-release-build AC-2, AC-9, AC-11, AC-12, AC-13, AC-18, AC-27,
// and AC-56 — Build and Rebuild extract the tagged commit via git archive,
// produce every supported target archive and checksums.txt (plus hashes.json
// on Rebuild), produce byte-identical artifacts across directories and umasks,
// refuse unsupported targets before any build, and publish no loose VPP file or
// vpp/ archive member: VPP is inside the Linux ze.
// PREVENTS: working-tree contamination, umask-dependent archive drift,
// silently building unsupported targets, or shipping VPP files beside ze.
package buildrelease

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/pkg/updatesig"
)

const testBuildTag = "26.49.41"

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

func fakeDeterministicSBOMWriter(binaryPath, outPath, version string, createdAt time.Time) (string, error) {
	binSum, err := FileSHA256(binaryPath)
	if err != nil {
		return "", err
	}
	doc := struct {
		SPDXVersion string `json:"spdxVersion"`
		Name        string `json:"name"`
		Version     string `json:"version"`
		Created     string `json:"created"`
		BinarySHA   string `json:"binary-sha256"`
	}{
		SPDXVersion: "SPDX-2.3",
		Name:        filepath.Base(binaryPath),
		Version:     version,
		Created:     createdAt.UTC().Format(time.RFC3339),
		BinarySHA:   binSum,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')
	if err := writeFileAtomically(outPath, func(w io.Writer) error {
		_, writeErr := w.Write(raw)
		return writeErr
	}); err != nil {
		return "", err
	}
	return FileSHA256(outPath)
}

func deterministicFakeUpdateSigner() *fakeUpdateSigner {
	seed := make([]byte, mldsa.PrivateKeySize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
	if err != nil {
		panic("BUG: deterministicFakeUpdateSigner: " + err.Error())
	}
	pub, err := updatesig.PublicKeyFromMLDSA87(priv.PublicKey(), "ze-test-release")
	if err != nil {
		panic("BUG: deterministicFakeUpdateSigner: " + err.Error())
	}
	return &fakeUpdateSigner{
		pub:  pub,
		priv: priv,
		signFn: func(statementBytes []byte) ([]byte, error) {
			return updatesig.SignWith(statementBytes, updatesig.NamespaceBinary, pub, func(preimage []byte) ([]byte, error) {
				return priv.SignDeterministic(preimage, nil)
			})
		},
	}
}

func fakeDeterministicCompletions(_ context.Context, _ string, _ TagMetadata, hostBinary string) (PackageCompletions, error) {
	if strings.TrimSpace(hostBinary) == "" {
		return PackageCompletions{}, errors.New("fake completions called with empty hostBinary")
	}
	return PackageCompletions{
		Bash: []byte("# ze bash completion\nlocal commands=\"bgp cli doctor init show\"\ncomplete -F _ze ze\n"),
		Zsh:  []byte("#compdef ze\ncommands=(\n    'bgp:BGP tools'\n    'init:Bootstrap database'\n    'show:Show daemon state'\n)\ncompdef _ze ze\n"),
		Fish: []byte("# ze fish completion\ncomplete -c ze -f\ncomplete -c ze -n __ze_needs_command -a bgp -d 'BGP tools'\ncomplete -c ze -n __ze_needs_command -a show -d 'Show daemon state'\n"),
	}, nil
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
		GPGSigner:           &fakeGPGSigner{},
		UpdateSigner:        deterministicFakeUpdateSigner(),
		BuildBinary:         fakeDeterministicBuilder,
		GenerateCompletions: fakeDeterministicCompletions,
		WriteSBOM:           fakeDeterministicSBOMWriter,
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
	opts.VPPBundlePin = makeTestLinuxVPPPin(t)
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
	sources := len(opts.VPPBundlePin.Sources)
	wantRebuildCount := len(supported) + linuxCount*3 + 2 + sources // archives + debs + rpms + sboms + ze.rb + CHANGELOG.md + VPP sources
	wantBuildCount := len(supported)*3 + linuxCount*3 + 2 + sources // archives + debs + rpms + sboms + update statements + update sigs + ze.rb + CHANGELOG.md + VPP sources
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
			sbomFile := BinarySBOMName(testBuildTag, supported[i])
			if _, err := os.Stat(filepath.Join(outDir, sbomFile)); err != nil {
				t.Errorf("missing expected sbom %s: %v", sbomFile, err)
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
	for _, extraFile := range []string{
		FormulaFile,
		ChangelogFile,
		ChecksumsFile,
		ChecksumsSigFile,
		ReleaseManifestFile,
		ReleaseManifestSigFile,
		SHA256SUMSFile,
		SHA256SUMSSigFile,
	} {
		if _, err := os.Stat(filepath.Join(outDir, extraFile)); err != nil {
			t.Errorf("missing %s: %v", extraFile, err)
		}
	}
	if err := VerifyReleaseEnvelope(outDir); err != nil {
		t.Errorf("VerifyReleaseEnvelope(Build): %v", err)
	}
	if res.ChecksumsSig != filepath.Join(outDir, ChecksumsSigFile) {
		t.Errorf("ChecksumsSig = %q, want %q", res.ChecksumsSig, filepath.Join(outDir, ChecksumsSigFile))
	}
	checksumsBytes, err := os.ReadFile(filepath.Join(outDir, ChecksumsFile))
	if err != nil {
		t.Fatalf("read %s: %v", ChecksumsFile, err)
	}
	listedFiles := []string{FormulaFile, ChangelogFile}
	for _, source := range opts.VPPBundlePin.Sources {
		if _, err := os.Stat(filepath.Join(outDir, source.Name)); err != nil {
			t.Errorf("missing VPP source archive %s: %v", source.Name, err)
		}
		listedFiles = append(listedFiles, source.Name)
	}
	for _, listed := range listedFiles {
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
	rebuildOpts.VPPBundlePin = opts.VPPBundlePin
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
	optsA.VPPBundlePin = makeTestLinuxVPPPin(t)
	resA, err := Build(t.Context(), &optsA)
	if err != nil {
		t.Fatalf("Build A: %v", err)
	}

	syscall.Umask(0o077)
	optsB := testBuildOptions(repoDir, commitSHA, commitTime, outB)
	optsB.VPPBundlePin = optsA.VPPBundlePin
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

// VPP travels inside the Linux ze alone: no archive member and no published
// file is a loose piece of it.
func TestReleaseArtifactsCarryNoLooseVPP(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)
	outDir := filepath.Join(t.TempDir(), "dist", testBuildTag)
	opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)
	opts.VPPBundlePin = makeTestLinuxVPPPin(t)

	res, err := Build(t.Context(), &opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	for _, entry := range entries {
		// The source archives the licences require are published by design.
		if slices.ContainsFunc(opts.VPPBundlePin.Sources, func(s VPPPinnedSource) bool { return s.Name == entry.Name() }) {
			continue
		}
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

func TestBuildEmitsSBOMAndClosedEnvelope(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	repoDir, commitSHA, commitTime := initTestGitRepo(t)

	realBinarySBOM := func(_, outPath, version string, createdAt time.Time) (string, error) {
		return appliance.WriteBinarySBOM(exe, outPath, version, createdAt)
	}

	vppPin := makeTestLinuxVPPPin(t)
	newRebuildOpts := func(outDir string) BuildOptions {
		opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)
		opts.VPPBundlePin = vppPin
		opts.Targets = []string{"linux/amd64", "linux/arm64"}
		opts.GPGSigner = nil
		opts.UpdateSigner = nil
		opts.BuildBinary = fakeDeterministicBuilder
		opts.WriteSBOM = realBinarySBOM
		return opts
	}

	dirA := filepath.Join(t.TempDir(), "rebuild-a", testBuildTag)
	dirB := filepath.Join(t.TempDir(), "rebuild-b-longer-dir", testBuildTag)

	optsA := newRebuildOpts(dirA)
	resA, err := Rebuild(t.Context(), &optsA)
	if err != nil {
		t.Fatalf("Rebuild A: %v", err)
	}
	optsB := newRebuildOpts(dirB)
	resB, err := Rebuild(t.Context(), &optsB)
	if err != nil {
		t.Fatalf("Rebuild B: %v", err)
	}

	if err := VerifyReleaseEnvelope(dirA); err != nil {
		t.Fatalf("VerifyReleaseEnvelope(dirA): %v", err)
	}
	if err := VerifyReleaseEnvelope(dirB); err != nil {
		t.Fatalf("VerifyReleaseEnvelope(dirB): %v", err)
	}

	linuxTargets := []Target{
		{OS: osLinux, Arch: archAMD64},
		{OS: osLinux, Arch: archARM64},
	}
	checkIdentical := []string{
		ReleaseManifestFile,
		SHA256SUMSFile,
		ChecksumsFile,
		HashListFile,
	}
	for _, tgt := range linuxTargets {
		checkIdentical = append(checkIdentical, BinarySBOMName(testBuildTag, tgt))
	}

	for _, name := range checkIdentical {
		bytesA, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatalf("read A %s: %v", name, err)
		}
		bytesB, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatalf("read B %s: %v", name, err)
		}
		if !bytes.Equal(bytesA, bytesB) {
			t.Errorf("%s is not byte-identical across two Rebuild runs", name)
		}
	}

	// Verify real SPDX 2.3 JSON fields produced by appliance.WriteBinarySBOM.
	sbomName := BinarySBOMName(testBuildTag, linuxTargets[0])
	rawSBOM, err := os.ReadFile(filepath.Join(dirA, sbomName))
	if err != nil {
		t.Fatalf("read %s: %v", sbomName, err)
	}
	var parsedSBOM struct {
		SPDXVersion  string `json:"spdxVersion"`
		DataLicense  string `json:"dataLicense"`
		SPDXID       string `json:"SPDXID"`
		CreationInfo struct {
			Created string `json:"created"`
		} `json:"creationInfo"`
		Packages []struct {
			Name string `json:"name"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(rawSBOM, &parsedSBOM); err != nil {
		t.Fatalf("unmarshal %s: %v", sbomName, err)
	}
	if parsedSBOM.SPDXVersion != "SPDX-2.3" {
		t.Errorf("spdxVersion = %q, want SPDX-2.3", parsedSBOM.SPDXVersion)
	}
	if parsedSBOM.DataLicense != "CC0-1.0" {
		t.Errorf("dataLicense = %q, want CC0-1.0", parsedSBOM.DataLicense)
	}
	if parsedSBOM.SPDXID != "SPDXRef-DOCUMENT" {
		t.Errorf("SPDXID = %q, want SPDXRef-DOCUMENT", parsedSBOM.SPDXID)
	}
	if parsedSBOM.CreationInfo.Created != commitTime.UTC().Format(time.RFC3339) {
		t.Errorf("creationInfo.created = %q, want %q", parsedSBOM.CreationInfo.Created, commitTime.UTC().Format(time.RFC3339))
	}
	if len(parsedSBOM.Packages) < 2 {
		t.Errorf("expected main binary + Go module packages in %s, got %d", sbomName, len(parsedSBOM.Packages))
	}

	// Verify hashes.json carries the *.spdx.json digests and BuildResult carries envelope paths.
	hlA, err := ReadHashList(resA.HashListPath)
	if err != nil {
		t.Fatalf("ReadHashList(A): %v", err)
	}
	if _, ok := hlA.Hashes[sbomName]; !ok {
		t.Errorf("hashes.json missing %s", sbomName)
	}
	if resA.ReleaseManifest != filepath.Join(dirA, ReleaseManifestFile) {
		t.Errorf("resA.ReleaseManifest = %q, want %q", resA.ReleaseManifest, filepath.Join(dirA, ReleaseManifestFile))
	}
	if resB.SHA256SUMS != filepath.Join(dirB, SHA256SUMSFile) {
		t.Errorf("resB.SHA256SUMS = %q, want %q", resB.SHA256SUMS, filepath.Join(dirB, SHA256SUMSFile))
	}

	// Verify signed Build path also emits detached .asc envelope signatures and passes verification.
	buildDir := filepath.Join(t.TempDir(), "build-signed", testBuildTag)
	buildOpts := testBuildOptions(repoDir, commitSHA, commitTime, buildDir)
	buildOpts.VPPBundlePin = vppPin
	buildOpts.Targets = []string{"linux/amd64"}
	buildOpts.BuildBinary = fakeDeterministicBuilder
	buildOpts.WriteSBOM = realBinarySBOM
	buildRes, err := Build(t.Context(), &buildOpts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if buildRes.ReleaseManifestSig != filepath.Join(buildDir, ReleaseManifestSigFile) {
		t.Errorf("ReleaseManifestSig = %q, want %q", buildRes.ReleaseManifestSig, filepath.Join(buildDir, ReleaseManifestSigFile))
	}
	if buildRes.SHA256SUMSSig != filepath.Join(buildDir, SHA256SUMSSigFile) {
		t.Errorf("SHA256SUMSSig = %q, want %q", buildRes.SHA256SUMSSig, filepath.Join(buildDir, SHA256SUMSSigFile))
	}
	if err := VerifyReleaseEnvelope(buildDir); err != nil {
		t.Fatalf("VerifyReleaseEnvelope(Build): %v", err)
	}
}

func TestGeneratePackageCompletionsCleanEnvAndLEGuard(t *testing.T) {
	t.Setenv("ZE_COMPLETION_POISON", "must-not-leak")

	dir := t.TempDir()
	stubPath := filepath.Join(dir, "ze")
	stubScript := `#!/bin/sh
set -eu
if [ "${ZE_COMPLETION_POISON:-}" != "" ]; then
  echo "ambient env leaked" >&2
  exit 1
fi
if [ "${HOME:-}" = "" ] || [ "${TMPDIR:-}" = "" ]; then
  echo "missing clean HOME/TMPDIR" >&2
  exit 1
fi
if [ "${1:-}" != "completion" ]; then
  exit 1
fi
case "${2:-}" in
  bash)
    printf '# home=%s\nlocal commands="bgp cli doctor init show"\ncomplete -F _ze ze\n' "$HOME"
    ;;
  zsh)
    printf '#compdef ze\ncommands=(\n    '\''bgp:BGP tools'\''\n    '\''show:Show state'\''\n)\ncompdef _ze ze\n'
    ;;
  fish)
    printf 'complete -c ze -f\ncomplete -c ze -n __ze_needs_command -a bgp -d '\''BGP tools'\''\n'
    ;;
  *)
    exit 1
    ;;
esac
`
	if err := os.WriteFile(stubPath, []byte(stubScript), 0o755); err != nil { //nolint:gosec // synthetic executable completion test stub
		t.Fatalf("write stub ze: %v", err)
	}

	got, err := GeneratePackageCompletions(t.Context(), dir, TagMetadata{Tag: testBuildTag}, stubPath)
	if err != nil {
		t.Fatalf("GeneratePackageCompletions: %v", err)
	}
	if !bytes.Contains(got.Bash, []byte("ze-completion-env-")) {
		t.Errorf("expected isolated HOME inside bash stub output, got:\n%s", got.Bash)
	}
	if !bytes.Contains(got.Zsh, []byte("#compdef ze")) {
		t.Errorf("unexpected zsh output:\n%s", got.Zsh)
	}
	if !bytes.Contains(got.Fish, []byte("complete -c ze")) {
		t.Errorf("unexpected fish output:\n%s", got.Fish)
	}

	// Empty completion or leaked 'le' root command in any shell must fail closed.
	poisonedCases := []struct {
		name string
		comp PackageCompletions
	}{
		{
			name: "empty bash",
			comp: PackageCompletions{Bash: []byte(" \n"), Zsh: got.Zsh, Fish: got.Fish},
		},
		{
			name: "empty zsh",
			comp: PackageCompletions{Bash: got.Bash, Zsh: nil, Fish: got.Fish},
		},
		{
			name: "empty fish",
			comp: PackageCompletions{Bash: got.Bash, Zsh: got.Zsh, Fish: []byte("")},
		},
		{
			name: "bash le command",
			comp: PackageCompletions{
				Bash: []byte("local commands=\"bgp le show\"\ncomplete -F _ze ze\n"),
				Zsh:  got.Zsh,
				Fish: got.Fish,
			},
		},
		{
			name: "bash le case branch",
			comp: PackageCompletions{
				Bash: []byte("local commands=\"bgp show\"\nle)\n  ;;\n"),
				Zsh:  got.Zsh,
				Fish: got.Fish,
			},
		},
		{
			name: "zsh le entry",
			comp: PackageCompletions{
				Bash: got.Bash,
				Zsh:  []byte("#compdef ze\ncommands=(\n    'le:Development launcher'\n)\n"),
				Fish: got.Fish,
			},
		},
		{
			name: "fish le entry",
			comp: PackageCompletions{
				Bash: got.Bash,
				Zsh:  got.Zsh,
				Fish: []byte("complete -c ze -n __ze_needs_command -a le -d 'Development launcher'\n"),
			},
		},
	}
	for _, tc := range poisonedCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePackageCompletions(tc.comp)
			if err == nil {
				t.Fatalf("ValidatePackageCompletions(%s) succeeded, want refusal", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("ValidatePackageCompletions(%s) error is %T, want *opererr.Error", tc.name, err)
			}
		})
	}
}

func TestBuildReusesOrCompilesHostBinaryForCompletions(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)
	hostPair := runtime.GOOS + "/" + runtime.GOARCH
	otherLinux := "linux/amd64"
	if hostPair == otherLinux {
		otherLinux = "linux/arm64"
	}

	// Case 1: Host target is included in requested targets -> reuse host binary, no extra build.
	var builtTargets []string
	var receivedHostBin string
	reuseDir := filepath.Join(t.TempDir(), "reuse", testBuildTag)
	reuseOpts := testBuildOptions(repoDir, commitSHA, commitTime, reuseDir)
	reuseOpts.VPPBundlePin = makeTestLinuxVPPPin(t)
	reuseOpts.GPGSigner = nil
	reuseOpts.UpdateSigner = nil
	reuseOpts.Targets = []string{otherLinux, hostPair}
	reuseOpts.BuildBinary = func(ctx context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		builtTargets = append(builtTargets, target.Pair())
		return fakeDeterministicBuilder(ctx, srcDir, meta, target, outputPath)
	}
	reuseOpts.GenerateCompletions = func(ctx context.Context, srcDir string, meta TagMetadata, hostBinary string) (PackageCompletions, error) {
		receivedHostBin = hostBinary
		return fakeDeterministicCompletions(ctx, srcDir, meta, hostBinary)
	}
	if _, err := Rebuild(t.Context(), &reuseOpts); err != nil {
		t.Fatalf("Rebuild(reuse): %v", err)
	}
	if len(builtTargets) != 2 {
		t.Fatalf("reuse built %d binaries (%v), want 2", len(builtTargets), builtTargets)
	}
	wantSuffix := filepath.Join(runtime.GOOS+"_"+runtime.GOARCH, "ze")
	if !strings.HasSuffix(receivedHostBin, wantSuffix) {
		t.Errorf("GenerateCompletions hostBinary = %q, want suffix %q", receivedHostBin, wantSuffix)
	}

	// Case 2: Host target is absent from requested targets -> compile temporary bin/host/ze once.
	builtTargets = nil
	receivedHostBin = ""
	extraDir := filepath.Join(t.TempDir(), "extra-host", testBuildTag)
	extraOpts := testBuildOptions(repoDir, commitSHA, commitTime, extraDir)
	extraOpts.VPPBundlePin = reuseOpts.VPPBundlePin
	extraOpts.GPGSigner = nil
	extraOpts.UpdateSigner = nil
	extraOpts.Targets = []string{otherLinux}
	extraOpts.BuildBinary = func(ctx context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		builtTargets = append(builtTargets, target.Pair())
		return fakeDeterministicBuilder(ctx, srcDir, meta, target, outputPath)
	}
	extraOpts.GenerateCompletions = func(ctx context.Context, srcDir string, meta TagMetadata, hostBinary string) (PackageCompletions, error) {
		receivedHostBin = hostBinary
		return fakeDeterministicCompletions(ctx, srcDir, meta, hostBinary)
	}
	if _, err := Rebuild(t.Context(), &extraOpts); err != nil {
		t.Fatalf("Rebuild(extra-host): %v", err)
	}
	if len(builtTargets) != 2 {
		t.Fatalf("extra-host built %d binaries (%v), want 2 (target + host)", len(builtTargets), builtTargets)
	}
	if builtTargets[1] != hostPair {
		t.Errorf("second compiled target = %q, want host %q", builtTargets[1], hostPair)
	}
	wantHostSuffix := filepath.Join("host", "ze")
	if !strings.HasSuffix(receivedHostBin, wantHostSuffix) {
		t.Errorf("GenerateCompletions hostBinary = %q, want suffix %q", receivedHostBin, wantHostSuffix)
	}
}

// makeTestLinuxVPPPin answers a pin with a bundle for each supported Linux
// target, which a release of all targets needs.
func makeTestLinuxVPPPin(t *testing.T) *VPPBundlePin {
	t.Helper()
	pin, _, _ := makeTestVPPBundlePin(t, archAMD64)
	other, _, _ := makeTestVPPBundlePin(t, archARM64)
	maps.Copy(pin.Bundles, other.Bundles)
	return pin
}

func makeTestVPPBundlePin(t *testing.T, arch string) (*VPPBundlePin, string, string) {
	t.Helper()
	assetDir := t.TempDir()
	binSum := sha256.Sum256([]byte("vpp-bin"))
	manifest := programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          "vpp",
		Version:       "26.06",
		SourceCommit:  "c3200b88dc46bd380f00a49ca3392a102cc1980b",
		PatchDigest:   "69b08019efa5dcd203f13aabf091f276e0fc0aacdb87a0f0d33e8a1e195d9fa3",
		Arch:          arch,
		Entry:         "bin/vpp",
		PluginDir:     "lib/vpp_plugins",
		Files: []programbundle.ManifestFile{
			{
				Path:   "bin/vpp",
				Type:   programbundle.EntryTypeFile,
				Mode:   0o755,
				Size:   7,
				SHA256: hex.EncodeToString(binSum[:]),
			},
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	archiveBytes := []byte("synthetic-zstd-vpp-bundle-" + arch)
	sourceBytes := []byte("synthetic-glibc-lgpl-source-archive\n")

	manifestPath := filepath.Join(assetDir, "manifest-"+arch+".json")
	archivePath := filepath.Join(assetDir, "vpp-bundle-"+arch+".tar.zst")
	sourceName := "glibc-2.39-vpp-source.tar.xz"
	sourcePath := filepath.Join(assetDir, sourceName)

	for path, body := range map[string][]byte{
		manifestPath: manifestBytes,
		archivePath:  archiveBytes,
		sourcePath:   sourceBytes,
	} {
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	hexDigest := func(b []byte) string {
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	manifestSHA := hexDigest(manifestBytes)
	archiveSHA := hexDigest(archiveBytes)
	sourceSHA := hexDigest(sourceBytes)

	pin := &VPPBundlePin{
		Version:      manifest.Version,
		SourceCommit: manifest.SourceCommit,
		PatchDigest:  manifest.PatchDigest,
		Bundles: map[string]VPPPinnedBundle{
			"linux/" + arch: {
				ArchiveName:    "vpp-bundle.tar.zst",
				ArchiveURL:     "file://" + filepath.ToSlash(archivePath),
				ArchiveSHA256:  archiveSHA,
				ManifestName:   "manifest.json",
				ManifestURL:    "file://" + filepath.ToSlash(manifestPath),
				ManifestSHA256: manifestSHA,
			},
		},
		Sources: []VPPPinnedSource{
			{
				Name:      sourceName,
				Component: "glibc",
				License:   "LGPL-2.1-or-later",
				URL:       "file://" + filepath.ToSlash(sourcePath),
				SHA256:    sourceSHA,
			},
		},
		Licenses: []VPPComponentLicense{
			{
				Component: "vpp",
				License:   "Apache-2.0",
				Copyright: "FD.io VPP Contributors",
				Text:      "Apache License Version 2.0",
			},
			{
				Component: "glibc",
				License:   "LGPL-2.1-or-later",
				Copyright: "Free Software Foundation",
				Text:      "GNU Lesser General Public License",
			},
		},
	}
	return pin, archivePath, sourceName
}

// VALIDATES: spec-vpp-embedded-runtime AC-25: pinned VPP bundle and LGPL
// source archives are fetched by SHA-256 without building VPP, mismatched
// digests fail naming both digests and the re-fetch command, and LGPL source
// archives appear in outputDir and checksums.txt.
// PREVENTS: rebuilding VPP during release builds or silently accepting corrupt
// or tampered bundle/source digests.
func TestReleaseBuildFetchesBundleByDigest(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)
	pin, archivePath, sourceName := makeTestVPPBundlePin(t, archAMD64)

	outDir := filepath.Join(t.TempDir(), "dist-vpp", testBuildTag)
	opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)
	opts.GPGSigner = nil
	opts.UpdateSigner = nil
	opts.Targets = []string{"linux/amd64"}
	opts.VPPBundlePin = pin
	opts.BuildBinary = func(_ context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		if target.OS != osLinux {
			return os.WriteFile(outputPath, []byte("ze-host:"+meta.Tag+":"+target.Pair()), 0o755) //nolint:gosec // synthetic test binary
		}
		manifestBody, err := os.ReadFile(filepath.Join(srcDir, "internal", "component", "vpp", "embedded", "manifest.json"))
		if err != nil {
			return err
		}
		archiveBody, err := os.ReadFile(filepath.Join(srcDir, "internal", "component", "vpp", "embedded", "vpp-bundle.tar.zst"))
		if err != nil {
			return err
		}
		body := append([]byte("ze:"+meta.Tag+":"+target.Pair()+":"), manifestBody...)
		body = append(body, archiveBody...)
		return os.WriteFile(outputPath, body, 0o755) //nolint:gosec // synthetic test binary
	}

	res, err := Rebuild(t.Context(), &opts)
	if err != nil {
		t.Fatalf("Rebuild with VPPBundlePin: %v", err)
	}
	if err := VerifyReleaseEnvelope(outDir); err != nil {
		t.Fatalf("VerifyReleaseEnvelope(dist-vpp): %v", err)
	}
	checksumsBody, err := os.ReadFile(res.Checksums)
	if err != nil {
		t.Fatalf("read checksums: %v", err)
	}
	if !strings.Contains(string(checksumsBody), sourceName) {
		t.Errorf("checksums.txt missing LGPL source archive %s:\n%s", sourceName, checksumsBody)
	}

	// Corrupt pinned archive digest -> build MUST fail naming BOTH expected and actual digests + re-fetch command.
	badPin, _, _ := makeTestVPPBundlePin(t, archAMD64)
	entry := badPin.Bundles["linux/amd64"]
	wrongWant := strings.Repeat("0", 64)
	actualBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	actualSum := sha256.Sum256(actualBytes)
	actualHex := hex.EncodeToString(actualSum[:])
	entry.ArchiveURL = "file://" + filepath.ToSlash(archivePath)
	entry.ArchiveSHA256 = wrongWant
	badPin.Bundles["linux/amd64"] = entry

	badOut := filepath.Join(t.TempDir(), "dist-bad", testBuildTag)
	badOpts := testBuildOptions(repoDir, commitSHA, commitTime, badOut)
	badOpts.GPGSigner = nil
	badOpts.UpdateSigner = nil
	badOpts.Targets = []string{"linux/amd64"}
	badOpts.VPPBundlePin = badPin

	_, badErr := Rebuild(t.Context(), &badOpts)
	if badErr == nil {
		t.Fatal("Rebuild accepted mismatched VPP bundle SHA-256")
	}
	msg := badErr.Error()
	for _, want := range []string{wrongWant, actualHex, "fetch "} {
		if !strings.Contains(msg, want) {
			t.Errorf("digest mismatch error missing %q:\n%s", want, msg)
		}
	}
}

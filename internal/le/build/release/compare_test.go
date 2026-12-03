// VALIDATES: spec-release-build AC-12, AC-27, AC-29, R-9 — RPM hashing skips
// ONLY the 8-byte-padded signature header (leaving lead, main header, and
// payload fully hashed), Rebuild's hashes.json matches Build's local artifacts
// (even with signed RPMs and maintainer-only signatures present), and
// CompareHashLists refuses every mismatch naming all differing fields and
// artifacts with both local and CI values.
// PREVENTS: publishing a tampered or non-reproducible release, false mismatches
// caused by OpenPGP RPM signatures, or skipping mismatch details.
package buildrelease

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

func buildSyntheticRPM(leadBody, sigIndex, sigData, mainIndex, mainData, payload []byte) []byte {
	var buf bytes.Buffer

	var lead [rpmLeadSize]byte
	copy(lead[:len(rpmLeadMagic)], rpmLeadMagic[:])
	copy(lead[len(rpmLeadMagic):], leadBody)
	buf.Write(lead[:])

	// Signature header intro + index + data + 8-byte alignment pad.
	var sigIntro [rpmHeaderIntroSize]byte
	copy(sigIntro[:len(rpmHeaderMagic)], rpmHeaderMagic[:])
	binary.BigEndian.PutUint32(sigIntro[8:12], uint32(len(sigIndex)/rpmHeaderIndexSize))
	binary.BigEndian.PutUint32(sigIntro[12:16], uint32(len(sigData)))
	buf.Write(sigIntro[:])
	buf.Write(sigIndex)
	buf.Write(sigData)
	sigBodyLen := len(sigIndex) + len(sigData)
	if pad := (rpmSignaturePadAlign - (sigBodyLen % rpmSignaturePadAlign)) % rpmSignaturePadAlign; pad > 0 {
		buf.Write(make([]byte, pad))
	}

	// Main header intro + index + data.
	var mainIntro [rpmHeaderIntroSize]byte
	copy(mainIntro[:len(rpmHeaderMagic)], rpmHeaderMagic[:])
	binary.BigEndian.PutUint32(mainIntro[8:12], uint32(len(mainIndex)/rpmHeaderIndexSize))
	binary.BigEndian.PutUint32(mainIntro[12:16], uint32(len(mainData)))
	buf.Write(mainIntro[:])
	buf.Write(mainIndex)
	buf.Write(mainData)

	// Payload.
	buf.Write(payload)
	return buf.Bytes()
}

func TestRPMHashSkipsSignatureHeader(t *testing.T) {
	leadBody := []byte("ze-26.12.03-1.x86_64")
	mainIndex := make([]byte, rpmHeaderIndexSize)
	mainIndex[0] = 0x01
	mainData := []byte("main-rpm-header-metadata-payload")
	payload := []byte("cpio-xz-compressed-rpm-payload-bytes")

	// Unsigned RPM: small signature header (1 index entry, 5 data bytes -> needs 3 pad bytes).
	unsignedSigIndex := make([]byte, rpmHeaderIndexSize)
	unsignedSigData := []byte("sha25")
	rpmUnsigned := buildSyntheticRPM(leadBody, unsignedSigIndex, unsignedSigData, mainIndex, mainData, payload)

	// Signed RPM: larger signature header (3 index entries, 257 data bytes -> needs 7 pad bytes)
	// with completely different OpenPGP signature bytes.
	signedSigIndex := make([]byte, 3*rpmHeaderIndexSize)
	signedSigIndex[0] = 0xaa
	signedSigData := bytes.Repeat([]byte{0x5a}, 257)
	rpmSigned := buildSyntheticRPM(leadBody, signedSigIndex, signedSigData, mainIndex, mainData, payload)

	if bytes.Equal(rpmUnsigned, rpmSigned) {
		t.Fatal("test fixture error: signed and unsigned RPMs must differ in raw bytes")
	}

	hashUnsigned, err := HashRPMWithoutSignatureHeader(bytes.NewReader(rpmUnsigned))
	if err != nil {
		t.Fatalf("HashRPMWithoutSignatureHeader(unsigned): %v", err)
	}
	hashSigned, err := HashRPMWithoutSignatureHeader(bytes.NewReader(rpmSigned))
	if err != nil {
		t.Fatalf("HashRPMWithoutSignatureHeader(signed): %v", err)
	}
	if hashUnsigned != hashSigned {
		t.Fatalf("RPM hash differed across signature headers: unsigned=%s signed=%s", hashUnsigned, hashSigned)
	}

	// Flipping a single byte in the lead MUST change the hash.
	mutLead := append([]byte(nil), leadBody...)
	mutLead[0] ^= 0x01
	rpmMutLead := buildSyntheticRPM(mutLead, unsignedSigIndex, unsignedSigData, mainIndex, mainData, payload)
	hashMutLead, err := HashRPMWithoutSignatureHeader(bytes.NewReader(rpmMutLead))
	if err != nil {
		t.Fatalf("HashRPMWithoutSignatureHeader(mutLead): %v", err)
	}
	if hashMutLead == hashUnsigned {
		t.Error("single-byte change in RPM lead did not change hash")
	}

	// Flipping a single byte in the main header MUST change the hash.
	mutMain := append([]byte(nil), mainData...)
	mutMain[len(mutMain)-1] ^= 0x01
	rpmMutMain := buildSyntheticRPM(leadBody, unsignedSigIndex, unsignedSigData, mainIndex, mutMain, payload)
	hashMutMain, err := HashRPMWithoutSignatureHeader(bytes.NewReader(rpmMutMain))
	if err != nil {
		t.Fatalf("HashRPMWithoutSignatureHeader(mutMain): %v", err)
	}
	if hashMutMain == hashUnsigned {
		t.Error("single-byte change in RPM main header did not change hash")
	}

	// Flipping a single byte in the payload MUST change the hash.
	mutPayload := append([]byte(nil), payload...)
	mutPayload[0] ^= 0x80
	rpmMutPayload := buildSyntheticRPM(leadBody, unsignedSigIndex, unsignedSigData, mainIndex, mainData, mutPayload)
	hashMutPayload, err := HashRPMWithoutSignatureHeader(bytes.NewReader(rpmMutPayload))
	if err != nil {
		t.Fatalf("HashRPMWithoutSignatureHeader(mutPayload): %v", err)
	}
	if hashMutPayload == hashUnsigned {
		t.Error("single-byte change in RPM payload did not change hash")
	}

	// Corrupt RPMs are refused.
	for name, bad := range map[string][]byte{
		"bad lead magic":      make([]byte, 128),
		"truncated lead":      rpmUnsigned[:20],
		"bad signature magic": append(append([]byte(nil), rpmUnsigned[:rpmLeadSize]...), make([]byte, 32)...),
		"truncated sig body":  rpmSigned[:rpmLeadSize+rpmHeaderIntroSize+10],
	} {
		if _, err := HashRPMWithoutSignatureHeader(bytes.NewReader(bad)); err == nil {
			t.Errorf("HashRPMWithoutSignatureHeader(%s) succeeded, want error", name)
		}
	}
}

func TestRebuildHashListMatchesBuild(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)

	// Attach a synthetic RPM via PostArchiveHooks where Build writes a signed
	// RPM and Rebuild writes an unsigned RPM with identical lead/main/payload.
	leadBody := []byte("ze-26.12.03-1.x86_64")
	mainIndex := make([]byte, rpmHeaderIndexSize)
	mainData := []byte("ze-main-header")
	payload := []byte("ze-rpm-payload")
	rpmName := "ze-" + testBuildTag + "-1.x86_64.rpm"

	unsignedRPM := buildSyntheticRPM(leadBody, make([]byte, rpmHeaderIndexSize), []byte("u"), mainIndex, mainData, payload)
	signedRPM := buildSyntheticRPM(leadBody, make([]byte, 2*rpmHeaderIndexSize), bytes.Repeat([]byte("S"), 90), mainIndex, mainData, payload)

	rpmHook := func(body []byte) PostArchiveHook {
		return func(_ context.Context, pctx *PostArchiveContext) ([]ArtifactRecord, error) {
			path := filepath.Join(pctx.OutputDir, rpmName)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				return nil, err
			}
			sum, err := FileSHA256(path)
			if err != nil {
				return nil, err
			}
			return []ArtifactRecord{{Name: rpmName, Kind: "rpm", OS: osLinux, Arch: archAMD64, SHA256: sum}}, nil
		}
	}

	buildDir := filepath.Join(t.TempDir(), "build")
	buildOpts := testBuildOptions(repoDir, commitSHA, commitTime, buildDir)
	buildOpts.PostArchiveHooks = []PostArchiveHook{rpmHook(signedRPM)}
	if _, err := Build(t.Context(), &buildOpts); err != nil {
		t.Fatalf("Build: %v", err)
	}

	rebuildDir := filepath.Join(t.TempDir(), "rebuild")
	rebuildOpts := testBuildOptions(repoDir, commitSHA, commitTime, rebuildDir)
	rebuildOpts.RunID = "424242"
	rebuildOpts.PostArchiveHooks = []PostArchiveHook{rpmHook(unsignedRPM)}
	rebuildRes, err := Rebuild(t.Context(), &rebuildOpts)
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	ciHashes, err := ReadHashList(rebuildRes.HashListPath)
	if err != nil {
		t.Fatalf("ReadHashList: %v", err)
	}
	localHashes, err := LocalHashList(buildDir, testBuildTag, commitSHA, runtime.Version())
	if err != nil {
		t.Fatalf("LocalHashList: %v", err)
	}

	if err := CompareHashLists(localHashes, ciHashes); err != nil {
		t.Fatalf("CompareHashLists(build, rebuild) failed:\n%v", err)
	}
}

func TestCompareHashListsReportsEveryMismatch(t *testing.T) {
	local := HashList{
		Tag:       "26.12.03",
		Commit:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		GoVersion: "go1.26.0",
		Hashes: map[string]string{
			"ze_26.12.03_linux_amd64.tar.gz": "1111",
			"ze_26.12.03_linux_arm64.tar.gz": "2222",
			"local-only.deb":                 "3333",
		},
	}
	ci := HashList{
		Tag:       "26.12.04",
		Commit:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		GoVersion: "go1.26.1",
		RunID:     "999",
		Hashes: map[string]string{
			"ze_26.12.03_linux_amd64.tar.gz": "1111",
			"ze_26.12.03_linux_arm64.tar.gz": "9999",
			"ci-only.rpm":                    "4444",
		},
	}

	err := CompareHashLists(local, ci)
	if err == nil {
		t.Fatal("CompareHashLists succeeded on mismatched hash lists, want AC-29 refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("CompareHashLists error is %T, want *opererr.Error", err)
	}
	rendered := err.Error()
	for _, want := range []string{
		"tag: local=26.12.03 ci=26.12.04",
		"commit: local=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa ci=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"go-version: local=go1.26.0 ci=go1.26.1",
		"ze_26.12.03_linux_arm64.tar.gz: local=2222 ci=9999",
		"local-only.deb: local=3333 ci=<missing>",
		"ci-only.rpm: local=<missing> ci=4444",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("mismatch error missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "ze_26.12.03_linux_amd64.tar.gz") {
		t.Errorf("matching artifact should not be listed as mismatch:\n%s", rendered)
	}
}

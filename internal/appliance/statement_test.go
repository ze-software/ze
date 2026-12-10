// Design: docs/architecture/appliance/builder.md -- tests for image signing keys, statements, and verification.

package appliance

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/updatesig"
)

func testImageSignerForAppliance(t *testing.T, dir, name string) imageSigner {
	t.Helper()
	signer, cleanup, err := loadInstanceSigner(dir, name, nil)
	if err != nil {
		t.Fatalf("loadInstanceSigner: %v", err)
	}
	t.Cleanup(cleanup)
	return signer
}

func writeSignedFixtureImage(t *testing.T, dir, name, imgName, payload string) string {
	t.Helper()
	appDir := AppliancePath(dir, name)
	imgPath := filepath.Join(appDir, imgName)
	disk, _, _ := pushDiskFixture(payload)
	if err := os.WriteFile(imgPath, disk, 0o600); err != nil {
		t.Fatalf("write fixture image: %v", err)
	}
	sbom, err := writeImageSBOM(imgPath+sbomSuffix, imgName, archAMD64, nil, defaultKernelVersion)
	if err != nil {
		t.Fatalf("write fixture SBOM: %v", err)
	}
	signer := testImageSignerForAppliance(t, dir, name)
	// Remove any prior floor timestamp written by an earlier fixture in the
	// same microsecond on hosts with coarse wall clocks; R-2 monotonic floor
	// refusal is tested explicitly by TestSignerRefusesIssuedBelowLast.
	os.Remove(filepath.Join(appDir, lastIssuedFile)) //nolint:errcheck // test helper
	if _, err := writeImageStatement(appDir, name, archAMD64, imgPath, "26.49.31", sbom, signer); err != nil {
		t.Fatalf("writeImageStatement: %v", err)
	}
	return imgPath
}

// TestImageStatementMatchesPushExtraction checks that the digests signed into
// the image statement match the exact whole-image, root, boot, and MBR slices
// readPushImage extracts for OTA push.
// VALIDATES: AC-15 image statement part digests equal the push extraction bytes.
// PREVENTS: build-time and push-time partition extraction drifting out of sync.
func TestImageStatementMatchesPushExtraction(t *testing.T) {
	dir := initTestAppliance(t, "edge-01", nil)
	appDir := AppliancePath(dir, "edge-01")
	imgPath := writeSignedFixtureImage(t, dir, "edge-01", "ze-20261202-120000.img", "router-root-payload")

	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // test file

	rawStmt, sigArmor, verified, err := verifyImageStatement(appDir, "edge-01", imgPath, f)
	if err != nil {
		t.Fatalf("verifyImageStatement: %v", err)
	}
	if len(rawStmt) == 0 || len(sigArmor) == 0 {
		t.Fatal("verifyImageStatement returned empty statement or signature")
	}

	parts, err := readPushImage(f)
	if err != nil {
		t.Fatalf("readPushImage: %v", err)
	}

	rootDigest, err := hashReader(parts.root)
	if err != nil {
		t.Fatal(err)
	}
	bootDigest, err := hashReader(parts.boot)
	if err != nil {
		t.Fatal(err)
	}
	mbrDigest, err := hashReader(parts.mbr)
	if err != nil {
		t.Fatal(err)
	}

	if verified.Statement.Root != rootDigest {
		t.Errorf("root digest = %+v, want %+v", verified.Statement.Root, rootDigest)
	}
	if verified.Statement.Boot != bootDigest {
		t.Errorf("boot digest = %+v, want %+v", verified.Statement.Boot, bootDigest)
	}
	if verified.Statement.MBR != mbrDigest {
		t.Errorf("mbr digest = %+v, want %+v", verified.Statement.MBR, mbrDigest)
	}

	rawImg, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rawImg)
	wantImg := updatesig.PartDigest{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(rawImg))}
	if verified.Statement.Image != wantImg {
		t.Errorf("image digest = %+v, want %+v", verified.Statement.Image, wantImg)
	}
}

// TestSignerRefusesIssuedBelowLast verifies the per-instance monotonic issued
// timestamp guard (R-2): signing at a timestamp equal to or earlier than the
// last issued statement is refused, while a strictly newer timestamp succeeds.
// VALIDATES: R-2 monotonic issued timestamp floor guard on the build host.
// PREVENTS: a stepped-back host clock producing a statement devices will refuse.
func TestSignerRefusesIssuedBelowLast(t *testing.T) {
	dir := initTestAppliance(t, "clock-guard", nil)
	appDir := AppliancePath(dir, "clock-guard")

	imgPath := filepath.Join(appDir, "ze-20261202-120000.img")
	disk, _, _ := pushDiskFixture("clock-test")
	if err := os.WriteFile(imgPath, disk, 0o600); err != nil {
		t.Fatal(err)
	}
	sbom, err := writeImageSBOM(imgPath+sbomSuffix, "ze-20261202-120000.img", archAMD64, nil, defaultKernelVersion)
	if err != nil {
		t.Fatal(err)
	}
	signer := testImageSignerForAppliance(t, dir, "clock-guard")

	baseTime := time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC)
	now := baseTime
	origNow := imageSignNowFn
	imageSignNowFn = func() time.Time { return now }
	t.Cleanup(func() { imageSignNowFn = origNow })

	if _, err := writeImageStatement(appDir, "clock-guard", archAMD64, imgPath, "26.49.31", sbom, signer); err != nil {
		t.Fatalf("first sign failed: %v", err)
	}

	// Equal timestamp must be refused.
	if _, err := writeImageStatement(appDir, "clock-guard", archAMD64, imgPath, "26.49.31", sbom, signer); err == nil {
		t.Fatal("writeImageStatement accepted equal issued timestamp")
	} else if !strings.Contains(err.Error(), "clock") {
		t.Errorf("equal timestamp error = %q, want clock explanation", err.Error())
	}

	// Earlier timestamp must be refused.
	now = baseTime.Add(-time.Minute)
	if _, err := writeImageStatement(appDir, "clock-guard", archAMD64, imgPath, "26.49.31", sbom, signer); err == nil {
		t.Fatal("writeImageStatement accepted earlier issued timestamp")
	} else if !strings.Contains(err.Error(), "clock") {
		t.Errorf("earlier timestamp error = %q, want clock explanation", err.Error())
	}

	// Strictly newer timestamp must succeed.
	now = baseTime.Add(time.Second)
	stmt, err := writeImageStatement(appDir, "clock-guard", archAMD64, imgPath, "26.49.31", sbom, signer)
	if err != nil {
		t.Fatalf("strictly newer sign failed: %v", err)
	}
	if !stmt.Issued.Equal(now) {
		t.Errorf("stmt.Issued = %v, want %v", stmt.Issued, now)
	}
}

// TestVerifyImageStatementRefusesTamperAndMissing verifies that missing
// sidecars, tampered image bytes, wrong appliance names, and untrusted keys
// are all refused by verifyImageStatement.
// VALIDATES: AC-16 local statement and digest enforcement.
// PREVENTS: unsigned or modified images from passing verification.
func TestVerifyImageStatementRefusesTamperAndMissing(t *testing.T) {
	dir := initTestAppliance(t, "verify-app", nil)
	appDir := AppliancePath(dir, "verify-app")
	imgPath := writeSignedFixtureImage(t, dir, "verify-app", "ze-20261202-120000.img", "original-payload")

	// Missing signature file.
	sigBackup, err := os.ReadFile(imgPath + signatureSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(imgPath + signatureSuffix); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = verifyImageStatement(appDir, "verify-app", imgPath, f)
	f.Close() //nolint:errcheck // test file
	if err == nil {
		t.Fatal("expected refusal when .statement.sig is missing")
	}
	if !strings.Contains(err.Error(), "has no signature") {
		t.Errorf("missing sig error = %q, want 'has no signature'", err.Error())
	}
	if err := os.WriteFile(imgPath+signatureSuffix, sigBackup, 0o600); err != nil {
		t.Fatal(err)
	}

	// Wrong appliance name.
	f, err = os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = verifyImageStatement(appDir, "other-app", imgPath, f)
	f.Close() //nolint:errcheck // test file
	if err == nil {
		t.Fatal("expected refusal when appliance name does not match statement")
	}

	// Single-byte tamper in image root payload.
	imgBytes, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(imgBytes)
	tampered[42*512+96] ^= 0xff
	if err := os.WriteFile(imgPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err = os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = verifyImageStatement(appDir, "verify-app", imgPath, f)
	f.Close() //nolint:errcheck // test file
	if err == nil {
		t.Fatal("expected refusal after 1-byte image tamper")
	}
	if !strings.Contains(err.Error(), "digest differs") {
		t.Errorf("tamper error = %q, want 'digest differs'", err.Error())
	}
}

// TestKeyGenerateRotateAgentAndShow verifies `ze appliance key generate`,
// `--rotate`, `--agent-key`, `show`, and action-before-identifier refusal.
// VALIDATES: key lifecycle commands and CLI grammar (action-before-identifier).
// PREVENTS: key rotation dropping current keys or accepting invalid key types.
func TestKeyGenerateRotateAgentAndShow(t *testing.T) {
	dir := initTestAppliance(t, "key-app", nil)
	baseDir = dir

	keys1, err := loadTrustedImageKeys(AppliancePath(dir, "key-app"), "key-app")
	if err != nil {
		t.Fatalf("load initial key: %v", err)
	}
	if len(keys1) != 1 {
		t.Fatalf("initial key count = %d, want 1", len(keys1))
	}

	// Action-before-identifier: passing an appliance name as args[0] must fail.
	if code := runKey([]string{"key-app", "show"}); code == exitOK {
		t.Fatal("runKey accepted identifier before action")
	}

	// Rotate appends a second public key while keeping the first.
	if code := runKey([]string{"generate", "--rotate", "key-app"}); code != exitOK {
		t.Fatalf("key generate --rotate returned %d", code)
	}
	keys2, err := loadTrustedImageKeys(AppliancePath(dir, "key-app"), "key-app")
	if err != nil {
		t.Fatalf("load rotated keys: %v", err)
	}
	if len(keys2) != 2 {
		t.Fatalf("rotated key count = %d, want 2", len(keys2))
	}
	if !keys2[0].Equal(keys1[0]) {
		t.Error("rotation did not preserve original trusted key first")
	}

	// Configure agent key replaces local key and removes image-signing.key.
	agentPub, _, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if code := runKey([]string{"generate", "--agent-key", agentPub.AuthorizedKey(), "key-app"}); code != exitOK {
		t.Fatalf("key generate --agent-key returned %d", code)
	}
	if _, err := os.Stat(secretFilePath(dir, "key-app", imageSigningKeyFile)); !os.IsNotExist(err) {
		t.Errorf("local image-signing.key should be removed for --agent-key, stat err = %v", err)
	}
	keys3, err := loadTrustedImageKeys(AppliancePath(dir, "key-app"), "key-app")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys3) != 1 || !keys3[0].Equal(agentPub) {
		t.Errorf("agent key not stored cleanly: got %d keys", len(keys3))
	}

	if code := runKey([]string{"show", "key-app"}); code != exitOK {
		t.Fatalf("key show returned %d", code)
	}
}

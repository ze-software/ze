package gokrazy

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ze.invalid/updatesig"
)

type signedTestFixture struct {
	verifier      *signedUpdateVerifier
	pub           updatesig.PublicKey
	priv          ed25519.PrivateKey
	rootPath      string
	bootPath      string
	mbrPath       string
	switchedTo    []int
	testbootCalls int
}

func newSignedTestFixture(t *testing.T) *signedTestFixture {
	t.Helper()
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	dir := t.TempDir()
	keysPath := filepath.Join(dir, "image-signing.pub")
	if err := os.WriteFile(keysPath, []byte(pub.AuthorizedKey()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	buildPath := filepath.Join(dir, "build.json")
	if err := os.WriteFile(buildPath, []byte(`{"appliance":"edge1","arch":"`+runtime.GOARCH+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rootPath := filepath.Join(dir, "root.part")
	bootPath := filepath.Join(dir, "boot.part")
	mbrPath := filepath.Join(dir, "disk.mbr")
	for path, sentinel := range map[string]string{
		rootPath: "ORIGINAL-ROOT-SENTINEL",
		bootPath: "ORIGINAL-BOOT-SENTINEL",
		mbrPath:  "ORIGINAL-MBR-SENTINEL",
	} {
		if err := os.WriteFile(path, []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	fx := &signedTestFixture{
		pub:      pub,
		priv:     priv,
		rootPath: rootPath,
		bootPath: bootPath,
		mbrPath:  mbrPath,
	}
	fx.verifier = &signedUpdateVerifier{
		keysPath:      keysPath,
		floorPath:     filepath.Join(dir, "perm", "image-statement.json"),
		buildManifest: buildPath,
		arch:          runtime.GOARCH,
		switchRootFn: func(p int) error {
			fx.switchedTo = append(fx.switchedTo, p)
			return nil
		},
		enableTestbootFn: func() error {
			fx.testbootCalls++
			return nil
		},
		activeRootFn: func() int { return 2 },
	}
	return fx
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func crc32HexBytes(data []byte) string {
	h := crc32.NewIEEE()
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func buildSignedImageEnvelope(t *testing.T, priv ed25519.PrivateKey, namespace, appliance, arch string, issued time.Time, rootBytes, bootBytes, mbrBytes []byte) ([]byte, []byte) {
	t.Helper()
	stmt := updatesig.ImageStatement{
		Format:    updatesig.FormatImage,
		Version:   "26.12.02",
		Appliance: appliance,
		Arch:      arch,
		Issued:    issued.UTC(),
		Image:     updatesig.PartDigest{SHA256: sha256HexBytes([]byte("whole-image")), Size: 11},
		Root:      updatesig.PartDigest{SHA256: sha256HexBytes(rootBytes), Size: int64(len(rootBytes))},
		Boot:      updatesig.PartDigest{SHA256: sha256HexBytes(bootBytes), Size: int64(len(bootBytes))},
		MBR:       updatesig.PartDigest{SHA256: sha256HexBytes(mbrBytes), Size: int64(len(mbrBytes))},
		SBOM:      updatesig.SBOMDigest{SHA256: sha256HexBytes([]byte("sbom")), Name: "ze.img.spdx.json"},
	}
	rawStmt, err := json.Marshal(stmt)
	if err != nil {
		t.Fatalf("marshal statement: %v", err)
	}
	sig, err := updatesig.Sign(rawStmt, namespace, priv)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	envBody, err := json.Marshal(zeStatementEnvelope{
		Statement: base64.StdEncoding.EncodeToString(rawStmt),
		Signature: string(sig),
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return rawStmt, envBody
}

func doSignedRequest(handler http.HandlerFunc, method, target string, body []byte, updateHash string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if updateHash != "" {
		req.Header.Set("X-Gokrazy-Update-Hash", updateHash)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// VALIDATES: AC-17 -- patched gokrazy accepts a signed image statement, verifies
// root, bootonly, and MBR digests, commits testboot, and atomically persists
// /perm/ze/image-statement.json.
// PREVENTS: a valid signed push failing digest/CRC32 negotiation or omitting
// the persisted floor.
func TestSignedUpdateAcceptsValidPushAndPersistsFloor(t *testing.T) {
	fx := newSignedTestFixture(t)
	rootBytes := []byte("signed-root-squashfs-payload-v1")
	bootBytes := []byte("signed-boot-fat-payload-v1")
	mbrBytes := bytes.Repeat([]byte{0x5a}, 440)
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)

	rawStmt, envBody := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)

	if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envBody, ""); rec.Code != http.StatusOK {
		t.Fatalf("PUT /update/ze-statement = %d: %s", rec.Code, rec.Body.String())
	}

	rec := doSignedRequest(fx.verifier.handleRoot(fx.rootPath), http.MethodPut, "/update/root", rootBytes, "crc32")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /update/root = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != crc32HexBytes(rootBytes) {
		t.Fatalf("root response hash = %q, want %q", rec.Body.String(), crc32HexBytes(rootBytes))
	}

	rec = doSignedRequest(fx.verifier.handleBoot(fx.bootPath, true), http.MethodPut, "/update/bootonly", bootBytes, "crc32")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /update/bootonly = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != crc32HexBytes(bootBytes) {
		t.Fatalf("bootonly response hash = %q, want %q", rec.Body.String(), crc32HexBytes(bootBytes))
	}
	if len(fx.switchedTo) != 1 || fx.switchedTo[0] != 2 {
		t.Fatalf("bootonly switched root to %v, want [2]", fx.switchedTo)
	}

	rec = doSignedRequest(fx.verifier.handleMBR(fx.mbrPath), http.MethodPut, "/update/mbr", mbrBytes, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /update/mbr = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != sha256HexBytes(mbrBytes) {
		t.Fatalf("mbr response hash = %q, want %q", rec.Body.String(), sha256HexBytes(mbrBytes))
	}

	rec = doSignedRequest(fx.verifier.handleTestboot(3), http.MethodPost, "/update/testboot", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /update/testboot = %d: %s", rec.Code, rec.Body.String())
	}
	if fx.testbootCalls != 1 {
		t.Fatalf("testbootCalls = %d, want 1", fx.testbootCalls)
	}

	floorBytes, err := os.ReadFile(fx.verifier.floorPath)
	if err != nil {
		t.Fatalf("persisted floor missing: %v", err)
	}
	if !bytes.Equal(floorBytes, rawStmt) {
		t.Fatalf("persisted floor differs from accepted raw statement")
	}

	// Session must be cleared after commit so a second switch cannot replay it.
	rec = doSignedRequest(fx.verifier.handleSwitch(3), http.MethodPost, "/update/switch", nil, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("second switch without fresh statement = %d, want 403", rec.Code)
	}
}

// VALIDATES: AC-18, R-3 -- unsigned requests and digest-mismatched payloads are
// refused; boot and MBR disk targets receive zero bytes on refusal; switch and
// testboot refuse until every listed payload matches.
// PREVENTS: an unsigned or tampered payload overwriting the shared boot
// partition or switching the active root slot.
func TestSignedUpdateRefusesUnsignedAndMismatchedPayloads(t *testing.T) {
	fx := newSignedTestFixture(t)

	// Without an accepted statement, every update endpoint refuses.
	for _, tc := range []struct {
		name    string
		method  string
		path    string
		handler http.HandlerFunc
	}{
		{"root", http.MethodPut, "/update/root", fx.verifier.handleRoot(fx.rootPath)},
		{"boot", http.MethodPut, "/update/boot", fx.verifier.handleBoot(fx.bootPath, false)},
		{"bootonly", http.MethodPut, "/update/bootonly", fx.verifier.handleBoot(fx.bootPath, true)},
		{"mbr", http.MethodPut, "/update/mbr", fx.verifier.handleMBR(fx.mbrPath)},
		{"switch", http.MethodPost, "/update/switch", fx.verifier.handleSwitch(3)},
		{"testboot", http.MethodPost, "/update/testboot", fx.verifier.handleTestboot(3)},
	} {
		rec := doSignedRequest(tc.handler, tc.method, tc.path, []byte("unsigned"), "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("unsigned %s = %d, want 403", tc.name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "no accepted signed image statement") {
			t.Errorf("unsigned %s refusal lacks reason: %q", tc.name, rec.Body.String())
		}
	}

	// Accept a valid statement, then send valid root + tampered boot (R-3).
	rootBytes := []byte("valid-root-bytes")
	bootBytes := []byte("valid-boot-bytes")
	mbrBytes := []byte("valid-mbr-bytes")
	_, envBody := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC), rootBytes, bootBytes, mbrBytes)
	if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envBody, ""); rec.Code != http.StatusOK {
		t.Fatalf("PUT /update/ze-statement = %d: %s", rec.Code, rec.Body.String())
	}

	// Extra trailing byte on root must be refused.
	tamperedRoot := append(bytes.Clone(rootBytes), 'X')
	rec := doSignedRequest(fx.verifier.handleRoot(fx.rootPath), http.MethodPut, "/update/root", tamperedRoot, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized root = %d, want 422", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "The device refused root: its digest differs from the signed statement") {
		t.Errorf("root mismatch refusal unexpected: %q", rec.Body.String())
	}

	// Upload valid root, then tampered boot: boot partition must remain untouched.
	if rec := doSignedRequest(fx.verifier.handleRoot(fx.rootPath), http.MethodPut, "/update/root", rootBytes, ""); rec.Code != http.StatusOK {
		t.Fatalf("valid root = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSignedRequest(fx.verifier.handleBoot(fx.bootPath, true), http.MethodPut, "/update/bootonly", []byte("tampered-boot-by"), "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered bootonly = %d, want 422", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "The device refused boot: its digest differs from the signed statement") {
		t.Errorf("boot mismatch refusal unexpected: %q", rec.Body.String())
	}
	gotBoot, err := os.ReadFile(fx.bootPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBoot) != "ORIGINAL-BOOT-SENTINEL" {
		t.Fatalf("refused boot modified boot partition on disk: %q", gotBoot)
	}
	if len(fx.switchedTo) != 0 {
		t.Fatalf("refused bootonly called switchRootPartition: %v", fx.switchedTo)
	}

	// Tampered MBR must also leave disk untouched.
	rec = doSignedRequest(fx.verifier.handleMBR(fx.mbrPath), http.MethodPut, "/update/mbr", []byte("tampered-mbr-by"), "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered mbr = %d, want 422", rec.Code)
	}
	gotMBR, err := os.ReadFile(fx.mbrPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMBR) != "ORIGINAL-MBR-SENTINEL" {
		t.Fatalf("refused mbr modified block device on disk: %q", gotMBR)
	}

	// Switch and testboot refuse because boot and mbr were not verified.
	rec = doSignedRequest(fx.verifier.handleSwitch(3), http.MethodPost, "/update/switch", nil, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("partial switch = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "boot") || !strings.Contains(rec.Body.String(), "mbr") {
		t.Errorf("partial switch refusal does not name missing parts: %q", rec.Body.String())
	}
	if len(fx.switchedTo) != 0 {
		t.Fatalf("partial switch invoked switchRootPartition: %v", fx.switchedTo)
	}
}

// VALIDATES: AC-19 -- the persisted issued floor rejects equal and older
// timestamps while accepting a freshly re-signed rollback image carrying a
// strictly newer issued timestamp.
// PREVENTS: replay of a previously signed older image without fresh signing.
func TestSignedUpdateEnforcesIssuedFloorAndAllowsResignedRollback(t *testing.T) {
	fx := newSignedTestFixture(t)
	rootBytes := []byte("root-v2")
	bootBytes := []byte("boot-v2")
	mbrBytes := []byte("mbr-v2")
	t0 := time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC)

	_, envT1 := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, t1, rootBytes, bootBytes, mbrBytes)
	if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envT1, ""); rec.Code != http.StatusOK {
		t.Fatalf("initial statement = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doSignedRequest(fx.verifier.handleRoot(fx.rootPath), http.MethodPut, "/update/root", rootBytes, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if rec := doSignedRequest(fx.verifier.handleBoot(fx.bootPath, false), http.MethodPut, "/update/boot", bootBytes, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if rec := doSignedRequest(fx.verifier.handleMBR(fx.mbrPath), http.MethodPut, "/update/mbr", mbrBytes, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if rec := doSignedRequest(fx.verifier.handleSwitch(3), http.MethodPost, "/update/switch", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("initial switch = %d: %s", rec.Code, rec.Body.String())
	}

	// Replaying the equal timestamp T1 must be refused, naming both timestamps.
	rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envT1, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("equal issued replay = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), t1.Format(time.RFC3339Nano)) {
		t.Errorf("equal issued refusal lacks floor timestamp: %q", rec.Body.String())
	}

	// Submitting an older timestamp T0 must be refused, naming both T0 and T1.
	_, envT0 := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, t0, []byte("old-root"), []byte("old-boot"), []byte("old-mbr"))
	rec = doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envT0, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("older issued statement = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), t0.Format(time.RFC3339Nano)) || !strings.Contains(rec.Body.String(), t1.Format(time.RFC3339Nano)) {
		t.Errorf("older issued refusal lacks both timestamps: %q", rec.Body.String())
	}

	// Re-signing the older image payloads with a strictly newer timestamp T2 succeeds.
	_, envT2 := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, t2, []byte("old-root"), []byte("old-boot"), []byte("old-mbr"))
	rec = doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envT2, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("freshly re-signed rollback = %d: %s", rec.Code, rec.Body.String())
	}
}

// VALIDATES: AC-17, AC-18 -- missing/empty trusted keys, wrong namespace,
// untrusted signer, wrong arch, wrong appliance, unknown envelope field, and
// corrupt floor all fail closed.
// PREVENTS: accepting a statement when trust roots, domain separation, or
// device identity checks fail.
func TestSignedUpdateRefusesInvalidStatements(t *testing.T) {
	rootBytes := []byte("r")
	bootBytes := []byte("b")
	mbrBytes := []byte("m")
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)

	t.Run("unknown key", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		_, otherPriv, err := updatesig.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		_, env := buildSignedImageEnvelope(t, otherPriv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("unknown key = %d, want 403", rec.Code)
		}
	})

	t.Run("binary namespace", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		_, env := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceBinary, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("binary namespace = %d, want 403", rec.Code)
		}
	})

	t.Run("wrong arch", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		otherArch := "arm64"
		if runtime.GOARCH == "arm64" {
			otherArch = "amd64"
		}
		_, env := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", otherArch, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong arch = %d, want 403", rec.Code)
		}
	})

	t.Run("wrong appliance", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		_, env := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "other-box", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong appliance = %d, want 403", rec.Code)
		}
	})

	t.Run("missing keys file", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		if err := os.Remove(fx.verifier.keysPath); err != nil {
			t.Fatal(err)
		}
		_, env := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("missing keys file = %d, want 403", rec.Code)
		}
	})

	t.Run("unknown envelope field", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", []byte(`{"statement":"e30=","signature":"sig","extra":true}`), "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("unknown envelope field = %d, want 400", rec.Code)
		}
	})

	t.Run("corrupt floor", func(t *testing.T) {
		fx := newSignedTestFixture(t)
		if err := os.MkdirAll(filepath.Dir(fx.verifier.floorPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fx.verifier.floorPath, []byte("{corrupt"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, env := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
		if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", env, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("corrupt floor = %d, want 403", rec.Code)
		}
	})
}

// VALIDATES: AC-20, D-4 -- /divert and /uploadtemp/ are refused with HTTP 403
// and the exact operator refusal message on Ze images.
// PREVENTS: executing unsigned code via gok run or /divert with the update token.
func TestDivertAndUploadTempDisabled(t *testing.T) {
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/divert"},
		{http.MethodPut, "/uploadtemp/binary"},
	} {
		rec := doSignedRequest(handleDivertDisabled, tc.method, tc.path, []byte("payload"), "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != divertDisabledMessage {
			t.Errorf("%s %s body = %q, want %q", tc.method, tc.path, got, divertDisabledMessage)
		}
	}
}

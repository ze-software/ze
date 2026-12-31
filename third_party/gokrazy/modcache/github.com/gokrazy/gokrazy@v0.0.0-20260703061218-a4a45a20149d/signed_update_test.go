package gokrazy

import (
	"bytes"
	"crypto/ecdsa"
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
	priv          *ecdsa.PrivateKey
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

// reboot replaces the verifier with the one a new boot creates: the same files,
// and nothing the previous process held in memory.
func (fx *signedTestFixture) reboot() {
	old := fx.verifier
	fx.verifier = &signedUpdateVerifier{
		keysPath:         old.keysPath,
		floorPath:        old.floorPath,
		buildManifest:    old.buildManifest,
		arch:             old.arch,
		switchRootFn:     old.switchRootFn,
		enableTestbootFn: old.enableTestbootFn,
		activeRootFn:     old.activeRootFn,
	}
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

func buildSignedImageEnvelope(t *testing.T, priv *ecdsa.PrivateKey, namespace, appliance, arch string, issued time.Time, rootBytes, bootBytes, mbrBytes []byte) ([]byte, []byte) {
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

	// The accepted session is dropped, and a second switch is refused. The
	// refusal alone does not show the drop: commitStarted answers it first.
	if fx.verifier.pending != nil {
		t.Errorf("accepted update still holds its session: %+v", fx.verifier.pending.statement)
	}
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

	// The floor is judged after the reboot: before it, every statement is refused.
	fx.reboot()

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

// uploadSignedUpdate sends a signed statement issued at issued and the payloads
// it lists, and leaves the update ready to commit.
func uploadSignedUpdate(t *testing.T, fx *signedTestFixture, issued time.Time) {
	t.Helper()
	rootBytes, bootBytes, mbrBytes := []byte("first-root"), []byte("first-boot"), []byte("first-mbr")
	_, envelope := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)
	for _, step := range []struct {
		path    string
		handler http.HandlerFunc
		body    []byte
	}{
		{"/update/ze-statement", fx.verifier.handleStatement, envelope},
		{"/update/root", fx.verifier.handleRoot(fx.rootPath), rootBytes},
		{"/update/bootonly", fx.verifier.handleBoot(fx.bootPath, true), bootBytes},
		{"/update/mbr", fx.verifier.handleMBR(fx.mbrPath), mbrBytes},
	} {
		if rec := doSignedRequest(step.handler, http.MethodPut, step.path, step.body, ""); rec.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d: %s", step.path, rec.Code, rec.Body.String())
		}
	}
}

// targetBytes reads what the root slot, the boot partition and the MBR hold.
func (fx *signedTestFixture) targetBytes(t *testing.T) map[string]string {
	t.Helper()
	held := make(map[string]string)
	for name, path := range map[string]string{"root": fx.rootPath, "boot": fx.bootPath, "mbr": fx.mbrPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		held[name] = string(data)
	}
	return held
}

func assertRebootFirst(t *testing.T, step string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusForbidden {
		t.Errorf("%s = %d, want 403: %s", step, rec.Code, rec.Body.String())
	}
	for _, want := range []string{"has not rebooted since", "request reboot"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s refusal lacks %q: %q", step, want, rec.Body.String())
		}
	}
}

// VALIDATES: after a switch or a testboot, one that failed included, a newer
// signed statement, every payload and every further commit are refused, and the
// root slot, the boot partition and the MBR keep their bytes.
// PREVENTS: unverified bytes in the root slot the next boot starts.
func TestSignedUpdateRefusesSecondUpdateUntilReboot(t *testing.T) {
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	for _, scenario := range []struct {
		name       string
		commitPath string
		breakIt    func(*testing.T, *signedTestFixture)
		wantCommit int
	}{
		{"switch accepted", "/update/switch", nil, http.StatusOK},
		{"testboot accepted", "/update/testboot", nil, http.StatusOK},
		{"switch failed", "/update/switch", func(_ *testing.T, fx *signedTestFixture) {
			fx.verifier.switchRootFn = func(int) error { return os.ErrInvalid }
		}, http.StatusInternalServerError},
		{"testboot failed", "/update/testboot", func(_ *testing.T, fx *signedTestFixture) {
			fx.verifier.enableTestbootFn = func() error { return os.ErrInvalid }
		}, http.StatusInternalServerError},
		{"floor write failed", "/update/switch", func(t *testing.T, fx *signedTestFixture) {
			// A file where the floor's directory belongs makes the write fail.
			if err := os.WriteFile(filepath.Dir(fx.verifier.floorPath), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, http.StatusInternalServerError},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fx := newSignedTestFixture(t)
			uploadSignedUpdate(t, fx, issued)
			if scenario.breakIt != nil {
				scenario.breakIt(t, fx)
			}
			commit := fx.verifier.handleSwitch(3)
			if scenario.commitPath == "/update/testboot" {
				commit = fx.verifier.handleTestboot(3)
			}
			if rec := doSignedRequest(commit, http.MethodPost, scenario.commitPath, nil, ""); rec.Code != scenario.wantCommit {
				t.Fatalf("POST %s = %d, want %d: %s", scenario.commitPath, rec.Code, scenario.wantCommit, rec.Body.String())
			}
			held := fx.targetBytes(t)
			switches, testboots := len(fx.switchedTo), fx.testbootCalls

			// The root payload does not match its statement: a verifier that
			// writes it first leaves it in the slot the next boot starts. Boot
			// and MBR match, because only matching ones are ever written.
			bootBytes, mbrBytes := []byte("second-boot"), []byte("second-mbr")
			_, envelope := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued.Add(time.Hour), []byte("second-root"), bootBytes, mbrBytes)
			for _, step := range []struct {
				method  string
				path    string
				handler http.HandlerFunc
				body    []byte
			}{
				{http.MethodPut, "/update/ze-statement", fx.verifier.handleStatement, envelope},
				{http.MethodPut, "/update/root", fx.verifier.handleRoot(fx.rootPath), []byte("not-the-signed-root")},
				{http.MethodPut, "/update/boot", fx.verifier.handleBoot(fx.bootPath, false), bootBytes},
				{http.MethodPut, "/update/bootonly", fx.verifier.handleBoot(fx.bootPath, true), bootBytes},
				{http.MethodPut, "/update/mbr", fx.verifier.handleMBR(fx.mbrPath), mbrBytes},
				{http.MethodPost, "/update/switch", fx.verifier.handleSwitch(3), nil},
				{http.MethodPost, "/update/testboot", fx.verifier.handleTestboot(3), nil},
			} {
				assertRebootFirst(t, step.path, doSignedRequest(step.handler, step.method, step.path, step.body, ""))
			}
			for name, now := range fx.targetBytes(t) {
				if now != held[name] {
					t.Errorf("refused update changed %s from %q to %q", name, held[name], now)
				}
			}
			if len(fx.switchedTo) != switches {
				t.Errorf("refused update selected a root slot: %v", fx.switchedTo[switches:])
			}
			if fx.testbootCalls != testboots {
				t.Errorf("refused update marked a testboot %d time(s)", fx.testbootCalls-testboots)
			}
		})
	}
}

// waitForStatementAtLock returns once a goroutine is inside handleStatement's
// call to Lock. It reads the goroutine stacks, because a mutex does not tell
// who waits for it.
func waitForStatementAtLock(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	stacks := make([]byte, 1<<20)
	for time.Now().Before(deadline) {
		dump := string(stacks[:runtime.Stack(stacks, true)])
		for _, goroutine := range strings.Split(dump, "\n\n") {
			if strings.Contains(goroutine, ".handleStatement(") && strings.Contains(goroutine, "(*Mutex).Lock(") {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the statement never reached the lock the commit holds")
}

// VALIDATES: a statement already waiting for the lock while a commit runs is
// refused once the commit ends.
// PREVENTS: a request that raced the commit opening a second update.
func TestSignedUpdateRefusesStatementRacingCommit(t *testing.T) {
	fx := newSignedTestFixture(t)
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	uploadSignedUpdate(t, fx, issued)
	_, envelope := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued.Add(time.Hour), []byte("r"), []byte("b"), []byte("m"))

	entered, release := make(chan struct{}), make(chan struct{})
	fx.verifier.enableTestbootFn = func() error {
		close(entered)
		<-release
		return nil
	}
	committed := make(chan *httptest.ResponseRecorder, 1)
	answered := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		committed <- doSignedRequest(fx.verifier.handleTestboot(3), http.MethodPost, "/update/testboot", nil, "")
	}()
	select {
	case <-entered:
	case rec := <-committed:
		t.Fatalf("testboot answered %d before it reached the command line: %s", rec.Code, rec.Body.String())
	}
	go func() {
		answered <- doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envelope, "")
	}()
	waitForStatementAtLock(t)
	close(release)
	if rec := <-committed; rec.Code != http.StatusOK {
		t.Fatalf("testboot = %d: %s", rec.Code, rec.Body.String())
	}
	assertRebootFirst(t, "racing statement", <-answered)
}

// VALIDATES: a reboot request is accepted after a commit, and the verifier of
// the next boot accepts a new update.
// PREVENTS: a refusal the operator has no way out of.
func TestSignedUpdateRebootEndsTheRefusal(t *testing.T) {
	fx := newSignedTestFixture(t)
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	uploadSignedUpdate(t, fx, issued)
	if rec := doSignedRequest(fx.verifier.handleSwitch(3), http.MethodPost, "/update/switch", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("switch = %d: %s", rec.Code, rec.Body.String())
	}

	powered := make(chan struct{})
	rec := doSignedRequest(func(w http.ResponseWriter, r *http.Request) {
		powerHandlerWithShutdown(w, r, "reboot", "Rebooting", func() error {
			close(powered)
			return nil
		}, func(time.Duration) {})
	}, http.MethodPost, "/reboot", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /reboot = %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case <-powered:
	case <-time.After(10 * time.Second):
		t.Fatal("the accepted reboot never reached the power operation")
	}

	fx.reboot()
	uploadSignedUpdate(t, fx, issued.Add(time.Hour))
}

// VALIDATES: /update/boot and /update/bootonly both put the active root back
// into the boot command line, on a device that runs from root slot 3.
// PREVENTS: a boot image, which names slot 2, selecting the other root slot
// with no switch and no complete verified update.
func TestSignedUpdateBootKeepsTheActiveRoot(t *testing.T) {
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	bootBytes := []byte("boot-image-naming-slot-2")
	for _, tc := range []struct {
		path     string
		bootOnly bool
	}{
		{"/update/boot", false},
		{"/update/bootonly", true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			fx := newSignedTestFixture(t)
			fx.verifier.activeRootFn = func() int { return 3 }
			_, envelope := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, []byte("r"), bootBytes, []byte("m"))
			if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envelope, ""); rec.Code != http.StatusOK {
				t.Fatalf("PUT /update/ze-statement = %d: %s", rec.Code, rec.Body.String())
			}
			if rec := doSignedRequest(fx.verifier.handleBoot(fx.bootPath, tc.bootOnly), http.MethodPut, tc.path, bootBytes, ""); rec.Code != http.StatusOK {
				t.Fatalf("PUT %s = %d: %s", tc.path, rec.Code, rec.Body.String())
			}
			if len(fx.switchedTo) != 1 || fx.switchedTo[0] != 3 {
				t.Fatalf("PUT %s selected root slots %v, want [3], the active one", tc.path, fx.switchedTo)
			}
		})
	}
}

// VALIDATES: a device that runs from the root slot updates write, or cannot
// tell, refuses a newer signed statement and every request after it, and keeps
// the bytes of the root slot, the boot partition and the MBR. The next boot
// takes the same statement.
// PREVENTS: a push after a testboot overwriting the running root filesystem.
func TestSignedUpdateRefusesUpdateWhileTestbooted(t *testing.T) {
	issued := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	rootBytes, bootBytes, mbrBytes := []byte("next-root"), []byte("next-boot"), []byte("next-mbr")
	for _, tc := range []struct {
		name    string
		refusal string
		want    string
	}{
		{"runs from the target slot", targetSlotRefusal(true, nil), "it runs a test boot"},
		{"running slot unknown", targetSlotRefusal(false, os.ErrNotExist), "cannot tell which root slot it runs from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newSignedTestFixture(t)
			fx.verifier.slotRefusal = tc.refusal
			held := fx.targetBytes(t)
			_, envelope := buildSignedImageEnvelope(t, fx.priv, updatesig.NamespaceImage, "edge1", runtime.GOARCH, issued, rootBytes, bootBytes, mbrBytes)

			rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envelope, "")
			if rec.Code != http.StatusForbidden {
				t.Errorf("PUT /update/ze-statement = %d, want 403: %s", rec.Code, rec.Body.String())
			}
			for _, want := range []string{tc.want, "request reboot"} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Errorf("statement refusal lacks %q: %q", want, rec.Body.String())
				}
			}
			for _, step := range []struct {
				method  string
				path    string
				handler http.HandlerFunc
				body    []byte
			}{
				{http.MethodPut, "/update/root", fx.verifier.handleRoot(fx.rootPath), rootBytes},
				{http.MethodPut, "/update/boot", fx.verifier.handleBoot(fx.bootPath, false), bootBytes},
				{http.MethodPut, "/update/bootonly", fx.verifier.handleBoot(fx.bootPath, true), bootBytes},
				{http.MethodPut, "/update/mbr", fx.verifier.handleMBR(fx.mbrPath), mbrBytes},
				{http.MethodPost, "/update/switch", fx.verifier.handleSwitch(3), nil},
				{http.MethodPost, "/update/testboot", fx.verifier.handleTestboot(3), nil},
			} {
				if rec := doSignedRequest(step.handler, step.method, step.path, step.body, ""); rec.Code != http.StatusForbidden {
					t.Errorf("%s %s = %d, want 403: %s", step.method, step.path, rec.Code, rec.Body.String())
				}
			}
			for name, now := range fx.targetBytes(t) {
				if now != held[name] {
					t.Errorf("refused update changed %s from %q to %q", name, held[name], now)
				}
			}
			if len(fx.switchedTo) != 0 {
				t.Errorf("refused update selected a root slot: %v", fx.switchedTo)
			}
			if fx.testbootCalls != 0 {
				t.Errorf("refused update marked a testboot %d time(s)", fx.testbootCalls)
			}

			fx.reboot()
			if rec := doSignedRequest(fx.verifier.handleStatement, http.MethodPut, "/update/ze-statement", envelope, ""); rec.Code != http.StatusOK {
				t.Errorf("the same statement after the reboot = %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// VALIDATES: a device that does not run from the target slot takes updates, and
// a target that is absent or no block device is an error, not "not running".
// The match itself needs a mounted partition: ./le test qemu appliance-ota.
// PREVENTS: a probe that could not look allowing the write it guards.
func TestTargetSlotProbeRefusesWhatItCannotRead(t *testing.T) {
	if refusal := targetSlotRefusal(false, nil); refusal != "" {
		t.Errorf("idle target slot is refused: %q", refusal)
	}
	regular := filepath.Join(t.TempDir(), "root.part")
	if err := os.WriteFile(regular, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{regular, regular + "-absent"} {
		if _, err := runsFromPartition(path); err == nil {
			t.Errorf("runsFromPartition(%s) answered without a block device", path)
		}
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

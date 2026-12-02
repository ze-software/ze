// Design: docs/architecture/appliance/builder.md -- tests for `ze appliance sign binary` and `sign image`.

package appliance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/ze-software/ze/pkg/updatesig"
)

// TestSignBinaryLocalKey verifies `ze appliance sign binary` using an OpenSSH
// Ed25519 private key file produces a statement and SSHSIG verified by
// updatesig.VerifyBinary.
// VALIDATES: binary statement signing with local Ed25519 key files.
// PREVENTS: broken OpenSSH key parsing or malformed binary statements.
func TestSignBinaryLocalKey(t *testing.T) {
	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "ze")
	binBytes := []byte("fake-ze-binary-payload-for-signing-test")
	if err := os.WriteFile(binPath, binBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pemBlock, err := ssh.MarshalPrivateKey(priv, "test-release-key")
	if err != nil {
		t.Fatalf("marshal OpenSSH private key: %v", err)
	}
	keyPath := filepath.Join(tmp, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(pemBlock), 0o600); err != nil {
		t.Fatal(err)
	}

	code := runSign([]string{
		"binary", binPath,
		"version", "26.12.02",
		"os", "linux",
		"arch", "amd64",
		"flavor", "distro",
		"minimum-version", "26.11.01",
		"key", keyPath,
	})
	if code != exitOK {
		t.Fatalf("sign binary returned %d, want 0", code)
	}

	rawStmt, err := os.ReadFile(binPath + statementSuffix)
	if err != nil {
		t.Fatalf("read statement: %v", err)
	}
	sigArmor, err := os.ReadFile(binPath + signatureSuffix)
	if err != nil {
		t.Fatalf("read signature: %v", err)
	}

	verified, err := updatesig.VerifyBinary(rawStmt, sigArmor, []updatesig.PublicKey{pub})
	if err != nil {
		t.Fatalf("VerifyBinary: %v", err)
	}

	sum := sha256.Sum256(binBytes)
	wantHash := hex.EncodeToString(sum[:])
	if verified.Statement.Version != "26.12.02" {
		t.Errorf("version = %q, want 26.12.02", verified.Statement.Version)
	}
	if verified.Statement.OS != "linux" || verified.Statement.Arch != "amd64" || verified.Statement.Flavor != "distro" {
		t.Errorf("target = %s/%s/%s, want linux/amd64/distro", verified.Statement.OS, verified.Statement.Arch, verified.Statement.Flavor)
	}
	if verified.Statement.MinimumVersion != "26.11.01" {
		t.Errorf("minimum-version = %q, want 26.11.01", verified.Statement.MinimumVersion)
	}
	if verified.Statement.SHA256 != wantHash || verified.Statement.Size != int64(len(binBytes)) {
		t.Errorf("digest = (%s, %d), want (%s, %d)", verified.Statement.SHA256, verified.Statement.Size, wantHash, len(binBytes))
	}
}

// TestSignBinarySSHAgent proves `ze appliance sign binary` signs through a
// live SSH agent over SSH_AUTH_SOCK (validating A-9 and D-6).
// VALIDATES: A-9 SSH agent signing via golang.org/x/crypto/ssh/agent.
// PREVENTS: release signing failing when the private key stays in ssh-agent or gpg-agent.
func TestSignBinarySSHAgent(t *testing.T) {
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{
		PrivateKey: priv,
		Comment:    "ze-release-test",
	}); err != nil {
		t.Fatalf("add key to keyring: %v", err)
	}

	// Keep the socket path short for macOS/Linux sun_path limits.
	sockDir, err := os.MkdirTemp("", "ze-agent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) }) //nolint:errcheck // test cleanup
	sockPath := filepath.Join(sockDir, "agent.sock")
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	t.Cleanup(func() { ln.Close() }) //nolint:errcheck // test cleanup

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = agent.ServeAgent(keyring, conn)
			_ = conn.Close()
		}
	}()

	t.Setenv("SSH_AUTH_SOCK", sockPath)

	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "ze-agent-signed")
	if err := os.WriteFile(binPath, []byte("agent-signed-binary-body"), 0o755); err != nil {
		t.Fatal(err)
	}

	code := runSign([]string{
		"binary", binPath,
		"version", "26.12.02.1",
		"agent", pub.Fingerprint(),
	})
	if code != exitOK {
		t.Fatalf("sign binary via SSH agent returned %d, want 0", code)
	}

	rawStmt, err := os.ReadFile(binPath + statementSuffix)
	if err != nil {
		t.Fatal(err)
	}
	sigArmor, err := os.ReadFile(binPath + signatureSuffix)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := updatesig.VerifyBinary(rawStmt, sigArmor, []updatesig.PublicKey{pub})
	if err != nil {
		t.Fatalf("VerifyBinary on agent signature: %v", err)
	}
	if !verified.Signer.Equal(pub) {
		t.Errorf("signer = %s, want %s", verified.Signer.Fingerprint(), pub.Fingerprint())
	}
	if verified.Statement.Version != "26.12.02.1" {
		t.Errorf("version = %q, want 26.12.02.1", verified.Statement.Version)
	}

	// Verify signing also works with raw 64-byte Ed25519 private key files.
	rawKeyPath := filepath.Join(tmp, "raw.key")
	if err := os.WriteFile(rawKeyPath, priv, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runSign([]string{"binary", binPath, "version", "26.12.02.2", "key", rawKeyPath}); code != exitOK {
		t.Fatalf("sign binary with raw key returned %d", code)
	}
}

// TestSignImageCommand verifies `ze appliance sign image <name> <image-path>`
// produces a verified statement, signature, and SBOM sidecar.
// VALIDATES: operator re-signing workflow (`ze appliance sign image`).
// PREVENTS: broken image re-signing when recovering or rolling back an image.
func TestSignImageCommand(t *testing.T) {
	dir := initTestAppliance(t, "sign-img", nil)
	baseDir = dir

	appDir := AppliancePath(dir, "sign-img")
	imgPath := filepath.Join(appDir, "ze-20261202-120000.img")
	disk, _, _ := pushDiskFixture("sign-image-cmd-root")
	if err := os.WriteFile(imgPath, disk, 0o600); err != nil {
		t.Fatal(err)
	}

	if code := runSign([]string{"image", "sign-img", imgPath, "version", "26.12.02"}); code != exitOK {
		t.Fatalf("sign image returned %d, want 0", code)
	}

	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // test file

	_, _, verified, err := verifyImageStatement(appDir, "sign-img", imgPath, f)
	if err != nil {
		t.Fatalf("verifyImageStatement: %v", err)
	}
	if verified.Statement.Version != "26.12.02" {
		t.Errorf("version = %q, want 26.12.02", verified.Statement.Version)
	}
	if _, err := os.Stat(imgPath + sbomSuffix); err != nil {
		t.Errorf("SBOM file missing after sign image: %v", err)
	}
}

// TestSignRefusesInvalidCLIForms verifies CLI grammar rules: action before
// identifier, no flags, no dash-leading values, and key/agent mutual exclusion.
// VALIDATES: ai/rules/cli.md grammar enforcement on `ze appliance sign`.
// PREVENTS: flag tokens or missing required keywords being silently accepted.
func TestSignRefusesInvalidCLIForms(t *testing.T) {
	cases := [][]string{
		{},
		{"/tmp/ze", "binary"},
		{"binary", "--version", "26.12.02"},
		{"binary", "/tmp/ze"},
		{"binary", "/tmp/ze", "version", "-bad"},
		{"binary", "/tmp/ze", "version", "26.12.02", "key", "/tmp/k", "agent", "auto"},
		{"image", "-bad", "/tmp/img"},
	}
	for _, args := range cases {
		if code := runSign(args); code == exitOK {
			t.Errorf("runSign(%v) returned exitOK, want refusal", args)
		}
	}
}

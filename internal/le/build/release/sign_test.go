// VALIDATES: spec-release-build AC-18 (GPG detached signing and gpgv
// verification with matching vs mismatched key), AC-57 (official per-target
// SSHSIG update statements over release archives verifying under
// updatesig.VerifyBinary and signed over live ssh-agent socket), and R-10
// (missing signing key or SSH agent fails fast with an operator fix).
// PREVENTS: shipping unsigned checksums or update statements, accepting a
// signature from the wrong GPG key, or leaking private key files on disk.
package buildrelease

import (
	"context"
	"crypto"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh/agent"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

type fakeGPGSigner struct {
	checkErr     error
	armorPayload string
	binarySig    []byte
	signedPaths  []string
}

func (f *fakeGPGSigner) CheckSigningKey(_ context.Context) error {
	return f.checkErr
}

func (f *fakeGPGSigner) DetachSignArmor(_ context.Context, inputPath, sigPath string) error {
	f.signedPaths = append(f.signedPaths, inputPath)
	body := f.armorPayload
	if body == "" {
		body = "-----BEGIN PGP SIGNATURE-----\nfake-sig\n-----END PGP SIGNATURE-----\n"
	}
	return os.WriteFile(sigPath, []byte(body), 0o600)
}

func (f *fakeGPGSigner) DetachSignBinary(_ context.Context, _ []byte) ([]byte, error) {
	if len(f.binarySig) > 0 {
		return f.binarySig, nil
	}
	return []byte("fake-rpm-pgp-sig"), nil
}

type fakeUpdateSigner struct {
	pub      updatesig.PublicKey
	priv     crypto.Signer
	signFn   func(statementBytes []byte) ([]byte, error)
	checkErr error
}

func newFakeUpdateSigner(t *testing.T) *fakeUpdateSigner {
	t.Helper()
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("updatesig.GenerateKey: %v", err)
	}
	return &fakeUpdateSigner{pub: pub, priv: priv}
}

func (f *fakeUpdateSigner) CheckKey(_ context.Context) (updatesig.PublicKey, error) {
	if f.checkErr != nil {
		return updatesig.PublicKey{}, f.checkErr
	}
	return f.pub, nil
}

func (f *fakeUpdateSigner) SignStatement(_ context.Context, statementBytes []byte) ([]byte, error) {
	if f.signFn != nil {
		return f.signFn(statementBytes)
	}
	return updatesig.Sign(statementBytes, updatesig.NamespaceBinary, f.priv)
}

func TestSignChecksumsFakeSignerAndRefusals(t *testing.T) {
	dir := t.TempDir()
	checksumsPath := filepath.Join(dir, ChecksumsFile)
	if err := os.WriteFile(checksumsPath, []byte("abcd  ze_26.12.03_linux_amd64.tar.gz\n"), 0o600); err != nil {
		t.Fatalf("write checksums: %v", err)
	}

	signer := &fakeGPGSigner{}
	sigPath, err := SignChecksums(t.Context(), signer, checksumsPath)
	if err != nil {
		t.Fatalf("SignChecksums: %v", err)
	}
	if sigPath != filepath.Join(dir, ChecksumsSigFile) {
		t.Fatalf("sigPath = %q, want %q", sigPath, filepath.Join(dir, ChecksumsSigFile))
	}
	sigData, err := os.ReadFile(sigPath)
	if err != nil {
		t.Fatalf("read %s: %v", sigPath, err)
	}
	if !strings.Contains(string(sigData), "BEGIN PGP SIGNATURE") {
		t.Errorf("unexpected signature content: %s", sigData)
	}

	if _, err := SignChecksums(t.Context(), nil, checksumsPath); err == nil {
		t.Fatal("SignChecksums with nil signer succeeded, want refusal")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("nil signer error is %T, want *opererr.Error", err)
	}
}

func TestSignAndVerifyChecksumsWithRealGPG(t *testing.T) {
	if _, err := exec.LookPath(gpgProgram); err != nil {
		t.Skip("gpg not installed on test host")
	}
	if _, err := exec.LookPath(gpgvProgram); err != nil {
		t.Skip("gpgv not installed on test host")
	}

	// macOS/Linux gpg-agent socket paths must stay short (<104 chars).
	homeA, err := os.MkdirTemp("", "zgA*")
	if err != nil {
		t.Fatalf("mktemp homeA: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeA) })
	homeB, err := os.MkdirTemp("", "zgB*")
	if err != nil {
		t.Fatalf("mktemp homeB: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeB) })

	pubA := generateTestGPGKey(t, homeA, "Ze Release Key A <a@ze.invalid>")
	pubB := generateTestGPGKey(t, homeB, "Ze Release Key B <b@ze.invalid>")

	signer := &ExecGPGSigner{HomeDir: homeA}
	if err := signer.CheckSigningKey(t.Context()); err != nil {
		t.Fatalf("CheckSigningKey: %v", err)
	}

	dir := t.TempDir()
	checksumsPath := filepath.Join(dir, ChecksumsFile)
	if err := os.WriteFile(checksumsPath, []byte("0000  ze_26.12.03_linux_amd64.tar.gz\n"), 0o600); err != nil {
		t.Fatalf("write checksums: %v", err)
	}

	sigPath, err := SignChecksums(t.Context(), signer, checksumsPath)
	if err != nil {
		t.Fatalf("SignChecksums: %v", err)
	}
	if err := VerifyChecksumsSignature(t.Context(), pubA, sigPath, checksumsPath); err != nil {
		t.Fatalf("VerifyChecksumsSignature with matching key failed: %v", err)
	}
	if err := VerifyChecksumsSignature(t.Context(), pubB, sigPath, checksumsPath); err == nil {
		t.Fatal("VerifyChecksumsSignature with different key succeeded, want failure (AC-18)")
	}

	rawSig, err := signer.DetachSignBinary(t.Context(), []byte("rpm-header-and-payload"))
	if err != nil {
		t.Fatalf("DetachSignBinary: %v", err)
	}
	if len(rawSig) == 0 {
		t.Fatal("DetachSignBinary returned empty signature")
	}
}

func generateTestGPGKey(t *testing.T, homeDir, userID string) string {
	t.Helper()
	if err := os.Chmod(homeDir, 0o700); err != nil {
		t.Fatalf("chmod %s: %v", homeDir, err)
	}
	gen := exec.CommandContext(
		t.Context(),
		gpgProgram,
		"--homedir", homeDir,
		"--batch",
		"--passphrase", "",
		"--quick-generate-key", userID, "ed25519", "sign", "never",
	)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("gpg key generation unavailable in this environment: %v\n%s", err, out)
	}
	pubPath := filepath.Join(homeDir, "ze-release.asc")
	exp := exec.CommandContext(
		t.Context(),
		gpgProgram,
		"--homedir", homeDir,
		"--batch",
		"--armor",
		"--export",
		"--output", pubPath,
	)
	if out, err := exp.CombinedOutput(); err != nil {
		t.Fatalf("gpg export failed: %v\n%s", err, out)
	}
	return pubPath
}

func TestEmitUpdateStatements(t *testing.T) {
	dir := t.TempDir()
	tag := testBuildTag
	commitTime := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	targets := SupportedTargets()

	archiveDigests := make(map[string]string, len(targets))
	archiveSizes := make(map[string]int64, len(targets))
	for i := range targets {
		name := ArchiveName(tag, targets[i])
		body := []byte("synthetic-archive-for-" + targets[i].Pair() + "\n")
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		sum, err := FileSHA256(path)
		if err != nil {
			t.Fatalf("FileSHA256(%s): %v", name, err)
		}
		archiveDigests[targets[i].Pair()] = sum
		archiveSizes[targets[i].Pair()] = int64(len(body))
	}

	signer := newFakeUpdateSigner(t)
	records, err := EmitUpdateStatements(t.Context(), &UpdateStatementOptions{
		Tag:        tag,
		CommitTime: commitTime,
		OutputDir:  dir,
		Targets:    targets,
		Signer:     signer,
	})
	if err != nil {
		t.Fatalf("EmitUpdateStatements: %v", err)
	}
	if len(records) != len(targets)*2 {
		t.Fatalf("len(records) = %d, want %d", len(records), len(targets)*2)
	}

	wrongPub, _, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey(wrong): %v", err)
	}

	for i := range targets {
		tgt := targets[i]
		stmtPath := filepath.Join(dir, UpdateStatementName(tag, tgt))
		sigPath := filepath.Join(dir, UpdateStatementSigName(tag, tgt))

		stmtBytes, err := os.ReadFile(stmtPath)
		if err != nil {
			t.Fatalf("read statement %s: %v", stmtPath, err)
		}
		sigBytes, err := os.ReadFile(sigPath)
		if err != nil {
			t.Fatalf("read sig %s: %v", sigPath, err)
		}

		verified, err := updatesig.VerifyBinary(stmtBytes, sigBytes, []updatesig.PublicKey{signer.pub})
		if err != nil {
			t.Fatalf("VerifyBinary(%s): %v", tgt.Pair(), err)
		}
		if verified.Statement.Version != tag {
			t.Errorf("%s version = %q, want %q", tgt.Pair(), verified.Statement.Version, tag)
		}
		if verified.Statement.OS != tgt.OS || verified.Statement.Arch != tgt.Arch {
			t.Errorf("%s os/arch = %s/%s, want %s", tgt.Pair(), verified.Statement.OS, verified.Statement.Arch, tgt.Pair())
		}
		if verified.Statement.Flavor != updatesig.FlavorDistro {
			t.Errorf("%s flavor = %q, want %q", tgt.Pair(), verified.Statement.Flavor, updatesig.FlavorDistro)
		}
		if verified.Statement.SHA256 != archiveDigests[tgt.Pair()] {
			t.Errorf("%s sha256 = %q, want %q", tgt.Pair(), verified.Statement.SHA256, archiveDigests[tgt.Pair()])
		}
		if verified.Statement.Size != archiveSizes[tgt.Pair()] {
			t.Errorf("%s size = %d, want %d", tgt.Pair(), verified.Statement.Size, archiveSizes[tgt.Pair()])
		}
		if !verified.Statement.Issued.Equal(commitTime) {
			t.Errorf("%s issued = %v, want %v", tgt.Pair(), verified.Statement.Issued, commitTime)
		}

		if _, err := updatesig.VerifyBinary(stmtBytes, sigBytes, []updatesig.PublicKey{wrongPub}); err == nil {
			t.Errorf("VerifyBinary(%s) unexpectedly accepted wrong trusted key", tgt.Pair())
		}
	}
}

func TestSSHAgentUpdateSignerSignsThroughLiveSocket(t *testing.T) {
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv, Comment: "ze-release-test"}); err != nil {
		t.Fatalf("agent.Add: %v", err)
	}

	sockDir, err := os.MkdirTemp("", "zsa*")
	if err != nil {
		t.Fatalf("mktemp sockDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "agent.sock")

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix %s: %v", sockPath, err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close() //nolint:errcheck // test agent socket
				_ = agent.ServeAgent(keyring, c)
			}(conn)
		}
	}()

	signer := &SSHAgentUpdateSigner{
		SocketPath:  sockPath,
		AllowedKeys: []updatesig.PublicKey{pub},
	}
	gotPub, err := signer.CheckKey(t.Context())
	if err != nil {
		t.Fatalf("CheckKey: %v", err)
	}
	if !gotPub.Equal(pub) {
		t.Fatalf("CheckKey returned %s, want %s", gotPub.Fingerprint(), pub.Fingerprint())
	}

	msg := []byte(`{"format":"ze-update-statement-1"}`)
	sig, err := signer.SignStatement(t.Context(), msg)
	if err != nil {
		t.Fatalf("SignStatement: %v", err)
	}
	verifiedPub, err := updatesig.Verify(msg, sig, updatesig.NamespaceBinary, []updatesig.PublicKey{pub})
	if err != nil {
		t.Fatalf("updatesig.Verify: %v", err)
	}
	if !verifiedPub.Equal(pub) {
		t.Errorf("verified signer = %s, want %s", verifiedPub.Fingerprint(), pub.Fingerprint())
	}

	// Missing SSH_AUTH_SOCK refuses with *opererr.Error (R-10).
	t.Setenv("SSH_AUTH_SOCK", "")
	emptySigner := NewSSHAgentUpdateSigner("", nil)
	if _, err := emptySigner.CheckKey(t.Context()); err == nil {
		t.Fatal("CheckKey with empty SSH_AUTH_SOCK succeeded, want R-10 refusal")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("missing agent error is %T, want *opererr.Error", err)
	}
}

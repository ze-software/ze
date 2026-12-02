package updatesig

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSignThenSSHKeygenFormat verifies that Ze's SSHSIG output matches the
// committed OpenSSH 10.5p1 armor layout, round-trips through VerifyBinary and
// SignWith, and interoperates in both directions with ssh-keygen when available.
//
// VALIDATES: AC-25 and A-1 -- Ze's SSHSIG armor matches OpenSSH's 70-column
// PEM layout, verifies with ssh-keygen -Y verify, and Ze verifies fresh
// signatures produced by ssh-keygen -Y sign.
// PREVENTS: formatting or preimage drift that breaks external verification
// with standard OpenSSH tools.
func TestSignThenSSHKeygenFormat(t *testing.T) {
	stmtBytes := readFixture(t, "binary-statement.json")
	fixtureSig := strings.TrimSpace(string(readFixture(t, "binary-statement.ed25519.sig")))

	pub, priv, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	sig, err := Sign(stmtBytes, NamespaceBinary, priv)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	t.Run("armor layout matches committed OpenSSH fixture", func(t *testing.T) {
		if !strings.HasPrefix(string(sig), sshsigArmorHeader) {
			t.Errorf("missing header %q", sshsigArmorHeader)
		}
		if !strings.HasSuffix(string(sig), sshsigArmorFooter) {
			t.Errorf("missing footer %q", sshsigArmorFooter)
		}

		gotLines := strings.Split(strings.TrimSpace(string(sig)), "\n")
		wantLines := strings.Split(fixtureSig, "\n")
		if len(gotLines) != len(wantLines) {
			t.Fatalf("armor line count = %d, want %d (matching OpenSSH fixture)", len(gotLines), len(wantLines))
		}
		if gotLines[0] != wantLines[0] {
			t.Errorf("header = %q, want %q", gotLines[0], wantLines[0])
		}
		if gotLines[len(gotLines)-1] != wantLines[len(wantLines)-1] {
			t.Errorf("footer = %q, want %q", gotLines[len(gotLines)-1], wantLines[len(wantLines)-1])
		}
		for i := 1; i < len(gotLines)-1; i++ {
			if len(gotLines[i]) != len(wantLines[i]) {
				t.Errorf("body line %d length = %d, want %d", i, len(gotLines[i]), len(wantLines[i]))
			}
		}
	})

	t.Run("round trip verify", func(t *testing.T) {
		verified, err := VerifyBinary(stmtBytes, sig, []PublicKey{pub})
		if err != nil {
			t.Fatalf("VerifyBinary(Ze sig): %v", err)
		}
		if !verified.Signer.Equal(pub) {
			t.Errorf("Signer = %s, want %s", verified.Signer.Fingerprint(), pub.Fingerprint())
		}
	})

	t.Run("SignWith callback matches Sign", func(t *testing.T) {
		var sawPreimage []byte
		cbSig, err := SignWith(stmtBytes, NamespaceBinary, pub, func(data []byte) ([]byte, error) {
			sawPreimage = append([]byte(nil), data...)
			return ed25519.Sign(priv, data), nil
		})
		if err != nil {
			t.Fatalf("SignWith: %v", err)
		}
		if !bytes.Equal(sawPreimage, SignPreimage(stmtBytes, NamespaceBinary)) {
			t.Error("SignWith callback did not receive SignPreimage bytes")
		}
		if !bytes.Equal(cbSig, sig) {
			t.Error("SignWith output differs from deterministic Ed25519 Sign output")
		}
	})

	t.Run("live ssh-keygen interop", func(t *testing.T) {
		sshKeygen, err := exec.LookPath("ssh-keygen")
		if err != nil {
			t.Skip("ssh-keygen not on PATH")
		}

		dir := t.TempDir()

		// Direction 1: Ze signs -> OpenSSH ssh-keygen -Y verify accepts.
		allowedPath := filepath.Join(dir, "allowed_signers")
		sigPath := filepath.Join(dir, "binary.sig")
		allowedLine := "ze-test " + pub.AuthorizedKey() + "\n"
		if err := os.WriteFile(allowedPath, []byte(allowedLine), 0o600); err != nil {
			t.Fatalf("write allowed_signers: %v", err)
		}
		if err := os.WriteFile(sigPath, sig, 0o600); err != nil {
			t.Fatalf("write sig: %v", err)
		}

		verifyCmd := exec.CommandContext(t.Context(), sshKeygen, "-Y", "verify", "-f", allowedPath, "-I", "ze-test", "-n", NamespaceBinary, "-s", sigPath)
		verifyCmd.Stdin = bytes.NewReader(stmtBytes)
		if out, err := verifyCmd.CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen -Y verify failed: %v\n%s", err, out)
		}

		// Direction 2: OpenSSH ssh-keygen -Y sign -> Ze VerifyBinary accepts.
		keyPath := filepath.Join(dir, "openssh_ed25519")
		genCmd := exec.CommandContext(t.Context(), sshKeygen, "-q", "-t", "ed25519", "-N", "", "-C", "live-interop", "-f", keyPath)
		if out, err := genCmd.CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen -t ed25519 failed: %v\n%s", err, out)
		}
		stmtPath := filepath.Join(dir, "stmt.json")
		if err := os.WriteFile(stmtPath, stmtBytes, 0o600); err != nil {
			t.Fatalf("write stmt.json: %v", err)
		}
		signCmd := exec.CommandContext(t.Context(), sshKeygen, "-Y", "sign", "-f", keyPath, "-n", NamespaceBinary, stmtPath)
		if out, err := signCmd.CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen -Y sign failed: %v\n%s", err, out)
		}

		osPubBytes, err := os.ReadFile(keyPath + ".pub")
		if err != nil {
			t.Fatalf("read generated pub: %v", err)
		}
		osSigBytes, err := os.ReadFile(stmtPath + ".sig")
		if err != nil {
			t.Fatalf("read generated sig: %v", err)
		}
		osPub, err := ParsePublicKey(string(osPubBytes))
		if err != nil {
			t.Fatalf("ParsePublicKey(live): %v", err)
		}
		verified, err := VerifyBinary(stmtBytes, osSigBytes, []PublicKey{osPub})
		if err != nil {
			t.Fatalf("VerifyBinary(live ssh-keygen sig) failed: %v", err)
		}
		if !verified.Signer.Equal(osPub) {
			t.Errorf("Signer = %s, want %s", verified.Signer.Fingerprint(), osPub.Fingerprint())
		}
	})
}

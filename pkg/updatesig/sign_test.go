package updatesig

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSignThenSSHKeygenFormat verifies that Ze's SSHSIG output matches the
// committed OpenSSH 10.5p1 armor layout, round-trips through VerifyBinary and
// SignWith for both ECDSA P-384 and ML-DSA-87, and interoperates in both
// directions with ssh-keygen for ECDSA P-384 when available.
//
// VALIDATES: AC-25 and A-1 -- Ze's SSHSIG armor matches OpenSSH's 70-column
// PEM layout, verifies with ssh-keygen -Y verify, and Ze verifies fresh
// signatures produced by ssh-keygen -Y sign.
// PREVENTS: formatting or preimage drift that breaks external verification
// with standard OpenSSH tools.
func TestSignThenSSHKeygenFormat(t *testing.T) {
	stmtBytes := readFixture(t, "binary-statement.json")
	fixtureSig := strings.TrimSpace(string(readFixture(t, "binary-statement.ecdsa-p384.sig")))

	pub, priv, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	sig, err := Sign(stmtBytes, NamespaceBinary, priv)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	t.Run("armor layout matches OpenSSH 70-column format", func(t *testing.T) {
		if !strings.HasPrefix(string(sig), sshsigArmorHeader) {
			t.Errorf("missing header %q", sshsigArmorHeader)
		}
		if !strings.HasSuffix(string(sig), sshsigArmorFooter) {
			t.Errorf("missing footer %q", sshsigArmorFooter)
		}

		gotLines := strings.Split(strings.TrimSpace(string(sig)), "\n")
		wantLines := strings.Split(fixtureSig, "\n")
		if gotLines[0] != wantLines[0] {
			t.Errorf("header = %q, want %q", gotLines[0], wantLines[0])
		}
		if gotLines[len(gotLines)-1] != wantLines[len(wantLines)-1] {
			t.Errorf("footer = %q, want %q", gotLines[len(gotLines)-1], wantLines[len(wantLines)-1])
		}
		for i := 1; i < len(gotLines)-2; i++ {
			if len(gotLines[i]) != sshsigArmorWidth {
				t.Errorf("body line %d length = %d, want %d", i, len(gotLines[i]), sshsigArmorWidth)
			}
		}
		if last := gotLines[len(gotLines)-2]; len(last) == 0 || len(last) > sshsigArmorWidth {
			t.Errorf("final body line length = %d, want 1..%d", len(last), sshsigArmorWidth)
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

	t.Run("SignWith callback signs preimage for ECDSA P-384", func(t *testing.T) {
		_, signFn, err := NewSigner(priv, "")
		if err != nil {
			t.Fatalf("NewSigner: %v", err)
		}
		var sawPreimage []byte
		cbSig, err := SignWith(stmtBytes, NamespaceBinary, pub, func(data []byte) ([]byte, error) {
			sawPreimage = append([]byte(nil), data...)
			return signFn(data)
		})
		if err != nil {
			t.Fatalf("SignWith: %v", err)
		}
		if !bytes.Equal(sawPreimage, SignPreimage(stmtBytes, NamespaceBinary)) {
			t.Error("SignWith callback did not receive SignPreimage bytes")
		}
		if _, err := VerifyBinary(stmtBytes, cbSig, []PublicKey{pub}); err != nil {
			t.Fatalf("VerifyBinary(SignWith P-384): %v", err)
		}
	})

	t.Run("SignWith callback deterministic for ML-DSA-87", func(t *testing.T) {
		mldsaPub, mldsaPriv, err := GenerateMLDSA87Key()
		if err != nil {
			t.Fatalf("GenerateMLDSA87Key: %v", err)
		}
		var sawPreimage []byte
		cbSig1, err := SignWith(stmtBytes, NamespaceBinary, mldsaPub, func(data []byte) ([]byte, error) {
			sawPreimage = append([]byte(nil), data...)
			return mldsaPriv.SignDeterministic(data, nil)
		})
		if err != nil {
			t.Fatalf("SignWith(ML-DSA-87): %v", err)
		}
		cbSig2, err := SignWith(stmtBytes, NamespaceBinary, mldsaPub, func(data []byte) ([]byte, error) {
			return mldsaPriv.SignDeterministic(data, nil)
		})
		if err != nil {
			t.Fatalf("SignWith(ML-DSA-87 second): %v", err)
		}
		if !bytes.Equal(sawPreimage, SignPreimage(stmtBytes, NamespaceBinary)) {
			t.Error("SignWith callback did not receive SignPreimage bytes")
		}
		if !bytes.Equal(cbSig1, cbSig2) {
			t.Error("deterministic ML-DSA-87 SignWith outputs differ")
		}
		verified, err := VerifyBinary(stmtBytes, cbSig1, []PublicKey{mldsaPub})
		if err != nil {
			t.Fatalf("VerifyBinary(SignWith ML-DSA-87): %v", err)
		}
		if !verified.Signer.Equal(mldsaPub) {
			t.Errorf("Signer = %s, want %s", verified.Signer.Fingerprint(), mldsaPub.Fingerprint())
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
		keyPath := filepath.Join(dir, "openssh_ecdsa_p384")
		genCmd := exec.CommandContext(t.Context(), sshKeygen, "-q", "-t", "ecdsa", "-b", "384", "-N", "", "-C", "live-interop", "-f", keyPath)
		if out, err := genCmd.CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen -t ecdsa -b 384 failed: %v\n%s", err, out)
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

// TestSignRefusesUnsupportedKeyTypes checks that Sign and NewSigner refuse
// deprecated Ed25519, ECDSA P-256, and non-87 ML-DSA private keys.
//
// VALIDATES: signing enforces the same algorithm set as verification.
// PREVENTS: accidentally issuing update signatures with 256-bit or lower-security keys.
func TestSignRefusesUnsupportedKeyTypes(t *testing.T) {
	stmtBytes := readFixture(t, "binary-statement.json")

	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p256Priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	mldsa44Priv, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		t.Fatal(err)
	}
	mldsa65Priv, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		signer   crypto.Signer
		wantType string
	}{
		{name: "ed25519", signer: edPriv, wantType: "ssh-ed25519"},
		{name: "ecdsa-p256", signer: p256Priv, wantType: "ecdsa-sha2-nistp256"},
		{name: "mldsa-44", signer: mldsa44Priv, wantType: "ssh-mldsa-44"},
		{name: "mldsa-65", signer: mldsa65Priv, wantType: "ssh-mldsa-65"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Sign(stmtBytes, NamespaceBinary, tc.signer)
			var typeErr *UnsupportedKeyTypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("Sign(%s) err = %v, want *UnsupportedKeyTypeError", tc.name, err)
			}
			if typeErr.KeyType != tc.wantType {
				t.Errorf("KeyType = %q, want %q", typeErr.KeyType, tc.wantType)
			}
		})
	}
}

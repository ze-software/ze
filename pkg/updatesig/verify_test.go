package updatesig

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// TestVerifyEd25519Fixture checks that committed OpenSSH 10.5p1 ssh-ed25519
// fixtures for both binary and image statements verify cleanly, and that
// authorized_keys parsing enforces single-line option-free Ed25519 keys.
//
// VALIDATES: AC-25 (OpenSSH -> Ze verification direction) and PublicKey parsing.
// PREVENTS: wire-format divergence between Ze's pure-stdlib SSHSIG verifier
// and real OpenSSH ssh-keygen output.
func TestVerifyEd25519Fixture(t *testing.T) {
	pubLine := string(readFixture(t, "ed25519.pub"))
	pub, err := ParsePublicKey(pubLine)
	if err != nil {
		t.Fatalf("ParsePublicKey(ed25519.pub) failed: %v", err)
	}
	if !pub.IsValid() {
		t.Fatal("parsed key should be valid")
	}
	if pub.Type() != KeyTypeEd25519 {
		t.Errorf("Type() = %q, want %q", pub.Type(), KeyTypeEd25519)
	}
	if pub.Comment() != "ze-fixture-ed25519" {
		t.Errorf("Comment() = %q, want %q", pub.Comment(), "ze-fixture-ed25519")
	}
	if !strings.HasPrefix(pub.Fingerprint(), "SHA256:") {
		t.Errorf("Fingerprint() = %q, want SHA256: prefix", pub.Fingerprint())
	}
	if got := pub.AuthorizedKey(); got != strings.TrimSpace(pubLine) {
		t.Errorf("AuthorizedKey() = %q, want %q", got, strings.TrimSpace(pubLine))
	}

	t.Run("binary statement fixture", func(t *testing.T) {
		stmtBytes := readFixture(t, "binary-statement.json")
		sigBytes := readFixture(t, "binary-statement.ed25519.sig")

		verified, err := VerifyBinary(stmtBytes, sigBytes, []PublicKey{pub})
		if err != nil {
			t.Fatalf("VerifyBinary(fixture) failed: %v", err)
		}
		if !verified.Signer.Equal(pub) {
			t.Errorf("Signer = %s, want %s", verified.Signer.Fingerprint(), pub.Fingerprint())
		}
		if verified.Statement.Version != "26.12.02" {
			t.Errorf("Statement.Version = %q, want %q", verified.Statement.Version, "26.12.02")
		}
		if !bytes.Equal(verified.RawStatement, stmtBytes) {
			t.Error("RawStatement does not match verified bytes")
		}
	})

	t.Run("image statement fixture", func(t *testing.T) {
		stmtBytes := readFixture(t, "image-statement.json")
		sigBytes := readFixture(t, "image-statement.ed25519.sig")

		verified, err := VerifyImage(stmtBytes, sigBytes, []PublicKey{pub})
		if err != nil {
			t.Fatalf("VerifyImage(fixture) failed: %v", err)
		}
		if !verified.Signer.Equal(pub) {
			t.Errorf("Signer = %s, want %s", verified.Signer.Fingerprint(), pub.Fingerprint())
		}
		if verified.Statement.Appliance != "edge-01" {
			t.Errorf("Statement.Appliance = %q, want %q", verified.Statement.Appliance, "edge-01")
		}
	})

	t.Run("authorized keys file parsing", func(t *testing.T) {
		otherPub, _, err := GenerateKey()
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		file := "# comment\n\n" + pub.AuthorizedKey() + "\n  # indented comment\n" + otherPub.AuthorizedKey() + "\n"
		keys, err := ParseAuthorizedKeys([]byte(file))
		if err != nil {
			t.Fatalf("ParseAuthorizedKeys: %v", err)
		}
		if len(keys) != 2 {
			t.Fatalf("len(keys) = %d, want 2", len(keys))
		}
		if !keys[0].Equal(pub) || !keys[1].Equal(otherPub) {
			t.Error("parsed keys do not match input order")
		}
	})

	t.Run("rejects options and multiline key input", func(t *testing.T) {
		badLines := []string{
			pub.AuthorizedKey() + "\n" + pub.AuthorizedKey(),
			`command="/bin/sh" ` + pub.AuthorizedKey(),
			`no-pty ` + pub.AuthorizedKey(),
			"# just a comment",
			"",
		}
		for _, line := range badLines {
			if _, err := ParsePublicKey(line); err == nil {
				t.Errorf("ParsePublicKey(%q) succeeded, want error", line)
			}
		}
	})
}

// TestVerifyRefusesNonEd25519KeyType checks that RSA, ECDSA, and FIDO2 sk
// keys are refused both at public-key parse time and inside SSHSIG blobs, with
// the rejected key type named in the error.
//
// VALIDATES: AC-25 / D-6 -- only ssh-ed25519 keys are accepted; every other
// key type is refused naming its type.
// PREVENTS: non-Ed25519 algorithms slipping into trusted-key config or SSHSIG
// verification.
func TestVerifyRefusesNonEd25519KeyType(t *testing.T) {
	edPub, err := ParsePublicKey(string(readFixture(t, "ed25519.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey(ed25519.pub): %v", err)
	}
	stmtBytes := readFixture(t, "binary-statement.json")

	skWire := appendSSHString(nil, []byte("sk-ssh-ed25519@openssh.com"))
	skWire = appendSSHString(skWire, make([]byte, 32))
	skWire = appendSSHString(skWire, []byte("ssh:"))
	skPubLine := "sk-ssh-ed25519@openssh.com " + base64.StdEncoding.EncodeToString(skWire) + " ze-fixture-sk"

	keyCases := []struct {
		name     string
		line     string
		wantType string
	}{
		{name: "rsa pub fixture", line: string(readFixture(t, "rsa.pub")), wantType: "ssh-rsa"},
		{name: "ecdsa pub fixture", line: string(readFixture(t, "ecdsa.pub")), wantType: "ecdsa-sha2-nistp256"},
		{name: "sk-ssh-ed25519 synthetic", line: skPubLine, wantType: "sk-ssh-ed25519@openssh.com"},
	}

	for _, tc := range keyCases {
		t.Run("ParsePublicKey/"+tc.name, func(t *testing.T) {
			_, err := ParsePublicKey(tc.line)
			var typeErr *UnsupportedKeyTypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("ParsePublicKey(%s) err = %v, want *UnsupportedKeyTypeError", tc.name, err)
			}
			if typeErr.KeyType != tc.wantType {
				t.Errorf("KeyType = %q, want %q", typeErr.KeyType, tc.wantType)
			}
			if !strings.Contains(err.Error(), tc.wantType) {
				t.Errorf("error %q does not name rejected type %q", err.Error(), tc.wantType)
			}
		})
	}

	skSigBlob := appendSSHString(nil, []byte("sk-ssh-ed25519@openssh.com"))
	skSigBlob = appendSSHString(skSigBlob, make([]byte, 64))
	skSSHSIGWire := make([]byte, 0, 256)
	skSSHSIGWire = append(skSSHSIGWire, sshsigMagic...)
	skSSHSIGWire = binary.BigEndian.AppendUint32(skSSHSIGWire, sshsigVersion)
	skSSHSIGWire = appendSSHString(skSSHSIGWire, skWire)
	skSSHSIGWire = appendSSHString(skSSHSIGWire, []byte(NamespaceBinary))
	skSSHSIGWire = appendSSHString(skSSHSIGWire, nil)
	skSSHSIGWire = appendSSHString(skSSHSIGWire, []byte(sshsigHashSHA512))
	skSSHSIGWire = appendSSHString(skSSHSIGWire, skSigBlob)
	skArmor := armorSSHSIG(skSSHSIGWire)

	sigCases := []struct {
		name     string
		sig      []byte
		wantType string
	}{
		{name: "rsa sig fixture", sig: readFixture(t, "binary-statement.rsa.sig"), wantType: "ssh-rsa"},
		{name: "ecdsa sig fixture", sig: readFixture(t, "binary-statement.ecdsa.sig"), wantType: "ecdsa-sha2-nistp256"},
		{name: "sk-ssh-ed25519 sig", sig: skArmor, wantType: "sk-ssh-ed25519@openssh.com"},
	}

	for _, tc := range sigCases {
		t.Run("Verify/"+tc.name, func(t *testing.T) {
			_, err := VerifyBinary(stmtBytes, tc.sig, []PublicKey{edPub})
			var typeErr *UnsupportedKeyTypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("VerifyBinary(%s) err = %v, want *UnsupportedKeyTypeError", tc.name, err)
			}
			if typeErr.KeyType != tc.wantType {
				t.Errorf("KeyType = %q, want %q", typeErr.KeyType, tc.wantType)
			}
			if !strings.Contains(err.Error(), tc.wantType) {
				t.Errorf("error %q does not name rejected type %q", err.Error(), tc.wantType)
			}
		})
	}
}

// TestVerifyRefusesWrongNamespace ensures domain separation between binary
// self-update statements and appliance image statements.
//
// VALIDATES: AC-6 -- a signature made under the image namespace is refused by
// VerifyBinary, and a signature made under the binary namespace is refused by
// VerifyImage.
// PREVENTS: cross-domain signature replay between binary and image channels.
func TestVerifyRefusesWrongNamespace(t *testing.T) {
	pub, err := ParsePublicKey(string(readFixture(t, "ed25519.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}

	t.Run("image signature passed to VerifyBinary", func(t *testing.T) {
		imgStmt := readFixture(t, "image-statement.json")
		imgSig := readFixture(t, "image-statement.ed25519.sig")
		_, err := VerifyBinary(imgStmt, imgSig, []PublicKey{pub})
		var nsErr *NamespaceMismatchError
		if !errors.As(err, &nsErr) {
			t.Fatalf("err = %v, want *NamespaceMismatchError", err)
		}
		if nsErr.Got != NamespaceImage || nsErr.Want != NamespaceBinary {
			t.Errorf("NamespaceMismatchError = {Got:%q Want:%q}, want {Got:%q Want:%q}", nsErr.Got, nsErr.Want, NamespaceImage, NamespaceBinary)
		}
	})

	t.Run("binary signature passed to VerifyImage", func(t *testing.T) {
		binStmt := readFixture(t, "binary-statement.json")
		binSig := readFixture(t, "binary-statement.ed25519.sig")
		_, err := VerifyImage(binStmt, binSig, []PublicKey{pub})
		var nsErr *NamespaceMismatchError
		if !errors.As(err, &nsErr) {
			t.Fatalf("err = %v, want *NamespaceMismatchError", err)
		}
		if nsErr.Got != NamespaceBinary || nsErr.Want != NamespaceImage {
			t.Errorf("NamespaceMismatchError = {Got:%q Want:%q}, want {Got:%q Want:%q}", nsErr.Got, nsErr.Want, NamespaceBinary, NamespaceImage)
		}
	})
}

// TestVerifyRefusesUnknownKey checks that a validly formed Ed25519 signature
// from a key outside the trusted set is refused and names the key fingerprint.
//
// VALIDATES: AC-4 -- signatures from untrusted keys return *UnknownKeyError
// carrying the signer's OpenSSH SHA256 fingerprint.
// PREVENTS: accepting signatures from arbitrary Ed25519 keys not in the
// configured trust root.
func TestVerifyRefusesUnknownKey(t *testing.T) {
	fixturePub, err := ParsePublicKey(string(readFixture(t, "ed25519.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	otherPub, _, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	stmtBytes := readFixture(t, "binary-statement.json")
	sigBytes := readFixture(t, "binary-statement.ed25519.sig")

	_, err = VerifyBinary(stmtBytes, sigBytes, []PublicKey{otherPub})
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
	var ukErr *UnknownKeyError
	if !errors.As(err, &ukErr) {
		t.Fatalf("err = %v, want *UnknownKeyError", err)
	}
	if ukErr.Fingerprint != fixturePub.Fingerprint() {
		t.Errorf("Fingerprint = %q, want %q", ukErr.Fingerprint, fixturePub.Fingerprint())
	}
	if !strings.Contains(err.Error(), fixturePub.Fingerprint()) {
		t.Errorf("error %q does not contain signer fingerprint %q", err.Error(), fixturePub.Fingerprint())
	}
}

// TestVerifyRefusesTamperedStatement checks that a single-byte mutation of the
// signed statement bytes invalidates verification before parsing runs.
//
// VALIDATES: AC-5 -- any single-byte modification of binary or image statement
// bytes causes VerifyBinary / VerifyImage to fail with ErrSignatureInvalid.
// PREVENTS: post-signing tampering of version, digest, size, or issued fields.
func TestVerifyRefusesTamperedStatement(t *testing.T) {
	pub, err := ParsePublicKey(string(readFixture(t, "ed25519.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}

	t.Run("tampered binary statement", func(t *testing.T) {
		stmt := append([]byte(nil), readFixture(t, "binary-statement.json")...)
		sig := readFixture(t, "binary-statement.ed25519.sig")
		stmt[len(stmt)-3] ^= 0x01

		_, err := VerifyBinary(stmt, sig, []PublicKey{pub})
		if !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyBinary(tampered) err = %v, want ErrSignatureInvalid", err)
		}
	})

	t.Run("tampered image statement", func(t *testing.T) {
		stmt := append([]byte(nil), readFixture(t, "image-statement.json")...)
		sig := readFixture(t, "image-statement.ed25519.sig")
		stmt[10] ^= 0x01

		_, err := VerifyImage(stmt, sig, []PublicKey{pub})
		if !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyImage(tampered) err = %v, want ErrSignatureInvalid", err)
		}
	})

	t.Run("verify runs before statement parse", func(t *testing.T) {
		garbage := []byte("not json at all")
		sig := readFixture(t, "binary-statement.ed25519.sig")
		_, err := VerifyBinary(garbage, sig, []PublicKey{pub})
		if !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyBinary(untrusted garbage) err = %v, want ErrSignatureInvalid (must not parse before verify)", err)
		}
	})
}

// TestVerifyRefusesEmptyTrustedKeys ensures verification always fails closed
// when no valid trusted keys are supplied.
//
// VALIDATES: AC-11 -- Verify returns ErrNoTrustedKeys for nil, empty, or
// zero-value trusted key slices.
// PREVENTS: fail-open verification when release keys are empty and no operator
// trusted-key is configured.
func TestVerifyRefusesEmptyTrustedKeys(t *testing.T) {
	stmt := readFixture(t, "binary-statement.json")
	sig := readFixture(t, "binary-statement.ed25519.sig")

	cases := []struct {
		name    string
		trusted []PublicKey
	}{
		{name: "nil slice", trusted: nil},
		{name: "empty slice", trusted: []PublicKey{}},
		{name: "zero value key only", trusted: []PublicKey{{}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyBinary(stmt, sig, tc.trusted)
			if !errors.Is(err, ErrNoTrustedKeys) {
				t.Fatalf("VerifyBinary(%s) err = %v, want ErrNoTrustedKeys", tc.name, err)
			}
		})
	}
}

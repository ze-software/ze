package updatesig

import (
	"bytes"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// TestVerifyECDSAP384Fixture checks that committed OpenSSH 10.5p1
// ecdsa-sha2-nistp384 fixtures for both binary and image statements verify
// cleanly, and that authorized_keys parsing enforces single-line option-free
// keys.
//
// VALIDATES: AC-25 (OpenSSH -> Ze verification direction) and PublicKey parsing.
// PREVENTS: wire-format divergence between Ze's pure-stdlib SSHSIG verifier
// and real OpenSSH ssh-keygen output.
func TestVerifyECDSAP384Fixture(t *testing.T) {
	pubLine := string(readFixture(t, "ecdsa-p384.pub"))
	pub, err := ParsePublicKey(pubLine)
	if err != nil {
		t.Fatalf("ParsePublicKey(ecdsa-p384.pub) failed: %v", err)
	}
	if !pub.IsValid() {
		t.Fatal("parsed key should be valid")
	}
	if pub.Type() != KeyTypeECDSAP384 {
		t.Errorf("Type() = %q, want %q", pub.Type(), KeyTypeECDSAP384)
	}
	if pub.Comment() != "ze-fixture-ecdsa-p384" {
		t.Errorf("Comment() = %q, want %q", pub.Comment(), "ze-fixture-ecdsa-p384")
	}
	if !strings.HasPrefix(pub.Fingerprint(), "SHA256:") {
		t.Errorf("Fingerprint() = %q, want SHA256: prefix", pub.Fingerprint())
	}
	if got := pub.AuthorizedKey(); got != strings.TrimSpace(pubLine) {
		t.Errorf("AuthorizedKey() = %q, want %q", got, strings.TrimSpace(pubLine))
	}

	t.Run("binary statement fixture", func(t *testing.T) {
		stmtBytes := readFixture(t, "binary-statement.json")
		sigBytes := readFixture(t, "binary-statement.ecdsa-p384.sig")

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
		sigBytes := readFixture(t, "image-statement.ecdsa-p384.sig")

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

	t.Run("authorized keys file parsing with mixed P-384 and ML-DSA-87", func(t *testing.T) {
		otherPub, _, err := GenerateKey()
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		mldsaPub, _, err := GenerateMLDSA87Key()
		if err != nil {
			t.Fatalf("GenerateMLDSA87Key: %v", err)
		}
		file := "# comment\n\n" + pub.AuthorizedKey() + "\n  # indented comment\n" + otherPub.AuthorizedKey() + "\n" + mldsaPub.AuthorizedKey() + "\n"
		keys, err := ParseAuthorizedKeys([]byte(file))
		if err != nil {
			t.Fatalf("ParseAuthorizedKeys: %v", err)
		}
		if len(keys) != 3 {
			t.Fatalf("len(keys) = %d, want 3", len(keys))
		}
		if !keys[0].Equal(pub) || !keys[1].Equal(otherPub) || !keys[2].Equal(mldsaPub) {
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

// TestVerifyMLDSA87RoundTripAndNegatives verifies pure ML-DSA-87 SSHSIG
// signing, public-key serialization, verification, and negative cases.
//
// VALIDATES: ssh-mldsa-87 key parsing, signing, verification, and failure modes.
// PREVENTS: broken ML-DSA-87 wire framing, length validation, or cross-key confusion.
func TestVerifyMLDSA87RoundTripAndNegatives(t *testing.T) {
	pub, priv, err := GenerateMLDSA87Key()
	if err != nil {
		t.Fatalf("GenerateMLDSA87Key: %v", err)
	}
	pub, err = pub.WithComment("ze-test-mldsa87")
	if err != nil {
		t.Fatalf("WithComment: %v", err)
	}
	if pub.Type() != KeyTypeMLDSA87 {
		t.Fatalf("Type() = %q, want %q", pub.Type(), KeyTypeMLDSA87)
	}

	parsed, err := ParsePublicKey(pub.AuthorizedKey())
	if err != nil {
		t.Fatalf("ParsePublicKey(mldsa87): %v", err)
	}
	if !parsed.Equal(pub) {
		t.Fatalf("parsed ML-DSA-87 key does not equal original")
	}
	if parsed.Comment() != "ze-test-mldsa87" {
		t.Errorf("Comment() = %q, want %q", parsed.Comment(), "ze-test-mldsa87")
	}

	binStmt := readFixture(t, "binary-statement.json")
	imgStmt := readFixture(t, "image-statement.json")

	binSig, err := Sign(binStmt, NamespaceBinary, priv)
	if err != nil {
		t.Fatalf("Sign(binary, ML-DSA-87): %v", err)
	}
	verifiedBin, err := VerifyBinary(binStmt, binSig, []PublicKey{parsed})
	if err != nil {
		t.Fatalf("VerifyBinary(ML-DSA-87): %v", err)
	}
	if !verifiedBin.Signer.Equal(pub) {
		t.Errorf("binary Signer = %s, want %s", verifiedBin.Signer.Fingerprint(), pub.Fingerprint())
	}

	imgSig, err := Sign(imgStmt, NamespaceImage, priv)
	if err != nil {
		t.Fatalf("Sign(image, ML-DSA-87): %v", err)
	}
	verifiedImg, err := VerifyImage(imgStmt, imgSig, []PublicKey{parsed})
	if err != nil {
		t.Fatalf("VerifyImage(ML-DSA-87): %v", err)
	}
	if !verifiedImg.Signer.Equal(pub) {
		t.Errorf("image Signer = %s, want %s", verifiedImg.Signer.Fingerprint(), pub.Fingerprint())
	}

	t.Run("tampered statement rejected", func(t *testing.T) {
		tampered := append([]byte(nil), binStmt...)
		tampered[len(tampered)-3] ^= 0x01
		if _, err := VerifyBinary(tampered, binSig, []PublicKey{parsed}); !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyBinary(tampered) err = %v, want ErrSignatureInvalid", err)
		}
	})

	t.Run("wrong namespace rejected", func(t *testing.T) {
		_, err := VerifyImage(binStmt, binSig, []PublicKey{parsed})
		var nsErr *NamespaceMismatchError
		if !errors.As(err, &nsErr) {
			t.Fatalf("VerifyImage(binary sig) err = %v, want *NamespaceMismatchError", err)
		}
	})

	t.Run("unknown key rejected", func(t *testing.T) {
		otherPub, _, err := GenerateMLDSA87Key()
		if err != nil {
			t.Fatal(err)
		}
		_, err = VerifyBinary(binStmt, binSig, []PublicKey{otherPub})
		if !errors.Is(err, ErrUnknownKey) {
			t.Fatalf("VerifyBinary(other key) err = %v, want ErrUnknownKey", err)
		}
	})

	t.Run("cross-algorithm P-384 trusted key rejects ML-DSA-87 sig", func(t *testing.T) {
		p384Pub, _, err := GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyBinary(binStmt, binSig, []PublicKey{p384Pub}); !errors.Is(err, ErrUnknownKey) {
			t.Fatalf("VerifyBinary(P-384 trust, ML-DSA-87 sig) err = %v, want ErrUnknownKey", err)
		}
	})

	t.Run("truncated ML-DSA-87 public key rejected", func(t *testing.T) {
		badWire := appendSSHString(nil, []byte(KeyTypeMLDSA87))
		badWire = appendSSHString(badWire, make([]byte, 32))
		badLine := KeyTypeMLDSA87 + " " + base64.StdEncoding.EncodeToString(badWire) + " bad-len"
		if _, err := ParsePublicKey(badLine); err == nil {
			t.Fatal("ParsePublicKey accepted truncated ML-DSA-87 public key")
		}
	})
}

// TestVerifyRefusesUnsupportedKeyTypes checks that Ed25519, RSA, ECDSA P-256,
// ML-DSA-44/65, and FIDO2 sk keys are refused both at public-key parse time
// and inside SSHSIG blobs, with the rejected key type named in the error.
//
// VALIDATES: AC-25 / D-6 -- only ecdsa-sha2-nistp384 and ssh-mldsa-87 keys are
// accepted; every other key type is refused naming its type.
// PREVENTS: deprecated 256-bit or unsupported algorithms slipping into
// trusted-key config or SSHSIG verification.
func TestVerifyRefusesUnsupportedKeyTypes(t *testing.T) {
	p384Pub, err := ParsePublicKey(string(readFixture(t, "ecdsa-p384.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey(ecdsa-p384.pub): %v", err)
	}
	stmtBytes := readFixture(t, "binary-statement.json")

	skWire := appendSSHString(nil, []byte("sk-ssh-ed25519@openssh.com"))
	skWire = appendSSHString(skWire, make([]byte, 32))
	skWire = appendSSHString(skWire, []byte("ssh:"))
	skPubLine := "sk-ssh-ed25519@openssh.com " + base64.StdEncoding.EncodeToString(skWire) + " ze-fixture-sk"

	mldsa44Priv, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		t.Fatal(err)
	}
	mldsa44Wire := appendSSHString(nil, []byte("ssh-mldsa-44"))
	mldsa44Wire = appendSSHString(mldsa44Wire, mldsa44Priv.PublicKey().Bytes())
	mldsa44PubLine := "ssh-mldsa-44 " + base64.StdEncoding.EncodeToString(mldsa44Wire) + " ze-fixture-mldsa44"

	mldsa65Priv, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	mldsa65Wire := appendSSHString(nil, []byte("ssh-mldsa-65"))
	mldsa65Wire = appendSSHString(mldsa65Wire, mldsa65Priv.PublicKey().Bytes())
	mldsa65PubLine := "ssh-mldsa-65 " + base64.StdEncoding.EncodeToString(mldsa65Wire) + " ze-fixture-mldsa65"

	keyCases := []struct {
		name     string
		line     string
		wantType string
	}{
		{name: "ed25519 pub fixture", line: string(readFixture(t, "ed25519.pub")), wantType: "ssh-ed25519"},
		{name: "rsa pub fixture", line: string(readFixture(t, "rsa.pub")), wantType: "ssh-rsa"},
		{name: "ecdsa-p256 pub fixture", line: string(readFixture(t, "ecdsa.pub")), wantType: "ecdsa-sha2-nistp256"},
		{name: "sk-ssh-ed25519 synthetic", line: skPubLine, wantType: "sk-ssh-ed25519@openssh.com"},
		{name: "ssh-mldsa-44 synthetic", line: mldsa44PubLine, wantType: "ssh-mldsa-44"},
		{name: "ssh-mldsa-65 synthetic", line: mldsa65PubLine, wantType: "ssh-mldsa-65"},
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
		{name: "ed25519 sig fixture", sig: readFixture(t, "binary-statement.ed25519.sig"), wantType: "ssh-ed25519"},
		{name: "rsa sig fixture", sig: readFixture(t, "binary-statement.rsa.sig"), wantType: "ssh-rsa"},
		{name: "ecdsa-p256 sig fixture", sig: readFixture(t, "binary-statement.ecdsa.sig"), wantType: "ecdsa-sha2-nistp256"},
		{name: "sk-ssh-ed25519 sig", sig: skArmor, wantType: "sk-ssh-ed25519@openssh.com"},
	}

	for _, tc := range sigCases {
		t.Run("Verify/"+tc.name, func(t *testing.T) {
			_, err := VerifyBinary(stmtBytes, tc.sig, []PublicKey{p384Pub})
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
	pub, err := ParsePublicKey(string(readFixture(t, "ecdsa-p384.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}

	t.Run("image signature passed to VerifyBinary", func(t *testing.T) {
		imgStmt := readFixture(t, "image-statement.json")
		imgSig := readFixture(t, "image-statement.ecdsa-p384.sig")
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
		binSig := readFixture(t, "binary-statement.ecdsa-p384.sig")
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

// TestVerifyRefusesUnknownKey checks that a validly formed ECDSA P-384
// signature from a key outside the trusted set is refused and names the key
// fingerprint.
//
// VALIDATES: AC-4 -- signatures from untrusted keys return *UnknownKeyError
// carrying the signer's OpenSSH SHA256 fingerprint.
// PREVENTS: accepting signatures from arbitrary keys not in the configured
// trust root.
func TestVerifyRefusesUnknownKey(t *testing.T) {
	fixturePub, err := ParsePublicKey(string(readFixture(t, "ecdsa-p384.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	otherPub, _, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	stmtBytes := readFixture(t, "binary-statement.json")
	sigBytes := readFixture(t, "binary-statement.ecdsa-p384.sig")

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
	pub, err := ParsePublicKey(string(readFixture(t, "ecdsa-p384.pub")))
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}

	t.Run("tampered binary statement", func(t *testing.T) {
		stmt := append([]byte(nil), readFixture(t, "binary-statement.json")...)
		sig := readFixture(t, "binary-statement.ecdsa-p384.sig")
		stmt[len(stmt)-3] ^= 0x01

		_, err := VerifyBinary(stmt, sig, []PublicKey{pub})
		if !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyBinary(tampered) err = %v, want ErrSignatureInvalid", err)
		}
	})

	t.Run("tampered image statement", func(t *testing.T) {
		stmt := append([]byte(nil), readFixture(t, "image-statement.json")...)
		sig := readFixture(t, "image-statement.ecdsa-p384.sig")
		stmt[10] ^= 0x01

		_, err := VerifyImage(stmt, sig, []PublicKey{pub})
		if !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("VerifyImage(tampered) err = %v, want ErrSignatureInvalid", err)
		}
	})

	t.Run("verify runs before statement parse", func(t *testing.T) {
		garbage := []byte("not json at all")
		sig := readFixture(t, "binary-statement.ecdsa-p384.sig")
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
	sig := readFixture(t, "binary-statement.ecdsa-p384.sig")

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

package crypto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func TestIKEAEADRoundTrip128(t *testing.T) {
	keyWithSalt := make([]byte, 16+4) // AES-128 key + 4-byte salt
	if _, err := rand.Read(keyWithSalt); err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("IKE AEAD roundtrip test payload")
	aad := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08} // IKE header stub

	ct, err := SealIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, plaintext, aad)
	if err != nil {
		t.Fatalf("EncryptIKEAEAD: %v", err)
	}
	if len(ct) < 8+len(plaintext)+16 {
		t.Fatalf("ciphertext too short: %d", len(ct))
	}

	pt, err := OpenIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, ct, aad)
	if err != nil {
		t.Fatalf("OpenIKEAEAD: %v", err)
	}
	if !bytes.Equal(pt, plaintext) {
		t.Error("IKE AEAD-128 roundtrip mismatch")
	}
}

func TestIKEAEADRoundTrip256(t *testing.T) {
	keyWithSalt := make([]byte, 32+4) // AES-256 key + 4-byte salt
	if _, err := rand.Read(keyWithSalt); err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("IKE AEAD 256-bit roundtrip")
	aad := make([]byte, 32) // IKE header + SK generic header
	if _, err := rand.Read(aad); err != nil {
		t.Fatal(err)
	}

	ct, err := SealIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, plaintext, aad)
	if err != nil {
		t.Fatalf("EncryptIKEAEAD: %v", err)
	}

	pt, err := OpenIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, ct, aad)
	if err != nil {
		t.Fatalf("OpenIKEAEAD: %v", err)
	}
	if !bytes.Equal(pt, plaintext) {
		t.Error("IKE AEAD-256 roundtrip mismatch")
	}
}

func TestIKEAEADWrongAAD(t *testing.T) {
	keyWithSalt := make([]byte, 32+4)
	if _, err := rand.Read(keyWithSalt); err != nil {
		t.Fatal(err)
	}
	ct, err := SealIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, []byte("test"), []byte("correct-aad"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, ct, []byte("wrong-aad"))
	if !errors.Is(err, ErrDecryptionFailed) {
		t.Errorf("wrong AAD: got %v, want ErrDecryptionFailed", err)
	}
}

func TestIKEAEADShortKey(t *testing.T) {
	_, err := SealIKEAEAD(ENCR_AES_GCM_16, []byte{1, 2, 3}, []byte("test"), nil)
	if !errors.Is(err, ErrInvalidKeyLength) {
		t.Errorf("short key: got %v, want ErrInvalidKeyLength", err)
	}
}

func TestIKEAEADShortData(t *testing.T) {
	keyWithSalt := make([]byte, 32+4)
	if _, err := rand.Read(keyWithSalt); err != nil {
		t.Fatal(err)
	}
	_, err := OpenIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, []byte{1, 2, 3}, nil)
	if !errors.Is(err, ErrDecryptionFailed) {
		t.Errorf("short data: got %v, want ErrDecryptionFailed", err)
	}
}

func TestIKEAEADWireFormat(t *testing.T) {
	keyWithSalt := make([]byte, 16+4)
	if _, err := rand.Read(keyWithSalt); err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("wire format check")

	ct, err := SealIKEAEAD(ENCR_AES_GCM_16, keyWithSalt, plaintext, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Wire format: IV(8) || ciphertext || GCM tag(16)
	expectedLen := 8 + len(plaintext) + 16
	if len(ct) != expectedLen {
		t.Errorf("wire length = %d, want %d (8 IV + %d plaintext + 16 tag)", len(ct), expectedLen, len(plaintext))
	}
}

func TestHMACSHA256Integrity(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	data := []byte("data to authenticate")

	mac, err := ComputeIntegrity(AUTH_HMAC_SHA2_256_128, key, data)
	if err != nil {
		t.Fatalf("ComputeIntegrity: %v", err)
	}
	if len(mac) != 16 {
		t.Errorf("HMAC-SHA256-128 output length = %d, want 16", len(mac))
	}

	if err := VerifyIntegrity(AUTH_HMAC_SHA2_256_128, key, data, mac); err != nil {
		t.Errorf("VerifyIntegrity on valid data: %v", err)
	}

	tampered := append([]byte(nil), mac...)
	tampered[0] ^= 0xff
	if err := VerifyIntegrity(AUTH_HMAC_SHA2_256_128, key, data, tampered); !errors.Is(err, ErrIntegrityFailed) {
		t.Errorf("VerifyIntegrity on tampered: got %v, want ErrIntegrityFailed", err)
	}
}

func TestHMACSHA384Integrity(t *testing.T) {
	key := make([]byte, 48)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	data := []byte("data to authenticate with sha384")

	mac, err := ComputeIntegrity(AUTH_HMAC_SHA2_384_192, key, data)
	if err != nil {
		t.Fatalf("ComputeIntegrity: %v", err)
	}
	if len(mac) != 24 {
		t.Errorf("HMAC-SHA384-192 output length = %d, want 24", len(mac))
	}

	if err := VerifyIntegrity(AUTH_HMAC_SHA2_384_192, key, data, mac); err != nil {
		t.Errorf("VerifyIntegrity on valid data: %v", err)
	}
}

func TestHMACSHA512Integrity(t *testing.T) {
	key := make([]byte, 64)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	data := []byte("data to authenticate with sha512")

	mac, err := ComputeIntegrity(AUTH_HMAC_SHA2_512_256, key, data)
	if err != nil {
		t.Fatalf("ComputeIntegrity: %v", err)
	}
	if len(mac) != 32 {
		t.Errorf("HMAC-SHA512-256 output length = %d, want 32", len(mac))
	}

	if err := VerifyIntegrity(AUTH_HMAC_SHA2_512_256, key, data, mac); err != nil {
		t.Errorf("VerifyIntegrity on valid data: %v", err)
	}
}

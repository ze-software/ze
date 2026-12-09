// Design: docs/architecture/ike/ipsec-6-ikev2-crypto.md -- AES-CBC decryption, HMAC integrity

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"hash"
)

var (
	ErrDecryptionFailed = errors.New("decryption failed: authentication tag mismatch")
	ErrInvalidKeyLength = errors.New("invalid key length")
	ErrIntegrityFailed  = errors.New("integrity verification failed")
)

// DecryptAESCBCRaw decrypts without unpadding (caller handles IKEv2 padding).
// Input is iv(blockSize) || ciphertext.
func DecryptAESCBCRaw(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) < aes.BlockSize*2 || len(data)%aes.BlockSize != 0 {
		return nil, ErrDecryptionFailed
	}
	iv := data[:aes.BlockSize]
	ct := data[aes.BlockSize:]
	plaintext := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, ct)
	return plaintext, nil
}

func integrityHashFunc(id IntegrityID) func() hash.Hash {
	switch id {
	case AUTH_HMAC_SHA2_256_128:
		return sha256.New
	case AUTH_HMAC_SHA2_384_192:
		return sha512.New384
	case AUTH_HMAC_SHA2_512_256:
		return sha512.New
	case AUTH_NONE, AUTH_HMAC_SHA1_96:
		return nil
	default:
		panic("BUG: validated integrity algorithm has no hash")
	}
}

// ComputeIntegrity computes a truncated HMAC for the given data.
func ComputeIntegrity(id IntegrityID, key, data []byte) ([]byte, error) {
	t, err := LookupIntegrity(id.String())
	if err != nil {
		return nil, err
	}
	hf := integrityHashFunc(id)
	if hf == nil {
		return nil, ErrUnsupportedAlgorithm
	}
	mac := hmac.New(hf, key)
	mac.Write(data)
	full := mac.Sum(nil)
	return full[:t.TruncatedLength], nil
}

// VerifyIntegrity checks a truncated HMAC using constant-time comparison.
func VerifyIntegrity(id IntegrityID, key, data, expected []byte) error {
	computed, err := ComputeIntegrity(id, key, data)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(computed, expected) != 1 {
		return ErrIntegrityFailed
	}
	return nil
}

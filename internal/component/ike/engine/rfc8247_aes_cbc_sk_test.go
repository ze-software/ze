// VALIDATES: RFC 8247 Section 2.1 makes ENCR_AES_CBC a MUST for the IKE SA, with 128-bit
// and 256-bit keys. The configuration names resolve to it, the in-process PSK handshake
// negotiates it and keys SK_e at the key size, and the Encrypted payload the engine sends
// is AES-CBC under that key: the standard library's AES-CBC decrypts the IKE_AUTH request
// buildSKMessageCBCWithMsgID sealed, and the responder's decryptSKPayload opens the same
// bytes.
// PREVENTS: an IKE SA whose Encrypted payload is sealed by anything but AES-CBC under the
// negotiated key, and a proof of AES-CBC that runs a cipher helper the daemon never calls.
package engine

import (
	"bytes"
	"crypto/aes"
	gocipher "crypto/cipher"
	"errors"
	"testing"

	ikecrypto "github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
)

// rfc8247CBCGroup answers an IKE group whose one proposal offers this AES-CBC algorithm.
func rfc8247CBCGroup(algo ipsec.EncryptionAlgo) ipsec.IKEGroup {
	return ipsec.IKEGroup{
		Name: "test-ike-aes-cbc",
		Proposals: []ipsec.IKEProposal{{
			Number:     1,
			Encryption: algo,
			Hash:       ipsec.HashSHA256,
			DHGroup:    14,
		}},
	}
}

// rfc8247SK answers the one Encrypted payload of a protected message.
func rfc8247SK(t *testing.T, raw []byte) *wire.PayloadSK {
	t.Helper()
	msg := parseMsg(t, raw)
	if len(msg.Payloads) != 1 {
		t.Fatalf("the IKE_AUTH request carries %d outer payloads, want the Encrypted payload alone",
			len(msg.Payloads))
	}
	sk, ok := msg.Payloads[0].Payload.(*wire.PayloadSK)
	if !ok {
		t.Fatalf("the IKE_AUTH request's payload is %T, want *wire.PayloadSK", msg.Payloads[0].Payload)
	}
	return sk
}

// rfc8247OpenCBC decrypts an Encrypted payload's data with the standard library's AES-CBC,
// independently of the engine: the IV is the first block, and the ICV of icvOctets octets
// ends the data (RFC 7296 Section 3.14). It answers the plaintext with its padding and Pad
// Length still on.
func rfc8247OpenCBC(t *testing.T, key, data []byte, icvOctets int) []byte {
	t.Helper()
	if len(data) < 2*aes.BlockSize+icvOctets {
		t.Fatalf("the Encrypted payload holds %d octets, too few for an IV, one block and a %d-octet ICV",
			len(data), icvOctets)
	}
	iv := data[:aes.BlockSize]
	ciphertext := data[aes.BlockSize : len(data)-icvOctets]
	if len(ciphertext)%aes.BlockSize != 0 {
		t.Fatalf("the ciphertext is %d octets, not a multiple of the AES block", len(ciphertext))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher with a %d-octet key: %v", len(key), err)
	}
	plaintext := make([]byte, len(ciphertext))
	gocipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, ciphertext)
	return plaintext
}

// TestRFC8247AESCBCKeysTheIKESA checks that ENCR_AES_CBC is implemented for the IKE SA with
// 128-bit and 256-bit keys, on the path the daemon seals and opens the Encrypted payload
// with.
//
// RFC 8247 Section 2.1: "ENCR_AES_CBC is raised from SHOULD+ for 128-bit keys and MAY for
// 256-bit keys in [RFC4307] to MUST."
func TestRFC8247AESCBCKeysTheIKESA(t *testing.T) {
	// RFC requirement: RFC8247-2.1-2 positive -- the configuration names aes128 and aes256
	// resolve to ENCR_AES_CBC with a 128-bit and a 256-bit key; a PSK handshake under each
	// establishes an IKE SA on both ends that negotiated it, with a send key of 16 and 32
	// octets; the IKE_AUTH request buildSKMessageCBCWithMsgID sealed decrypts under that key
	// with the standard library's AES-CBC to the inner payloads, Padding and Pad Length; and
	// the responder's decryptSKPayload opens it to the same inner payloads.
	var negotiated ikecrypto.IKEProposal
	for _, tc := range []struct {
		algo ipsec.EncryptionAlgo
		bits uint16
	}{
		{ipsec.EncryptionAES128, 128},
		{ipsec.EncryptionAES256, 256},
	} {
		name := tc.algo.String()
		enc, err := ikecrypto.LookupEncryption(name)
		if err != nil {
			t.Fatalf("LookupEncryption(%s): %v", name, err)
		}
		if enc.ID != ikecrypto.ENCR_AES_CBC || enc.KeyLength != tc.bits {
			t.Fatalf("LookupEncryption(%s) = %+v, want ENCR_AES_CBC with a %d-bit key", name, enc, tc.bits)
		}

		ini, resp, _ := establishPSKGroup(t, rfc8247CBCGroup(tc.algo))
		for _, sa := range []*SA{ini, resp} {
			if sa.Proposal.Encryption.ID != ikecrypto.ENCR_AES_CBC || sa.Proposal.Encryption.KeyLength != tc.bits {
				t.Fatalf("the %s handshake negotiated %+v, want ENCR_AES_CBC with a %d-bit key",
					name, sa.Proposal.Encryption, tc.bits)
			}
		}
		key := skSendEncKey(ini)
		if len(key) != int(tc.bits)/8 {
			t.Fatalf("the %s IKE SA's send key is %d octets, want %d", name, len(key), tc.bits/8)
		}
		icvOctets := int(ini.Proposal.Integrity.TruncatedLength)
		if icvOctets == 0 {
			t.Fatalf("the %s IKE SA negotiated integrity %+v with no ICV length", name, ini.Proposal.Integrity)
		}

		raw := ini.LastSentMsg
		sk := rfc8247SK(t, raw)
		inner, err := decryptSKPayload(resp, raw, sk)
		if err != nil {
			t.Fatalf("decryptSKPayload of the %s IKE_AUTH request: %v", name, err)
		}
		if len(inner) == 0 {
			t.Fatalf("the %s IKE_AUTH request opened to no inner payloads, so the comparison proves nothing", name)
		}
		padded := rfc8247OpenCBC(t, key, sk.CipherText, icvOctets)
		if len(padded) <= len(inner) {
			t.Fatalf("AES-CBC-%d decrypted %d octets, fewer than the %d inner octets and a Pad Length",
				tc.bits, len(padded), len(inner))
		}
		if !bytes.Equal(padded[:len(inner)], inner) {
			t.Errorf("AES-CBC-%d of the IKE_AUTH request under the send key = %x, want the inner payloads %x",
				tc.bits, padded[:len(inner)], inner)
		}
		if padLen := int(padded[len(padded)-1]); padLen != len(padded)-len(inner)-1 {
			t.Errorf("AES-CBC-%d of the IKE_AUTH request ends with Pad Length %d, want %d",
				tc.bits, padLen, len(padded)-len(inner)-1)
		}
		negotiated = ini.Proposal
	}

	// RFC requirement: RFC8247-2.1-2 negative -- NegotiateIKE, the responder's selection,
	// negotiates the AES-CBC proposal the handshake chose and refuses the same proposal
	// with ENCR_3DES in place of the cipher, a cipher the IKE registry does not hold, with
	// ErrTransformUnspecified, with local policy holding the same proposal, so the
	// acceptance above is not a blanket accept.
	proposal := negotiated
	proposal.Number = 1
	control := []ikecrypto.IKEProposal{proposal}
	if _, err := ikecrypto.NegotiateIKE(control, control); err != nil {
		t.Fatalf("the negotiated AES-CBC proposal: NegotiateIKE = %v, want it negotiated", err)
	}
	// ENCR_3DES is admitted for ESP alone, so the IKE registry does not hold it.
	proposal.Encryption = ikecrypto.EncryptionTransform{ID: ikecrypto.ENCR_3DES}
	offer := []ikecrypto.IKEProposal{proposal}
	if _, err := ikecrypto.NegotiateIKE(offer, offer); !errors.Is(err, ikecrypto.ErrTransformUnspecified) {
		t.Errorf("ENCR_3DES for the IKE SA: NegotiateIKE = %v, want ErrTransformUnspecified", err)
	}
}

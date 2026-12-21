//go:build linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the combined-mode state Ze installs
// Related: rfc4302_sequence_integration_linux_test.go -- newSeqWire, the bench
// Related: rfc4106_gcm_install_linux_test.go -- the state Ze builds, without a kernel
//
// VALIDATES: the IV of every ESP packet the kernel sends on an AES-GCM or
// ChaCha20-Poly1305 SA Ze installed, read off the wire.
// PREVENTS: a claim about IVs that no packet was ever read for.
package dataplane

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/ze-software/ze/internal/test/userns"
)

// TestAEADIVIsEightOctetsAndNeverRepeats sends one plaintext many times on one
// SA and opens each captured packet with Go's own cipher. The packet opens only
// when its IV is the eight octets between the ESP header and the ciphertext, so
// the octets compared are the ones the kernel's cipher was invoked with.
func TestAEADIVIsEightOctetsAndNeverRepeats(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	newGCM := func(key []byte) (cipher.AEAD, error) {
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(block)
	}
	// RFC requirement: RFC4106-3.1-1 positive -- each of 17 ESP packets sent on an aes128gcm and on an aes256gcm SA opens with an IV of exactly the eight octets that follow the ESP header, the ciphertext starting at the ninth
	// RFC requirement: RFC4106-3.1-2 positive -- no two of those 17 packets, the one with the SA's last sequence number included, carry the same IV under the SA's one key
	// RFC requirement: RFC4106-2-1 positive -- the nonces those 17 packets open with, the SA's fixed salt and each packet's IV, are all different under the SA's one key
	// RFC requirement: RFC7634-2-1 positive -- each of 17 ESP packets sent on one chacha20poly1305 SA, the one with the SA's last sequence number included, opens with the IV it carries, and no two carry the same IV
	for _, tc := range []struct {
		algorithm string
		keyOctets int
		open      func(key []byte) (cipher.AEAD, error)
	}{
		{"aes128gcm", 16, newGCM},
		{"aes256gcm", 32, newGCM},
		{"chacha20poly1305", chacha20poly1305.KeySize, chacha20poly1305.New},
	} {
		t.Run(tc.algorithm, func(t *testing.T) {
			key := bytes.Repeat([]byte{0x76}, tc.keyOctets)
			salt := []byte{0x34, 0x35, 0x36, 0x37}
			aead, err := tc.open(key)
			if err != nil {
				t.Fatalf("the test's own cipher: %v", err)
			}
			w := newSeqWire(t, &SAParams{
				Proto: ProtoESP, IsAEAD: true, EncAlgo: tc.algorithm,
				EncKey: append(bytes.Clone(key), salt...),
			})

			const ordinary = 16
			payload := []byte("one plaintext")
			seen := make(map[string]int)
			for count := range ordinary + 1 {
				if count == ordinary {
					w.setSent(seqWireLast - 1)
				}
				// RFC 4303 Section 2: SPI (4), Sequence Number (4), then the IV (8),
				// the ciphertext and the ICV. The first eight octets are the AAD
				// (RFC 4106 Section 5, RFC 7634 Section 2.1).
				packet := w.sendProtected(payload)
				if len(packet) < 16+aead.Overhead() {
					t.Fatalf("packet %d is %d octets, too short for ESP with this cipher", count, len(packet))
				}
				iv := packet[8:16]
				plain, err := aead.Open(nil, append(bytes.Clone(salt), iv...), packet[16:], packet[:8])
				if err != nil {
					t.Fatalf("packet %d does not open with the eight-octet IV %x: %v", count, iv, err)
				}
				if !bytes.Contains(plain, payload) {
					t.Fatalf("packet %d carries %x, want the payload %x", count, plain, payload)
				}
				if earlier, repeated := seen[string(iv)]; repeated {
					t.Fatalf("packets %d and %d carry the same IV %x", earlier, count, iv)
				}
				seen[string(iv)] = count
			}
			// The IV follows the sequence number, so past the last one there is no
			// fresh IV left, and the kernel sends nothing.
			w.requireRefused(payload)
		})
	}
}
